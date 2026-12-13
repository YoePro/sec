// The P23 string verification boundary (sec-mlir-dialect_package23.md
// §§ 8, 32, 36): static literal bytes are valid UTF-8, a string value is
// produced only by a Sec or func operation (never fabricated by a cast or a
// foreign dialect), it is consumed only by Sec, func and cf operations before
// sec-lower-strings selects the descriptor, and a byte count never reaches a
// rune position directly (explicit byte/rune unit tags).

#include "sec/Analysis/Passes.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/Support/ConvertUTF.h"

namespace sec {
#define GEN_PASS_DEF_SECVERIFYSTRINGS
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

// Builtin string or a named chain over it (layout.md § 18).
bool isStringValue(Type type) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  return isa<sec::StringType>(type);
}

bool fromStringDialects(Operation *operation) {
  Dialect *dialect = operation->getDialect();
  return dialect && isa<sec::SecDialect, func::FuncDialect>(dialect);
}

LogicalResult verifyLiteral(sec::ConstStringOp literal) {
  StringRef bytes = literal.getValue();
  const auto *begin = reinterpret_cast<const llvm::UTF8 *>(bytes.data());
  if (!llvm::isLegalUTF8String(&begin, begin + bytes.size()))
    return literal.emitOpError("static string literal payload is not valid UTF-8");
  return success();
}

LogicalResult verifyStringValue(Value value) {
  if (Operation *producer = value.getDefiningOp(); producer && !fromStringDialects(producer))
    return producer->emitOpError("fabricates a string value outside the Sec string operations");
  for (OpOperand &use : value.getUses()) {
    Operation *user = use.getOwner();
    Dialect *dialect = user->getDialect();
    if (!dialect || !isa<sec::SecDialect, func::FuncDialect, cf::ControlFlowDialect>(dialect))
      return user->emitOpError("reinterprets a string value outside the Sec string operations");
  }
  return success();
}

// A rune position is never a byte count (package23.md §§ 5, 14).
LogicalResult verifyRuneStart(sec::StringIndexOfOp search) {
  if (search.getStart().getDefiningOp<sec::StringByteLenOp>())
    return search.emitOpError("uses a byte count as its rune start position");
  return success();
}

// A constant-string segment is static literal bytes (package23.md §§ 20-21),
// so its operand is a sec.const.string, never a runtime string value.
LogicalResult verifyMaterializeSegments(sec::StringMaterializeOp materialize) {
  for (auto [kind, segment] : llvm::zip(materialize.getSegmentKinds(), materialize.getSegments()))
    if (cast<StringAttr>(kind).getValue() == "constant-string" && !segment.getDefiningOp<sec::ConstStringOp>())
      return materialize.emitOpError("has a constant-string segment that is not a static literal");
  return success();
}

LogicalResult verifyStrings(ModuleOp module) {
  WalkResult result = module.walk([&](Operation *operation) {
    if (auto literal = dyn_cast<sec::ConstStringOp>(operation); literal && failed(verifyLiteral(literal)))
      return WalkResult::interrupt();
    if (auto search = dyn_cast<sec::StringIndexOfOp>(operation); search && failed(verifyRuneStart(search)))
      return WalkResult::interrupt();
    if (auto materialize = dyn_cast<sec::StringMaterializeOp>(operation);
        materialize && failed(verifyMaterializeSegments(materialize)))
      return WalkResult::interrupt();
    for (Value value : operation->getResults())
      if (isStringValue(value.getType()) && failed(verifyStringValue(value)))
        return WalkResult::interrupt();
    for (Region &region : operation->getRegions())
      for (Block &block : region)
        for (BlockArgument argument : block.getArguments())
          if (isStringValue(argument.getType()) && failed(verifyStringValue(argument)))
            return WalkResult::interrupt();
    return WalkResult::advance();
  });
  return failure(result.wasInterrupted());
}

class VerifyStringsPass final : public sec::impl::SecVerifyStringsBase<VerifyStringsPass> {
  void runOnOperation() override {
    if (failed(verifyStrings(getOperation())))
      signalPassFailure();
  }
};
} // namespace

// Register the P23 string verification boundary (§ 36).
std::unique_ptr<Pass> sec::createSecVerifyStringsPass() {
  return std::make_unique<VerifyStringsPass>();
}
