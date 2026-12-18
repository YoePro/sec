#ifndef SEC_CONVERSION_SECTOCORE_SCALARCONTAINERS_H
#define SEC_CONVERSION_SECTOCORE_SCALARCONTAINERS_H

namespace mlir {
class TypeConverter;
class MLIRContext;
class ModuleOp;
} // namespace mlir

namespace sec {
// Install P6 scalar resolution through semantic containers without selecting
// their physical representation. P16 section 112 preserves slice authority.
void addScalarContainerConversions(mlir::TypeConverter &converter,
                                   mlir::MLIRContext *context);

// Keep the schema-20 layout table in step with a pass's type conversion:
// each sec.layouts record names the type its values now have, so the
// native representation can be checked against the resolved facts
// (package24 §§ 35(4), 44-45).
void convertLayoutTableTypes(mlir::ModuleOp module,
                             const mlir::TypeConverter &converter);
} // namespace sec

#endif
