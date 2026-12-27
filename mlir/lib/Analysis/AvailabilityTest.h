#ifndef SEC_ANALYSIS_AVAILABILITYTEST_H
#define SEC_ANALYSIS_AVAILABILITYTEST_H

#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/DenseSet.h"
#include "llvm/ADT/SmallPtrSet.h"
#include <optional>

namespace sec::detail {
// AvailabilityEdge is what one value of a bool says about a tested Place or value.
struct AvailabilityEdge {
  mlir::Value place;
  bool available = false;
};

// availabilityWhen reads what `condition == holds` proves at the end of block:
// the condition is a sec.own.is_available of that block, possibly negated, with
// nothing after it that could end or begin a value.
// Rules: rules/memory/ownership.md sections 21.1, 21.3; semantic_ir.md section 23.
inline AvailabilityEdge availabilityWhen(mlir::Block &block, mlir::Value condition, bool holds) {
  llvm::DenseSet<mlir::Value> seen;
  while (condition && seen.insert(condition).second) {
    if (auto test = condition.getDefiningOp<sec::OwnIsAvailableOp>()) {
      mlir::Value last = test.getOperands().back();
      if (test->getBlock() != &block || last.getType().isInteger(1))
        return {};
      for (mlir::Operation *op = test->getNextNode(); op != block.getTerminator(); op = op->getNextNode())
        if (!op || !mlir::isa<mlir::arith::ConstantOp, mlir::arith::XOrIOp, sec::ConstBoolOp>(op))
          return {};
      return {last, holds};
    }
    auto invert = condition.getDefiningOp<mlir::arith::XOrIOp>();
    if (!invert)
      return {};
    condition = mlir::Value();
    for (unsigned side = 0; side != 2; ++side) {
      mlir::Operation *definer = invert->getOperand(side).getDefiningOp();
      bool one = false;
      if (auto constant = mlir::dyn_cast_or_null<mlir::arith::ConstantOp>(definer)) {
        auto integer = mlir::dyn_cast<mlir::IntegerAttr>(constant.getValue());
        one = integer && integer.getType().isInteger(1) && integer.getValue().isOne();
      } else if (auto constant = mlir::dyn_cast_or_null<sec::ConstBoolOp>(definer)) {
        one = constant.getValue();
      }
      if (one)
        condition = invert->getOperand(1 - side);
    }
    holds = !holds;
  }
  return {};
}

// forwardedTruth is the value a branch is known to forward along one edge: a
// constant, or the condition the branch itself tested.
// Rules: rules/compiler/semantic_ir.md section 23.
inline std::optional<bool> forwardedTruth(mlir::Operation *terminator, unsigned successor, mlir::Value value) {
  if (auto constant = value.getDefiningOp<sec::ConstBoolOp>())
    return constant.getValue();
  if (auto constant = value.getDefiningOp<mlir::arith::ConstantOp>())
    if (auto integer = mlir::dyn_cast<mlir::IntegerAttr>(constant.getValue()); integer && integer.getType().isInteger(1))
      return integer.getValue().isOne();
  if (auto tested = mlir::dyn_cast<mlir::cf::CondBranchOp>(terminator); tested && tested.getCondition() == value)
    return successor == 0;
  return std::nullopt;
}

// availabilityEdge is the proof one successor of a block carries.
inline AvailabilityEdge availabilityEdge(mlir::Block &block, unsigned successor) {
  auto branch = mlir::dyn_cast<mlir::cf::CondBranchOp>(block.getTerminator());
  return branch ? availabilityWhen(block, branch.getCondition(), successor == 0) : AvailabilityEdge{};
}
} // namespace sec::detail

#endif
