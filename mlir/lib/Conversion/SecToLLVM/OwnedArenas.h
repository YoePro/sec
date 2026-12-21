#ifndef SEC_CONVERSION_SECTOLLVM_OWNEDARENAS_H
#define SEC_CONVERSION_SECTOLLVM_OWNEDARENAS_H

#include "mlir/IR/Operation.h"

namespace sec {
// Whether sec-lower-strings lowers this owned-Arena operation natively: the
// hosted owned creation, the empty default (MD-136), HasResetHeadroom, Reset,
// Release and implicit destruction of an Arena value, and the Place
// initialization, move and destruction of an Arena local, and the proven
// address-only borrow and dereference of an Arena reference (P26-07 slice),
// and Arena.New[T] on a fixed owned Arena with the validated reads and
// writes through its dynamic-epoch reference (P26-08/P26-16 slice)
// (Strings.cpp; arena.md §§ 12-13, 20, 35, 43, 46, 51, 68, 131).
bool isLoweredOwnedArenaOperation(mlir::Operation *operation);
// Whether a Place is an ordinary local Arena slot with no projection.
bool isArenaSlotPlace(mlir::Value place);
// Whether a Place is an Arena slot reached whole, directly or through the
// dereference of an address-only Arena reference.
bool isArenaReferentPlace(mlir::Value place);
// Whether a type is `ref Arena` or `ref mut Arena`.
bool isArenaReferenceType(mlir::Type type);
// Whether a type is the dynamic-epoch `ref mut T` of a native Arena.New[T]
// with a scalar or struct referent, the value {address, domain, epoch} of layout.md
// § 22(6) (P26-08/P26-16 slice).
bool isEpochReferenceType(mlir::Type type);
// Whether a type may be a native Arena.New referent or a stored field of one.
bool isEpochReferentElement(mlir::Type element);
// Whether a Place is the referent of such a dynamic-epoch reference.
bool isEpochReferentPlace(mlir::Value place);
} // namespace sec

#endif
