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
/// The {i64 or i128 coefficient, i32 scale} struct of a decimal value.
inline bool isDecimalCarrier(mlir::LLVM::LLVMStructType type) {
  return type && !type.isIdentified() && type.getBody().size() == 2 &&
         (type.getBody()[0].isInteger(64) || type.getBody()[0].isInteger(128)) &&
         type.getBody()[1].isInteger(32);
}
/// The {ptr axes, i64 byte_len, i64 axis_count} struct of a UnitDimension
/// (layout.md § 20(10)).
inline bool isDimensionValue(mlir::LLVM::LLVMStructType type) {
  return type && !type.isIdentified() && type.getBody().size() == 3 &&
         mlir::isa<mlir::LLVM::LLVMPointerType>(type.getBody()[0]) &&
         type.getBody()[1].isInteger(64) && type.getBody()[2].isInteger(64);
}
mlir::Value buildDecimalConstant(mlir::OpBuilder &builder, mlir::Location location,
                                 mlir::Type carrier, mlir::Attribute tree);
/// A static belongs to one object, except a shared one (dialect v21 § 20):
/// every module that uses it defines it, and the linker keeps one.
inline mlir::LLVM::Linkage staticLinkage(mlir::Operation *global) {
  return global->hasAttr("sec.shared_static") ? mlir::LLVM::Linkage::LinkonceODR
                                              : mlir::LLVM::Linkage::Internal;
}
}
#endif
