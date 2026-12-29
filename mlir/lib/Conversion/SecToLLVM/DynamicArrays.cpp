// Native lowering of owning dynamic arrays (P18; layout.md § 21). A
// !sec.dynamic_array<T> value is the literal descriptor {ptr data, iN len,
// iN capacity, ptr allocator} of layout.md § 21(7), and its owner is an
// ordinary stack slot. The pass runs right after the support gate, while the
// element types are still semantic: strides, alignments and field offsets
// come from the module's sec.layouts records (layout.md §§ 12-13, 21(3)),
// never from a second placement. Elements move with sec.raw_ptr.read/write
// at an address the pass computes, so every later type pass treats them as
// it treats any raw access. Three sec.lowered.* operations bridge the two
// levels until sec-lower-strings discharges them.
//
// The backing belongs to the Arena of the selected allocation context. It is
// returned when that Arena is destroyed, so ending a backing domain,
// reclaiming it and destroying an owner of trivially destructible elements
// need no code here (P18 §§ 28-31; memory/allocation.md § 28A).
//
// Rules:
//   - rules/memory/layout.md — §§ 11-13, 21(3), 21(7)
//   - rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 21-37, 63-67, 81-97
//   - rules/mlir/packages/sec-mlir-dialect_package24.md — § 27
//   - rules/collections/collections.md — §§ 6.7-6.9

#include "DynamicArrays.h"
#include "References.h"
#include "../SecToCore/ScalarContainers.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/Func/Transforms/FuncConversions.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"
#include "mlir/Transforms/DialectConversion.h"
#include "sec/Conversion/SecToLLVM/Passes.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/StringSet.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERDYNAMICARRAYS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

DictionaryAttr sec::layoutRecord(ModuleOp module, Type type) {
  auto table = module ? module->getAttrOfType<DictionaryAttr>("sec.layouts") : DictionaryAttr();
  if (!table || !type)
    return {};
  auto complete = [&](Type wanted) -> DictionaryAttr {
    for (NamedAttribute entry : table) {
      auto record = cast<DictionaryAttr>(entry.getValue());
      if (cast<TypeAttr>(record.get("type")).getValue() == wanted &&
          cast<StringAttr>(record.get("completeness")).getValue() == "complete")
        return record;
    }
    return {};
  };
  Type base = type;
  while (auto named = dyn_cast<sec::NamedType>(base))
    base = named.getBase();
  if (DictionaryAttr record = complete(base))
    return record;
  return complete(type);
}

using sec::layoutRecord;

namespace {

std::optional<int64_t> layoutFact(DictionaryAttr record, StringRef name) {
  auto value = record ? record.getAs<IntegerAttr>(name) : IntegerAttr();
  return value ? std::optional<int64_t>(value.getInt()) : std::nullopt;
}

// The element type of a type that is an owning dynamic array, or null.
Type dynamicElement(Type type) {
  auto array = dyn_cast_or_null<sec::DynamicArrayType>(type);
  return array ? array.getElementType() : Type();
}

Type placeElement(Value place) {
  auto type = dyn_cast<sec::PlaceType>(place.getType());
  return type ? type.getElementType() : Type();
}

// The width of an index or range bound: target-sized int/uint at the index
// width, otherwise its own.
unsigned integerWidth(Type type, unsigned indexWidth) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  if (isa<sec::IntType, sec::UIntType>(type))
    return indexWidth;
  if (isa<sec::CharType>(type))
    return 8;
  if (isa<sec::RuneType>(type))
    return 32;
  auto integer = dyn_cast<IntegerType>(type);
  return integer ? integer.getWidth() : 0;
}

// Whether the element has the resolved stride and the represented value the
// backing stores. An element that is itself an owning array is its
// descriptor.
bool isStoredElement(Operation *op, Type element) {
  DictionaryAttr record = layoutRecord(op->getParentOfType<ModuleOp>(), element);
  if (!record || !layoutFact(record, "stride") || !layoutFact(record, "align"))
    return false;
  if (Type nested = dynamicElement(element))
    return isStoredElement(op, nested);
  return sec::isRepresentedPayloadType(element);
}

// Whether an aggregate holds an Arena value in any value position. A bare
// Arena is not an aggregate: its slot belongs to sec-lower-strings.
bool aggregatesArena(Type type) {
  bool found = false;
  if (!isa<sec::ArenaType>(type))
    type.walk([&](Type nested) { found = found || isa<sec::ArenaType>(nested); });
  return found;
}

// Whether the pass owns the whole value of a type: an owning array, or a
// represented aggregate that carries one or an Arena.
bool isOwnedValueType(Type type) {
  return type && (sec::carriesDynamicArray(type) || aggregatesArena(type)) && sec::isRepresentedPayloadType(type);
}

// The recorded offset of the payload a projection names, when its tagged
// value has a complete layout.
// Rules: rules/memory/layout.md — § 15.
std::optional<int64_t> payloadOffset(sec::PlaceUnionPayloadOp payload) {
  DictionaryAttr record = layoutRecord(payload->getParentOfType<ModuleOp>(), placeElement(payload.getBase()));
  if (auto variants = record ? record.getAs<ArrayAttr>("variants") : ArrayAttr())
    for (Attribute entry : variants)
      if (auto variant = cast<DictionaryAttr>(entry); layoutFact(variant, "index") == static_cast<int64_t>(payload.getVariant()))
        return layoutFact(variant, "offset");
  return std::nullopt;
}

// Whether a Place has an address the pass computes: a local slot or an SSA
// value (spilled to a slot) that carries an owning array, an element of an
// owning array, or a stored field or fixed-array element below one of them.
// An active payload lies at its recorded offset; `unpacked` also admits one
// without a recorded offset: its address is a copy of that payload, so only a
// read, a move or a destruction may use it.
bool isAddressed(Value place, bool unpacked = false) {
  Operation *definition = place.getDefiningOp();
  if (auto root = dyn_cast_or_null<sec::PlaceStorageOp>(definition))
    return root.getAddressSpace() == "ordinary" && isOwnedValueType(placeElement(place));
  if (isa_and_nonnull<sec::PlaceValueOp>(definition))
    return isOwnedValueType(placeElement(place));
  // The referent of a proven reference or slice element, before and after
  // sec-lower-references gave it a lowered root.
  if (sec::isBorrowedOwnerRoot(place) ||
      (isa_and_nonnull<sec::LoweredTypedAddressOp>(definition) && isa<sec::PlaceType>(place.getType())))
    return isOwnedValueType(placeElement(place));
  if (auto element = dyn_cast_or_null<sec::DynamicArrayElementPlaceOp>(definition))
    return isAddressed(element.getOwner(), unpacked);
  if (auto field = dyn_cast_or_null<sec::PlaceFieldOp>(definition))
    return isAddressed(field.getBase(), unpacked);
  if (auto element = dyn_cast_or_null<sec::PlaceArrayElementOp>(definition))
    return isAddressed(element.getBase(), unpacked);
  if (auto payload = dyn_cast_or_null<sec::PlaceUnionPayloadOp>(definition))
    return payloadOffset(payload) ? isAddressed(payload.getBase(), unpacked) : unpacked && isAddressed(payload.getBase(), true);
  return false;
}

// Whether a Place is an owning array the pass can address.
bool isOwnerPlace(Value place) { return dynamicElement(placeElement(place)) && isAddressed(place); }

// Whether a destruction plan emits no code: trivial values, and the owning
// arrays whose Arena returns their backing, in any aggregate without its own
// destructor.
// Rules: rules/memory/destruction.md — § 13; P18 §§ 28-31, 54, 97.
bool planNeedsNoCode(Operation *op, StringRef id, llvm::StringSet<> &visiting) {
  auto module = op->getParentOfType<ModuleOp>();
  auto plans = module ? module->getAttrOfType<ArrayAttr>("sec.destruction_plans") : ArrayAttr();
  if (!plans || !visiting.insert(id).second)
    return false;
  for (Attribute attribute : plans) {
    auto plan = dyn_cast<DictionaryAttr>(attribute);
    auto identity = plan ? plan.getAs<StringAttr>("id") : StringAttr();
    if (!identity || identity.getValue() != id)
      continue;
    StringRef kind = plan.getAs<StringAttr>("kind").getValue();
    bool idle = kind == "trivial";
    if (!idle && !plan.get("custom_free") && !plan.get("resource")) {
      idle = true;
      if (auto element = plan.getAs<StringAttr>("element"))
        idle = planNeedsNoCode(op, element.getValue(), visiting);
      for (StringRef group : {"fields", "variants"})
        if (auto steps = plan.getAs<ArrayAttr>(group))
          for (Attribute step : steps)
            idle = idle && planNeedsNoCode(op, cast<DictionaryAttr>(step).getAs<StringAttr>("plan").getValue(), visiting);
    }
    visiting.erase(id);
    return idle;
  }
  return false;
}

bool isOwnedSlot(Value place, bool unpacked = false) {
  return isOwnedValueType(placeElement(place)) && isAddressed(place, unpacked);
}

// Whether a Place holds an owner reached through an addressed one: an owned
// slot, or an element or field whose own type only has a custom free. A bare
// Arena stays with sec-lower-strings.
// Rules: rules/memory/destruction.md — §§ 7, 15.5; P26-15.
bool isReachedSlot(Value place, bool unpacked = false) {
  Type type = placeElement(place);
  return type && !isa<sec::ArenaType>(type) && sec::isRepresentedPayloadType(type) && isAddressed(place, unpacked);
}

} // namespace

bool sec::destructionNeedsNoCode(Operation *op, StringRef id) {
  llvm::StringSet<> visiting;
  return planNeedsNoCode(op, id, visiting);
}

bool sec::carriesDynamicArray(Type type) {
  bool found = false;
  type.walk([&](Type nested) {
    found = found || isa<sec::DynamicArrayType>(nested);
  });
  return found;
}

bool sec::isOwnedArrayPlace(Value place) { return isa<sec::PlaceType>(place.getType()) && isOwnerPlace(place); }

bool sec::isAddressedPlace(Value place) { return isa<sec::PlaceType>(place.getType()) && isAddressed(place); }

bool sec::isOwnedPlace(Value place) { return isa<sec::PlaceType>(place.getType()) && isReachedSlot(place); }

bool sec::isTakeablePlace(Value place) { return isa<sec::PlaceType>(place.getType()) && isAddressed(place, true); }

bool sec::isLoweredDynamicArrayOperation(Operation *op) {
  if (isa<sec::DynamicArrayEmptyOp>(op))
    return isStoredElement(op, dynamicElement(op->getResult(0).getType()));
  if (isa<sec::StorageEstablishDomainOp, sec::StorageAdvanceEpochOp, sec::StorageEndDomainOp, sec::StorageReclaimOp>(op)) {
    auto authority = op->getAttrOfType<StringAttr>("authority");
    return isOwnerPlace(op->getOperand(0)) && authority && authority.getValue() == "Arena";
  }
  if (auto grow = dyn_cast<sec::DynamicArrayGrowBackingOp>(op)) {
    std::optional<StringRef> authority = grow.getAuthority();
    uint64_t count = 0;
    return isOwnerPlace(grow.getOwner()) && isStoredElement(op, dynamicElement(placeElement(grow.getOwner()))) &&
           grow.getContext() && authority && *authority == "Arena" && (!grow.getCount() || !grow.getCount()->getAsInteger(10, count)) &&
           isa<sec::EnumType>(grow.getError().getType());
  }
  if (isa<sec::DynamicArrayHasBackingOp, sec::DynamicArrayHasCapacityOp, sec::DynamicArrayLenOp,
          sec::DynamicArrayLenIntOp, sec::DynamicArrayCapacityInternalOp, sec::DynamicArrayPayloadSizeOp,
          sec::DynamicArrayDataPtrOp, sec::DynamicArrayAppendPreparedOp>(op))
    return isOwnerPlace(op->getOperand(0)) && isStoredElement(op, dynamicElement(placeElement(op->getOperand(0))));
  if (isa<sec::DynamicArrayIndexInBoundsOp, sec::DynamicArrayElementPlaceOp, sec::DynamicArrayRemoveAtOp, sec::DynamicArrayMoveLastOp,
          sec::DynamicArrayAppendRangePreparedOp>(op))
    return isOwnerPlace(op->getOperand(0)) && isStoredElement(op, dynamicElement(placeElement(op->getOperand(0)))) &&
           integerWidth(op->getOperand(1).getType(), 64) != 0;
  if (auto clear = dyn_cast<sec::DynamicArrayClearOp>(op))
    return isOwnerPlace(clear.getOwner()) &&
           (!clear.getDestructionPlan() || destructionNeedsNoCode(op, *clear.getDestructionPlan()));
  if (auto root = dyn_cast<sec::PlaceStorageOp>(op))
    return isOwnedSlot(root.getResult());
  if (auto root = dyn_cast<sec::PlaceValueOp>(op))
    return isOwnedSlot(root.getResult());
  if (auto read = dyn_cast<sec::PlaceReadOp>(op))
    return isAddressed(read.getPlace(), true);
  if (auto write = dyn_cast<sec::PlaceWriteOp>(op))
    return isAddressed(write.getPlace());
  if (auto pointer = dyn_cast<sec::RawPtrFromPlaceOp>(op))
    return isAddressed(pointer.getPlace(), true);
  if (auto field = dyn_cast<sec::PlaceFieldOp>(op))
    return isAddressed(field.getBase(), true);
  if (auto element = dyn_cast<sec::PlaceArrayElementOp>(op))
    return isAddressed(element.getBase(), true);
  if (auto payload = dyn_cast<sec::PlaceUnionPayloadOp>(op))
    return isAddressed(payload.getBase(), true);
  if (auto bounds = dyn_cast<sec::PlaceArrayIndexInBoundsOp>(op))
    return isAddressed(bounds.getBase(), true);
  if (auto move = dyn_cast<sec::OwnMoveOp>(op))
    return isOwnedValueType(move.getSource().getType());
  if (auto move = dyn_cast<sec::OwnMoveFromPlaceOp>(op))
    return isReachedSlot(move.getPlace(), true);
  if (auto initialize = dyn_cast<sec::OwnInitializePlaceOp>(op))
    return isReachedSlot(initialize.getPlace());
  if (auto replace = dyn_cast<sec::OwnReplacePlaceOp>(op))
    return isReachedSlot(replace.getPlace()) && !replace.getIfOwned() && destructionNeedsNoCode(op, replace.getDestructionPlan());
  if (auto destroy = dyn_cast<sec::OwnDestroyPlaceOp>(op))
    return isReachedSlot(destroy.getPlace(), true) && destructionNeedsNoCode(op, destroy.getDestructionPlan());
  if (auto destroy = dyn_cast<sec::OwnDestroyValueOp>(op))
    return isOwnedValueType(destroy.getValue().getType()) && destructionNeedsNoCode(op, destroy.getDestructionPlan());
  if (auto discard = dyn_cast<sec::OwnDiscardOp>(op))
    return isOwnedValueType(discard.getValue().getType()) && !discard.getIfOwned() &&
           discard.getDestructionPlan() && destructionNeedsNoCode(op, *discard.getDestructionPlan());
  return false;
}

namespace {

// Rewrites the dynamic-array family of one module in place. Values of
// unconverted types cross through unrealized casts, which the type
// conversion after it and the final folding remove.
class Rewriter {
public:
  Rewriter(ModuleOp module, const TypeConverter &types) : module(module), types(types), builder(module.getContext()) {
    MLIRContext *context = module.getContext();
    width = DataLayout(module).getTypeSizeInBits(IndexType::get(context)).getFixedValue();
    count = IntegerType::get(context, width);
    pointer = LLVM::LLVMPointerType::get(context);
    descriptor = LLVM::LLVMStructType::getLiteral(context, {pointer, count, count, pointer});
  }

  LLVM::LLVMStructType descriptorType() const { return descriptor; }

  // Settles the address another pass asked for of a whole owned array.
  void addressCast(UnrealizedConversionCastOp cast) {
    builder.setInsertionPoint(cast);
    loc = cast.getLoc();
    cast.getResult(0).replaceAllUsesWith(address(cast.getOperand(0)));
    cast.erase();
  }

  void rewrite(Operation *op) {
    builder.setInsertionPoint(op);
    loc = op->getLoc();
    // A materialization reads a borrowed char or rune array through its
    // descriptor (compiler_known_members.md §§ 59-61, 73).
    if (isa<sec::StringMaterializeOp>(op)) {
      for (OpOperand &operand : op->getOpOperands())
        if (sec::isOwnedArrayPlace(operand.get()))
          operand.set(builder.create<LLVM::LoadOp>(loc, descriptor, address(operand.get())));
      return;
    }
    if (auto empty = dyn_cast<sec::DynamicArrayEmptyOp>(op))
      return replace(op, view(builder.create<LLVM::ZeroOp>(loc, descriptor), empty.getResult().getType()));
    if (isa<sec::StorageEstablishDomainOp, sec::StorageAdvanceEpochOp, sec::StorageEndDomainOp, sec::StorageReclaimOp,
            sec::OwnDestroyPlaceOp, sec::OwnDestroyValueOp, sec::OwnDiscardOp>(op))
      return op->erase();
    if (auto grow = dyn_cast<sec::DynamicArrayGrowBackingOp>(op))
      return growBacking(grow);
    if (auto backing = dyn_cast<sec::DynamicArrayHasBackingOp>(op))
      return replace(op, builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ne, field(backing.getOwner(), 2), constant(0)));
    if (auto capacity = dyn_cast<sec::DynamicArrayHasCapacityOp>(op)) {
      Value free = builder.create<LLVM::SubOp>(loc, field(capacity.getOwner(), 2), field(capacity.getOwner(), 1));
      return replace(op, builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::uge, free, requested(capacity.getCount(), capacity.getAdditional())));
    }
    if (isa<sec::DynamicArrayLenOp, sec::DynamicArrayLenIntOp>(op))
      return replace(op, carrier(field(op->getOperand(0), 1), op->getResult(0).getType(), false));
    if (isa<sec::DynamicArrayCapacityInternalOp>(op))
      return replace(op, carrier(field(op->getOperand(0), 2), op->getResult(0).getType(), false));
    if (auto element = dyn_cast<sec::RawPtrFromPlaceOp>(op))
      return replace(op, builder.create<sec::LoweredTypedAddressOp>(loc, element.getPointer().getType(), address(element.getPlace())).getResult());
    if (auto data = dyn_cast<sec::DynamicArrayDataPtrOp>(op))
      return replace(op, builder.create<sec::LoweredTypedAddressOp>(loc, data.getResult().getType(), field(data.getOwner(), 0)).getResult());
    if (auto size = dyn_cast<sec::DynamicArrayPayloadSizeOp>(op))
      return replace(op, carrier(builder.create<LLVM::MulOp>(loc, field(size.getOwner(), 1), decimal(size.getStride())),
                                 size.getSize().getType(), false));
    if (auto bounds = dyn_cast<sec::DynamicArrayIndexInBoundsOp>(op))
      return replace(op, inBounds(bounds.getIndex(), bounds.getIndexSigned(), field(bounds.getOwner(), 1)));
    if (auto append = dyn_cast<sec::DynamicArrayAppendPreparedOp>(op)) {
      Type element = dynamicElement(placeElement(append.getOwner()));
      Value length = field(append.getOwner(), 1);
      store(elementAddress(append.getOwner(), length), element, append.getElement());
      setLength(append.getOwner(), builder.create<LLVM::AddOp>(loc, length, constant(1)));
      return op->erase();
    }
    if (auto append = dyn_cast<sec::DynamicArrayAppendRangePreparedOp>(op))
      return appendRange(append);
    if (auto clear = dyn_cast<sec::DynamicArrayClearOp>(op)) {
      setLength(clear.getOwner(), constant(0));
      return op->erase();
    }
    if (auto remove = dyn_cast<sec::DynamicArrayRemoveAtOp>(op))
      return removeAt(remove);
    if (auto move = dyn_cast<sec::DynamicArrayMoveLastOp>(op))
      return moveLast(move);
    if (auto element = dyn_cast<sec::DynamicArrayElementPlaceOp>(op))
      return replace(op, view(elementAddress(element.getOwner(), carrier(element.getIndex(), count, element.getIndexSigned())),
                              element.getPlace().getType()));
    if (auto projection = dyn_cast<sec::PlaceFieldOp>(op)) {
      auto offsets = layoutRecord(module, placeElement(projection.getBase())).getAs<ArrayAttr>("field_offsets");
      Value offset = constant(cast<IntegerAttr>(offsets[projection.getField()]).getInt());
      return replace(op, view(advance(address(projection.getBase()), offset), projection.getResult().getType()));
    }
    if (auto projection = dyn_cast<sec::PlaceArrayElementOp>(op)) {
      int64_t stride = *layoutFact(layoutRecord(module, placeElement(projection.getResult())), "stride");
      Value offset = builder.create<LLVM::MulOp>(loc, carrier(projection.getIndex(), count, false), constant(stride));
      return replace(op, view(advance(address(projection.getBase()), offset), projection.getResult().getType()));
    }
    if (auto payload = dyn_cast<sec::PlaceUnionPayloadOp>(op)) {
      std::optional<int64_t> offset = payloadOffset(payload);
      Value held = offset ? advance(address(payload.getBase()), constant(*offset)) : unpack(payload);
      return replace(op, view(held, payload.getResult().getType()));
    }
    if (auto bounds = dyn_cast<sec::PlaceArrayIndexInBoundsOp>(op)) {
      Type array = placeElement(bounds.getBase());
      while (auto named = dyn_cast<sec::NamedType>(array))
        array = named.getBase();
      uint64_t length = 0;
      (void)cast<sec::ArrayType>(array).getLength().getValue().getAsInteger(10, length);
      return replace(op, inBounds(bounds.getIndex(), bounds.getIndexSigned(), constant(length)));
    }
    if (auto read = dyn_cast<sec::PlaceReadOp>(op))
      return replace(op, load(address(read.getPlace()), placeElement(read.getPlace())));
    if (auto write = dyn_cast<sec::PlaceWriteOp>(op)) {
      store(address(write.getPlace()), placeElement(write.getPlace()), write.getValue());
      return op->erase();
    }
    if (auto move = dyn_cast<sec::OwnMoveOp>(op))
      return replace(op, move.getSource());
    if (auto move = dyn_cast<sec::OwnMoveFromPlaceOp>(op))
      return replace(op, load(address(move.getPlace()), placeElement(move.getPlace())));
    if (isa<sec::OwnInitializePlaceOp, sec::OwnReplacePlaceOp>(op)) {
      store(address(op->getOperand(0)), placeElement(op->getOperand(0)), op->getOperand(1));
      return op->erase();
    }
    // A local that carries an owner is one entry-block stack slot.
    if (auto declare = dyn_cast<sec::StorageDeclareOp>(op)) {
      Type held = cast<sec::StorageType>(declare.getStorage().getType()).getElementType();
      Value slot = op->hasAttr(sec::kFrameInstanceAttr) ? slotHere(held) : entrySlot(op, held);
      return replace(op, view(slot, declare.getStorage().getType()));
    }
    if (auto read = dyn_cast<sec::StorageLoadOp>(op))
      return replace(op, load(view(read.getStorage(), pointer), read.getResult().getType()));
    if (isa<sec::StorageInitOp, sec::StorageStoreOp>(op)) {
      store(view(op->getOperand(0), pointer), op->getOperand(1).getType(), op->getOperand(1));
      return op->erase();
    }
  }

  // The address a Place names: the slot of a local, or the element, field
  // or fixed-array element already computed for it.
  Value address(Value place) {
    if (auto root = place.getDefiningOp<sec::PlaceStorageOp>())
      return view(root.getStorage(), pointer);
    if (auto root = place.getDefiningOp<sec::PlaceValueOp>()) {
      if (!root->hasAttr(sec::kFrameInstanceAttr))
        return spill(root->getOperand(0));
      Value &slot = slots[place];
      if (!slot) {
        OpBuilder::InsertionGuard guard(builder);
        builder.setInsertionPointAfter(root);
        slot = slotHere(root->getOperand(0).getType());
        store(slot, root->getOperand(0).getType(), root->getOperand(0));
      }
      return slot;
    }
    if (auto root = place.getDefiningOp<sec::LoweredTypedAddressOp>())
      return root.getAddress();
    return view(place, pointer);
  }

private:
  void replace(Operation *op, Value value) {
    op->getResult(0).replaceAllUsesWith(value);
    op->erase();
  }

  Value view(Value value, Type type) {
    if (value.getType() == type)
      return value;
    // sec-lower-strings lowers the Arena operations of an addressed Arena.
    if (auto place = dyn_cast<sec::PlaceType>(type); place && isa<sec::ArenaType>(place.getElementType()))
      return builder.create<sec::LoweredTypedAddressOp>(loc, type, value);
    return builder.create<UnrealizedConversionCastOp>(loc, type, value).getResult(0);
  }

  Value constant(uint64_t value) {
    return builder.create<LLVM::ConstantOp>(loc, count, builder.getIntegerAttr(count, APInt(64, value).zextOrTrunc(width)));
  }

  Value decimal(StringRef text) {
    uint64_t value = 0;
    (void)text.getAsInteger(10, value);
    return constant(value);
  }

  // The active payload of a stored tagged value, copied to a slot of its own.
  // Its verified variant proof dominates the projection (P22 §§ 29-33).
  // Rules: rules/memory/destruction.md — § 10.1; rules/declarations/unions.md — payload Places.
  Value unpack(sec::PlaceUnionPayloadOp projection) {
    Type tagged = placeElement(projection.getBase()), held = placeElement(projection.getResult());
    Value value = load(address(projection.getBase()), tagged);
    Value slot = entrySlot(projection, held);
    auto variant = projection.getVariantAttr();
    while (auto named = dyn_cast<sec::NamedType>(tagged))
      tagged = named.getBase();
    if (isa<sec::ResultType>(tagged)) {
      store(slot, held, variant.getInt() == 0 ? builder.create<sec::ResultUnwrapOkOp>(loc, held, value).getResult()
                                              : builder.create<sec::ResultUnwrapErrOp>(loc, held, value).getResult());
      return slot;
    }
    auto entry = cast<sec::UnionVariantAttr>(cast<sec::UnionType>(tagged).getVariants()[variant.getInt()]);
    if (entry.getPayload()) {
      store(slot, held, builder.create<sec::UnionUnwrapPayloadOp>(loc, held, variant, builder.getStringAttr("move"), value));
      return slot;
    }
    auto offsets = layoutRecord(module, held).getAs<ArrayAttr>("field_offsets");
    for (auto [attribute, offset] : llvm::zip(entry.getFields(), offsets)) {
      auto part = cast<sec::UnionFieldAttr>(attribute);
      Value unwrapped = builder.create<sec::UnionUnwrapFieldOp>(loc, part.getType(), variant, part.getName(),
                                                                builder.getStringAttr("copy-trivial"), value);
      store(advance(slot, constant(cast<IntegerAttr>(offset).getInt())), part.getType(), unwrapped);
    }
    return slot;
  }

  // The slot of an owned value, written once where the value is defined, so
  // every Place over that value names the same descriptor.
  Value spill(Value owned) {
    Value &slot = slots[owned];
    if (slot)
      return slot;
    OpBuilder::InsertionGuard guard(builder);
    if (Operation *definition = owned.getDefiningOp())
      builder.setInsertionPointAfter(definition);
    else
      builder.setInsertionPointToStart(owned.getParentBlock());
    slot = entrySlot(owned.getParentBlock()->getParentOp(), owned.getType());
    // The entry slot of a value of the entry block's head follows it.
    if (builder.getInsertionBlock() == slot.getParentBlock() && !owned.getDefiningOp())
      builder.setInsertionPointAfter(slot.getDefiningOp());
    store(slot, owned.getType(), owned);
    return slot;
  }

  // A stack slot in the function's entry block with the resolved size and
  // alignment of the type it holds.
  Value entrySlot(Operation *scope, Type held) {
    auto function = isa<func::FuncOp>(scope) ? cast<func::FuncOp>(scope) : scope->getParentOfType<func::FuncOp>();
    OpBuilder::InsertionGuard guard(builder);
    builder.setInsertionPointToStart(&function.getBody().front());
    return slotHere(held);
  }

  // The same slot at the builder's point: a new instance at each execution,
  // which lives until the function returns.
  // Rules: rules/control-flow/defer.md — § 13.
  Value slotHere(Type held) {
    Value one = builder.create<LLVM::ConstantOp>(loc, count, builder.getIntegerAttr(count, 1));
    if (dynamicElement(held))
      return builder.create<LLVM::AllocaOp>(loc, pointer, descriptor, one);
    DictionaryAttr record = layoutRecord(module, held);
    Value bytes = builder.create<LLVM::ConstantOp>(loc, count, builder.getIntegerAttr(count, *layoutFact(record, "stride")));
    return builder.create<LLVM::AllocaOp>(loc, pointer, builder.getI8Type(), bytes, static_cast<unsigned>(*layoutFact(record, "align")));
  }

  Value fieldAddress(Value owner, int32_t index) {
    return builder.create<LLVM::GEPOp>(loc, pointer, descriptor, address(owner), ArrayRef<LLVM::GEPArg>{0, index});
  }

  Value field(Value owner, int32_t index) {
    return builder.create<LLVM::LoadOp>(loc, descriptor.getBody()[index], fieldAddress(owner, index));
  }

  void setLength(Value owner, Value length) {
    builder.create<LLVM::StoreOp>(loc, length, fieldAddress(owner, 1));
  }

  Value advance(Value base, Value bytes) {
    return builder.create<LLVM::GEPOp>(loc, pointer, builder.getI8Type(), base, ArrayRef<LLVM::GEPArg>{bytes});
  }

  int64_t stride(Value owner) {
    return *layoutFact(layoutRecord(module, dynamicElement(placeElement(owner))), "stride");
  }

  // The number of further elements a growth step asks for.
  Value requested(std::optional<StringRef> constantCount, Value additional) {
    return constantCount ? decimal(*constantCount) : carrier(additional, count, false);
  }

  Value elementAddress(Value owner, Value index) {
    return advance(field(owner, 0), builder.create<LLVM::MulOp>(loc, index, constant(stride(owner))));
  }

  Value carrier(Value value, Type type, bool isSigned) {
    if (value.getType() == type)
      return value;
    return builder.create<sec::LoweredIntCarrierOp>(loc, type, value, isSigned);
  }

  // 0 <= index < length in the wider of the index's own and the index
  // width; a negative index is a large unsigned one.
  // Rules: rules/collections/arrays.md — bounds checks; P18 § 88.
  Value inBounds(Value index, bool isSigned, Value length) {
    unsigned wide = std::max(width, integerWidth(index.getType(), width));
    auto type = builder.getIntegerType(wide);
    if (wide > width)
      length = builder.create<LLVM::ZExtOp>(loc, type, length);
    return builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ult, carrier(index, type, isSigned), length);
  }

  // One stored value at an address: an owning array is its descriptor, a
  // function value its two addresses, any other element a typed raw access.
  Value load(Value source, Type element) {
    if (dynamicElement(element))
      return view(builder.create<LLVM::LoadOp>(loc, descriptor, source), element);
    Type lowered = types.convertType(element);
    if (isa<LLVM::LLVMStructType>(lowered))
      return view(builder.create<LLVM::LoadOp>(loc, lowered, source), element);
    Value typed = builder.create<sec::LoweredTypedAddressOp>(loc, sec::RawPtrType::get(builder.getContext(), lowered), source);
    return view(builder.create<sec::RawPtrReadOp>(loc, lowered, typed), element);
  }

  void store(Value target, Type element, Value value) {
    if (dynamicElement(element)) {
      builder.create<LLVM::StoreOp>(loc, view(value, descriptor), target);
      return;
    }
    Type lowered = types.convertType(element);
    if (isa<LLVM::LLVMStructType>(lowered)) {
      builder.create<LLVM::StoreOp>(loc, view(value, lowered), target);
      return;
    }
    Value typed = builder.create<sec::LoweredTypedAddressOp>(loc, sec::RawPtrType::get(builder.getContext(), lowered), target);
    builder.create<sec::RawPtrWriteOp>(loc, typed, view(value, lowered));
  }

  // The fallible growth (P18 §§ 63-67, 91): status 0 published the new
  // backing, 1 is a refused allocation and 2 an unrepresentable size, both
  // with the owner unchanged (target_profiles.md § 41A(7)).
  void growBacking(sec::DynamicArrayGrowBackingOp op) {
    DictionaryAttr record = layoutRecord(module, dynamicElement(placeElement(op.getOwner())));
    Value status = builder.create<sec::LoweredGrowDynamicArrayOp>(
        loc, builder.getI8Type(), address(op.getOwner()), op.getContext(), requested(op.getCount(), op.getAdditional()),
        constant(std::max<int64_t>(1, *layoutFact(record, "stride"))), constant(*layoutFact(record, "align")));
    auto code = [&](int64_t value) -> Value {
      return builder.create<LLVM::ConstantOp>(loc, builder.getI8Type(), builder.getI8IntegerAttr(value));
    };
    Value failed = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ne, status, code(0));
    Value oversized = builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::eq, status, code(2));
    auto error = cast<sec::EnumType>(op.getError().getType());
    auto named = [&](StringRef name) -> Value {
      for (Attribute attribute : error.getCases())
        if (auto entry = cast<sec::EnumCaseAttr>(attribute); entry.getName().getValue() == name)
          return builder.create<sec::EnumConstantOp>(loc, error, builder.getI32IntegerAttr(entry.getOrdinal()));
      return {};
    };
    Value size = named("InvalidSize"), memory = named("OutOfMemory");
    Block *current = op->getBlock();
    Block *rest = current->splitBlock(op);
    BlockArgument selected = rest->addArgument(error, loc);
    builder.setInsertionPointToEnd(current);
    builder.create<cf::CondBranchOp>(loc, oversized, rest, ValueRange{size}, rest, ValueRange{memory});
    op.getFailed().replaceAllUsesWith(failed);
    op.getError().replaceAllUsesWith(selected);
    op.erase();
  }

  // Append lower, lower + 1, ... into capacity already ensured
  // (collections.md § 6.7).
  void appendRange(sec::DynamicArrayAppendRangePreparedOp op) {
    Value owner = op.getOwner();
    auto type = builder.getIntegerType(integerWidth(op.getLower().getType(), width));
    Value lower = carrier(op.getLower(), type, false);
    Value total = decimal(op.getCount()), length = field(owner, 1), start = elementAddress(owner, length);
    Value step = constant(stride(owner)), zero = constant(0), one = constant(1);
    Block *current = op->getBlock();
    Block *rest = current->splitBlock(op);
    Block *head = builder.createBlock(rest, count, loc);
    Block *body = builder.createBlock(rest);
    builder.setInsertionPointToEnd(current);
    builder.create<cf::BranchOp>(loc, head, zero);
    builder.setInsertionPointToEnd(head);
    Value index = head->getArgument(0);
    builder.create<cf::CondBranchOp>(loc, builder.create<LLVM::ICmpOp>(loc, LLVM::ICmpPredicate::ult, index, total), body,
                                     ValueRange{}, rest, ValueRange{});
    builder.setInsertionPointToEnd(body);
    Value value = builder.create<LLVM::AddOp>(loc, lower, carrier(index, type, false));
    builder.create<LLVM::StoreOp>(loc, value, advance(start, builder.create<LLVM::MulOp>(loc, index, step)));
    builder.create<cf::BranchOp>(loc, head, ValueRange{builder.create<LLVM::AddOp>(loc, index, one)});
    builder.setInsertionPoint(op);
    setLength(owner, builder.create<LLVM::AddOp>(loc, length, total));
    op.erase();
  }

  // Extract one element, close the gap and shrink (collections.md § 6.9).
  void removeAt(sec::DynamicArrayRemoveAtOp op) {
    Value owner = op.getOwner();
    Value index = carrier(op.getIndex(), count, op.getIndexSigned());
    Value source = elementAddress(owner, index);
    Value element = load(source, dynamicElement(placeElement(owner)));
    Value last = builder.create<LLVM::SubOp>(loc, field(owner, 1), constant(1));
    Value step = constant(stride(owner));
    Value tail = builder.create<LLVM::MulOp>(loc, builder.create<LLVM::SubOp>(loc, last, index), step);
    builder.create<LLVM::MemmoveOp>(loc, source, advance(source, step), tail, /*isVolatile=*/false);
    setLength(owner, last);
    replace(op, element);
  }

  // moveLast relocates the last element to a guarded index: it is held while
  // the elements from the index on move one stride up.
  void moveLast(sec::DynamicArrayMoveLastOp op) {
    Value owner = op.getOwner();
    Value index = carrier(op.getIndex(), count, op.getIndexSigned());
    Type element = dynamicElement(placeElement(owner));
    Value target = elementAddress(owner, index);
    Value last = builder.create<LLVM::SubOp>(loc, field(owner, 1), constant(1));
    Value held = load(elementAddress(owner, last), element);
    Value step = constant(stride(owner));
    Value tail = builder.create<LLVM::MulOp>(loc, builder.create<LLVM::SubOp>(loc, last, index), step);
    builder.create<LLVM::MemmoveOp>(loc, advance(target, step), target, tail, /*isVolatile=*/false);
    store(target, element, held);
    op->erase();
  }

  ModuleOp module;
  const TypeConverter &types;
  OpBuilder builder;
  Location loc = UnknownLoc::get(module.getContext());
  unsigned width = 0;
  IntegerType count;
  LLVM::LLVMPointerType pointer;
  LLVM::LLVMStructType descriptor;
  DenseMap<Value, Value> slots;
};

// Any other Sec operation that only carries an owning array keeps its
// meaning with the descriptor in its place.
class CarrierLowering : public ConversionPattern {
public:
  CarrierLowering(const TypeConverter &converter, MLIRContext *context)
      : ConversionPattern(converter, MatchAnyOpTypeTag(), 1, context) {}
  LogicalResult matchAndRewrite(Operation *op, ArrayRef<Value> operands,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isa<sec::SecDialect>(op->getDialect()) || op->getNumRegions() != 0)
      return failure();
    SmallVector<Type> results;
    if (failed(getTypeConverter()->convertTypes(op->getResultTypes(), results)))
      return failure();
    OperationState state(op->getLoc(), op->getName(), operands, results, op->getAttrs(), op->getSuccessors());
    rewriter.replaceOp(op, rewriter.create(state)->getResults());
    return success();
  }
};

// A signature and every block argument of its body take the descriptor.
class FunctionLowering : public OpConversionPattern<func::FuncOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(func::FuncOp op, OpAdaptor, ConversionPatternRewriter &rewriter) const override {
    TypeConverter::SignatureConversion signature(op.getNumArguments());
    SmallVector<Type> results;
    if (failed(getTypeConverter()->convertSignatureArgs(op.getArgumentTypes(), signature)) ||
        failed(getTypeConverter()->convertTypes(op.getResultTypes(), results)))
      return failure();
    if (!op.getBody().empty() && failed(rewriter.convertRegionTypes(&op.getBody(), *getTypeConverter(), &signature)))
      return failure();
    rewriter.modifyOpInPlace(
        op, [&] { op.setType(FunctionType::get(op.getContext(), signature.getConvertedTypes(), results)); });
    return success();
  }
};

// Fold cast(cast(x: A -> B): B -> A) to x until nothing changes, and drop the
// casts left without uses.
void foldCasts(ModuleOp module) {
  for (bool changed = true; changed;) {
    changed = false;
    SmallVector<UnrealizedConversionCastOp> casts;
    module.walk([&](UnrealizedConversionCastOp cast) { casts.push_back(cast); });
    for (UnrealizedConversionCastOp cast : casts)
      if (auto inner = cast.getOperand(0).getDefiningOp<UnrealizedConversionCastOp>();
          inner && inner.getOperand(0).getType() == cast.getResult(0).getType() && !cast->use_empty()) {
        cast.getResult(0).replaceAllUsesWith(inner.getOperand(0));
        changed = true;
      }
    for (UnrealizedConversionCastOp cast : llvm::reverse(casts))
      if (cast->use_empty()) {
        cast.erase();
        changed = true;
      }
  }
}

// The number of projections between a projected Place and its root.
unsigned depthOf(Operation *op) {
  unsigned depth = 0;
  while (isa_and_nonnull<sec::PlaceFieldOp, sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp>(op)) {
    ++depth;
    op = op->getOperand(0).getDefiningOp();
  }
  return depth;
}

struct LowerDynamicArraysPass : sec::impl::SecLowerDynamicArraysBase<LowerDynamicArraysPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    MLIRContext *context = &getContext();
    bool present = false;
    module.walk([&](Operation *op) {
      auto carries = [](Type type) { return sec::carriesDynamicArray(type) || aggregatesArena(type); };
      present = present || llvm::any_of(op->getResultTypes(), carries) || llvm::any_of(op->getOperandTypes(), carries);
      if (auto function = dyn_cast<func::FuncOp>(op))
        present = present || carries(function.getFunctionType());
    });
    if (!present)
      return;
    // Ownership was settled above this level: a moved descriptor or aggregate
    // is passed like any trivial value and its callee owns the slot.
    module.walk([&](sec::CallDirectOp call) {
      auto actions = call->getAttrOfType<ArrayAttr>("sec.argument_actions");
      if (!actions)
        return;
      auto move = StringAttr::get(context, "move");
      SmallVector<Attribute> settled(actions.begin(), actions.end());
      for (auto [index, type] : llvm::enumerate(call->getOperandTypes()))
        if (index < settled.size() && isOwnedValueType(type) && settled[index] == move)
          settled[index] = StringAttr::get(context, "copy-trivial");
      call->setAttr("sec.argument_actions", ArrayAttr::get(context, settled));
    });

    TypeConverter converter;
    Rewriter rewriter(module, converter);
    LLVM::LLVMStructType descriptor = rewriter.descriptorType();
    auto pointer = LLVM::LLVMPointerType::get(context);
    converter.addConversion([](Type type) { return type; });
    converter.addConversion([descriptor](sec::DynamicArrayType) -> Type { return descriptor; });
    sec::addScalarContainerConversions(converter, context);
    converter.addConversion([pointer](sec::PlaceType type) -> std::optional<Type> {
      if (!dynamicElement(type.getElementType()))
        return std::nullopt;
      return Type(pointer);
    });
    converter.addConversion([&converter, pointer, context](sec::StorageType type) -> std::optional<Type> {
      if (dynamicElement(type.getElementType()))
        return Type(pointer);
      Type element = converter.convertType(type.getElementType());
      if (!element)
        return std::nullopt;
      return Type(sec::StorageType::get(context, element));
    });
    auto materialize = [](OpBuilder &builder, Type type, ValueRange inputs, Location location) -> Value {
      if (inputs.size() != 1)
        return Value();
      return builder.create<UnrealizedConversionCastOp>(location, type, inputs).getResult(0);
    };
    converter.addSourceMaterialization(materialize);
    converter.addTargetMaterialization(materialize);

    SmallVector<Operation *> selected, roots;
    module.walk([&](Operation *op) {
      if (isa<sec::PlaceStorageOp, sec::PlaceValueOp>(op) && sec::isLoweredDynamicArrayOperation(op))
        roots.push_back(op);
      else if (sec::isLoweredDynamicArrayOperation(op))
        selected.push_back(op);
      else if (isa<sec::StringMaterializeOp>(op) && llvm::any_of(op->getOperands(), sec::isOwnedArrayPlace))
        selected.push_back(op);
      else if (isa<sec::StorageDeclareOp, sec::StorageLoadOp, sec::StorageInitOp, sec::StorageStoreOp>(op)) {
        Value storage = isa<sec::StorageDeclareOp>(op) ? op->getResult(0) : op->getOperand(0);
        if (isOwnedValueType(cast<sec::StorageType>(storage.getType()).getElementType()))
          selected.push_back(op);
      }
    });
    for (Operation *op : selected)
      rewriter.rewrite(op);
    // sec-lower-references asks for the address of a whole array it borrows
    // (a slice of a local or of an owned parameter): that is its slot.
    for (Operation *root : roots)
      for (Operation *user : llvm::make_early_inc_range(root->getUsers()))
        if (auto cast = dyn_cast<UnrealizedConversionCastOp>(user); cast && cast.getType(0) == pointer) {
          rewriter.addressCast(cast);
        }
    // Every use of an owned Place is an address now. A projection of another
    // projection is unused only once the inner one is gone.
    SmallVector<Operation *> projections;
    module.walk([&](Operation *op) {
      if (isa<sec::PlaceFieldOp, sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp>(op))
        projections.push_back(op);
    });
    llvm::sort(projections, [&](Operation *left, Operation *right) { return depthOf(left) > depthOf(right); });
    for (Operation *projection : projections)
      if (projection->use_empty())
        projection->erase();
    for (Operation *root : roots)
      if (root->use_empty())
        root->erase();
    SmallVector<sec::LoweredTypedAddressOp> settledRoots;
    module.walk([&](sec::LoweredTypedAddressOp root) {
      if (root->use_empty())
        settledRoots.push_back(root);
    });
    for (sec::LoweredTypedAddressOp root : settledRoots)
      root.erase();

    ConversionTarget target(*context);
    target.addLegalOp<UnrealizedConversionCastOp, ModuleOp>();
    target.markUnknownOpDynamicallyLegal([&](Operation *op) { return converter.isLegal(op); });
    target.addDynamicallyLegalOp<func::FuncOp>([&](func::FuncOp op) {
      return converter.isSignatureLegal(op.getFunctionType()) && converter.isLegal(&op.getBody());
    });
    RewritePatternSet patterns(context);
    patterns.add<CarrierLowering, FunctionLowering>(converter, context);
    populateCallOpTypeConversionPattern(patterns, converter);
    populateReturnOpTypeConversionPattern(patterns, converter);
    populateBranchOpInterfaceTypeConversionPattern(patterns, converter);
    if (failed(applyPartialConversion(module, target, std::move(patterns))))
      return signalPassFailure();
    foldCasts(module);
    sec::convertLayoutTableTypes(module, converter);
    WalkResult left = module.walk([](UnrealizedConversionCastOp cast) {
      if (sec::carriesDynamicArray(cast->getOperand(0).getType()) || sec::carriesDynamicArray(cast->getResult(0).getType())) {
        cast.emitError("[unsupported-lowering] an owning dynamic array reaches an operation this track does not lower yet");
        return WalkResult::interrupt();
      }
      return WalkResult::advance();
    });
    if (left.wasInterrupted())
      signalPassFailure();
  }
};

} // namespace
