#ifndef SEC_DIALECT_SEC_SECTYPES_H
#define SEC_DIALECT_SEC_SECTYPES_H

#include "mlir/IR/BuiltinAttributes.h"
#include "mlir/IR/BuiltinTypes.h"
#include "sec/Dialect/Sec/SecAttributes.h"

#define GET_TYPEDEF_CLASSES
#include "sec/Dialect/Sec/SecTypes.h.inc"

namespace sec {

/// C's `long double` where no Sec float has its format: x87's 80 bits or IEEE
/// binary128 (sec_mlir_dialect_v25.md § 17).
inline bool isWideFloat(mlir::Type type) {
  return mlir::isa<mlir::Float80Type, mlir::Float128Type>(type);
}

/// A resolved binary floating scalar: f32, f64 or a wide float.
inline bool isBinaryFloat(mlir::Type type) {
  return mlir::isa<mlir::Float32Type, mlir::Float64Type>(type) || isWideFloat(type);
}

} // namespace sec

#endif // SEC_DIALECT_SEC_SECTYPES_H
