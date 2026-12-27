#ifndef SEC_CONVERSION_SECTOLLVM_DYNAMICARRAYS_H
#define SEC_CONVERSION_SECTOLLVM_DYNAMICARRAYS_H

#include "mlir/IR/Operation.h"
#include "mlir/IR/Types.h"
#include "mlir/IR/Value.h"
#include "llvm/ADT/StringRef.h"

#include "mlir/IR/BuiltinOps.h"

namespace sec {
// A local, or the slot of an immutable value, that is a new instance at each
// execution and lives until the function returns: a defer registered in a loop
// reads the instance of its own iteration (defer.md § 13).
inline constexpr llvm::StringLiteral kFrameInstanceAttr = "sec.frame_instance";
// Whether sec-lower-dynamic-arrays lowers this operation natively: the
// owning dynamic-array family over an owner in a local slot or an array
// element, growth in an Arena allocation context, element Places and the
// ownership operations whose destruction plan needs no code
// (DynamicArrays.cpp; layout.md §§ 21(3), 21(7)).
bool isLoweredDynamicArrayOperation(mlir::Operation *operation);
// Whether a destruction plan of the module emits no code: trivial values and
// Arena-backed owning arrays, in any aggregate without its own destructor.
bool destructionNeedsNoCode(mlir::Operation *operation, llvm::StringRef plan);
// Whether a Place is an owning array this pass addresses, which a reading
// operation then receives as its loaded descriptor.
bool isOwnedArrayPlace(mlir::Value place);
// Whether a type holds an owning dynamic array in any value position.
bool carriesDynamicArray(mlir::Type type);
// Whether a Place is a slot, element or field this pass addresses, and
// whether it holds a whole aggregate the pass moves: an owning array, or a
// represented aggregate that carries one or an Arena, or any other value
// reached through such an owner.
bool isAddressedPlace(mlir::Value place);
bool isOwnedPlace(mlir::Value place);
// Also a Place inside a tagged value's active payload, which may be read,
// moved out of or destroyed but not written.
bool isTakeablePlace(mlir::Value place);
// Whether the LLVM track represents a value of this type as a payload, field
// or element (SecToLLVM.cpp, the lowering-support gate).
bool isRepresentedPayloadType(mlir::Type type);
// The complete sec.layouts record of a type, or null: the record of its base
// type, which also holds field offsets, otherwise the named type's own
// (sec_mlir_dialect_v20.md §§ 1-2).
mlir::DictionaryAttr layoutRecord(mlir::ModuleOp module, mlir::Type type);
} // namespace sec

#endif
