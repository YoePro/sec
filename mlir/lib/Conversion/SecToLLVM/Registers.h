#ifndef SEC_CONVERSION_SECTOLLVM_REGISTERS_H
#define SEC_CONVERSION_SECTOLLVM_REGISTERS_H
#include "mlir/IR/BuiltinOps.h"

namespace sec {
// Whether sec-lower-registers gives every register of the module its stored
// bytes; the support gate rejects the registers of any other module.
// Rules: rules/memory/layout.md — § 17(6)–(8).
bool hasRegisterStorage(mlir::ModuleOp module);
} // namespace sec
#endif
