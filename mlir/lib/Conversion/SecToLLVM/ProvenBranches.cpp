// Remove only branches whose lowered arithmetic condition folds to a constant.
// Rules: rules/errors/panic.md -- §§2(4),24(4),29(7);
// rules/errors/runtime_checks.md -- Static proof and check elimination.
#include "sec/Conversion/SecToLLVM/Passes.h"
#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/IR/Matchers.h"
#include "mlir/IR/PatternMatch.h"
#include "mlir/Transforms/RegionUtils.h"
#include "llvm/ADT/DenseMap.h"

using namespace mlir;
namespace {
// Reuse standard arithmetic fold hooks on detached clones. This establishes
// constant result bits without moving constants, changing live operations or
// evaluating calls/loads/foreign code. Exhausting the work bound means unknown.
// Rules: rules/errors/runtime_checks.md -- Static proof and check elimination.
Attribute constantBits(Value value, llvm::DenseMap<Value, Attribute> &memo,
                       unsigned &budget, unsigned depth = 0) {
  if (auto found = memo.find(value); found != memo.end())
    return found->second;
  if (budget == 0 || depth >= 128)
    return {};
  --budget;
  Attribute result;
  if (matchPattern(value, m_Constant(&result))) {
    memo[value] = result;
    return result;
  }
  auto output = dyn_cast<OpResult>(value);
  Operation *operation = value.getDefiningOp();
  if (!output || !operation || !isa<arith::ArithDialect>(operation->getDialect()) ||
      operation->getNumRegions() != 0)
    return {};
  SmallVector<Attribute> inputs;
  for (Value input : operation->getOperands()) {
    Attribute bits = constantBits(input, memo, budget, depth + 1);
    if (!bits)
      return {};
    inputs.push_back(bits);
  }
  Operation *copy = operation->cloneWithoutRegions();
  SmallVector<OpFoldResult> results;
  if (succeeded(copy->fold(inputs, results)) &&
      results.size() == operation->getNumResults()) {
    OpFoldResult folded = results[output.getResultNumber()];
    result = dyn_cast<Attribute>(folded);
    if (Value forwarded = dyn_cast<Value>(folded))
      if (forwarded.getDefiningOp() != copy)
        result = constantBits(forwarded, memo, budget, depth + 1);
  }
  copy->destroy();
  memo[value] = result;
  return result;
}

// Only canonical CF edges change; condition producers retain their effects.
// Dead blocks are erased by the shared region utility. No source attribute is
// accepted as evidence, and the preceding native support gate remains intact.
// Rules: rules/errors/panic.md -- §§2(4),24(4);
// rules/memory/unsafe.md -- §§46,49(6).
struct PruneProvenBranchesPass
    : PassWrapper<PruneProvenBranchesPass, OperationPass<ModuleOp>> {
  MLIR_DEFINE_EXPLICIT_INTERNAL_INLINE_TYPE_ID(PruneProvenBranchesPass)
  void runOnOperation() override {
    getOperation().walk([&](func::FuncOp function) {
      if (function.isExternal())
        return;
      llvm::DenseMap<Value, Attribute> memo;
      unsigned budget = 4096;
      IRRewriter rewriter(function.getContext());
      SmallVector<cf::CondBranchOp> branches;
      function.walk([&](cf::CondBranchOp branch) { branches.push_back(branch); });
      bool changed = false;
      for (cf::CondBranchOp branch : branches) {
        auto bit = dyn_cast_or_null<IntegerAttr>(
            constantBits(branch.getCondition(), memo, budget));
        if (!bit || !bit.getType().isInteger(1))
          continue;
        bool takeTrue = !bit.getValue().isZero();
        rewriter.setInsertionPoint(branch);
        cf::BranchOp::create(rewriter, branch.getLoc(),
                             takeTrue ? branch.getTrueDest() : branch.getFalseDest(),
                             takeTrue ? branch.getTrueDestOperands()
                                      : branch.getFalseDestOperands());
        rewriter.eraseOp(branch);
        changed = true;
      }
      if (changed)
        (void)eraseUnreachableBlocks(rewriter, function.getBody());
    });
  }
};

// Erase the blocks no path from the function entry reaches, after the native
// support gate checked them and before the type conversions, which convert
// reachable blocks only.
// Rules: rules/compiler/compiler_pipeline.md -- one compilation track;
// rules/errors/panic.md -- §2(4).
struct EraseUnreachableBlocksPass
    : PassWrapper<EraseUnreachableBlocksPass, OperationPass<ModuleOp>> {
  MLIR_DEFINE_EXPLICIT_INTERNAL_INLINE_TYPE_ID(EraseUnreachableBlocksPass)
  void runOnOperation() override {
    IRRewriter rewriter(&getContext());
    getOperation().walk([&](func::FuncOp function) {
      if (!function.isExternal())
        (void)eraseUnreachableBlocks(rewriter, function.getBody());
    });
  }
};
} // namespace

// Keep this proof-only simplification within the single native pipeline.
// Rules: rules/compiler/compiler_pipeline.md -- one compilation track;
// rules/errors/panic.md -- §24(4).
std::unique_ptr<Pass> sec::createSecPruneProvenBranches() {
  return std::make_unique<PruneProvenBranchesPass>();
}

std::unique_ptr<Pass> sec::createSecEraseUnreachableBlocks() {
  return std::make_unique<EraseUnreachableBlocksPass>();
}
