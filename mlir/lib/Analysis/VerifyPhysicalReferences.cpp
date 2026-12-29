// The P26 physical reference, descriptor and discharge verifiers. The dialect
// checks each operation, the P15/P16 passes check borrow identity and guard
// placement and the P24 pass checks the layout arithmetic; these passes check
// what a selected machine representation additionally rests on.
//
// --sec-verify-physical-references (§ 43):
//   - a safe reference, slice or view is never made by a bare conversion;
//     from a raw pointer only sec.ref.from_raw forms one, so no other borrow
//     claims its unsafe-caller proof;
//   - a producer attaches no LLVM promise (nonnull, noalias, dereferenceable)
//     that the recorded proof does not carry;
//   - when the module records representations of a reference type, the policy
//     a value was proven under is one of them.
// --sec-verify-physical-descriptors (§ 44):
//   - a recorded reference, slice, string, view, owning-array or Arena
//     descriptor has exactly the size its selected fields need at the plan's
//     pointer width (layout.md §§ 20(6), 21(6)-(8), 22(6));
//   - an element is never proven inside a view known to be empty;
//   - a complete call plan passes an address as one part and a view as two.
// --sec-verify-reference-discharges (§ 45):
//   - every use of a reference has one kind of validity discharge, valid for
//     all of its possible origins;
//   - a static proof is one the compiler knows, and a reference derived from
//     a raw-formed one keeps the raw proof;
//   - a dynamic-epoch reference is used only while its last sec.ref.is_valid
//     still holds: no Reset, Release, storage transition of its domain or
//     call that may reset an Arena lies between the test and the use;
//   - a reference validated for one call is used by that call alone, and the
//     callee receives no Arena it could reset;
//   - a call that claims in sec.preserved_arenas not to reset an Arena it
//     lends names a callee whose body, when present, cannot reset it.
//
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md — §§ 7, 12, 17, 20,
// 32, 42-46; rules/memory/reference_model.md — §§ 13, 45, 70-76.

#include "sec/Analysis/Passes.h"
#include "ReferenceFlow.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/MapVector.h"
#include "llvm/Support/MathExtras.h"

namespace sec {
#define GEN_PASS_DEF_SECVERIFYPHYSICALREFERENCES
#define GEN_PASS_DEF_SECVERIFYPHYSICALDESCRIPTORS
#define GEN_PASS_DEF_SECVERIFYREFERENCEDISCHARGES
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;
using namespace sec::detail;

namespace {

constexpr StringLiteral kRawProof = "unsafe-caller-contract";
constexpr StringLiteral kCallProof = "call-bounded-validation";

bool isView(Type type) { return isa<sec::SliceType, sec::SliceMutType, sec::StringViewType>(type); }
bool isDirect(Type type) { return isa<sec::RefType, sec::RefMutType>(type); }
bool isSafeReference(Type type) { return isDirect(type) || isView(type); }

StringRef textOf(DictionaryAttr record, StringRef name) {
  auto value = record ? record.getAs<StringAttr>(name) : StringAttr();
  return value ? value.getValue() : StringRef();
}

bool isComplete(DictionaryAttr record) { return textOf(record, "completeness") == "complete"; }

//===-- Physical references -----------------------------------------------===//

// The policies recorded for each reference type.
using RecordedPolicies = DenseMap<Type, SmallVector<StringRef, 2>>;

RecordedPolicies recordedPolicies(ModuleOp module) {
  RecordedPolicies policies;
  if (auto table = module->getAttrOfType<DictionaryAttr>("sec.layouts"))
    for (NamedAttribute entry : table) {
      auto record = cast<DictionaryAttr>(entry.getValue());
      Type type = cast<TypeAttr>(record.get("type")).getValue();
      if (isComplete(record) && isSafeReference(type) && !textOf(record, "reference_policy").empty())
        policies[type].push_back(textOf(record, "reference_policy"));
    }
  return policies;
}

// The record an operation names is the representation its own facts select; a
// type may have one record per policy, so the type alone does not tell.
LogicalResult verifySelectedRecord(Operation *op, DictionaryAttr table) {
  auto ref = op->getAttrOfType<sec::LayoutRefAttr>("sec.layout");
  auto record = ref && table ? table.getAs<DictionaryAttr>(("L" + Twine(ref.getId())).str()) : DictionaryAttr();
  StringRef policy = textOf(record, "reference_policy");
  ReferenceFacts facts = op->getNumResults() ? referenceFacts(op->getResult(0)) : ReferenceFacts();
  if (policy.empty() || !facts.known || !isSafeReference(op->getResult(0).getType()))
    return success();
  StringRef selected = facts.dynamic ? "dynamic-epoch" : "proven";
  if (policy != selected)
    return op->emitOpError() << "names layout L" << ref.getId() << ", the " << policy
                             << " representation, but its facts select " << selected;
  return success();
}

LogicalResult verifyRepresentation(Operation *reporter, Value reference, const RecordedPolicies &policies) {
  ReferenceFacts facts = referenceFacts(reference);
  auto recorded = policies.find(reference.getType());
  if (!facts.known || recorded == policies.end())
    return success();
  StringRef policy = facts.dynamic ? "dynamic-epoch" : "proven";
  if (llvm::is_contained(recorded->second, policy))
    return success();
  return reporter->emitError() << "reference of type " << reference.getType() << " is " << policy
                               << ", but the module records no " << policy << " representation of that type";
}

LogicalResult verifyProducer(Operation *op, const RecordedPolicies &policies) {
  if (llvm::none_of(op->getResultTypes(), isSafeReference))
    return success();
  if (isa<UnrealizedConversionCastOp>(op))
    return op->emitOpError("fabricates a safe reference by conversion; only a borrow or sec.ref.from_raw forms one");
  for (NamedAttribute attribute : op->getDiscardableAttrs())
    if (attribute.getName().getValue().starts_with("llvm."))
      return op->emitOpError() << "attaches '" << attribute.getName().getValue()
                               << "' to a reference, which is stronger than its recorded proof";
  if (isa<sec::RefBorrowSharedOp, sec::RefBorrowMutOp, sec::SliceBorrowSharedOp, sec::SliceBorrowMutOp,
          sec::StringViewBorrowOp>(op))
    if (referenceFacts(op->getResult(0)).proof == kRawProof)
      return op->emitOpError("claims the raw-pointer proof of sec.ref.from_raw for a borrowed Place");
  for (Value result : op->getResults())
    if (isSafeReference(result.getType()) && failed(verifyRepresentation(op, result, policies)))
      return failure();
  return success();
}

class VerifyPhysicalReferencesPass final
    : public sec::impl::SecVerifyPhysicalReferencesBase<VerifyPhysicalReferencesPass> {
  void runOnOperation() override {
    RecordedPolicies policies = recordedPolicies(getOperation());
    auto table = getOperation()->getAttrOfType<DictionaryAttr>("sec.layouts");
    WalkResult result = getOperation().walk([&](Operation *op) {
      if (auto function = dyn_cast<func::FuncOp>(op); function && !function.isExternal())
        for (Value argument : function.getArguments())
          if (isSafeReference(argument.getType()) && failed(verifyRepresentation(op, argument, policies)))
            return WalkResult::interrupt();
      return failed(verifyProducer(op, policies)) || failed(verifySelectedRecord(op, table)) ? WalkResult::interrupt() : WalkResult::advance();
    });
    if (result.wasInterrupted())
      signalPassFailure();
  }
};

//===-- Physical descriptors ----------------------------------------------===//

// A borrowed interface view: the object's address and its dispatch table.
// Rules: rules/declarations/interfaces.md — § 7.2(2).
bool isInterfaceView(Type type) {
  if (auto shared = dyn_cast<sec::RefType>(type))
    return isa<sec::InterfaceType>(shared.getElementType());
  auto exclusive = dyn_cast<sec::RefMutType>(type);
  return exclusive && isa<sec::InterfaceType>(exclusive.getElementType());
}

// The words of a descriptor whose fields are all pointer-wide, or 0.
unsigned descriptorWords(Type type, StringRef policy) {
  if (isDirect(type))
    return policy != "proven" ? 0 : isInterfaceView(type) ? 2 : 1;
  if (isView(type) || isa<sec::StringType>(type))
    return 2;
  return isa<sec::DynamicArrayType, sec::ArenaType>(type) ? 4 : 0;
}

LogicalResult verifyDescriptorRecord(ModuleOp module, StringRef key, DictionaryAttr record, int64_t word) {
  Type type = cast<TypeAttr>(record.get("type")).getValue();
  if (!isComplete(record))
    return success();
  StringRef policy = textOf(record, "reference_policy");
  int64_t size = cast<IntegerAttr>(record.get("size")).getInt();
  auto fail = [&]() { return module.emitError() << "layout " << key << " of " << type << " "; };
  if (unsigned words = descriptorWords(type, policy)) {
    if (size != int64_t(words) * word)
      return fail() << "has size " << size << ", but its descriptor is exactly " << words << " words of " << word
                    << " bytes";
  } else if (isDirect(type) && policy == "dynamic-epoch") {
    // {address, domain, epoch}: the epoch keeps its plan width and is never
    // narrowed to the pointer (layout.md § 22(6)).
    int64_t align = cast<IntegerAttr>(record.get("align")).getInt();
    if (llvm::none_of(ArrayRef<int64_t>{1, 2, 4, 8}, [&](int64_t epoch) {
          return size == int64_t(llvm::alignTo(uint64_t(2 * word + epoch), uint64_t(align)));
        }))
      return fail() << "has size " << size << ", which does not hold exactly an address, a domain and an epoch";
  } else {
    return success();
  }
  if (auto offsets = record.getAs<ArrayAttr>("field_offsets"))
    for (auto [index, offset] : llvm::enumerate(offsets))
      if (cast<IntegerAttr>(offset).getInt() != int64_t(index) * word)
        return fail() << "places descriptor field " << index << " at " << cast<IntegerAttr>(offset).getInt()
                      << ", not at word " << index;
  return success();
}

// A view with recorded constant bounds and no elements.
bool isKnownEmpty(Value view) {
  Operation *definition = view.getDefiningOp();
  auto start = definition ? definition->getAttrOfType<StringAttr>("sec.slice_static_start") : StringAttr();
  auto end = definition ? definition->getAttrOfType<StringAttr>("sec.slice_static_end_exclusive") : StringAttr();
  return start && end && start.getValue() == end.getValue();
}

LogicalResult verifyCallParts(Operation *call, DictionaryAttr plans) {
  auto ref = call->getAttrOfType<sec::CallPlanRefAttr>("sec.abi.call_plan");
  auto plan = ref && plans ? plans.getAs<DictionaryAttr>(("A" + Twine(ref.getId())).str()) : DictionaryAttr();
  auto parameters = plan ? plan.getAs<ArrayAttr>("parameters") : ArrayAttr();
  if (!parameters || plan.get("missing") || parameters.size() != call->getNumOperands())
    return success();
  auto direct = dyn_cast<sec::CallDirectOp>(call);
  Operation *callee = direct ? SymbolTable::lookupNearestSymbolFrom(call, direct.getCalleeAttr()) : nullptr;
  bool throughSlot = callee && callee->hasAttr("sec.interface_slot");
  for (auto [index, operand] : llvm::enumerate(call->getOperands())) {
    // The receiver of an interface slot travels as the object's address.
    if (index == 0 && throughSlot)
      continue;
    auto parameter = dyn_cast<DictionaryAttr>(parameters[index]);
    auto parts = parameter ? parameter.getAs<ArrayAttr>("parts") : ArrayAttr();
    if (!parts || textOf(parameter, "kind") != "direct" || !isSafeReference(operand.getType()))
      continue;
    ReferenceFacts facts = referenceFacts(operand);
    if (isDirect(operand.getType()) && (!facts.known || facts.dynamic))
      continue;
    unsigned expected = isView(operand.getType()) || isInterfaceView(operand.getType()) ? 2 : 1;
    if (parts.size() != expected)
      return call->emitOpError() << "call plan passes argument " << index << " of type " << operand.getType() << " in "
                                 << parts.size() << " parts, but its representation has " << expected;
  }
  return success();
}

class VerifyPhysicalDescriptorsPass final
    : public sec::impl::SecVerifyPhysicalDescriptorsBase<VerifyPhysicalDescriptorsPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    int64_t word =
        int64_t(DataLayout(module).getTypeSizeInBits(IndexType::get(module.getContext())).getFixedValue()) / 8;
    if (auto table = module->getAttrOfType<DictionaryAttr>("sec.layouts"))
      for (NamedAttribute entry : table)
        if (failed(verifyDescriptorRecord(module, entry.getName(), cast<DictionaryAttr>(entry.getValue()), word)))
          return signalPassFailure();
    auto plans = module->getAttrOfType<DictionaryAttr>("sec.abi.call_plans");
    WalkResult result = module.walk([&](Operation *op) {
      if (auto element = dyn_cast<sec::SliceElementPlaceOp>(op))
        if (element.getBoundsKind() != "runtime-check" && isKnownEmpty(element.getSource()))
          return op->emitOpError("proves an element inside a view whose recorded range is empty"),
                 WalkResult::interrupt();
      return failed(verifyCallParts(op, plans)) ? WalkResult::interrupt() : WalkResult::advance();
    });
    if (result.wasInterrupted())
      signalPassFailure();
  }
};

//===-- Reference discharges ----------------------------------------------===//

// The proofs Sema and the reference planner record for a proven reference.
bool isKnownProof(StringRef proof) {
  return llvm::is_contained({"lexical-borrow", "caller-owned-borrow", "static-storage", "fixed-address-storage",
                             "joined-proven-origins", "reborrow-of-valid-reference", kRawProof.data(), kCallProof.data()},
                            proof);
}

// The reference a Place was dereferenced from, or null for another root.
Value dereferencedBy(Value place) {
  while (Operation *definition = place.getDefiningOp()) {
    if (auto deref = dyn_cast<sec::PlaceDerefOp>(definition))
      return deref.getReference();
    if (auto element = dyn_cast<sec::SliceElementPlaceOp>(definition))
      return element.getSource();
    if (!isa<sec::PlaceFieldOp, sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp, sec::DynamicArrayElementPlaceOp>(
            definition))
      return {};
    place = definition->getOperand(0);
  }
  return {};
}

// The dynamic-epoch reference an argument was validated through for its call,
// or null for any other value.
Value validatedForCall(Value argument) {
  argument = viewedObject(argument);
  Operation *definition = argument.getDefiningOp();
  if (!isa_and_nonnull<sec::RefReborrowSharedOp, sec::RefReborrowMutOp>(definition) ||
      referenceFacts(argument).proof != kCallProof)
    return {};
  Value source = definition->getOperand(0);
  return isa<sec::PlaceType>(source.getType()) ? dereferencedBy(source) : source;
}

// Whether a value of the type lets a callee reset, release or destroy an
// Arena. A shared reference does not.
bool reachesArena(Type type) {
  if (isa<sec::RefType, sec::SliceType>(type))
    return false;
  bool found = false;
  type.walk([&](Type nested) { found = found || isa<sec::ArenaType>(nested); });
  return found;
}

constexpr StringLiteral kPreservedArenas = "sec.preserved_arenas";

// Whether a call lends operand `index` an Arena its callee keeps valid.
bool preservesArena(Operation *call, unsigned index) {
  auto preserved = call->getAttrOfType<DenseI32ArrayAttr>(kPreservedArenas);
  return preserved && llvm::is_contained(preserved.asArrayRef(), int32_t(index));
}

// Whether a call lets its callee reset, release or destroy an Arena.
bool mayResetArena(Operation *call, Value except = {}) {
  for (OpOperand &operand : call->getOpOperands())
    if (operand.get() != except && reachesArena(operand.get().getType()) &&
        !preservesArena(call, operand.getOperandNumber()))
      return true;
  return false;
}

// The references whose referent `op` reaches: its own reference operand of an
// observing operation, and the root of every Place operand.
SmallVector<Value, 2> usedReferences(Operation *op) {
  SmallVector<Value, 2> used;
  bool observes = isa<sec::PlaceDerefOp, sec::RefCompareOp, sec::RefReborrowSharedOp, sec::RefReborrowMutOp, sec::InterfaceViewOp, sec::InterfaceUpcastOp,
                      sec::SliceLenOp, sec::SliceDataPtrOp, sec::SliceFillOp, sec::SliceIndexInBoundsOp, sec::SliceElementPlaceOp,
                      sec::SliceReborrowSharedOp, sec::SliceReborrowMutOp, sec::StringViewDecodeNextOp,
                      sec::StringViewByteLenOp, sec::StringViewTextOp>(op);
  for (Value operand : op->getOperands()) {
    // A call uses the reference its argument was validated through.
    if (Value validated = validatedForCall(operand)) {
      used.push_back(validated);
      continue;
    }
    if (observes && isSafeReference(operand.getType()))
      used.push_back(operand);
    else if (isa<sec::PlaceType>(operand.getType()))
      if (Value root = dereferencedBy(operand))
        used.push_back(root);
  }
  return used;
}

// What an operation ends: nothing, one invalidation domain, or every domain
// (a call that receives an Arena it may reset).
struct Invalidation {
  bool happens = false;
  uint32_t domain = 0;
  bool ends(uint32_t other) const { return happens && (domain == 0 || other == 0 || domain == other); }
};

Invalidation invalidationBy(Operation *op) {
  auto of = [](auto transition) { return Invalidation{true, transition.getDomain().value_or(0)}; };
  if (auto reset = dyn_cast<sec::ArenaResetOp>(op))
    return of(reset);
  if (auto release = dyn_cast<sec::ArenaReleaseOp>(op))
    return of(release);
  if (auto destroy = dyn_cast<sec::ArenaDestroyOp>(op))
    return of(destroy);
  if (auto advance = dyn_cast<sec::StorageAdvanceEpochOp>(op))
    return of(advance);
  if (auto end = dyn_cast<sec::StorageEndDomainOp>(op))
    return of(end);
  if (auto reclaim = dyn_cast<sec::StorageReclaimOp>(op))
    return of(reclaim);
  if (isa<sec::CallDirectOp>(op))
    if (mayResetArena(op))
      return Invalidation{true, 0};
  return {};
}

// References whose last validity test still holds, with their domains. An
// unvisited block holds every reference (the greatest fixpoint).
using Validated = llvm::SmallMapVector<Value, uint32_t, 4>;

Value identity(Value reference) {
  Value source = sourceValue(reference);
  return source ? source : reference;
}

void applyInvalidation(Operation *op, Validated &held) {
  Invalidation invalidation = invalidationBy(op);
  if (invalidation.happens)
    held.remove_if([&](auto &entry) { return invalidation.ends(entry.second); });
}

// The state on the edge to successor `index` of a block that starts with
// `held`: a test counts on the true edge of the branch that ends its own
// block, unless something in between invalidated it.
Validated alongEdge(Block &block, Validated held, unsigned index) {
  auto branch = dyn_cast<cf::CondBranchOp>(block.getTerminator());
  auto test = branch && index == 0 && branch.getTrueDest() != branch.getFalseDest()
                  ? branch.getCondition().getDefiningOp<sec::RefIsValidOp>()
                  : sec::RefIsValidOp();
  for (Operation &op : block) {
    applyInvalidation(&op, held);
    if (test && &op == test.getOperation())
      held[identity(test.getReference())] = referenceFacts(sourceValue(test.getReference())).invalidationDomain;
  }
  return held;
}

// Whether control can go from after `from` to `to` in their common region.
bool mayPrecede(Operation *from, Operation *to) {
  if (from->getBlock() == to->getBlock() && from->isBeforeInBlock(to))
    return true;
  SmallVector<Block *> worklist(from->getBlock()->getSuccessors());
  llvm::SmallPtrSet<Block *, 8> seen;
  while (!worklist.empty()) {
    Block *block = worklist.pop_back_val();
    if (block == to->getBlock())
      return true;
    if (seen.insert(block).second)
      llvm::append_range(worklist, block->getSuccessors());
  }
  return false;
}

// Names the missing guarantee, the reference's origin and representation, and
// every operation before the use that may have ended its epoch (book § 45).
LogicalResult reportMissingValidity(Operation *use, Value reference) {
  uint32_t domain = referenceFacts(sourceValue(reference)).invalidationDomain;
  InFlightDiagnostic diagnostic =
      use->emitOpError("uses a dynamic-epoch reference whose validity test does not hold here: the use lacks a "
                       "sec.ref.is_valid of the reference's current epoch");
  diagnostic.attachNote(identity(reference).getLoc())
      << "the reference originates here, in invalidation domain " << domain
      << ", with the dynamic-epoch representation";
  for (Block &block : *use->getParentRegion())
    for (Operation &op : block)
      if (invalidationBy(&op).ends(domain) && mayPrecede(&op, use))
        diagnostic.attachNote(op.getLoc()) << "'" << op.getName() << "' may end that epoch before the use";
  return diagnostic;
}

LogicalResult verifyTemporalOrder(Region &region) {
  DenseMap<Block *, Validated> entry;
  SmallVector<Block *> worklist{&region.front()};
  entry[&region.front()] = {};
  while (!worklist.empty()) {
    Block *block = worklist.pop_back_val();
    for (auto [index, successor] : llvm::enumerate(block->getSuccessors())) {
      Validated held = alongEdge(*block, entry[block], index);
      auto [slot, first] = entry.try_emplace(successor, held);
      bool changed = first;
      if (!first) {
        size_t before = slot->second.size();
        slot->second.remove_if([&](auto &item) { return !held.count(item.first); });
        changed = slot->second.size() != before;
      }
      if (changed)
        worklist.push_back(successor);
    }
  }
  for (auto &[block, start] : entry) {
    Validated held = start;
    for (Operation &op : *block) {
      for (Value reference : usedReferences(&op)) {
        bool dynamic = llvm::any_of(incomingReferenceFacts(reference), [](const ReferenceFacts &f) { return f.dynamic; });
        if (dynamic && !held.count(identity(reference)))
          return reportMissingValidity(&op, reference);
      }
      applyInvalidation(&op, held);
    }
  }
  return success();
}

// One discharge kind for every origin that reaches a use.
LogicalResult verifyOrigins(Operation *op) {
  for (Value reference : usedReferences(op)) {
    bool proven = false, dynamic = false;
    for (const ReferenceFacts &facts : incomingReferenceFacts(reference)) {
      (facts.dynamic ? dynamic : proven) = true;
      if (!facts.dynamic && !isKnownProof(facts.proof))
        return op->emitOpError() << "uses a reference whose static validity proof \"" << facts.proof
                                 << "\" the compiler does not establish";
    }
    if (proven && dynamic)
      return op->emitOpError("uses a reference that is proven on one path and dynamic-epoch on another; no single "
                             "discharge covers both origins");
  }
  return success();
}

// A derived reference is never better proven than the raw-formed reference it
// derives from.
LogicalResult verifyRawProofKept(Operation *op) {
  if (!isa<sec::RefCopySharedOp, sec::RefMoveOp, sec::RefReborrowSharedOp, sec::RefReborrowMutOp, sec::InterfaceViewOp, sec::InterfaceUpcastOp>(op))
    return success();
  Value source = op->getOperand(0);
  if (isa<sec::PlaceType>(source.getType()))
    source = dereferencedBy(source);
  if (!source || referenceFacts(op->getResult(0)).proof == kRawProof)
    return success();
  for (const ReferenceFacts &facts : incomingReferenceFacts(source))
    if (facts.proof == kRawProof)
      return op->emitOpError("replaces the unsafe caller's contract of a raw-formed reference with a stronger proof");
  return success();
}

// Whether the reference `call` returns is kept with the validity of
// `argument`, which was validated only for the call, or cannot refer to it.
// The callee's return origins tell which: none names the argument, or all do
// and the result carries the domain and epoch of `source`.
// Rules: rules/memory/reference_model.md — § 45(6); lifetime_analysis.md — § 28.
bool keepsArgumentValidity(Operation *call, Value argument, Value source) {
  if (call->getNumResults() != 1 || !isSafeReference(call->getResult(0).getType()))
    return false;
  auto origins = returnedOperands(call);
  if (!origins)
    return false;
  size_t named = llvm::count(*origins, argument);
  if (named == 0)
    return true;
  ReferenceFacts result = referenceFacts(call->getResult(0));
  return named == origins->size() && result.dynamic &&
         llvm::all_of(incomingReferenceFacts(source), [&](const ReferenceFacts &facts) {
           return facts.invalidationDomain == result.invalidationDomain && facts.epochDependency == result.epochDependency;
         });
}

// A reference validated for one call is only that call's argument, and the
// callee can neither end the epoch nor hand the reference back. An interface
// view of it is that same argument with a dispatch table.
// Rules: rules/memory/reference_model.md — § 45(6); arena.md — § 132(7);
// declarations/interfaces.md — § 7.2(1).
LogicalResult verifyCallBounded(Operation *op) {
  if (op->getNumResults() != 1 || !isSafeReference(op->getResult(0).getType()) ||
      referenceFacts(op->getResult(0)).proof != kCallProof)
    return success();
  Value argument = op->getResult(0);
  Value source = validatedForCall(argument);
  auto dynamic = [](const ReferenceFacts &facts) { return facts.dynamic; };
  if (!source || !llvm::all_of(incomingReferenceFacts(source), dynamic))
    return op->emitOpError("claims validation for a call, but derives from no dynamic-epoch reference");
  SmallVector<std::pair<Value, Operation *>> uses;
  auto collect = [&](Value value, auto &self) -> void {
    for (Operation *user : value.getUsers())
      if (isa<sec::InterfaceViewOp, sec::InterfaceUpcastOp>(user))
        self(user->getResult(0), self);
      else
        uses.push_back({value, user});
  };
  collect(argument, collect);
  for (auto [argument, user] : uses) {
    if (!isa<sec::CallDirectOp, sec::CallForeignOp>(user))
      return op->emitOpError() << "is validated for one call but used by '" << user->getName() << "'";
    if (mayResetArena(user, argument))
      return user->emitOpError("receives an Arena it could reset together with a reference validated only before the call");
    if (llvm::any_of(user->getResultTypes(), [](Type type) {
          bool holds = false;
          type.walk([&](Type nested) { holds = holds || isSafeReference(nested); });
          return holds;
        }) &&
        !keepsArgumentValidity(user, argument, source))
      return user->emitOpError("may return a reference that was validated only for the call");
  }
  return success();
}

// The parameter of `function` that lends the Arena `value` reaches, or null
// for an Arena the function owns. `known` is false when the origin is neither.
Value lendingParameter(Value value, bool &known) {
  known = true;
  while (value) {
    value = isa<sec::PlaceType>(value.getType()) ? value : identity(value);
    if (auto argument = dyn_cast<BlockArgument>(value)) {
      known = argument.getOwner()->isEntryBlock() && isa<func::FuncOp>(argument.getOwner()->getParentOp());
      return argument;
    }
    Operation *definition = value.getDefiningOp();
    // An owned Arena, by value or in the function's own storage.
    if (isa<sec::PlaceStorageOp>(definition) || isa<sec::ArenaType>(value.getType()))
      return {};
    if (!isa<sec::PlaceDerefOp, sec::RefBorrowMutOp, sec::RefReborrowMutOp, sec::RefMoveOp, sec::PlaceFieldOp>(
            definition))
      break;
    value = definition->getOperand(0);
  }
  known = false;
  return {};
}

// A callee present in the module really keeps every Arena its callers say it
// preserves: no operation of its body resets, releases or destroys the
// parameter, or an Arena of unknown origin, or lends it to a call that may.
// Rules: rules/memory/reference_model.md — § 45(6); arena.md — §§ 44, 132(7).
LogicalResult verifyPreservedArenas(Operation *call) {
  Attribute recorded = call->getAttr(kPreservedArenas);
  if (!recorded)
    return success();
  auto preserved = dyn_cast<DenseI32ArrayAttr>(recorded);
  auto direct = dyn_cast<sec::CallDirectOp>(call);
  if (!preserved || !direct)
    return call->emitOpError("carries sec.preserved_arenas, which lists operand positions of a direct call");
  auto callee = SymbolTable::lookupNearestSymbolFrom<func::FuncOp>(call, direct.getCalleeAttr());
  for (int32_t index : preserved.asArrayRef()) {
    auto lent = index >= 0 && unsigned(index) < call->getNumOperands()
                    ? dyn_cast<sec::RefMutType>(call->getOperand(index).getType())
                    : sec::RefMutType();
    if (!lent || !isa<sec::ArenaType>(lent.getElementType()))
      return call->emitOpError() << "preserves operand " << index << ", which lends no mutable Arena";
    if (!callee || callee.isExternal() || unsigned(index) >= callee.getNumArguments())
      continue;
    Value parameter = callee.getArgument(index);
    Operation *reset = nullptr;
    callee.walk([&](Operation *op) {
      if (!isa<sec::CallDirectOp>(op) && !invalidationBy(op).happens)
        return WalkResult::advance();
      for (OpOperand &operand : op->getOpOperands()) {
        Type type = operand.get().getType();
        bool arena = isa<sec::PlaceType>(type) ? isa<sec::ArenaType>(cast<sec::PlaceType>(type).getElementType())
                                               : reachesArena(type);
        if (!arena || isa<sec::CallDirectOp>(op) && preservesArena(op, operand.getOperandNumber()))
          continue;
        bool known;
        Value lender = lendingParameter(operand.get(), known);
        if (!known || lender == parameter) {
          reset = op;
          return WalkResult::interrupt();
        }
      }
      return WalkResult::advance();
    });
    if (reset) {
      InFlightDiagnostic diagnostic = call->emitOpError()
                                      << "claims that its callee preserves the Arena of operand " << index;
      diagnostic.attachNote(reset->getLoc()) << "'" << reset->getName() << "' may reset that Arena in the callee";
      return diagnostic;
    }
  }
  return success();
}

class VerifyReferenceDischargesPass final
    : public sec::impl::SecVerifyReferenceDischargesBase<VerifyReferenceDischargesPass> {
  void runOnOperation() override {
    WalkResult result = getOperation().walk([&](Operation *op) {
      if (failed(verifyOrigins(op)) || failed(verifyRawProofKept(op)) || failed(verifyCallBounded(op)) ||
          failed(verifyPreservedArenas(op)))
        return WalkResult::interrupt();
      // A deferred body runs later than its registration, so each region
      // starts without any test that still holds.
      if (!isa<ModuleOp>(op))
        for (Region &region : op->getRegions())
          if (!region.empty() && failed(verifyTemporalOrder(region)))
            return WalkResult::interrupt();
      return WalkResult::advance();
    });
    if (result.wasInterrupted())
      signalPassFailure();
  }
};
} // namespace

std::unique_ptr<Pass> sec::createSecVerifyPhysicalReferencesPass() {
  return std::make_unique<VerifyPhysicalReferencesPass>();
}

std::unique_ptr<Pass> sec::createSecVerifyPhysicalDescriptorsPass() {
  return std::make_unique<VerifyPhysicalDescriptorsPass>();
}

std::unique_ptr<Pass> sec::createSecVerifyReferenceDischargesPass() {
  return std::make_unique<VerifyReferenceDischargesPass>();
}
