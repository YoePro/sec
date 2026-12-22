#ifndef SEC_CONVERSION_SECTOLLVM_REFERENCES_H
#define SEC_CONVERSION_SECTOLLVM_REFERENCES_H

#include "mlir/IR/BuiltinOps.h"
#include "mlir/IR/Operation.h"
#include "mlir/IR/Types.h"
#include "mlir/IR/Value.h"

namespace sec {
// Whether a type is a proven reference or borrowed view that
// sec-lower-references gives a physical value: ref/ref mut of anything but a
// whole Arena (sec-lower-strings owns those), a slice or a StringView.
bool isBorrowedViewType(mlir::Type type);
// Whether sec-lower-references lowers this operation: Places rooted in such a
// reference, in an immutable value or in addressed local storage, borrows,
// reborrows, slices and string views (References.cpp; layout.md §§ 20-22).
bool isLoweredReferenceOperation(mlir::Operation *operation);
// Whether a Place is the referent of a reference or an element of a slice
// that carries an owner, which sec-lower-dynamic-arrays addresses.
bool isBorrowedOwnerRoot(mlir::Value place);
// Whether a local slot can hold a value of the type with its recorded layout.
bool isSlottedType(mlir::ModuleOp module, mlir::Type type);
// Whether a Place starts at a root sec-lower-references addresses itself: a
// value or local without an owner, or the referent of a proven reference.
bool isReferencePlace(mlir::Value place);
} // namespace sec

#endif
