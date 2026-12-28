#ifndef SEC_DIALECT_SEC_INTERFACETABLES_H
#define SEC_DIALECT_SEC_INTERFACETABLES_H

#include "sec/Dialect/Sec/SecOps.h"

namespace sec {
// The sec.interface.definition of a !sec.interface type in the module around
// `from`, or null.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v24.md — § 3.
InterfaceDefinitionOp interfaceDefinitionOf(mlir::Operation *from, mlir::Type interface);
} // namespace sec

#endif
