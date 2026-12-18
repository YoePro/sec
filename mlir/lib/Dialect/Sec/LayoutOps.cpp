// Schema-20 layout and representation operations (SEC-MLIR-P24). Each
// verifier resolves the complete sec.layouts record named by the operation
// and checks the fact the operation repeats against it, plus the semantic
// type relation of its Place or value operands. Guard dominance, the
// obligation ledger and representation-lowering order are pass-level.
//
// Rules:
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v20.md — §§ 4-9, 11
//   - rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 34-39, 42
#include "sec/Dialect/Sec/SecOps.h"
#include "OperationContracts.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "mlir/IR/BuiltinOps.h"

using namespace mlir;
using namespace sec;
using namespace sec::detail;

namespace {

int64_t recordInteger(DictionaryAttr record, StringRef name) {
  auto value = record.getAs<IntegerAttr>(name);
  return value ? value.getInt() : -1;
}

Type recordType(DictionaryAttr record) {
  return cast<TypeAttr>(record.get("type")).getValue();
}

FailureOr<PlaceType> placeOf(Operation *operation, Type type, StringRef role) {
  auto place = dyn_cast<PlaceType>(type);
  if (!place)
    return operation->emitOpError() << role << " must have !sec.place type";
  return place;
}

// The record describes exactly the type the operation addresses.
LogicalResult requireRecordType(Operation *operation, DictionaryAttr record, Type type) {
  if (recordType(record) != type)
    return operation->emitOpError() << "names a layout of " << recordType(record) << ", not of " << type;
  return success();
}

// A query yields the recorded fact as a Sec uint (dialect v20 § 4).
template <typename OpT>
LogicalResult verifyQuery(OpT op, StringRef fact) {
  auto record = completeLayoutRecord(op, op.getLayout());
  if (failed(record))
    return failure();
  if (!isa<UIntType>(op.getResult().getType()))
    return op.emitOpError("result must be !sec.uint");
  if (op.getValue() != recordInteger(*record, fact))
    return op.emitOpError() << "value " << op.getValue() << " is not the recorded " << fact << " "
                            << recordInteger(*record, fact);
  return success();
}

// The recorded struct field offset of a declaration-order field identity.
FailureOr<int64_t> fieldOffset(Operation *operation, DictionaryAttr record, uint32_t field) {
  auto offsets = record.getAs<ArrayAttr>("field_offsets");
  if (!offsets || field >= offsets.size())
    return operation->emitOpError() << "field " << field << " has no recorded offset";
  return cast<IntegerAttr>(offsets[field]).getInt();
}

} // namespace

LogicalResult LayoutSizeOfOp::verify() { return verifyQuery(*this, "size"); }
LogicalResult LayoutAlignOfOp::verify() { return verifyQuery(*this, "align"); }
LogicalResult LayoutStrideOfOp::verify() { return verifyQuery(*this, "stride"); }

LogicalResult LayoutFieldOffsetOp::verify() {
  auto record = completeLayoutRecord(*this, getLayout());
  if (failed(record))
    return failure();
  if (!isa<UIntType>(getResult().getType()))
    return emitOpError("result must be !sec.uint");
  auto offset = fieldOffset(*this, *record, getField());
  if (failed(offset))
    return failure();
  if (getValue() != *offset)
    return emitOpError() << "value " << getValue() << " is not the recorded offset " << *offset;
  return success();
}

LogicalResult ReprMaterializeOp::verify() {
  auto record = completeLayoutRecord(*this, getLayout());
  if (failed(record) || failed(requireRecordType(*this, *record, getValue().getType())))
    return failure();
  if (getResult().getType() != getValue().getType())
    return emitOpError("materialization keeps the value type");
  return success();
}

LogicalResult ReprProjectFieldOp::verify() {
  auto record = completeLayoutRecord(*this, getLayout());
  auto base = placeOf(*this, getBase().getType(), "base");
  auto place = placeOf(*this, getPlace().getType(), "result");
  if (failed(record) || failed(base) || failed(place) ||
      failed(requireRecordType(*this, *record, base->getElementType())))
    return failure();
  auto structType = dyn_cast<StructType>(base->getElementType());
  if (!structType)
    return emitOpError("base Place must denote a !sec.struct");
  auto field = lookupStructField(structType, getFieldAttr(), *this);
  auto offset = fieldOffset(*this, *record, getField());
  if (failed(field) || failed(offset))
    return failure();
  if (getOffset() != *offset)
    return emitOpError() << "offset " << getOffset() << " is not the recorded offset " << *offset
                         << " of field " << getField();
  if (place->getElementType() != field->getType())
    return emitOpError("result Place must denote the selected field type");
  if (place->getAuthority() != base->getAuthority())
    return emitOpError("a field Place keeps its base authority");
  return success();
}

LogicalResult ReprProjectElementOp::verify() {
  auto record = completeLayoutRecord(*this, getLayout());
  auto base = placeOf(*this, getBase().getType(), "base");
  auto place = placeOf(*this, getPlace().getType(), "result");
  if (failed(record) || failed(base) || failed(place) ||
      failed(requireRecordType(*this, *record, base->getElementType())))
    return failure();
  auto array = dyn_cast<ArrayType>(base->getElementType());
  if (!array)
    return emitOpError("base Place must denote a fixed !sec.array");
  if (recordInteger(*record, "element_count") <= 0)
    return emitOpError("a zero-length array has no element to project");
  if (getStride() != recordInteger(*record, "element_stride"))
    return emitOpError() << "stride " << getStride() << " is not the recorded element stride "
                         << recordInteger(*record, "element_stride");
  if (!isBuiltinIntegerSemanticType(getIndex().getType()))
    return emitOpError("index must have a builtin Sec integer semantic type");
  if (place->getElementType() != array.getElementType())
    return emitOpError("result Place must denote the array element type");
  if (place->getAuthority() != base->getAuthority())
    return emitOpError("an element Place keeps its base authority");
  return verifyArrayBoundsMetadata(*this, getBoundsKind(), getBoundsProof());
}

LogicalResult ReprProjectVariantOp::verify() {
  auto record = completeLayoutRecord(*this, getLayout());
  auto base = placeOf(*this, getBase().getType(), "base");
  auto place = placeOf(*this, getPlace().getType(), "result");
  if (failed(record) || failed(base) || failed(place) ||
      failed(requireRecordType(*this, *record, base->getElementType())))
    return failure();
  if (getActiveProof() != "guarded" && getActiveProof() != "proven")
    return emitOpError("active_proof must be guarded or proven");
  auto variants = record->getAs<ArrayAttr>("variants");
  DictionaryAttr selected;
  for (Attribute item : variants ? variants : ArrayAttr::get(getContext(), {}))
    if (auto variant = cast<DictionaryAttr>(item); variant.getAs<IntegerAttr>("index").getInt() == getVariant())
      selected = variant;
  if (!selected)
    return emitOpError() << "variant " << getVariant() << " is not in the layout";
  if (getTag() != selected.getAs<IntegerAttr>("tag").getInt() ||
      getOffset() != selected.getAs<IntegerAttr>("offset").getInt())
    return emitOpError() << "tag and offset of variant " << getVariant() << " are not the recorded ones";
  if (place->getAuthority() != base->getAuthority())
    return emitOpError("a payload Place keeps its base authority");
  if (auto result = dyn_cast<ResultType>(base->getElementType())) {
    if (getVariant() > 1 || place->getElementType() != (getVariant() == 0 ? result.getSuccessType() : result.getErrorType()))
      return emitOpError("result Place must denote the Result variant payload");
    return success();
  }
  if (!isa<UnionType>(base->getElementType()))
    return emitOpError("base Place must denote a !sec.union or !sec.result");
  return success();
}

LogicalResult ReprLoadValidatedOp::verify() {
  auto record = completeLayoutRecord(*this, getLayout());
  auto place = placeOf(*this, getPlace().getType(), "place");
  if (failed(record) || failed(place) || failed(requireRecordType(*this, *record, place->getElementType())))
    return failure();
  if (getValue().getType() != place->getElementType())
    return emitOpError("loads exactly the Place element type");
  auto admission = record->getAs<StringAttr>("admission");
  if (!admission || admission.getValue() != getAdmission())
    return emitOpError() << "admission \"" << getAdmission() << "\" is not the recorded load admission";
  return success();
}

LogicalResult ReprStoreValidatedOp::verify() {
  auto record = completeLayoutRecord(*this, getLayout());
  auto place = placeOf(*this, getPlace().getType(), "place");
  if (failed(record) || failed(place) || failed(requireRecordType(*this, *record, place->getElementType())))
    return failure();
  if (place->getAuthority().getValue() != "rw")
    return emitOpError("stores only through a read/write Place");
  if (getValue().getType() != place->getElementType())
    return emitOpError("stores exactly the Place element type");
  return success();
}

LogicalResult ReprCheckValidityOp::verify() {
  auto record = completeLayoutRecord(*this, getLayout());
  if (failed(record) || failed(requireRecordType(*this, *record, getValue().getType())))
    return failure();
  auto admission = record->getAs<StringAttr>("admission");
  if (!admission || admission.getValue() == "trivial")
    return emitOpError("a layout whose every bit pattern is valid has no validity test");
  return success();
}

// The three discharge proofs of package24 § 42, with the ledger vocabulary
// of Semantic IR (layout_obligations.go).
LogicalResult ReprDischargeOp::verify() {
  auto module = (*this)->getParentOfType<ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
  if (!version || version.getInt() < 20)
    return emitOpError("requires a schema-20 module");
  if (!isOneOf(getObligation(), {"bounds", "active-variant", "reference-validity", "representation-validity",
                                 "initialization", "cleanup", "address-space-alignment"}))
    return emitOpError() << "unknown obligation \"" << getObligation() << "\"";
  StringRef outcome = getOutcome();
  bool proof = getProof() && !getProof()->empty();
  bool lower = getLowerOp() && !getLowerOp()->empty() && getContract() && !getContract()->empty();
  if (outcome == "statically-discharged") {
    if (!proof || !getGuard().empty() || getLowerOp())
      return emitOpError("a static discharge names its proof and has no guard or lower operation");
  } else if (outcome == "runtime-materialized") {
    if (getGuard().size() != 1 || getLowerOp())
      return emitOpError("a runtime discharge has exactly one guard");
  } else if (outcome == "transferred-to-lower-level") {
    if (!lower || !getGuard().empty())
      return emitOpError("a transferred obligation names its lower operation and contract");
  } else {
    return emitOpError() << "unknown outcome \"" << outcome << "\"";
  }
  return success();
}
