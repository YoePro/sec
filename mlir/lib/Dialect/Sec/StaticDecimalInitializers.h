// Exact decimal static recipes (sec_mlir_dialect.md §44(3)).
#ifndef SEC_STATIC_DECIMAL_INITIALIZERS_H
#define SEC_STATIC_DECIMAL_INITIALIZERS_H
#include "mlir/IR/Attributes.h"
#include "mlir/IR/Types.h"
#include "mlir/Support/LogicalResult.h"
namespace mlir { class Operation; }
namespace sec {
unsigned staticDecimalBits(mlir::Type type);
/// Checks one {decimal = {coefficient, scale}} pair against a signed width.
mlir::LogicalResult verifyStaticDecimalPair(mlir::Operation *op,
                                            mlir::Attribute value,
                                            unsigned width);
mlir::LogicalResult verifyStaticDecimalInitializer(mlir::Operation *op,
                                                  mlir::Type type,
                                                  mlir::Attribute value);
}
#endif
