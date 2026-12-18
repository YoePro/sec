// The P24 representation-lowering and obligation verifiers
// (sec-mlir-dialect_package24.md §§ 35-38, 42-43; sec_mlir_dialect_v20.md
// §§ 6-7, 9-10). The operation verifiers already match every recorded fact
// against sec.layouts; these passes check the control flow around them.
//
// --sec-verify-representation-lowering:
//   - a runtime-check element projection lies on the true edge of
//     sec.place.array_index_in_bounds on the same base and index (§ 37);
//   - a guarded variant projection lies on the edge that proves its variant:
//     the true edge of sec.union.is_variant, or the matching edge of
//     sec.result.is_err, over the value stored at the same base Place
//     (RepresentationFacts.h testedValueOf, § 38).
// --sec-verify-layout-obligations:
//   - no high-level obligation disappears without a discharge record: a
//     function with a guarded element or variant projection, or with a
//     validating load, carries a sec.repr.discharge of that obligation (§ 42);
//   - a runtime discharge's guard is a test, never a value read straight
//     from a Place.

#include "sec/Analysis/Passes.h"
#include "ReferenceFacts.h"
#include "RepresentationFacts.h"
#include "mlir/IR/BuiltinOps.h"
#include "sec/Dialect/Sec/SecDialect.h"
#include "llvm/ADT/StringSet.h"

namespace sec {
#define GEN_PASS_DEF_SECVERIFYREPRESENTATIONLOWERING
#define GEN_PASS_DEF_SECVERIFYLAYOUTOBLIGATIONS
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

LogicalResult verifyElement(sec::ReprProjectElementOp element, DominanceInfo &dominance) {
  if (element.getBoundsKind() != "runtime-check")
    return success();
  for (Operation *user : element.getBase().getUsers())
    if (auto predicate = dyn_cast<sec::PlaceArrayIndexInBoundsOp>(user);
        predicate && predicate.getIndex() == element.getIndex() &&
        sec::detail::guardedBy(dominance, predicate.getResult(), true, element))
      return success();
  return element.emitOpError("runtime-check element projection requires a dominating true edge of "
                             "sec.place.array_index_in_bounds on the same base and index");
}

LogicalResult verifyVariant(sec::ReprProjectVariantOp project, DominanceInfo &dominance) {
  if (project.getActiveProof() != "guarded")
    return success();
  auto function = project->getParentOfType<func::FuncOp>();
  bool guarded = false;
  function.walk([&](Operation *test) {
    if (auto isVariant = dyn_cast<sec::UnionIsVariantOp>(test)) {
      guarded |= int64_t(isVariant.getVariantAttr().getInt()) == int64_t(project.getVariant()) &&
                 sec::detail::testedValueOf(isVariant.getValue(), project.getBase()) &&
                 sec::detail::guardedBy(dominance, isVariant.getResult(), true, project);
    } else if (auto isErr = dyn_cast<sec::ResultIsErrOp>(test)) {
      guarded |= project.getVariant() <= 1 && sec::detail::testedValueOf(isErr.getValue(), project.getBase()) &&
                 sec::detail::guardedBy(dominance, isErr.getResult(), project.getVariant() == 1, project);
    }
  });
  if (!guarded)
    return project.emitOpError("guarded variant projection requires a dominating edge that proves variant ")
           << project.getVariant() << " of a value read from the same base Place";
  return success();
}

class VerifyRepresentationLoweringPass final
    : public sec::impl::SecVerifyRepresentationLoweringBase<VerifyRepresentationLoweringPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    DominanceInfo dominance(module);
    WalkResult result = module.walk([&](Operation *operation) {
      if (auto element = dyn_cast<sec::ReprProjectElementOp>(operation); element && failed(verifyElement(element, dominance)))
        return WalkResult::interrupt();
      if (auto variant = dyn_cast<sec::ReprProjectVariantOp>(operation); variant && failed(verifyVariant(variant, dominance)))
        return WalkResult::interrupt();
      return WalkResult::advance();
    });
    if (result.wasInterrupted())
      signalPassFailure();
  }
};

// The obligation a repr operation erases, or "" when it erases none.
StringRef erasedObligation(Operation *operation) {
  if (auto element = dyn_cast<sec::ReprProjectElementOp>(operation))
    return element.getBoundsKind() == "runtime-check" ? "bounds" : "";
  if (auto variant = dyn_cast<sec::ReprProjectVariantOp>(operation))
    return variant.getActiveProof() == "guarded" ? "active-variant" : "";
  if (auto load = dyn_cast<sec::ReprLoadValidatedOp>(operation))
    return load.getAdmission() == "trivial" ? "" : "representation-validity";
  return "";
}

LogicalResult verifyObligations(func::FuncOp function) {
  llvm::StringSet<> discharged;
  WalkResult guards = function.walk([&](sec::ReprDischargeOp discharge) {
    discharged.insert(discharge.getObligation());
    for (Value guard : discharge.getGuard())
      if (isa_and_nonnull<sec::PlaceReadOp, sec::ReprLoadValidatedOp>(guard.getDefiningOp())) {
        discharge.emitOpError("a runtime discharge guard must be a test, not a value read from a Place");
        return WalkResult::interrupt();
      }
    return WalkResult::advance();
  });
  if (guards.wasInterrupted())
    return failure();
  WalkResult erased = function.walk([&](Operation *operation) {
    StringRef obligation = erasedObligation(operation);
    if (!obligation.empty() && !discharged.contains(obligation)) {
      operation->emitOpError() << "erases the " << obligation
                               << " obligation without a sec.repr.discharge record in its function";
      return WalkResult::interrupt();
    }
    return WalkResult::advance();
  });
  return failure(erased.wasInterrupted());
}

class VerifyLayoutObligationsPass final
    : public sec::impl::SecVerifyLayoutObligationsBase<VerifyLayoutObligationsPass> {
  void runOnOperation() override {
    for (auto function : getOperation().getOps<func::FuncOp>())
      if (failed(verifyObligations(function)))
        return signalPassFailure();
  }
};
} // namespace

// Register the P24 representation and obligation verifiers (§ 43).
std::unique_ptr<Pass> sec::createSecVerifyRepresentationLoweringPass() {
  return std::make_unique<VerifyRepresentationLoweringPass>();
}
std::unique_ptr<Pass> sec::createSecVerifyLayoutObligationsPass() {
  return std::make_unique<VerifyLayoutObligationsPass>();
}
