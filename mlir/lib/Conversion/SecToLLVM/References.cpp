// Physical form of proven safe references, slices and string views (package
// 26). A proven `ref T` is the referent's address alone and a slice is
// {ptr data, iN len} (layout.md §§ 21(6), 22(2), 22(6)); a StringView has the
// same form as the string it borrows (§ 20(6)). The pass runs directly after
// the support gate, while types are still semantic, so every offset and
// stride comes from the module's sec.layouts records and never from a second
// placement.
//
// What it keeps apart:
//   - A dynamic-epoch reference (Arena.New) is {address, domain, epoch} and
//     belongs to sec-lower-strings. The two forms share one semantic type, so
//     they are told apart by the value's origin, never by the type.
//   - A referent that carries an owning array or an Arena stays a Place with
//     a lowered root; sec-lower-dynamic-arrays addresses it.
//   - A whole-Arena reference keeps its own slice in sec-lower-strings.
//
// No nonnull, noalias, dereferenceable or lifetime fact is attached to an
// address: the lowering promises no more than the proof it consumed.
//
// Rules:
//   - rules/memory/layout.md — §§ 11-13, 20(6), 21(6), 22
//   - rules/memory/reference_model.md — §§ 13, 45, 70-76
//   - rules/collections/collections.md — §§ 7.5, 7.9, 7.10
//   - rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 13-16, 22-25, 32-34

#include "References.h"
#include "DynamicArrays.h"
#include "OwnedArenas.h"
#include "PhysicalTypes.h"
#include "../../Analysis/ReferenceFacts.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/AttrTypeSubElements.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include "sec/Conversion/SecToLLVM/Passes.h"
#include "sec/Dialect/Sec/InterfaceTables.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/DenseSet.h"
#include "llvm/ADT/SetVector.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERREFERENCES
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

Type unnamed(Type type) {
  while (auto named = dyn_cast_or_null<sec::NamedType>(type))
    type = named.getBase();
  return type;
}

using sec::layoutRecord;

std::optional<int64_t> layoutFact(DictionaryAttr record, StringRef name) {
  auto value = record ? record.getAs<IntegerAttr>(name) : IntegerAttr();
  return value ? std::optional<int64_t>(value.getInt()) : std::nullopt;
}

Type referentOf(Type type) {
  if (auto shared = dyn_cast<sec::RefType>(type))
    return shared.getElementType();
  if (auto exclusive = dyn_cast<sec::RefMutType>(type))
    return exclusive.getElementType();
  return {};
}

Type sliceElement(Type type) {
  if (auto shared = dyn_cast<sec::SliceType>(type))
    return shared.getElementType();
  if (auto exclusive = dyn_cast<sec::SliceMutType>(type))
    return exclusive.getElementType();
  return {};
}

Type placeElement(Value place) {
  auto type = dyn_cast<sec::PlaceType>(place.getType());
  return type ? type.getElementType() : Type();
}

// A borrowed interface view: {object address, dispatch table address}.
// Rules: rules/declarations/interfaces.md — § 7.2(2).
bool isInterfaceView(Type type) { return isa_and_nonnull<sec::InterfaceType>(referentOf(type)); }

// A function value: {code address, environment address}.
// Rules: rules/declarations/lambda-functions.md — § 38; rules/memory/layout.md — § 23A.
bool isCallable(Type type) { return isa_and_nonnull<sec::CallableType>(type); }

bool carriesArena(Type type) {
  bool found = false;
  type.walk([&](Type nested) { found = found || isa<sec::ArenaType>(nested); });
  return found;
}

// A value whose slot and ownership belong to sec-lower-dynamic-arrays or, for
// a whole Arena, to sec-lower-strings.
bool carriesOwner(Type type) { return type && (sec::carriesDynamicArray(type) || carriesArena(type)); }

bool isWholeArena(Type type) { return isa_and_nonnull<sec::ArenaType>(type); }

// The operation a projected Place starts from.
Value placeRoot(Value place) {
  while (Operation *definition = place.getDefiningOp()) {
    if (!isa<sec::PlaceFieldOp, sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp, sec::DynamicArrayElementPlaceOp>(definition))
      break;
    place = definition->getOperand(0);
  }
  return place;
}

// The LLVM type of a value that is one machine value or the string
// descriptor, or null. Such a value needs no recorded offset: a plan without
// alignment facts still gives every access of it the same target type.
Type wholeMachineType(Type type, unsigned width) {
  type = unnamed(type);
  MLIRContext *context = type.getContext();
  if (isa<sec::StringType>(type))
    return LLVM::LLVMStructType::getLiteral(context, {LLVM::LLVMPointerType::get(context), IntegerType::get(context, width)});
  if (isa<sec::IntType, sec::UIntType>(type))
    return IntegerType::get(context, width);
  if (isa<sec::CharType>(type))
    return IntegerType::get(context, 8);
  if (isa<sec::RuneType>(type))
    return IntegerType::get(context, 32);
  if (auto integer = dyn_cast<IntegerType>(type))
    return IntegerType::get(context, std::max(8u, integer.getWidth()));
  return sec::isBinaryFloat(type) ? type : Type();
}

// Whether a type has a value this track represents and, for a stored value,
// the resolved record its slot needs.
bool isStored(Operation *op, Type type) {
  if (!type || !sec::isRepresentedPayloadType(type))
    return false;
  if (sec::isBorrowedViewType(unnamed(type)) || isa<sec::RawPtrType, sec::CallableType>(unnamed(type)))
    return true;
  if (wholeMachineType(type, 64))
    return true;
  auto module = dyn_cast<ModuleOp>(op);
  DictionaryAttr record = layoutRecord(module ? module : op->getParentOfType<ModuleOp>(), type);
  return layoutFact(record, "stride") && layoutFact(record, "align");
}

// Whether a Place root is one this pass turns into an address.
bool isAddressedRoot(Value root) {
  Operation *definition = root.getDefiningOp();
  Type element = placeElement(root);
  if (!definition || !element || isWholeArena(element))
    return false;
  if (auto deref = dyn_cast<sec::PlaceDerefOp>(definition))
    return sec::isBorrowedViewType(deref.getReference().getType()) && isStored(definition, element);
  if (isa<sec::SliceElementPlaceOp>(definition))
    return isStored(definition, element);
  if (carriesOwner(element))
    return false;
  if (auto storage = dyn_cast<sec::PlaceStorageOp>(definition))
    return storage.getAddressSpace() == "ordinary" && isStored(definition, element);
  if (auto global = dyn_cast<sec::PlaceStaticOp>(definition))
    return global.getAddressSpace() == "ordinary" && isStored(definition, element);
  return isa<sec::PlaceValueOp, sec::LoweredTypedAddressOp>(definition) && isStored(definition, element);
}

bool needsNoDestruction(Operation *op, std::optional<StringRef> plan) {
  return !plan || sec::destructionNeedsNoCode(op, *plan);
}

} // namespace

bool sec::isBorrowedViewType(Type type) {
  if (Type referent = referentOf(type))
    return !isWholeArena(referent);
  return sliceElement(type) || isa<sec::StringViewType>(type);
}

// A value made of addresses alone: a borrow or a function value.
static bool isAddressValue(Type type) { return sec::isBorrowedViewType(type) || isCallable(unnamed(type)); }

bool sec::isSlottedType(ModuleOp module, Type type) {
  return carriesOwner(type) || isStored(module.getOperation(), type);
}

bool sec::isReferencePlace(Value place) {
  Value root = placeRoot(place);
  return isAddressedRoot(root) && !carriesOwner(placeElement(root));
}

bool sec::isBorrowedOwnerRoot(Value place) {
  Type element = placeElement(place);
  return element && carriesOwner(element) && place.getDefiningOp() &&
         isa<sec::PlaceDerefOp, sec::SliceElementPlaceOp>(place.getDefiningOp()) && isAddressedRoot(place);
}

bool sec::isLoweredReferenceOperation(Operation *op) {
  // Places: the root decides. One that carries an owner is addressed by
  // sec-lower-dynamic-arrays below the root this pass gives it.
  if (isa<sec::PlaceDerefOp, sec::SliceElementPlaceOp, sec::PlaceValueOp, sec::PlaceStorageOp, sec::PlaceStaticOp>(op))
    return isAddressedRoot(op->getResult(0));
  if (isa<sec::PlaceFieldOp, sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp, sec::PlaceArrayIndexInBoundsOp, sec::PlaceReadOp,
          sec::PlaceWriteOp, sec::OwnCopyFromPlaceOp, sec::OwnMoveFromPlaceOp, sec::OwnInitializePlaceOp, sec::RawPtrFromPlaceOp>(op)) {
    Value root = placeRoot(op->getOperand(0));
    return isAddressedRoot(root) && !carriesOwner(placeElement(root));
  }
  if (auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op)) {
    Value root = placeRoot(replace.getPlace());
    return isAddressedRoot(root) && !carriesOwner(placeElement(root)) && !replace.getIfOwned() &&
           needsNoDestruction(op, replace.getDestructionPlan());
  }
  if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op)) {
    Value root = placeRoot(destroy.getPlace());
    return isAddressedRoot(root) && !carriesOwner(placeElement(root)) && needsNoDestruction(op, destroy.getDestructionPlan());
  }
  // The move of a value that owns no storage is that value; its explicit end
  // runs no code. An owner's move belongs to the pass that lowers the owner.
  if (auto move = dyn_cast<sec::OwnMoveOp>(op))
    return !carriesOwner(move.getSource().getType());
  if (auto destroy = dyn_cast<sec::OwnDestroyValueOp>(op))
    return !carriesOwner(destroy.getValue().getType()) && needsNoDestruction(op, destroy.getDestructionPlan());
  // The address of a captured Place in a defer record, and the Place read back
  // from it (Cleanups.cpp).
  if (auto address = dyn_cast<sec::LoweredTypedAddressOp>(op)) {
    if (isa<sec::PlaceType>(address.getPointer().getType()))
      return isAddressedRoot(address.getPointer()) || carriesOwner(placeElement(address.getPointer()));
    Value source = address.getAddress();
    if (!isa<sec::PlaceType>(source.getType()) || !isa<LLVM::LLVMPointerType>(address.getPointer().getType()))
      return false;
    return carriesOwner(placeElement(placeRoot(source))) ? sec::isAddressedPlace(source) : isAddressedRoot(placeRoot(source));
  }
  // Borrows of an addressed Place, and transfers of a proven reference.
  auto proven = [&]() {
    auto policy = op->getAttrOfType<StringAttr>("validity_policy");
    return policy && policy.getValue() == "proven" && sec::isBorrowedViewType(op->getResult(0).getType());
  };
  auto borrows = [&](Value source) {
    if (sec::isBorrowedViewType(source.getType()))
      return true;
    Value root = placeRoot(source);
    return isAddressedRoot(root) || (carriesOwner(placeElement(root)) && sec::isAddressedPlace(source));
  };
  if (isa<sec::RefBorrowSharedOp, sec::RefBorrowMutOp, sec::RefReborrowSharedOp, sec::RefReborrowMutOp, sec::SliceBorrowSharedOp,
          sec::SliceBorrowMutOp, sec::SliceReborrowSharedOp, sec::SliceReborrowMutOp, sec::StringViewBorrowOp>(op))
    return proven() && borrows(op->getOperand(0));
  if (isa<sec::InterfaceViewOp, sec::InterfaceUpcastOp>(op))
    return proven();
  if (isa<sec::CallableFunctionOp, sec::CallableStrengthenOp>(op))
    return true;
  if (auto closure = dyn_cast<sec::CallableClosureOp>(op))
    return llvm::all_of(closure.getCaptures().getTypes(), [&](Type type) { return isStored(op, type); });
  if (auto capture = dyn_cast<sec::CallableCaptureOp>(op))
    return isStored(op, capture.getValue().getType());
  if (auto convert = dyn_cast<sec::NamedConvertOp>(op))
    return isCallable(unnamed(convert.getValue().getType()));
  if (isa<sec::RefCopySharedOp, sec::RefMoveOp, sec::RefFromRawOp, sec::SliceCopySharedOp, sec::SliceMoveMutOp>(op))
    return proven();
  if (isa<sec::RefCompareOp, sec::RefEndBorrowOp>(op))
    return sec::isBorrowedViewType(op->getOperand(0).getType());
  if (isa<sec::SliceLenOp, sec::SliceDataPtrOp, sec::SliceIndexInBoundsOp, sec::SliceFillOp, sec::StringViewDecodeNextOp, sec::StringViewByteLenOp, sec::StringViewTextOp>(op))
    return sec::isBorrowedViewType(op->getOperand(0).getType()) || borrows(op->getOperand(0));
  if (auto length = dyn_cast<sec::StringRuneLenOp>(op))
    return !isa<sec::StringType>(length.getSource().getType()) && borrows(length.getSource());
  return isa<sec::SliceRangeNormalizeOp, sec::SliceRangeCheckOp>(op);
}

namespace {

// Rewrites one module in place. A reference value keeps its semantic type
// until the end, when every remaining value, signature and type attribute is
// retyped at once.
class Rewriter {
public:
  explicit Rewriter(ModuleOp module) : module(module), builder(module.getContext()) {
    MLIRContext *context = module.getContext();
    width = DataLayout(module).getTypeSizeInBits(IndexType::get(context)).getFixedValue();
    count = IntegerType::get(context, width);
    pointer = LLVM::LLVMPointerType::get(context);
    view = LLVM::LLVMStructType::getLiteral(context, {pointer, count});
    dispatched = LLVM::LLVMStructType::getLiteral(context, {pointer, pointer});
    replacer.addReplacement([this, context](Type type) -> std::optional<Type> {
      if (isa<sec::StringViewType>(type))
        return Type(sec::StringType::get(context));
      if (sliceElement(type))
        return Type(view);
      // A named function type is the same two addresses (layout.md § 18).
      if (isInterfaceView(type) || isCallable(unnamed(type)))
        return Type(dispatched);
      if (referentOf(type) && sec::isBorrowedViewType(type))
        return Type(pointer);
      return std::nullopt;
    });
  }

  LogicalResult run() {
    markEpochValues();
    rejectMixedResults();
    SmallVector<Operation *> work, bounded, derived, ended;
    llvm::SetVector<Operation *> slots;
    // The argument a call's result refers to, found while its view still stands.
    DenseMap<Operation *, Value> returned;
    module.walk([&](Operation *op) {
      if (touchesEpoch(op)) {
        if (isCallBounded(op)) {
          bounded.push_back(op);
          return;
        }
        if (Value argument = returnedArgument(op))
          returned[op] = argument;
        if (returned.contains(op) || isDerivedReference(op)) {
          derived.push_back(op);
          return;
        }
        // The end of a borrow leaves no runtime work in either form.
        if (isa<sec::RefEndBorrowOp>(op))
          ended.push_back(op);
        else
          rejectEpochEscape(op);
        return;
      }
      if (auto root = dyn_cast<sec::PlaceStorageOp>(op); root && isAddressedRoot(root.getResult()))
        if (Operation *declaration = root.getStorage().getDefiningOp())
          slots.insert(declaration);
      if (sec::isLoweredReferenceOperation(op))
        work.push_back(op);
      // Storage of a reference or a function value is an ordinary slot of its
      // physical value.
      if (auto declare = dyn_cast<sec::StorageDeclareOp>(op);
          declare && isAddressValue(unnamed(cast<sec::StorageType>(declare.getStorage().getType()).getElementType())))
        slots.insert(op);
    });
    if (failed)
      return failure();
    for (Operation *declaration : slots)
      lowerSlot(cast<sec::StorageDeclareOp>(declaration));
    for (Operation *op : work)
      rewrite(op);
    for (Operation *op : ended)
      op->erase();
    // A reference derived from a dynamic-epoch one is a new address in the
    // same domain and epoch: the bare one a callee returns, or a reborrowed
    // Place. A copy is the value itself.
    for (Operation *op : derived) {
      Value argument = returned.lookup(op);
      Value source = argument ? argument.getDefiningOp()->getOperand(0) : op->getOperand(0);
      builder.setInsertionPoint(op);
      Value address;
      if (argument) {
        auto call = cast<sec::CallDirectOp>(op);
        auto lowered = builder.create<sec::CallDirectOp>(op->getLoc(), TypeRange{pointer}, call.getCalleeAttr(), call.getArguments());
        for (NamedAttribute attribute : op->getDiscardableAttrs())
          if (attribute.getName() != "sec.reference")
            lowered->setDiscardableAttr(attribute.getName(), attribute.getValue());
        address = lowered->getResult(0);
      } else {
        address = builder.create<sec::LoweredTypedAddressOp>(op->getLoc(), pointer, source);
      }
      if (isa<sec::PlaceType>(source.getType()))
        source = placeRoot(source).getDefiningOp<sec::PlaceDerefOp>().getReference();
      Value rebuilt = builder.create<sec::LoweredRebaseReferenceOp>(op->getLoc(), op->getResult(0).getType(), address, source);
      epoch.insert(rebuilt);
      op->getResult(0).replaceAllUsesWith(rebuilt);
      epoch.erase(op->getResult(0));
      op->erase();
    }
    // The callee receives the bare address; the reference and the Places
    // below it stay with the pass that lowers the epoch.
    for (Operation *op : bounded) {
      builder.setInsertionPoint(op);
      Value address = builder.create<sec::LoweredTypedAddressOp>(op->getLoc(), pointer, op->getOperand(0));
      op->getResult(0).replaceAllUsesWith(address);
      op->erase();
    }
    // A projection may stand in an earlier block than the Place below it, so
    // the walk repeats while it still frees another one.
    for (bool progress = true; progress;) {
      progress = false;
      for (Operation *op : llvm::reverse(work)) {
        if (erased.contains(op) || !op->use_empty() || !isa<sec::PlaceStorageOp, sec::PlaceStaticOp, sec::PlaceValueOp, sec::PlaceDerefOp, sec::PlaceFieldOp,
                                                        sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp, sec::SliceElementPlaceOp,
                                                        sec::LoweredTypedAddressOp>(op))
          continue;
        erased.insert(op);
        op->erase();
        progress = true;
      }
    }
    retype();
    return success(!failed);
  }

private:
  // ---- Dynamic-epoch values ------------------------------------------------

  static bool carriesEpochType(Type type) {
    bool found = false;
    type.walk([&](Type nested) { found = found || sec::isEpochReferenceType(nested); });
    return found;
  }

  // Whether a function hands its caller the {address, domain, epoch} form as
  // the success value of its Result: a fact of its signature, so a caller in
  // another module knows it too (layout.md § 22(6)).
  static bool returnsEpoch(Operation *function) { return function && function->hasAttr("sec.result_validity"); }

  bool callsEpochProducer(Operation *op) {
    auto call = dyn_cast<sec::CallDirectOp>(op);
    return call && returnsEpoch(SymbolTable::lookupNearestSymbolFrom(op, call.getCalleeAttr()));
  }

  // The call-bounded argument whose referent the direct reference a call
  // returns lies in: its facts keep that argument's epoch, while the callee
  // returns a bare address.
  // Rules: rules/memory/reference_model.md — § 45(6).
  static Value returnedArgument(Operation *op) {
    if (!isa<sec::CallDirectOp>(op) || op->getNumResults() != 1 || !isa<sec::RefType, sec::RefMutType>(op->getResult(0).getType()) ||
        !sec::detail::referenceFacts(op->getResult(0)).dynamic)
      return {};
    auto origins = sec::detail::returnedOperands(op);
    if (!origins || !llvm::all_equal(*origins) || !origins->front())
      return {};
    Value argument = sec::detail::viewedObject(origins->front());
    Operation *definition = argument.getDefiningOp();
    return definition && isCallBounded(definition) ? argument : Value();
  }

  // A Result that takes the epoch form holds no address of another kind.
  void rejectMixedResults() {
    module.walk([&](sec::ResultOkOp ok) {
      if (ok->getNumOperands() == 0 || !epoch.contains(ok->getResult(0)) || epoch.contains(ok->getOperand(0)))
        return;
      ok->emitError("[unsupported-lowering] the Sec MLIR -> LLVM track does not lower a Result that holds an Arena "
                    "reference on one path and an ordinary one on another yet");
      failed = true;
    });
  }

  // The values an Arena.New reference flows to: through Result wrapping and
  // unwrapping, holders (also rebindable ones in storage) and branches. Everything else of the same type is a
  // proven address.
  // The other values that meet one of them at a branch, such as the failure
  // result of the same operation, share its representation.
  void markEpochValues() {
    SmallVector<Value> pending;
    auto mark = [&](Value value) {
      if (carriesEpochType(value.getType()) && epoch.insert(value).second)
        pending.push_back(value);
    };
    module.walk([&](Operation *op) {
      if (auto allocate = dyn_cast<sec::ArenaNewOp>(op))
        mark(allocate.getReference());
      else if (callsEpochProducer(op) || returnedArgument(op))
        mark(op->getResult(0));
      else if (isa<func::ReturnOp>(op) && returnsEpoch(op->getParentOp()))
        mark(op->getOperand(0));
      // A holder read back from a cleanup record (Cleanups.cpp).
      else if (auto read = dyn_cast<sec::PlaceReadOp>(op); read && read.getPlace().getDefiningOp<sec::LoweredTypedAddressOp>() &&
                                                           sec::detail::referenceFacts(read.getResult()).dynamic)
        mark(read.getPlace());
    });
    while (!pending.empty()) {
      Value value = pending.pop_back_val();
      if (auto argument = dyn_cast<BlockArgument>(value); argument && !argument.getOwner()->isEntryBlock())
        for (Block *predecessor : argument.getOwner()->getPredecessors())
          if (auto branch = dyn_cast<BranchOpInterface>(predecessor->getTerminator()))
            for (unsigned index = 0, count = branch->getNumSuccessors(); index < count; ++index)
              if (branch->getSuccessor(index) == argument.getOwner())
                mark(branch.getSuccessorOperands(index)[argument.getArgNumber()]);
      for (OpOperand &use : value.getUses()) {
        Operation *user = use.getOwner();
        if (isa<sec::PlaceDerefOp>(user))
          markReborrowed(user->getResult(0), mark);
        else if (isDerivedReference(user))
          mark(user->getResult(0));
        if (auto branch = dyn_cast<BranchOpInterface>(user)) {
          if (std::optional<BlockArgument> argument = branch.getSuccessorBlockArgument(use.getOperandNumber()))
            mark(*argument);
          continue;
        }
        if (isa<sec::ResultOkOp, sec::ResultUnwrapOkOp, sec::PlaceValueOp, sec::PlaceStorageOp, sec::PlaceReadOp, sec::StorageLoadOp,
                sec::RefMoveOp>(user))
          for (Value result : user->getResults())
            mark(result);
        if (isa<sec::StorageInitOp, sec::StorageStoreOp>(user) && use.getOperandNumber() == 1)
          mark(user->getOperand(0));
      }
    }
  }

  // A reference taken from a dynamic-epoch one that keeps its epoch.
  static bool isDerivedReference(Operation *op) {
    return isa<sec::RefReborrowSharedOp, sec::RefReborrowMutOp, sec::RefCopySharedOp>(op) &&
           sec::detail::referenceFacts(op->getResult(0)).dynamic;
  }

  // Every reference reborrowed from `place` or a Place below it.
  static void markReborrowed(Value place, llvm::function_ref<void(Value)> mark) {
    for (Operation *user : place.getUsers())
      if (isDerivedReference(user))
        mark(user->getResult(0));
      else if (isa<sec::PlaceFieldOp, sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp>(user) && user->getOperand(0) == place)
        markReborrowed(user->getResult(0), mark);
  }

  bool touchesEpoch(Operation *op) {
    auto marked = [&](Value value) { return epoch.contains(value); };
    if (llvm::any_of(op->getOperands(), marked) || llvm::any_of(op->getResults(), marked))
      return true;
    // A Place below the referent of such a reference.
    if (op->getNumOperands() != 0 && isa<sec::PlaceType>(op->getOperand(0).getType()))
      if (auto deref = placeRoot(op->getOperand(0)).getDefiningOp<sec::PlaceDerefOp>())
        return epoch.contains(deref.getReference());
    return false;
  }

  // A dynamic-epoch reference validated for one call, which
  // sec-verify-reference-discharges keeps inside that call.
  // Rules: rules/memory/reference_model.md — § 45(6).
  static bool isCallBounded(Operation *op) {
    auto proof = op->getAttrOfType<StringAttr>("validity_proof");
    return isa<sec::RefReborrowSharedOp, sec::RefReborrowMutOp>(op) && proof && proof.getValue() == "call-bounded-validation";
  }

  // A dynamic-epoch value may not take the form of a proven one.
  void rejectEpochEscape(Operation *op) {
    if (isa<func::ReturnOp>(op) && returnsEpoch(op->getParentOp()))
      return;
    if (callsEpochProducer(op) && llvm::none_of(op->getOperands(), [&](Value operand) { return epoch.contains(operand); }))
      return;
    if (!isa<sec::RefBorrowSharedOp, sec::RefBorrowMutOp, sec::RefReborrowSharedOp, sec::RefReborrowMutOp, sec::RefCopySharedOp,
             sec::SliceBorrowSharedOp, sec::SliceBorrowMutOp, sec::RawPtrFromPlaceOp, sec::CallDirectOp, sec::CallForeignOp, func::ReturnOp,
             sec::StructConstructOp, sec::UnionConstructOp, sec::ArrayConstructOp>(op))
      return;
    op->emitError("[unsupported-lowering] the Sec MLIR -> LLVM track does not lower '")
        << op->getName() << "' over a dynamic-epoch reference yet";
    failed = true;
  }

  // ---- Small builders ------------------------------------------------------

  Value constant(IntegerType type, int64_t value) {
    return builder.create<LLVM::ConstantOp>(loc, type, builder.getIntegerAttr(type, value));
  }
  Value constant(int64_t value) { return constant(count, value); }

  Value advance(Value base, Value bytes) {
    return builder.create<LLVM::GEPOp>(loc, pointer, builder.getI8Type(), base, ArrayRef<LLVM::GEPArg>{bytes});
  }

  Value scaled(Value index, Type element) {
    return builder.create<LLVM::MulOp>(loc, index, constant(strideOf(element)));
  }

  // The element stride: the resolved record's, or the physical size of a
  // machine value or reference the module has no record of.
  int64_t strideOf(Type element) {
    if (std::optional<int64_t> stride = layoutFact(layoutRecord(module, element), "stride"))
      return *stride;
    if (Type machine = wholeMachineType(element, width)) {
      if (isa<LLVM::LLVMStructType>(machine))
        return width / 4;
      return int64_t(llvm::PowerOf2Ceil(llvm::divideCeil(machine.getIntOrFloatBitWidth(), 8)));
    }
    return sliceElement(unnamed(element)) || isInterfaceView(unnamed(element)) || isa<sec::StringViewType, sec::CallableType>(unnamed(element)) ? width / 4 : width / 8;
  }

  // An integer value between its semantic type and a signless carrier.
  Value carrier(Value value, Type type, bool isSigned) {
    if (value.getType() == type)
      return value;
    return builder.create<sec::LoweredIntCarrierOp>(loc, type, value, isSigned);
  }

  unsigned integerWidth(Type type) {
    type = unnamed(type);
    if (isa<sec::IntType, sec::UIntType>(type))
      return width;
    if (isa<sec::CharType>(type))
      return 8;
    if (isa<sec::RuneType>(type))
      return 32;
    auto integer = dyn_cast<IntegerType>(type);
    return integer ? integer.getWidth() : width;
  }

  Value compare(LLVM::ICmpPredicate predicate, Value left, Value right) {
    return builder.create<LLVM::ICmpOp>(loc, predicate, left, right);
  }

  Value inBounds(Value index, bool isSigned, Value length) {
    unsigned wide = std::max(width, integerWidth(index.getType()));
    auto type = builder.getIntegerType(wide);
    if (wide > width)
      length = builder.create<LLVM::ZExtOp>(loc, type, length);
    return compare(LLVM::ICmpPredicate::ult, carrier(index, type, isSigned), length);
  }

  // The physical value of a reference or slice that may still have its
  // semantic type; both are the same value once the module is retyped.
  Value field(Value slice, int64_t position) {
    Type result = view.getBody()[position];
    auto extract = builder.create<LLVM::ExtractValueOp>(loc, result, physical(slice, view), builder.getDenseI64ArrayAttr(position));
    return extract;
  }

  Value physical(Value value, Type type) {
    if (value.getType() == type)
      return value;
    return builder.create<UnrealizedConversionCastOp>(loc, type, value).getResult(0);
  }

  Value describe(Value data, Value length) {
    Value result = builder.create<LLVM::UndefOp>(loc, view);
    result = builder.create<LLVM::InsertValueOp>(loc, result, data, builder.getDenseI64ArrayAttr(0));
    return builder.create<LLVM::InsertValueOp>(loc, result, length, builder.getDenseI64ArrayAttr(1));
  }

  Value dispatchView(Value object, Value table) {
    Value result = builder.create<LLVM::UndefOp>(loc, dispatched);
    result = builder.create<LLVM::InsertValueOp>(loc, result, object, builder.getDenseI64ArrayAttr(0));
    return builder.create<LLVM::InsertValueOp>(loc, result, table, builder.getDenseI64ArrayAttr(1));
  }

  // The same object with the table of an inherited interface: each table
  // names those of its direct parents after its slots.
  // Rules: rules/declarations/interfaces.md — § 7.2(7).
  Value inherited(sec::InterfaceUpcastOp upcast) {
    Value source = physical(upcast.getSource(), dispatched);
    Value table = builder.create<LLVM::ExtractValueOp>(loc, pointer, source, builder.getDenseI64ArrayAttr(1));
    Type reached = referentOf(upcast.getSource().getType());
    for (int32_t step : upcast.getPath()) {
      auto definition = sec::interfaceDefinitionOf(upcast, reached);
      Value entry = builder.create<LLVM::GEPOp>(loc, pointer, pointer, table, ArrayRef<LLVM::GEPArg>{int32_t(definition.getSlots().size()) + step});
      auto parent = builder.create<LLVM::LoadOp>(loc, pointer, entry);
      parent.setInvariant(true);
      table = parent;
      reached = cast<TypeAttr>(definition.getParents()[step]).getValue();
    }
    return dispatchView(builder.create<LLVM::ExtractValueOp>(loc, pointer, source, builder.getDenseI64ArrayAttr(0)), table);
  }

  // One stored value at an address. A reference or slice is its physical
  // value; anything else is a typed raw access.
  Value load(Value source, Type element, int64_t align = 0) {
    Type lowered = replacer.replace(unnamed(element));
    if (isa<LLVM::LLVMPointerType, LLVM::LLVMStructType>(lowered))
      return builder.create<LLVM::LoadOp>(loc, lowered, source, static_cast<unsigned>(align));
    Type result = replacer.replace(element);
    Value typed = builder.create<sec::LoweredTypedAddressOp>(loc, sec::RawPtrType::get(builder.getContext(), result), source);
    auto read = builder.create<sec::RawPtrReadOp>(loc, result, typed);
    if (align != 0)
      read->setAttr("sec.access_alignment", builder.getI64IntegerAttr(align));
    return read;
  }

  void store(Value target, Type element, Value value, int64_t align = 0) {
    Type lowered = replacer.replace(unnamed(element));
    if (isa<LLVM::LLVMPointerType, LLVM::LLVMStructType>(lowered)) {
      builder.create<LLVM::StoreOp>(loc, physical(value, lowered), target, static_cast<unsigned>(align));
      return;
    }
    Value typed = builder.create<sec::LoweredTypedAddressOp>(
        loc, sec::RawPtrType::get(builder.getContext(), replacer.replace(element)), target);
    auto write = builder.create<sec::RawPtrWriteOp>(loc, typed, value);
    if (align != 0)
      write->setAttr("sec.access_alignment", builder.getI64IntegerAttr(align));
  }

  Value entrySlot(func::FuncOp function, Type held) {
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToStart(&function.getBody().front());
    return slotHere(held);
  }

  // Room for the environment word of a function value.
  Value environmentWord(func::FuncOp function) {
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToStart(&function.getBody().front());
    return builder.create<LLVM::AllocaOp>(loc, pointer, pointer, constant(1), 0u);
  }

  // Room for an environment that lies in the frame.
  Value environmentSlot(func::FuncOp function, int64_t size, int64_t align) {
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToStart(&function.getBody().front());
    Type bytes = LLVM::LLVMArrayType::get(builder.getI8Type(), std::max<int64_t>(size, 1));
    return builder.create<LLVM::AllocaOp>(loc, pointer, bytes, constant(1), static_cast<unsigned>(align));
  }

  // A slot for one value at the builder's point. Outside the entry block each
  // execution is a new instance that lives until the function returns.
  // Rules: rules/control-flow/defer.md -- § 13; rules/memory/layout.md -- § 24(2).
  Value slotHere(Type held) {
    DictionaryAttr record = layoutRecord(module, held);
    Type whole = wholeMachineType(held, width);
    if (whole && !layoutFact(record, "align"))
      return builder.create<LLVM::AllocaOp>(loc, pointer, whole, constant(1), 0u);
    int64_t align = layoutFact(record, "align").value_or(width / 8);
    // A zero-sized value still has an address of its own (layout.md § 24(2)).
    Value bytes = constant(std::max<int64_t>(1, strideOf(held)));
    return builder.create<LLVM::AllocaOp>(loc, pointer, builder.getI8Type(), bytes, static_cast<unsigned>(align));
  }

  // ---- Slots and addresses -------------------------------------------------

  // An addressed local is one entry-block stack slot that every load, store
  // and Place of it names.
  void lowerSlot(sec::StorageDeclareOp declare) {
    loc = declare.getLoc();
    Type held = cast<sec::StorageType>(declare.getStorage().getType()).getElementType();
    Value slot;
    if (declare->hasAttr(sec::kFrameInstanceAttr)) {
      builder.setInsertionPoint(declare);
      slot = slotHere(held);
    } else {
      slot = entrySlot(declare->getParentOfType<func::FuncOp>(), held);
    }
    for (Operation *user : llvm::make_early_inc_range(declare.getStorage().getUsers())) {
      builder.setInsertionPoint(user);
      loc = user->getLoc();
      if (auto read = dyn_cast<sec::StorageLoadOp>(user)) {
        read.getResult().replaceAllUsesWith(load(slot, held));
        read.erase();
      } else if (isa<sec::StorageInitOp, sec::StorageStoreOp>(user)) {
        store(slot, held, user->getOperand(1));
        user->erase();
      } else if (auto root = dyn_cast<sec::PlaceStorageOp>(user)) {
        addresses[root.getResult()] = slot;
      } else if (auto address = dyn_cast<sec::StorageAddressOp>(user)) {
        address.getPointer().replaceAllUsesWith(
            builder.create<sec::LoweredTypedAddressOp>(loc, address.getPointer().getType(), slot).getResult());
        address.erase();
      } else if (auto empty = sec::emptyUnionState(held);
                 empty && isa<sec::StorageInitEmptyOp, sec::StorageIsEmptyOp>(user)) {
        Value state = builder.create<LLVM::ConstantOp>(
            loc, empty->first, builder.getIntegerAttr(empty->first, empty->second));
        if (isa<sec::StorageInitEmptyOp>(user)) {
          builder.create<LLVM::StoreOp>(loc, state, slot);
        } else {
          Value tag = builder.create<LLVM::LoadOp>(loc, empty->first, slot);
          user->getResult(0).replaceAllUsesWith(
              builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::eq, tag, state));
        }
        user->erase();
      } else {
        user->emitError("[unsupported-lowering] the Sec MLIR -> LLVM track does not lower '")
            << user->getName() << "' over addressed storage yet";
        failed = true;
      }
    }
    if (declare->use_empty() || llvm::all_of(declare.getStorage().getUsers(), [](Operation *user) { return isa<sec::PlaceStorageOp>(user); }))
      storages.push_back(declare);
  }

  // A referent root that carries an owner. The gate decided its shape; the
  // reference it dereferences may already be the address of a local borrow.
  static bool isOwnerReferent(Value place) {
    Type element = placeElement(place);
    return isa_and_nonnull<sec::PlaceDerefOp, sec::SliceElementPlaceOp>(place.getDefiningOp()) && carriesOwner(element) &&
           !isWholeArena(element);
  }

  // The address a Place names, computed once where the Place is defined.
  Value address(Value place) {
    if (Value known = addresses.lookup(place))
      return known;
    Operation *definition = place.getDefiningOp();
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointAfter(definition);
    Location saved = loc;
    loc = definition->getLoc();
    Value result;
    if (carriesOwner(placeElement(placeRoot(place)))) {
      // The owner's pass computes the address of this Place.
      if (isOwnerReferent(place))
        result = referentAddress(definition);
      else
        result = physical(place, pointer);
    } else if (auto root = dyn_cast<sec::PlaceValueOp>(definition)) {
      if (root->hasAttr(sec::kFrameInstanceAttr)) {
        Value held = root->getOperand(0);
        result = slotHere(held.getType());
        store(result, held.getType(), held);
      } else {
        result = spill(root);
      }
    } else if (auto root = dyn_cast<sec::LoweredTypedAddressOp>(definition)) {
      result = root.getAddress();
    } else if (auto root = dyn_cast<sec::PlaceStaticOp>(definition)) {
      // The global exists as an LLVM symbol only once its physical type is
      // selected; sec-finalize-for-llvm turns this into its address.
      result = builder.create<sec::LoweredStaticAddressOp>(loc, pointer, root.getGlobalAttr());
    } else if (auto projection = dyn_cast<sec::PlaceFieldOp>(definition)) {
      auto offsets = layoutRecord(module, placeElement(projection.getBase())).getAs<ArrayAttr>("field_offsets");
      result = advance(address(projection.getBase()), constant(cast<IntegerAttr>(offsets[projection.getField()]).getInt()));
    } else if (auto projection = dyn_cast<sec::PlaceArrayElementOp>(definition)) {
      result = advance(address(projection.getBase()),
                       scaled(carrier(projection.getIndex(), count, false), placeElement(projection.getResult())));
    } else if (auto payload = dyn_cast<sec::PlaceUnionPayloadOp>(definition)) {
      result = advance(address(payload.getBase()), constant(payloadOffset(payload)));
    } else {
      result = referentAddress(definition);
    }
    loc = saved;
    addresses[place] = result;
    return result;
  }

  // The alignment the chain proves for a Place: its root's recorded one,
  // reduced by every offset and stride on the way down; zero while it is the
  // element's own, so only a packed or explicitly placed field differs
  // (layout.md §§ 27, 47.5; struct.md § 15A).
  int64_t accessAlignment(Value place) {
    int64_t natural = layoutFact(layoutRecord(module, placeElement(place)), "align").value_or(0);
    int64_t proven = provenAlignment(place);
    return natural == 0 || proven == 0 || proven >= natural ? 0 : proven;
  }

  int64_t provenAlignment(Value place) {
    Operation *definition = place.getDefiningOp();
    auto below = [&](Value base, std::optional<int64_t> distance) {
      int64_t align = provenAlignment(base);
      if (align == 0 || !distance || *distance == 0)
        return align;
      return std::min(align, *distance & -*distance);
    };
    if (auto projection = dyn_cast<sec::PlaceFieldOp>(definition)) {
      DictionaryAttr record = layoutRecord(module, placeElement(projection.getBase()));
      auto offsets = record ? record.getAs<ArrayAttr>("field_offsets") : ArrayAttr();
      return offsets ? below(projection.getBase(), cast<IntegerAttr>(offsets[projection.getField()]).getInt()) : 0;
    }
    if (auto projection = dyn_cast<sec::PlaceArrayElementOp>(definition))
      return below(projection.getBase(), strideOf(placeElement(projection.getResult())));
    if (auto payload = dyn_cast<sec::PlaceUnionPayloadOp>(definition))
      return below(payload.getBase(), payloadOffset(payload));
    return layoutFact(layoutRecord(module, placeElement(place)), "align").value_or(0);
  }

  // The address behind a reference or a slice element.
  Value referentAddress(Operation *definition) {
    if (auto deref = dyn_cast<sec::PlaceDerefOp>(definition))
      return physical(deref.getReference(), pointer);
    auto element = cast<sec::SliceElementPlaceOp>(definition);
    return advance(field(element.getSource(), 0),
                   scaled(carrier(element.getIndex(), count, element.getIndexSigned()), placeElement(element.getPlace())));
  }

  // The recorded offset of a variant's payload (layout.md § 15).
  int64_t payloadOffset(sec::PlaceUnionPayloadOp payload) {
    DictionaryAttr record = layoutRecord(module, placeElement(payload.getBase()));
    if (auto variants = record ? record.getAs<ArrayAttr>("variants") : ArrayAttr())
      for (Attribute entry : variants)
        if (auto variant = cast<DictionaryAttr>(entry); layoutFact(variant, "index") == static_cast<int64_t>(payload.getVariant()))
          if (std::optional<int64_t> offset = layoutFact(variant, "offset"))
            return *offset;
    payload.emitError("[unsupported-lowering] the layout of this tagged value records no payload offset");
    failed = true;
    return 0;
  }

  // The slot of an immutable value, written where the value is defined. The
  // branch on a checked operation's failure stays next to it, so its value is
  // written at each Place root instead.
  Value spill(sec::PlaceValueOp root) {
    Value value = root->getOperand(0);
    Operation *checked = value.getDefiningOp();
    if (checked && (checked->getNumResults() == 1 || !isa_and_nonnull<cf::CondBranchOp>(checked->getNextNode())))
      checked = nullptr;
    Value &slot = spilled[value];
    if (slot) {
      if (checked)
        store(slot, value.getType(), value);
      return slot;
    }
    OpBuilder::InsertionGuard guard(builder);
    slot = entrySlot(cast<func::FuncOp>(isa<func::FuncOp>(value.getParentBlock()->getParentOp())
                                            ? value.getParentBlock()->getParentOp()
                                            : value.getParentBlock()->getParentOp()->getParentOfType<func::FuncOp>()),
                     value.getType());
    if (checked)
      builder.setInsertionPointAfter(root);
    else if (Operation *definition = value.getDefiningOp())
      builder.setInsertionPointAfter(definition);
    else if (value.getParentBlock() == slot.getParentBlock())
      builder.setInsertionPointAfter(slot.getDefiningOp());
    else
      builder.setInsertionPointToStart(value.getParentBlock());
    store(slot, value.getType(), value);
    return slot;
  }

  // ---- Operations ----------------------------------------------------------

  void replace(Operation *op, ValueRange values) {
    op->replaceAllUsesWith(values);
    erase(op);
  }
  void erase(Operation *op) {
    erased.insert(op);
    op->erase();
  }

  // A borrowed source as a data address and an element count it starts from.
  Value dataOf(Value source) {
    if (!isa<sec::PlaceType>(source.getType()))
      return field(source, 0);
    Value base = address(source);
    // The elements of an owning array lie in its backing (layout.md § 21(7)).
    if (isa<sec::DynamicArrayType>(unnamed(placeElement(source))))
      return builder.create<LLVM::LoadOp>(loc, pointer, base);
    return base;
  }

  // The string a view or a string Place denotes.
  Value text(Value source) {
    auto place = dyn_cast<sec::PlaceType>(source.getType());
    return place ? load(address(source), place.getElementType(), accessAlignment(source)) : source;
  }

  void rewrite(Operation *op) {
    builder.setInsertionPoint(op);
    loc = op->getLoc();
    // Roots and projections are used through their addresses.
    if (isa<sec::PlaceStorageOp, sec::PlaceStaticOp, sec::PlaceValueOp, sec::PlaceFieldOp, sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp>(op))
      return;
    if (isa<sec::PlaceDerefOp, sec::SliceElementPlaceOp>(op)) {
      if (isOwnerReferent(op->getResult(0))) {
        // An element's address is computed right after the element Place.
        Value target = address(op->getResult(0));
        if (Operation *computed = target.getDefiningOp(); computed && computed->getBlock() == op->getBlock() && op->isBeforeInBlock(computed))
          builder.setInsertionPointAfter(computed);
        Value root = builder.create<sec::LoweredTypedAddressOp>(loc, op->getResult(0).getType(), target);
        op->getResult(0).replaceAllUsesWith(root);
        // A slice of the whole referent borrows through this root.
        addresses[root] = target;
      }
      return;
    }
    if (isa<sec::PlaceReadOp, sec::OwnCopyFromPlaceOp, sec::OwnMoveFromPlaceOp>(op)) {
      // The read of an immutable value's own Place is the value.
      if (auto root = op->getOperand(0).getDefiningOp<sec::PlaceValueOp>())
        return replace(op, root->getOperand(0));
      return replace(op, load(address(op->getOperand(0)), placeElement(op->getOperand(0)), accessAlignment(op->getOperand(0))));
    }
    if (isa<sec::PlaceWriteOp, sec::OwnInitializePlaceOp, sec::OwnReplacePlaceOp>(op)) {
      store(address(op->getOperand(0)), placeElement(op->getOperand(0)), op->getOperand(1), accessAlignment(op->getOperand(0)));
      return erase(op);
    }
    if (isa<sec::OwnDestroyPlaceOp, sec::OwnDestroyValueOp, sec::RefEndBorrowOp>(op))
      return erase(op);
    if (auto captured = dyn_cast<sec::LoweredTypedAddressOp>(op)) {
      if (!isa<sec::PlaceType>(captured.getPointer().getType()))
        replace(op, address(captured.getAddress()));
      return;
    }
    if (auto move = dyn_cast<sec::OwnMoveOp>(op))
      return replace(op, move.getSource());
    if (auto bounds = dyn_cast<sec::PlaceArrayIndexInBoundsOp>(op)) {
      uint64_t length = 0;
      (void)cast<sec::ArrayType>(unnamed(placeElement(bounds.getBase()))).getLength().getValue().getAsInteger(10, length);
      return replace(op, inBounds(bounds.getIndex(), bounds.getIndexSigned(), constant(static_cast<int64_t>(length))));
    }
    if (isa<sec::RefBorrowSharedOp, sec::RefBorrowMutOp, sec::RefReborrowSharedOp, sec::RefReborrowMutOp, sec::RefCopySharedOp,
            sec::RefMoveOp, sec::SliceCopySharedOp, sec::SliceMoveMutOp>(op)) {
      Value source = op->getOperand(0);
      return replace(op, isa<sec::PlaceType>(source.getType()) ? address(source) : source);
    }
    if (isa<sec::SliceBorrowSharedOp, sec::SliceBorrowMutOp, sec::SliceReborrowSharedOp, sec::SliceReborrowMutOp>(op)) {
      Value start = carrier(op->getOperand(1), count, false), length = carrier(op->getOperand(2), count, false);
      // A view of a view selects code points, not elements.
      if (isa<sec::StringViewType>(op->getResult(0).getType()))
        return replace(op, builder.create<func::CallOp>(loc, viewHelper(), ValueRange{text(op->getOperand(0)), start, length}).getResults());
      Value data = advance(dataOf(op->getOperand(0)), scaled(start, sliceElement(op->getResult(0).getType())));
      return replace(op, describe(data, length));
    }
    if (auto formed = dyn_cast<sec::InterfaceViewOp>(op))
      return replace(op, dispatchView(physical(formed.getSource(), pointer),
                               builder.create<sec::LoweredStaticAddressOp>(loc, pointer, formed.getTableAttr())));
    if (auto upcast = dyn_cast<sec::InterfaceUpcastOp>(op))
      return replace(op, inherited(upcast));
    // A function without captures has no environment. Its address is taken
    // once its signature is physical (sec-lower-interface-tables).
    if (auto made = dyn_cast<sec::CallableFunctionOp>(op))
      return replace(op, dispatchView(builder.create<sec::LoweredCodeAddressOp>(loc, pointer, made.getTargetAttr()), builder.create<LLVM::ZeroOp>(loc, pointer)));
    // The environment is the second word itself. Bytes no capture fills are
    // zero, so copies of a value never carry unset bytes. An environment in
    // the frame is one slot for each place that makes the closure.
    if (auto closure = dyn_cast<sec::CallableClosureOp>(op)) {
      std::optional<ArrayRef<int64_t>> frame = closure.getFrame();
      Value word = frame ? environmentSlot(op->getParentOfType<func::FuncOp>(), (*frame)[0], (*frame)[1]) : environmentWord(op->getParentOfType<func::FuncOp>());
      if (!frame)
        builder.create<LLVM::StoreOp>(loc, builder.create<LLVM::ZeroOp>(loc, pointer), word);
      for (auto [capture, offset] : llvm::zip(closure.getCaptures(), closure.getOffsets()))
        store(advance(word, builder.create<LLVM::ConstantOp>(loc, count, builder.getIntegerAttr(count, offset))), capture.getType(), capture, 1);
      return replace(op, dispatchView(builder.create<sec::LoweredCodeAddressOp>(loc, pointer, closure.getTargetAttr()), frame ? word : builder.create<LLVM::LoadOp>(loc, pointer, word).getResult()));
    }
    if (auto capture = dyn_cast<sec::CallableCaptureOp>(op)) {
      Value word = builder.create<sec::LoweredTypedAddressOp>(loc, pointer, capture.getEnvironment()).getResult();
      if (!capture.getFrame()) {
        Value held = environmentWord(op->getParentOfType<func::FuncOp>());
        builder.create<LLVM::StoreOp>(loc, word, held);
        word = held;
      }
      Value place = advance(word, builder.create<LLVM::ConstantOp>(loc, count, builder.getIntegerAttr(count, capture.getOffset())));
      if (capture.getInPlace())
        return replace(op, place);
      return replace(op, load(place, capture.getValue().getType(), 1));
    }
    if (auto stronger = dyn_cast<sec::CallableStrengthenOp>(op))
      return replace(op, physical(stronger.getSource(), dispatched));
    if (auto convert = dyn_cast<sec::NamedConvertOp>(op))
      return replace(op, physical(convert.getValue(), dispatched));
    // A raw pointer and a proven reference are the same bare address.
    if (auto formed = dyn_cast<sec::RefFromRawOp>(op))
      return replace(op, builder.create<sec::LoweredTypedAddressOp>(loc, pointer, formed.getPointer()).getResult());
    if (auto addressed = dyn_cast<sec::RawPtrFromPlaceOp>(op))
      return replace(op, builder.create<sec::LoweredTypedAddressOp>(loc, addressed.getPointer().getType(), address(addressed.getPlace())).getResult());
    if (auto compared = dyn_cast<sec::RefCompareOp>(op)) {
      auto predicate = compared.getPredicate() == "ne" ? LLVM::ICmpPredicate::ne : LLVM::ICmpPredicate::eq;
      return replace(op, compare(predicate, physical(compared.getLhs(), pointer), physical(compared.getRhs(), pointer)));
    }
    if (auto length = dyn_cast<sec::SliceLenOp>(op)) {
      Type result = length.getLength().getType();
      if (isa<sec::StringViewType, sec::StringType>(length.getSource().getType()))
        return replace(op, builder.create<sec::StringRuneLenOp>(loc, result, length.getSource())->getResults());
      return replace(op, carrier(field(length.getSource(), 1), result, false));
    }
    if (auto data = dyn_cast<sec::SliceDataPtrOp>(op))
      return replace(op, builder.create<sec::LoweredTypedAddressOp>(loc, data.getPointer().getType(), field(data.getSource(), 0)).getResult());
    if (auto length = dyn_cast<sec::StringRuneLenOp>(op))
      return replace(op, builder.create<sec::StringRuneLenOp>(loc, length.getLength().getType(), text(length.getSource()))->getResults());
    if (auto length = dyn_cast<sec::StringViewByteLenOp>(op))
      return replace(op, builder.create<sec::StringByteLenOp>(loc, length.getLength().getType(), text(length.getView()))->getResults());
    if (auto observed = dyn_cast<sec::StringViewTextOp>(op))
      return replace(op, text(observed.getView()));
    if (auto decode = dyn_cast<sec::StringViewDecodeNextOp>(op))
      return replace(op, builder.create<sec::StringDecodeNextOp>(loc, op->getResultTypes(), text(decode.getView()), decode.getCursor())
                             ->getResults());
    if (auto bounds = dyn_cast<sec::SliceIndexInBoundsOp>(op))
      return replace(op, inBounds(bounds.getIndex(), bounds.getIndexSigned(), field(bounds.getSource(), 1)));
    if (auto fill = dyn_cast<sec::SliceFillOp>(op))
      return fillSlice(fill);
    if (auto borrow = dyn_cast<sec::StringViewBorrowOp>(op)) {
      Value source = text(borrow.getSource());
      auto call = builder.create<func::CallOp>(
          loc, viewHelper(), ValueRange{source, carrier(borrow.getStart(), count, false), carrier(borrow.getLength(), count, false)});
      return replace(op, call.getResults());
    }
    if (isa<sec::SliceRangeNormalizeOp, sec::SliceRangeCheckOp>(op))
      return lowerRange(op);
  }

  // Range validation in the order of collections.md § 7.5, in the widest
  // operand width so no endpoint is narrowed before it is checked.
  void lowerRange(Operation *op) {
    auto flag = [&](StringRef name) { return op->getAttrOfType<BoolAttr>(name).getValue(); };
    bool hasStart = flag("start_present"), hasEnd = flag("end_present"), exclusive = flag("end_exclusive");
    bool startSigned = flag("start_signed"), endSigned = flag("end_signed");
    unsigned wide = width;
    for (Value operand : op->getOperands())
      wide = std::max(wide, integerWidth(operand.getType()));
    auto type = builder.getIntegerType(wide);
    unsigned next = 1;
    Value length = carrier(op->getOperand(0), type, false), zero = constant(type, 0);
    Value start = hasStart ? carrier(op->getOperand(next++), type, startSigned) : zero;
    Value end = hasEnd ? carrier(op->getOperand(next), type, endSigned) : length;
    Value stop = hasEnd && !exclusive ? Value(builder.create<LLVM::AddOp>(loc, end, constant(type, 1))) : end;
    Value size = builder.create<LLVM::SubOp>(loc, stop, start);
    auto narrow = [&](Value value, Type result) {
      return carrier(wide == width ? value : Value(builder.create<LLVM::TruncOp>(loc, count, value)), result, false);
    };
    SmallVector<Value> results{narrow(start, op->getResult(0).getType()), narrow(size, op->getResult(1).getType())};
    if (isa<sec::SliceRangeNormalizeOp>(op))
      return replace(op, results);
    auto no = [&]() -> Value { return builder.create<LLVM::ConstantOp>(loc, builder.getI1Type(), builder.getBoolAttr(false)); };
    auto either = [&](Value left, Value right) -> Value { return builder.create<LLVM::OrOp>(loc, left, right); };
    using Predicate = LLVM::ICmpPredicate;
    Value invalid = no(), descending = no();
    if (hasStart && startSigned)
      invalid = either(invalid, compare(Predicate::slt, start, zero));
    if (hasEnd && endSigned)
      invalid = either(invalid, compare(Predicate::slt, end, zero));
    if (hasStart && hasEnd)
      descending = compare(Predicate::ugt, start, end);
    Value outside = compare(Predicate::ugt, start, length);
    if (hasEnd)
      outside = either(outside, compare(exclusive ? Predicate::ugt : Predicate::uge, end, length));
    auto error = cast<sec::EnumType>(op->getResult(3).getType());
    auto named = [&](StringRef name) -> Value {
      for (Attribute attribute : error.getCases())
        if (auto entry = cast<sec::EnumCaseAttr>(attribute); entry.getName().getValue() == name)
          return builder.create<sec::EnumConstantOp>(loc, error, builder.getI32IntegerAttr(entry.getOrdinal()));
      return {};
    };
    Value first = named("InvalidRange"), second = named("StartAfterEnd"), third = named("OutOfBounds");
    results.push_back(either(invalid, either(descending, outside)));
    // The error value is chosen by control flow: an enum has no select here.
    Block *current = op->getBlock();
    Block *rest = current->splitBlock(op);
    BlockArgument selected = rest->addArgument(error, loc);
    Block *later = builder.createBlock(rest);
    builder.setInsertionPointToEnd(current);
    builder.create<cf::CondBranchOp>(loc, invalid, rest, ValueRange{first}, later, ValueRange{});
    builder.setInsertionPointToEnd(later);
    builder.create<cf::CondBranchOp>(loc, descending, rest, ValueRange{second}, rest, ValueRange{third});
    results.push_back(selected);
    replace(op, results);
  }

  // Every element in increasing order gets a trivial copy (collections.md § 7.9).
  void fillSlice(sec::SliceFillOp op) {
    Type element = sliceElement(op.getSource().getType());
    Value data = field(op.getSource(), 0), total = field(op.getSource(), 1), value = op.getValue();
    Value zero = constant(0), one = constant(1), stride = constant(strideOf(element));
    Block *current = op->getBlock();
    Block *rest = current->splitBlock(op);
    Block *head = builder.createBlock(rest, count, loc);
    Block *body = builder.createBlock(rest);
    builder.setInsertionPointToEnd(current);
    builder.create<cf::BranchOp>(loc, head, zero);
    builder.setInsertionPointToEnd(head);
    Value index = head->getArgument(0);
    builder.create<cf::CondBranchOp>(loc, compare(LLVM::ICmpPredicate::ult, index, total), body, ValueRange{}, rest, ValueRange{});
    builder.setInsertionPointToEnd(body);
    store(advance(data, builder.create<LLVM::MulOp>(loc, index, stride)), element, value);
    builder.create<cf::BranchOp>(loc, head, ValueRange{builder.create<LLVM::AddOp>(loc, index, one)});
    erase(op);
  }

  // `string[start..]` in runes to the bytes it covers: the normalized rune
  // range is inside the text, so each step decodes one scalar.
  // Rules: rules/collections/collections.md — § 7.10; semantic_ir.md — § 17(9).
  func::FuncOp viewHelper() {
    constexpr StringLiteral name = "__sec_string_view_range";
    if (auto known = module.lookupSymbol<func::FuncOp>(name))
      return known;
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToStart(module.getBody());
    Type string = sec::StringType::get(builder.getContext()), uint = sec::UIntType::get(builder.getContext());
    auto function = builder.create<func::FuncOp>(loc, name, builder.getFunctionType({string, count, count}, {string}));
    function.setPrivate();
    Block *entry = function.addEntryBlock();
    Block *head = builder.createBlock(&function.getBody(), function.getBody().end(), {count, count, count}, {loc, loc, loc});
    Block *body = builder.createBlock(&function.getBody(), function.getBody().end());
    Block *done = builder.createBlock(&function.getBody(), function.getBody().end());
    Value source = entry->getArgument(0), start = entry->getArgument(1), runes = entry->getArgument(2);
    builder.setInsertionPointToEnd(entry);
    Value stop = builder.create<LLVM::AddOp>(loc, start, runes);
    Value descriptor = physical(source, view);
    builder.create<cf::BranchOp>(loc, head, ValueRange{constant(0), constant(0), constant(0)});
    builder.setInsertionPointToEnd(head);
    Value index = head->getArgument(0), cursor = head->getArgument(1), first = head->getArgument(2);
    builder.create<cf::CondBranchOp>(loc, compare(LLVM::ICmpPredicate::ult, index, stop), body, ValueRange{}, done, ValueRange{});
    builder.setInsertionPointToEnd(body);
    auto decode = builder.create<sec::StringDecodeNextOp>(loc, TypeRange{builder.getI1Type(), sec::RuneType::get(builder.getContext()), uint},
                                                          source, carrier(cursor, uint, false));
    Value next = carrier(decode.getNext(), count, false), advanced = builder.create<LLVM::AddOp>(loc, index, constant(1));
    // `first` is the byte offset of rune `start`.
    Value begins = builder.create<LLVM::SelectOp>(loc, compare(LLVM::ICmpPredicate::ule, advanced, start), next, first);
    builder.create<cf::BranchOp>(loc, head, ValueRange{advanced, next, begins});
    builder.setInsertionPointToEnd(done);
    Value data = builder.create<LLVM::ExtractValueOp>(loc, pointer, descriptor, builder.getDenseI64ArrayAttr(0));
    Value result = describe(advance(data, first), builder.create<LLVM::SubOp>(loc, cursor, first));
    builder.create<func::ReturnOp>(loc, physical(result, string));
    return function;
  }

  // ---- Types ---------------------------------------------------------------

  // Give every remaining value, signature and type attribute its physical
  // form, and drop the facts a proof has discharged.
  void retype() {
    for (Operation *declare : storages)
      if (declare->use_empty())
        declare->erase();
    MLIRContext *context = module.getContext();
    auto copy = StringAttr::get(context, "copy-trivial");
    module.walk([&](Operation *op) {
      if (op == module.getOperation())
        return;
      for (Value result : op->getResults())
        if (!epoch.contains(result))
          result.setType(replacer.replace(result.getType()));
      for (Region &region : op->getRegions())
        for (Block &block : region)
          for (BlockArgument argument : block.getArguments())
            if (!epoch.contains(argument))
              argument.setType(replacer.replace(argument.getType()));
    });
    module.walk([&](Operation *op) {
      bool producer = callsEpochProducer(op);
      if (op == module.getOperation() || touchesEpoch(op) && !producer)
        return;
      if (auto function = dyn_cast<func::FuncOp>(op)) {
        function->removeAttr("sec.return_origins");
        for (auto [index, type] : llvm::enumerate(function.getArgumentTypes()))
          if (sec::isBorrowedViewType(unnamed(type)))
            function.removeArgAttr(index, "sec.reference");
        for (auto [index, type] : llvm::enumerate(function.getResultTypes()))
          if (sec::isBorrowedViewType(unnamed(type)))
            function.removeResultAttr(index, StringAttr::get(context, "sec.reference"));
      } else if (!isa<sec::RefBorrowSharedOp, sec::RefBorrowMutOp>(op)) {
        op->removeAttr("sec.reference");
      }
      if (auto actions = op->getAttrOfType<ArrayAttr>("sec.argument_actions")) {
        SmallVector<Attribute> settled(actions.begin(), actions.end());
        for (auto [index, operand] : llvm::enumerate(op->getOperands()))
          if (auto action = index < settled.size() ? dyn_cast<StringAttr>(settled[index]) : StringAttr();
              action && action.getValue() != "copy-trivial" &&
              (isa<LLVM::LLVMPointerType, LLVM::LLVMStructType, sec::StringType>(operand.getType()) ||
               // A moved aggregate that held a mutable reference or slice.
               (action.getValue() == "move" && isa<sec::StructType, sec::UnionType, sec::ResultType, sec::ArrayType>(unnamed(operand.getType())))))
            settled[index] = copy;
        op->setAttr("sec.argument_actions", ArrayAttr::get(context, settled));
      }
      if (auto action = op->getAttrOfType<StringAttr>("sec.result_action"); action && action.getValue() == "non-owning")
        op->removeAttr("sec.result_action");
      if (returnsEpoch(op)) {
        auto function = cast<func::FuncOp>(op);
        SmallVector<Type> inputs = llvm::map_to_vector(function.getArgumentTypes(), [&](Type type) { return replacer.replace(type); });
        function.setFunctionType(FunctionType::get(context, inputs, function.getResultTypes()));
        return;
      }
      replacer.replaceElementsIn(op, /*replaceAttrs=*/true, /*replaceLocs=*/false, /*replaceTypes=*/false);
    });
    module.walk([](func::FuncOp function) { function->removeAttr("sec.result_validity"); });
    retypeLayouts();
    foldCasts();
  }

  // Each record names the type its values now have. A proven reference and a
  // slice record only their size and alignment from here on: their
  // obligations were discharged by the proof this pass consumed.
  void retypeLayouts() {
    auto table = module->getAttrOfType<DictionaryAttr>("sec.layouts");
    if (!table)
      return;
    MLIRContext *context = module.getContext();
    SmallVector<NamedAttribute> entries;
    for (NamedAttribute entry : table) {
      auto record = cast<DictionaryAttr>(entry.getValue());
      Type type = cast<TypeAttr>(record.get("type")).getValue();
      auto policy = record.getAs<StringAttr>("reference_policy");
      if (policy && policy.getValue() != "proven") {
        entries.push_back(entry);
        continue;
      }
      // A view becomes a string value; two records of one type agree on every
      // fact, so it takes the string's when the module records one.
      if (isa<sec::StringViewType>(type))
        if (DictionaryAttr text = layoutRecord(module, sec::StringType::get(context))) {
          entries.push_back(NamedAttribute(entry.getName(), text));
          continue;
        }
      NamedAttrList facts(record);
      facts.set("type", TypeAttr::get(replacer.replace(type)));
      if (isAddressValue(type)) {
        facts.erase("obligations");
        facts.erase("reference_policy");
        facts.set("kind", StringAttr::get(context, "scalar"));
        facts.set("admission", StringAttr::get(context, "trivial"));
      }
      entries.push_back(NamedAttribute(entry.getName(), facts.getDictionary(context)));
    }
    module->setAttr("sec.layouts", DictionaryAttr::get(context, entries));
  }

  void foldCasts() {
    SmallVector<UnrealizedConversionCastOp> casts;
    module.walk([&](UnrealizedConversionCastOp cast) { casts.push_back(cast); });
    for (UnrealizedConversionCastOp cast : casts)
      if (cast.getOperand(0).getType() == cast.getResult(0).getType()) {
        cast.getResult(0).replaceAllUsesWith(cast.getOperand(0));
        cast.erase();
      }
  }

  ModuleOp module;
  OpBuilder builder;
  AttrTypeReplacer replacer;
  Location loc = UnknownLoc::get(module.getContext());
  unsigned width = 0;
  IntegerType count;
  LLVM::LLVMPointerType pointer;
  LLVM::LLVMStructType view, dispatched;
  DenseSet<Value> epoch;
  DenseMap<Value, Value> addresses, spilled;
  DenseSet<Operation *> erased;
  SmallVector<Operation *> storages;
  bool failed = false;
};

struct LowerReferencesPass : sec::impl::SecLowerReferencesBase<LowerReferencesPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    bool present = false;
    module.walk([&](Operation *op) {
      auto borrowed = [](Type type) {
        bool found = false;
        type.walk([&](Type nested) { found = found || isAddressValue(nested); });
        return found;
      };
      present = present || isa<sec::PlaceValueOp, sec::PlaceStorageOp, sec::PlaceStaticOp, sec::OwnMoveOp, sec::OwnDestroyValueOp>(op) ||
                llvm::any_of(op->getResultTypes(), borrowed);
      if (auto function = dyn_cast<func::FuncOp>(op))
        present = present || borrowed(function.getFunctionType());
    });
    if (present && failed(Rewriter(module).run()))
      signalPassFailure();
  }
};

} // namespace
