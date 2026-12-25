// Scalar decimal statics on the single native track (layout.md §19).
#ifndef SEC_DECIMAL_STATICS_H
#define SEC_DECIMAL_STATICS_H
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Transforms/DialectConversion.h"
namespace sec {
mlir::LogicalResult prepareDecimalStaticLowering(mlir::ModuleOp module,
    mlir::TypeConverter &converter, mlir::ConversionTarget &target,
    mlir::RewritePatternSet &patterns);
/// A static belongs to one object, except a shared one (dialect v21 § 20):
/// every module that uses it defines it, and the linker keeps one.
inline mlir::LLVM::Linkage staticLinkage(mlir::Operation *global) {
  return global->hasAttr("sec.shared_static") ? mlir::LLVM::Linkage::LinkonceODR
                                              : mlir::LLVM::Linkage::Internal;
}
}
#endif
