#ifndef SEC_CONVERSION_SECTOLLVM_DESTRUCTION_H
#define SEC_CONVERSION_SECTOLLVM_DESTRUCTION_H

#include "mlir/IR/Operation.h"

namespace sec {
// Whether sec-lower-destruction expands this operation: a destruction,
// discard, replacement or Clear whose plan reaches an Arena or a custom free
// through structs, fixed arrays, active variants or owning dynamic arrays
// (Destruction.cpp; destruction.md §§ 7, 15-17).
bool isExpandedDestruction(mlir::Operation *operation);
} // namespace sec

#endif
