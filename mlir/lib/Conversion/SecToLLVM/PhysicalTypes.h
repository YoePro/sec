#ifndef SEC_CONVERSION_SECTOLLVM_PHYSICALTYPES_H
#define SEC_CONVERSION_SECTOLLVM_PHYSICALTYPES_H

#include "mlir/IR/BuiltinOps.h"

namespace sec {
// The physical LLVM type of a struct or fixed-array value in the module's
// selected placement, or null without a represented layout (TaggedValues.cpp).
mlir::Type rawPointeePhysicalType(mlir::ModuleOp module, mlir::Type pointee);
// The LLVM element position of field `ordinal` of a struct pointee in that
// placement, or -1 when it has none.
int64_t rawPointeeFieldPosition(mlir::ModuleOp module, mlir::Type pointee, unsigned ordinal);
} // namespace sec

#endif
