// Canonical struct value operation contracts and the P16 mutable-slice boundary.
// Rules: rules/mlir/packages/sec-mlir-dialect_package13.md — §§33–39;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §114.
#include "sec/Dialect/Sec/SecOps.h"
#include "OperationContracts.h"
#include "mlir/IR/BuiltinOps.h"

using namespace mlir;
using namespace sec;
using namespace sec::detail;

// Verify declaration-order construction without exclusive-holder duplication.
// Rules: rules/mlir/packages/sec-mlir-dialect_package13.md — §§33–39;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §114.
LogicalResult StructConstructOp::verify() {
  auto type = requireStructType(getResult().getType(), *this);
  if (failed(type))
    return failure();
  if (getFields().size() != type->getFields().size() ||
      getFieldOrigins().size() != getFields().size() ||
      getFieldActions().size() != getFields().size())
    return emitOpError("field operands, origins, and actions must match the stored-field count");
  // Moving fields arrives with schema 13 (dialect v13 section 28); earlier
  // schemas keep the P13 actions. There are no semantic copies (v11.41.8).
  auto module = getOperation()->getParentOfType<mlir::ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
  bool owning = version && version.getInt() >= 13;
  if (!owning && containsOwnedMutableSlice(getResult().getType()))
    return emitOpError("mutable slice aggregate construction requires move-aware lowering (P17)");
  if (failed(verifyStringArrayValues(
          *this, getFieldOrigins(), {"explicit", "spread", "default"},
          "field origins")) ||
      failed(owning ? verifyStringArrayValues(*this, getFieldActions(),
                                              {"construct-direct", "copy-trivial", "move"},
                                              "field actions")
                    : verifyStringArrayValues(*this, getFieldActions(), {"construct-direct", "copy-trivial"},
                                              "field actions")))
    return failure();
  for (auto [index, attribute] : llvm::enumerate(type->getFields())) {
    auto field = cast<StructFieldAttr>(attribute);
    if (cast<StringAttr>(getFieldActions()[index]).getValue() == "copy-trivial" &&
        containsOwnedMutableSlice(field.getType()))
      return emitOpError("cannot copy a mutable slice into a struct field; it only moves");
    if (cast<StringAttr>(getFieldActions()[index]).getValue() == "copy-trivial" &&
        (failed(verifyHardwareInstanceCopy(*this, field.getType())) ||
         failed(verifyExclusiveReferenceCopy(*this, field.getType()))))
      return failure();
    if (getFields()[index].getType() != field.getType())
      return emitOpError("field operands must use declaration order and exact types");
  }
  return success();
}

// Verify exact shared/trivial field copies in a struct spread.
// Rules: rules/mlir/packages/sec-mlir-dialect_package13.md — §§33–39;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §114.
LogicalResult StructSpreadFieldsOp::verify() {
  if (failed(verifyHardwareInstanceCopy(*this, getSource().getType())))
    return failure();
  if (containsOwnedMutableSlice(getSource().getType()))
    return emitOpError("cannot copy a mutable slice through struct spread");
  if (failed(verifyExclusiveReferenceCopy(*this, getSource().getType())))
    return failure();
  auto type = requireStructType(getSource().getType(), *this);
  if (failed(type))
    return failure();
  if (getFields().size() != type->getFields().size() ||
      getActions().size() != getFields().size())
    return emitOpError("results and actions must match the stored-field count");
  if (failed(verifyStringArrayValues(*this, getActions(), {"copy-trivial"},
                                     "spread actions")))
    return failure();
  for (auto [index, attribute] : llvm::enumerate(type->getFields())) {
    auto field = cast<StructFieldAttr>(attribute);
    if (getFields()[index].getType() != field.getType())
      return emitOpError("results must use declaration-order field types");
  }
  return success();
}

// Verify field extraction copies only copyable holders.
// Rules: rules/mlir/packages/sec-mlir-dialect_package13.md — §§33–39;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §114.
LogicalResult StructExtractOp::verify() {
  if (failed(verifyHardwareInstanceCopy(*this, getResult().getType())))
    return failure();
  if (containsOwnedMutableSlice(getResult().getType()))
    return emitOpError("cannot copy a mutable slice through struct extract");
  if (failed(verifyExclusiveReferenceCopy(*this, getResult().getType())))
    return failure();
  auto type = requireStructType(getSource().getType(), *this);
  if (failed(type))
    return failure();
  auto field = lookupStructField(*type, getFieldAttr(), *this);
  if (failed(field))
    return failure();
  // A field that owns something is only observed: compared, never taken.
  if (getAction() != "copy-trivial" && getAction() != "observe")
    return emitOpError("schema 9 struct extract action must be copy-trivial or observe");
  if (getResult().getType() != field->getType())
    return emitOpError("result type must exactly match the selected field type");
  return success();
}

// Verify trivial replacement preserves exact field and aggregate identities.
// Rules: rules/mlir/packages/sec-mlir-dialect_package13.md — §§33–39;
// rules/mlir/packages/sec-mlir-dialect_package16.md — §114.
LogicalResult StructReplaceFieldOp::verify() {
  if (failed(verifyHardwareInstanceCopy(*this, getSource().getType())))
    return failure();
  if (containsOwnedMutableSlice(getSource().getType()))
    return emitOpError("cannot copy a mutable slice through struct replacement");
  if (failed(verifyExclusiveReferenceCopy(*this, getSource().getType())))
    return failure();
  auto type = requireStructType(getSource().getType(), *this);
  if (failed(type))
    return failure();
  auto field = lookupStructField(*type, getFieldAttr(), *this);
  if (failed(field))
    return failure();
  if (getResult().getType() != getSource().getType())
    return emitOpError("source and result struct types must match exactly");
  if (getReplacement().getType() != field->getType())
    return emitOpError("replacement type must exactly match the selected field type");
  return success();
}

// Verify a C union built from exactly one member of a type the module places
// with overlapping members.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 11.
LogicalResult ForeignUnionConstructOp::verify() {
  auto module = getOperation()->getParentOfType<mlir::ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
  if (!version || version.getInt() < 25)
    return emitOpError("requires schema 25");
  auto type = requireStructType(getResult().getType(), *this);
  if (failed(type))
    return failure();
  auto field = lookupStructField(*type, getFieldAttr(), *this);
  if (failed(field))
    return failure();
  if (getMember().getType() != field->getType())
    return emitOpError("member type must exactly match the selected member of the union");
  return success();
}
