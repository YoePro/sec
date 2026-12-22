#ifndef SEC_CONVERSION_SECTOLLVM_PHYSICALTYPES_H
#define SEC_CONVERSION_SECTOLLVM_PHYSICALTYPES_H

#include <optional>
#include <utility>
#include "mlir/IR/BuiltinOps.h"

namespace sec {
// The physical LLVM type of a struct or fixed-array value in the module's
// selected placement, or null without a represented layout (TaggedValues.cpp).
mlir::Type rawPointeePhysicalType(mlir::ModuleOp module, mlir::Type pointee);
// The LLVM element position of field `ordinal` of a struct pointee in that
// placement, or -1 when it has none.
int64_t rawPointeeFieldPosition(mlir::ModuleOp module, mlir::Type pointee, unsigned ordinal);
// The tag type and tag value of a union slot in the `empty` initialization
// state (default_values.md § 33): the value just past the last variant, which
// no union value holds and every write of the slot replaces. None for another
// type, or when the tag has no such value left.
std::optional<std::pair<mlir::IntegerType, uint64_t>> emptyUnionState(mlir::Type type);
} // namespace sec

#endif
