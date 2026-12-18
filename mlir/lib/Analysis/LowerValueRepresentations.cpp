// The P24 layout resolution and value-representation lowering passes
// (sec-mlir-dialect_package24.md §§ 31, 35-38, 42; sec_mlir_lowering_v20.md
// §§ 2-3, 5-7, 9-10, 13).
//
// --sec-resolve-layouts (stages 1-2): every Sec result without sec.layout
// gets the reference of the complete plan record of the type it denotes —
// the element type of a Place or storage identity, otherwise an aggregate
// result type. One plan has one complete record per semantic type; two
// that disagree are an error (after type resolution, several semantic types
// may share one resolved type and then record the same facts). Types without
// a complete record keep no reference.
//
// --sec-lower-value-representations (stages 4-5, 7-8): the Place operations
// become sec.repr operations that repeat the recorded fact they use:
//   place.field          -> repr.project_field   (recorded field offset)
//   place.array_element  -> repr.project_element (recorded element stride)
//   place.union_payload  -> repr.project_variant (recorded tag and offset)
//   place.read           -> repr.load_validated  (recorded trivial admission)
//   place.write          -> repr.store_validated
// A runtime-checked element or variant projection gets a runtime-materialized
// sec.repr.discharge on the test that guards it; a proven element projection
// gets a statically-discharged one naming its bounds proof. An operation
// whose record, guard or admission does not permit lowering stays high-level
// and carries sec.repr_deferred with the reason; nothing is guessed.

#include "sec/Analysis/Passes.h"
#include "ReferenceFacts.h"
#include "RepresentationFacts.h"
#include "mlir/IR/BuiltinOps.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/DenseMap.h"

namespace sec {
#define GEN_PASS_DEF_SECRESOLVELAYOUTS
#define GEN_PASS_DEF_SECLOWERVALUEREPRESENTATIONS
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

// The complete records of one module plan, indexed by semantic type.
struct LayoutIndex {
  StringAttr plan;
  llvm::DenseMap<Type, std::pair<uint32_t, DictionaryAttr>> complete;

  // Index a schema-20 module; false (with a diagnostic) when one type has
  // two complete records. A module without a plan yields an empty index.
  bool build(ModuleOp module) {
    auto version = module->getAttrOfType<IntegerAttr>("sec.dialect_version");
    auto table = module->getAttrOfType<DictionaryAttr>("sec.layouts");
    plan = module->getAttrOfType<StringAttr>("sec.layout_plan_id");
    if (!version || version.getInt() < 20 || !table || !plan)
      return true;
    for (NamedAttribute entry : table) {
      auto record = cast<DictionaryAttr>(entry.getValue());
      if (cast<StringAttr>(record.get("completeness")).getValue() != "complete")
        continue;
      uint32_t id = 0;
      (void)entry.getName().getValue().drop_front().getAsInteger(10, id);
      Type type = cast<TypeAttr>(record.get("type")).getValue();
      auto [slot, inserted] = complete.try_emplace(type, id, record);
      // After a lowering pass has resolved semantic types (int and int64 both
      // become si64), records of one resolved type must agree on every fact.
      if (!inserted && slot->second.second != record) {
        module.emitError() << "sec.layouts has two complete records, L" << slot->second.first << " and L" << id
                           << ", for " << type;
        return false;
      }
    }
    return true;
  }

  // The record and reference of a type, or none.
  std::pair<sec::LayoutRefAttr, DictionaryAttr> lookup(Type type) const {
    auto found = complete.find(type);
    if (found == complete.end())
      return {};
    return {sec::LayoutRefAttr::get(type.getContext(), found->second.first, plan), found->second.second};
  }
};

// The semantic type a result denotes: a Place or storage identity denotes
// its element type.
Type denotedType(Type type) {
  if (auto place = dyn_cast<sec::PlaceType>(type))
    return place.getElementType();
  if (auto storage = dyn_cast<sec::StorageType>(type))
    return storage.getElementType();
  return type;
}

class ResolveLayoutsPass final : public sec::impl::SecResolveLayoutsBase<ResolveLayoutsPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    LayoutIndex index;
    if (!index.build(module))
      return signalPassFailure();
    if (index.complete.empty())
      return;
    module.walk([&](Operation *operation) {
      if (operation->getNumResults() == 0 || operation->hasAttr("sec.layout") ||
          !isa_and_nonnull<sec::SecDialect>(operation->getDialect()))
        return;
      Type result = operation->getResult(0).getType();
      Type denoted = denotedType(result);
      auto [ref, record] = index.lookup(denoted);
      if (!ref)
        return;
      if (denoted == result && cast<StringAttr>(record.get("kind")).getValue() == "scalar")
        return;
      operation->setAttr("sec.layout", ref);
    });
  }
};

int64_t recordInteger(DictionaryAttr record, StringRef name) {
  auto value = record.getAs<IntegerAttr>(name);
  return value ? value.getInt() : -1;
}

// The dominating test that proves an element in bounds: the true edge of
// sec.place.array_index_in_bounds on the same base and index.
Value boundsGuard(sec::PlaceArrayElementOp element, DominanceInfo &dominance) {
  for (Operation *user : element.getBase().getUsers())
    if (auto predicate = dyn_cast<sec::PlaceArrayIndexInBoundsOp>(user);
        predicate && predicate.getIndex() == element.getIndex() &&
        sec::detail::guardedBy(dominance, predicate.getResult(), true, element))
      return predicate.getResult();
  return {};
}

// The dominating test that proves the active variant of the value stored at
// the same base Place (the representation verifier's rule, which is
// narrower than the P15 canonical-chain rule: other guards are deferred).
Value variantGuard(sec::PlaceUnionPayloadOp payload, DominanceInfo &dominance) {
  int64_t variant = payload.getVariantAttr().getInt();
  Value guard;
  payload->getParentOfType<func::FuncOp>().walk([&](Operation *test) {
    if (guard)
      return;
    if (auto isVariant = dyn_cast<sec::UnionIsVariantOp>(test)) {
      if (isVariant.getVariantAttr().getInt() == variant && sec::detail::testedValueOf(isVariant.getValue(), payload.getBase()) &&
          sec::detail::guardedBy(dominance, isVariant.getResult(), true, payload))
        guard = isVariant.getResult();
    } else if (auto isErr = dyn_cast<sec::ResultIsErrOp>(test)) {
      if ((variant == 0 || variant == 1) && sec::detail::testedValueOf(isErr.getValue(), payload.getBase()) &&
          sec::detail::guardedBy(dominance, isErr.getResult(), variant == 1, payload))
        guard = isErr.getResult();
    }
  });
  return guard;
}

class LowerValueRepresentationsPass final
    : public sec::impl::SecLowerValueRepresentationsBase<LowerValueRepresentationsPass> {
  LayoutIndex index;

  void defer(Operation *operation, StringRef reason) {
    operation->setAttr("sec.repr_deferred", StringAttr::get(operation->getContext(), reason));
  }

  // Replace `from` by `to`, keeping its discardable metadata (sec.layout,
  // locations of the source construct) on the representation operation.
  void replace(Operation *from, Operation *to) {
    for (NamedAttribute attribute : from->getDiscardableAttrs())
      if (attribute.getName() != "sec.repr_deferred")
        to->setAttr(attribute.getName(), attribute.getValue());
    from->replaceAllUsesWith(to);
    from->erase();
  }

  void discharge(OpBuilder &builder, Location location, StringRef obligation, StringRef outcome, StringAttr proof,
                 ValueRange guard) {
    builder.create<sec::ReprDischargeOp>(location, builder.getStringAttr(obligation), builder.getStringAttr(outcome),
                                         proof, StringAttr{}, StringAttr{}, guard);
  }

  void lowerField(sec::PlaceFieldOp field) {
    auto [ref, record] = index.lookup(denotedType(field.getBase().getType()));
    auto offsets = record ? record.getAs<ArrayAttr>("field_offsets") : ArrayAttr{};
    if (!offsets || field.getField() >= offsets.size())
      return defer(field, "no-layout");
    OpBuilder builder(field);
    auto lowered = builder.create<sec::ReprProjectFieldOp>(
        field.getLoc(), field.getPlace().getType(), ref, field.getFieldAttr(),
        builder.getI64IntegerAttr(cast<IntegerAttr>(offsets[field.getField()]).getInt()), field.getBase());
    replace(field, lowered);
  }

  void lowerElement(sec::PlaceArrayElementOp element, DominanceInfo &dominance) {
    auto [ref, record] = index.lookup(denotedType(element.getBase().getType()));
    if (!ref || !record.get("element_count"))
      return defer(element, "no-layout");
    if (recordInteger(record, "element_count") <= 0)
      return defer(element, "zero-length-array");
    bool runtime = element.getBoundsKind() == "runtime-check";
    Value guard = runtime ? boundsGuard(element, dominance) : Value();
    if (runtime && !guard)
      return defer(element, "no-dominating-guard");
    OpBuilder builder(element);
    auto lowered = builder.create<sec::ReprProjectElementOp>(
        element.getLoc(), element.getPlace().getType(), ref,
        builder.getI64IntegerAttr(recordInteger(record, "element_stride")), element.getBoundsKindAttr(),
        element.getBoundsProofAttr(), element.getBase(), element.getIndex());
    if (runtime)
      discharge(builder, element.getLoc(), "bounds", "runtime-materialized", {}, guard);
    else
      discharge(builder, element.getLoc(), "bounds", "statically-discharged", element.getBoundsProofAttr(), {});
    replace(element, lowered);
  }

  void lowerPayload(sec::PlaceUnionPayloadOp payload, DominanceInfo &dominance) {
    auto [ref, record] = index.lookup(denotedType(payload.getBase().getType()));
    DictionaryAttr selected;
    if (auto variants = record ? record.getAs<ArrayAttr>("variants") : ArrayAttr{})
      for (Attribute item : variants)
        if (auto variant = cast<DictionaryAttr>(item); recordInteger(variant, "index") == payload.getVariantAttr().getInt())
          selected = variant;
    if (!selected)
      return defer(payload, "no-layout");
    Value guard = variantGuard(payload, dominance);
    if (!guard)
      return defer(payload, "no-dominating-guard");
    OpBuilder builder(payload);
    auto lowered = builder.create<sec::ReprProjectVariantOp>(
        payload.getLoc(), payload.getPlace().getType(), ref, payload.getVariantAttr(),
        builder.getI64IntegerAttr(recordInteger(selected, "tag")),
        builder.getI64IntegerAttr(recordInteger(selected, "offset")), builder.getStringAttr("guarded"),
        payload.getBase());
    discharge(builder, payload.getLoc(), "active-variant", "runtime-materialized", {}, guard);
    replace(payload, lowered);
  }

  // Only a load whose every bit pattern is valid lowers here; a validating
  // admission needs its validity materialization first (P24-44 onward).
  void lowerRead(sec::PlaceReadOp read) {
    auto [ref, record] = index.lookup(denotedType(read.getPlace().getType()));
    if (!ref)
      return defer(read, "no-layout");
    auto admission = record.getAs<StringAttr>("admission");
    if (!admission || admission.getValue() != "trivial")
      return defer(read, "validating-load");
    OpBuilder builder(read);
    auto lowered = builder.create<sec::ReprLoadValidatedOp>(read.getLoc(), read.getResult().getType(), ref,
                                                            admission, read.getPlace());
    replace(read, lowered);
  }

  void lowerWrite(sec::PlaceWriteOp write) {
    auto [ref, record] = index.lookup(denotedType(write.getPlace().getType()));
    if (!ref)
      return defer(write, "no-layout");
    OpBuilder builder(write);
    auto lowered = builder.create<sec::ReprStoreValidatedOp>(write.getLoc(), ref, write.getPlace(), write.getValue());
    replace(write, lowered);
  }

  void runOnOperation() override {
    ModuleOp module = getOperation();
    auto version = module->getAttrOfType<IntegerAttr>("sec.dialect_version");
    if (!version || version.getInt() < 20)
      return;
    index = LayoutIndex();
    if (!index.build(module))
      return signalPassFailure();
    // Projections first, in program order, so a base is lowered before the
    // projections and reads that use it; reads and writes last, so the
    // variant guards still find the read they test.
    SmallVector<Operation *> projections, accesses;
    module.walk([&](Operation *operation) {
      if (isa<sec::PlaceFieldOp, sec::PlaceArrayElementOp, sec::PlaceUnionPayloadOp>(operation))
        projections.push_back(operation);
      else if (isa<sec::PlaceReadOp, sec::PlaceWriteOp>(operation))
        accesses.push_back(operation);
    });
    DominanceInfo dominance(module);
    for (Operation *operation : projections) {
      if (auto field = dyn_cast<sec::PlaceFieldOp>(operation))
        lowerField(field);
      else if (auto element = dyn_cast<sec::PlaceArrayElementOp>(operation))
        lowerElement(element, dominance);
      else
        lowerPayload(cast<sec::PlaceUnionPayloadOp>(operation), dominance);
    }
    for (Operation *operation : accesses) {
      if (auto read = dyn_cast<sec::PlaceReadOp>(operation))
        lowerRead(read);
      else
        lowerWrite(cast<sec::PlaceWriteOp>(operation));
    }
  }
};
} // namespace

// Register the P24 layout resolution pass (§ 35(1)-(2)).
std::unique_ptr<Pass> sec::createSecResolveLayoutsPass() {
  return std::make_unique<ResolveLayoutsPass>();
}
// Register the P24 value-representation lowering pass (§ 35(4)-(8)).
std::unique_ptr<Pass> sec::createSecLowerValueRepresentationsPass() {
  return std::make_unique<LowerValueRepresentationsPass>();
}
