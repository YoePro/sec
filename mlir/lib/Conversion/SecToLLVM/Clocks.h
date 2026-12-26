#ifndef SEC_CONVERSION_CLOCKS_H
#define SEC_CONVERSION_CLOCKS_H
namespace mlir { class Operation; }
namespace sec {
// Whether sec-lower-clock knows the UTC wall clock of the operation's plan.
// Rules: rules/platform/platform_model.md — §§ 14.1, 15.
bool hasLoweredWallClock(mlir::Operation *operation);
}
#endif
