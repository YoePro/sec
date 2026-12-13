// Scalar decimal statics on the single native track (layout.md §19).
#ifndef SEC_DECIMAL_STATICS_H
#define SEC_DECIMAL_STATICS_H
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Transforms/DialectConversion.h"
namespace sec {
mlir::LogicalResult prepareDecimalStaticLowering(mlir::ModuleOp module,
    mlir::TypeConverter &converter, mlir::ConversionTarget &target,
    mlir::RewritePatternSet &patterns);
}
#endif
