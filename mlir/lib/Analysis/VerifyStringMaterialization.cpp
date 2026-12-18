// The P23 string materialization verifier (sec-mlir-dialect_package23.md
// §§ 19, 22, 36; sec_mlir_dialect_v19.md § 14). sec-verify-strings checks
// values, units and provenance; this pass checks the one runtime
// materialization of MD-004:
//   - no hidden allocator: the selected !sec.alloc_context is a function
//     parameter or comes from a sec.alloc_context producer, never from a
//     cast or a foreign dialect;
//   - failure-branch polarity and candidate dominance: a try
//     materialization's string is unwrapped only on the non-error edge of a
//     cf.cond_br over sec.result.is_err of that same Result, and its error
//     only on the error edge.
// The local operation verifier already fixes the segment kinds, the
// formatter parity and the exact StringError result.

#include "sec/Analysis/Passes.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/Dominance.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "sec/Dialect/Sec/SecOps.h"

namespace sec {
#define GEN_PASS_DEF_SECVERIFYSTRINGMATERIALIZATION
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

// The selected context is explicit (package23.md § 19; P19 §§ 52-58).
LogicalResult verifyContext(sec::StringMaterializeOp materialize) {
  Value context = materialize.getContext();
  if (isa<BlockArgument>(context))
    return success();
  Operation *producer = context.getDefiningOp();
  if (isa<sec::AllocContextTargetOp, sec::AllocContextCompilerLocalOp, sec::AllocContextFromArenaOp>(producer))
    return success();
  return materialize.emitOpError("materializes through a hidden allocator: its allocation context is not a parameter or a sec.alloc_context producer");
}

// guardedBy reports whether `use` lies in a block entered only through the
// `wantError` edge of a cf.cond_br on sec.result.is_err(result).
bool guardedBy(Value result, Block *use, bool wantError, DominanceInfo &dominance) {
  for (Operation *user : result.getUsers()) {
    auto test = dyn_cast<sec::ResultIsErrOp>(user);
    if (!test)
      continue;
    for (Operation *branchUser : test.getResult().getUsers()) {
      auto branch = dyn_cast<cf::CondBranchOp>(branchUser);
      if (!branch || branch.getCondition() != test.getResult())
        continue;
      Block *edge = wantError ? branch.getTrueDest() : branch.getFalseDest();
      if (branch.getTrueDest() == branch.getFalseDest() || edge->getSinglePredecessor() != branch->getBlock())
        continue;
      if (dominance.dominates(edge, use))
        return true;
    }
  }
  return false;
}

// § 22: the candidate string exists only on success, the error only on
// failure.
LogicalResult verifyCandidate(sec::StringMaterializeOp materialize, DominanceInfo &dominance) {
  if (materialize.getFailure() != "try")
    return success();
  Value result = materialize.getResult();
  for (Operation *user : result.getUsers()) {
    if (isa<sec::ResultUnwrapOkOp>(user) && !guardedBy(result, user->getBlock(), false, dominance))
      return user->emitOpError("reads the materialized string outside the success edge of its sec.result.is_err test");
    if (isa<sec::ResultUnwrapErrOp>(user) && !guardedBy(result, user->getBlock(), true, dominance))
      return user->emitOpError("reads the materialization error outside the failure edge of its sec.result.is_err test");
  }
  return success();
}

class VerifyStringMaterializationPass final
    : public sec::impl::SecVerifyStringMaterializationBase<VerifyStringMaterializationPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    DominanceInfo dominance(module);
    WalkResult result = module.walk([&](sec::StringMaterializeOp materialize) {
      if (failed(verifyContext(materialize)) || failed(verifyCandidate(materialize, dominance)))
        return WalkResult::interrupt();
      return WalkResult::advance();
    });
    if (result.wasInterrupted())
      signalPassFailure();
  }
};
} // namespace

// Register the P23 materialization verifier (§ 36).
std::unique_ptr<Pass> sec::createSecVerifyStringMaterializationPass() {
  return std::make_unique<VerifyStringMaterializationPass>();
}
