// The P24 resolved-layout verifier (sec-mlir-dialect_package24.md §§ 31-33,
// 40-41; sec_mlir_dialect_v20.md §§ 2, 10-12). The dialect checks the shape
// of sec.layouts and that every #sec.layout names a record of the module
// plan; this pass checks what the records claim and what a reference may use:
//   - exact arithmetic of each complete record: a power-of-two alignment,
//     stride = AlignUp(size, align), struct field offsets in declaration
//     order inside the extent, fixed-array size = count x element stride,
//     distinct variant indexes and tags with payloads inside the extent;
//   - a referenced layout is complete (missing facts block materialization,
//     v20 § 11) and describes exactly the type of the result it annotates
//     (the element type of a Place or storage identity, P24-39);
//   - fields with recorded sizes never overlap (P24-41);
//   - a safe reference is borrowed only from ordinary memory and only from
//     a Place whose proven alignment meets the referent's resolved
//     alignment: a packed field yields no falsely aligned ref (struct.md
//     § 15A(7); package24 § 37; P24-41/42/57);
//   - a schema-20 Sec module carries no call-ABI metadata yet: no llvm.*
//     attribute on a function, argument or result (package24 § 49, P24-50).

#include "sec/Analysis/Passes.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/BuiltinOps.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/DenseSet.h"
#include "llvm/Support/MathExtras.h"
#include <limits>

namespace sec {
#define GEN_PASS_DEF_SECVERIFYRESOLVEDLAYOUTS
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

int64_t integer(DictionaryAttr record, StringRef name) {
  return cast<IntegerAttr>(record.get(name)).getInt();
}

LogicalResult verifyArithmetic(ModuleOp module, StringRef key, DictionaryAttr record) {
  auto fail = [&]() { return module.emitError() << "layout " << key << " "; };
  int64_t size = integer(record, "size"), align = integer(record, "align"), stride = integer(record, "stride");
  if (size < 0 || align <= 0 || !llvm::isPowerOf2_64(uint64_t(align)))
    return fail() << "has a negative size or an alignment that is not a positive power of two";
  if (stride != int64_t(llvm::alignTo(uint64_t(size), uint64_t(align))))
    return fail() << "has stride " << stride << ", not AlignUp(size " << size << ", align " << align << ")";
  auto placement = record.getAs<StringAttr>("placement");
  if (placement && placement.getValue() == "overlap") {
    // The members of a C union share the storage (dialect v25 § 11).
    if (auto sizes = record.getAs<ArrayAttr>("field_sizes"))
      for (auto [index, item] : llvm::enumerate(sizes))
        if (int64_t member = cast<IntegerAttr>(item).getInt(); member < 0 || member > size)
          return fail() << "has member " << index << " of " << member << " bytes in a union of " << size;
  } else if (auto offsets = record.getAs<ArrayAttr>("field_offsets")) {
    int64_t previous = 0;
    for (Attribute item : offsets) {
      int64_t offset = cast<IntegerAttr>(item).getInt();
      if (offset < previous || offset > size)
        return fail() << "has field offset " << offset << " out of declaration order or beyond its size " << size;
      previous = offset;
    }
    // Each field ends at or before the next declared field and inside the
    // extent (layout.md §§ 13, 47.3; struct.md § 15A(5)).
    if (auto sizes = record.getAs<ArrayAttr>("field_sizes"))
      for (size_t index = 0; index < offsets.size(); ++index) {
        int64_t end = 0;
        int64_t limit = index + 1 < offsets.size() ? cast<IntegerAttr>(offsets[index + 1]).getInt() : size;
        if (llvm::AddOverflow(cast<IntegerAttr>(offsets[index]).getInt(), cast<IntegerAttr>(sizes[index]).getInt(), end) ||
            cast<IntegerAttr>(sizes[index]).getInt() < 0 || end > limit)
          return fail() << "has field " << index << " overlapping the next field or its extent (ends at " << end
                        << ", limit " << limit << ")";
      }
  }
  if (record.get("element_count")) {
    int64_t count = integer(record, "element_count"), elementStride = integer(record, "element_stride");
    int64_t product = 0;
    if (count < 0 || elementStride < 0 || llvm::MulOverflow(count, elementStride, product) || product != size)
      return fail() << "has size " << size << ", not element_count x element_stride";
  }
  if (auto variants = record.getAs<ArrayAttr>("variants")) {
    llvm::DenseSet<int64_t> indexes, tags;
    for (Attribute item : variants) {
      auto variant = cast<DictionaryAttr>(item);
      if (!indexes.insert(integer(variant, "index")).second || !tags.insert(integer(variant, "tag")).second)
        return fail() << "repeats a variant index or tag";
      int64_t offset = integer(variant, "offset");
      if (offset < 0 || offset > size)
        return fail() << "places a variant payload at " << offset << ", outside its size " << size;
    }
  }
  return success();
}

LogicalResult verifyReference(Operation *operation, sec::LayoutRefAttr ref, DictionaryAttr table) {
  auto record = cast<DictionaryAttr>(table.get(("L" + llvm::Twine(ref.getId())).str()));
  if (cast<StringAttr>(record.get("completeness")).getValue() != "complete")
    return operation->emitOpError() << "materializes layout L" << ref.getId() << ", which is not complete";
  Type type = cast<TypeAttr>(record.get("type")).getValue();
  // A Place or storage identity carries the layout of the type it denotes.
  Type described = operation->getNumResults() ? operation->getResult(0).getType() : Type();
  if (auto place = dyn_cast_or_null<sec::PlaceType>(described))
    described = place.getElementType();
  else if (auto storage = dyn_cast_or_null<sec::StorageType>(described))
    described = storage.getElementType();
  if (!described || described != type)
    return operation->emitOpError() << "carries layout L" << ref.getId() << " of " << type
                                    << ", not of its result type";
  return success();
}

// The one complete non-reference record of each type (references may have
// one record per policy and are not looked up here).
DenseMap<Type, DictionaryAttr> recordsByType(DictionaryAttr table) {
  DenseMap<Type, DictionaryAttr> records;
  DenseSet<Type> ambiguous;
  for (NamedAttribute entry : table) {
    auto record = cast<DictionaryAttr>(entry.getValue());
    if (cast<StringAttr>(record.get("completeness")).getValue() != "complete" || record.get("reference_policy"))
      continue;
    Type type = cast<TypeAttr>(record.get("type")).getValue();
    auto [slot, inserted] = records.try_emplace(type, record);
    if (!inserted && slot->second != record)
      ambiguous.insert(type);
  }
  for (Type type : ambiguous)
    records.erase(type);
  return records;
}

uint64_t lowestSetBit(int64_t value) {
  return value <= 0 ? std::numeric_limits<uint64_t>::max() : uint64_t(value) & (~uint64_t(value) + 1);
}

// The proven alignment and address space of a Place chain, or nullopt when
// a link has no recorded fact (the record verifiers report missing layouts).
struct PlaceFacts {
  uint64_t align;
  StringRef addressSpace;
};

std::optional<PlaceFacts> placeFacts(Value place, const DenseMap<Type, DictionaryAttr> &records) {
  auto recordOf = [&](Type type) { return records.lookup(type); };
  auto elementOf = [](Value value) -> Type {
    auto placeType = dyn_cast<sec::PlaceType>(value.getType());
    return placeType ? placeType.getElementType() : Type();
  };
  Operation *definition = place.getDefiningOp();
  if (!definition)
    return std::nullopt;
  auto rootFacts = [&](StringRef space) -> std::optional<PlaceFacts> {
    DictionaryAttr record = recordOf(elementOf(place));
    if (!record)
      return std::nullopt;
    return PlaceFacts{uint64_t(integer(record, "align")), space};
  };
  if (auto root = dyn_cast<sec::PlaceStorageOp>(definition))
    return rootFacts(root.getAddressSpace());
  if (auto root = dyn_cast<sec::PlaceStaticOp>(definition))
    return rootFacts(root.getAddressSpace());
  if (auto root = dyn_cast<sec::PlaceValueOp>(definition))
    return rootFacts(root.getAddressSpace());
  // A safe reference is aligned for its referent (layout.md § 22(2)).
  if (isa<sec::PlaceDerefOp>(definition))
    return rootFacts("ordinary");
  Value base;
  std::optional<uint64_t> step;
  if (auto field = dyn_cast<sec::PlaceFieldOp>(definition)) {
    base = field.getBase();
    DictionaryAttr record = recordOf(elementOf(base));
    auto structType = dyn_cast_or_null<sec::StructType>(elementOf(base));
    auto offsets = record ? record.getAs<ArrayAttr>("field_offsets") : ArrayAttr();
    if (!structType || !offsets)
      return std::nullopt;
    for (auto [index, attribute] : llvm::enumerate(structType.getFields()))
      if (cast<sec::StructFieldAttr>(attribute).getOrdinal() == field.getField() && index < offsets.size())
        step = lowestSetBit(cast<IntegerAttr>(offsets[index]).getInt());
  } else if (auto element = dyn_cast<sec::PlaceArrayElementOp>(definition)) {
    base = element.getBase();
    DictionaryAttr record = recordOf(elementOf(base));
    if (record && record.get("element_stride"))
      step = lowestSetBit(integer(record, "element_stride"));
  } else if (auto payload = dyn_cast<sec::PlaceUnionPayloadOp>(definition)) {
    base = payload.getBase();
    DictionaryAttr record = recordOf(elementOf(base));
    if (auto variants = record ? record.getAs<ArrayAttr>("variants") : ArrayAttr())
      for (Attribute item : variants) {
        auto variant = cast<DictionaryAttr>(item);
        if (integer(variant, "index") == int64_t(payload.getVariant()))
          step = lowestSetBit(integer(variant, "offset"));
      }
  } else if (auto field = dyn_cast<sec::ReprProjectFieldOp>(definition)) {
    base = field.getBase(), step = lowestSetBit(field.getOffset());
  } else if (auto element = dyn_cast<sec::ReprProjectElementOp>(definition)) {
    base = element.getBase(), step = lowestSetBit(element.getStride());
  } else if (auto variant = dyn_cast<sec::ReprProjectVariantOp>(definition)) {
    base = variant.getBase(), step = lowestSetBit(variant.getOffset());
  }
  if (!base || !step)
    return std::nullopt;
  std::optional<PlaceFacts> facts = placeFacts(base, records);
  if (!facts)
    return std::nullopt;
  facts->align = std::min(facts->align, *step);
  return facts;
}

// A safe reference needs an ordinary-memory Place aligned for its referent.
LogicalResult verifyBorrow(Operation *borrow, Value place, const DenseMap<Type, DictionaryAttr> &records) {
  auto placeType = dyn_cast<sec::PlaceType>(place.getType());
  DictionaryAttr referent = placeType ? records.lookup(placeType.getElementType()) : DictionaryAttr();
  std::optional<PlaceFacts> facts = placeFacts(place, records);
  if (!referent || !facts)
    return success();
  if (facts->addressSpace != "ordinary")
    return borrow->emitOpError() << "borrows a safe reference to a Place in address space \"" << facts->addressSpace
                                 << "\", which has no selected reference representation (layout.md § 23(5))";
  uint64_t required = uint64_t(integer(referent, "align"));
  if (facts->align < required)
    return borrow->emitOpError() << "borrows a safe reference to a Place aligned only to " << facts->align
                                 << ", below the resolved alignment " << required << " of "
                                 << placeType.getElementType() << " (struct.md § 15A(7))";
  return success();
}

// Call-ABI decisions belong to final lowering (package24 § 49): a schema-20
// Sec module names no llvm.* attribute on a function, argument or result.
LogicalResult verifyNoPrematureABI(func::FuncOp function) {
  auto premature = [](DictionaryAttr attributes) -> std::optional<StringRef> {
    if (attributes)
      for (NamedAttribute attribute : attributes)
        if (attribute.getName().getValue().starts_with("llvm."))
          return attribute.getName().getValue();
    return std::nullopt;
  };
  if (auto name = premature(function->getDiscardableAttrDictionary()))
    return function.emitOpError() << "carries call-ABI metadata '" << *name << "' before final lowering";
  for (unsigned index = 0; index < function.getNumArguments(); ++index)
    if (auto name = premature(function.getArgAttrDict(index)))
      return function.emitOpError() << "argument " << index << " carries call-ABI metadata '" << *name
                                    << "' before final lowering";
  for (unsigned index = 0; index < function.getNumResults(); ++index)
    if (auto name = premature(function.getResultAttrDict(index)))
      return function.emitOpError() << "result " << index << " carries call-ABI metadata '" << *name
                                    << "' before final lowering";
  return success();
}

class VerifyResolvedLayoutsPass final
    : public sec::impl::SecVerifyResolvedLayoutsBase<VerifyResolvedLayoutsPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    auto table = module->getAttrOfType<DictionaryAttr>("sec.layouts");
    if (table)
      for (NamedAttribute entry : table) {
        auto record = cast<DictionaryAttr>(entry.getValue());
        if (cast<StringAttr>(record.get("completeness")).getValue() == "complete" &&
            failed(verifyArithmetic(module, entry.getName().getValue(), record)))
          return signalPassFailure();
      }
    DenseMap<Type, DictionaryAttr> records = table ? recordsByType(table) : DenseMap<Type, DictionaryAttr>();
    auto version = module->getAttrOfType<IntegerAttr>("sec.dialect_version");
    bool schema20 = version && version.getInt() >= 20;
    WalkResult result = module.walk([&](Operation *operation) {
      auto ref = operation->getAttrOfType<sec::LayoutRefAttr>("sec.layout");
      if (ref && (!table || failed(verifyReference(operation, ref, table))))
        return WalkResult::interrupt();
      if (auto function = dyn_cast<func::FuncOp>(operation); function && schema20 &&
                                                              failed(verifyNoPrematureABI(function)))
        return WalkResult::interrupt();
      if (auto borrow = dyn_cast<sec::RefBorrowSharedOp>(operation);
          borrow && failed(verifyBorrow(operation, borrow.getPlace(), records)))
        return WalkResult::interrupt();
      if (auto borrow = dyn_cast<sec::RefBorrowMutOp>(operation);
          borrow && failed(verifyBorrow(operation, borrow.getPlace(), records)))
        return WalkResult::interrupt();
      // A slice addresses its elements from the source Place, so the same two
      // conditions hold for it (package26 §§ 15-16, 30).
      if (isa<sec::SliceBorrowSharedOp, sec::SliceBorrowMutOp>(operation) &&
          failed(verifyBorrow(operation, operation->getOperand(0), records)))
        return WalkResult::interrupt();
      return WalkResult::advance();
    });
    if (result.wasInterrupted())
      signalPassFailure();
  }
};
} // namespace

// Register the P24 resolved-layout verifier (§ 40).
std::unique_ptr<Pass> sec::createSecVerifyResolvedLayoutsPass() {
  return std::make_unique<VerifyResolvedLayoutsPass>();
}
