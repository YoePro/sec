#include "sec/Analysis/Passes.h"

#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/Dominance.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/STLExtras.h"
#include "llvm/ADT/SmallVector.h"

#include <map>
#include <optional>
#include <set>

namespace sec {
#define GEN_PASS_DEF_SECVERIFYCHECKEDINTEGERGUARDS
#define GEN_PASS_DEF_SECVERIFYRESULTGUARDS
#define GEN_PASS_DEF_SECVERIFYTRYHANDLERS
#define GEN_PASS_DEF_SECVERIFYUNIONGUARDS
#define GEN_PASS_DEF_SECVERIFYMATCHCFG
#define GEN_PASS_DEF_SECVERIFYARRAYINDEXGUARDS
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;

LogicalResult sec::verifyCheckedIntegerGuards(func::FuncOp function) {
  int64_t schema = 0;
  if (auto module = function->getParentOfType<ModuleOp>())
    if (auto version = module->getAttrOfType<IntegerAttr>("sec.dialect_version"))
      schema = version.getInt();
  WalkResult result = function.walk([&](Operation *operation) {
      Value checkedResult;
      Value failedValue;
      Value reasonValue;
      StringRef expectedCategory;
      StringRef expectedOperator;

      if (auto neg = dyn_cast<sec::IntNegCheckedOp>(operation)) {
    if (operation->getNumResults() < 2)
      return WalkResult::interrupt();
        checkedResult = operation->getResult(0);
        failedValue = operation->getResult(1);
        expectedCategory = "overflow";
        expectedOperator = "-";
      } else if (auto binary = dyn_cast<sec::IntBinaryCheckedOp>(operation)) {
        checkedResult = operation->getResult(0);
        failedValue = operation->getResult(1);
        StringRef kind = binary.getKind();
        expectedCategory = kind == "divide"     ? "division"
                           : kind == "remainder" ? "remainder"
                                                  : "overflow";
        expectedOperator = kind == "add"        ? "+"
                           : kind == "subtract" ? "-"
                           : kind == "multiply" ? "*"
                           : kind == "divide"   ? "/"
                                                  : "%";
      } else if (auto decimal = dyn_cast<sec::DecimalBinaryCheckedOp>(operation)) {
        // P21: checked decimal operators share the integer failure CFG.
        checkedResult = operation->getResult(0);
        failedValue = operation->getResult(1);
        StringRef kind = decimal.getKind();
        expectedCategory = kind == "div"   ? "division"
                           : kind == "rem" ? "remainder"
                                           : "overflow";
        expectedOperator = kind == "add"   ? "+"
                           : kind == "sub" ? "-"
                           : kind == "mul" ? "*"
                           : kind == "div" ? "/"
                                           : "%";
      } else if (isa<sec::DecimalUnaryOp>(operation)) {
        checkedResult = operation->getResult(0);
        failedValue = operation->getResult(1);
        expectedCategory = "overflow";
        expectedOperator = "-";
      } else if (auto shift = dyn_cast<sec::IntShiftCheckedOp>(operation)) {
        checkedResult = operation->getResult(0);
        failedValue = operation->getResult(1);
        expectedCategory = "shift";
        expectedOperator = shift.getKind().starts_with("left_") ? "<<" : ">>";
      } else {
        return WalkResult::advance();
      }
    if (schema >= 5) {
    if (operation->getNumResults() != 3 ||
      !isa<sec::ArithmeticFailureReasonType>(operation->getResult(2).getType()))
      return operation->emitOpError(
         "schema 5 checked operation requires typed reason result"),
       WalkResult::interrupt();
    reasonValue = operation->getResult(2);
    } else if (operation->getNumResults() != 2) {
    return operation->emitOpError("schema 4 checked operation requires two results"),
         WalkResult::interrupt();
    }

      auto branch = dyn_cast_or_null<cf::CondBranchOp>(operation->getNextNode());
      if (!branch || branch.getCondition() != failedValue)
        return operation->emitOpError(
                   "must be immediately followed by cf.cond_br on failed result"),
               WalkResult::interrupt();
      if (!failedValue.hasOneUse())
        return operation->emitOpError("failed result must have exactly one use"),
               WalkResult::interrupt();
      Block *failureBlock = branch.getTrueDest();
      unsigned expectedArguments = schema >= 5 ? 1 : 0;
      if (failureBlock == branch.getFalseDest() ||
          failureBlock->getNumArguments() != expectedArguments)
        return operation->emitOpError(
                   "true successor must be a dedicated arithmetic failure block"),
               WalkResult::interrupt();
    if (schema >= 5) {
    if (branch.getTrueDestOperands().size() != 1 ||
      branch.getTrueDestOperands().front() != reasonValue ||
      failureBlock->getArgument(0).getType() != reasonValue.getType())
      return operation->emitOpError(
         "true successor must receive the checked reason"),
       WalkResult::interrupt();
    }
      if (llvm::any_of(checkedResult.getUses(), [&](OpOperand &use) {
            return use.getOwner()->getBlock() == failureBlock;
          }))
        return operation->emitOpError(
                   "checked result must not be used in failure block"),
               WalkResult::interrupt();
    if (auto failure = dyn_cast<sec::FailArithmeticOp>(failureBlock->getTerminator())) {
    if (!llvm::hasSingleElement(*failureBlock))
      return operation->emitOpError(
         "ordinary failure successor must contain only sec.fail.arithmetic"),
       WalkResult::interrupt();
    if (schema >= 5) {
      if (failure->getNumOperands() != 1 ||
        failure->getOperand(0) != failureBlock->getArgument(0))
      return operation->emitOpError("sec.fail.arithmetic must consume block reason"),
           WalkResult::interrupt();
    } else {
      auto category = failure->getAttrOfType<StringAttr>("category");
      if (!category || category.getValue() != expectedCategory)
      return operation->emitOpError(
             "failure category does not match checked operation"),
           WalkResult::interrupt();
    }
    auto sourceOperator = failure->getAttrOfType<StringAttr>("sec.operator");
    if (!sourceOperator || sourceOperator.getValue() != expectedOperator)
      return operation->emitOpError(
         "sec.operator does not match checked operation"),
       WalkResult::interrupt();
    } else if (schema >= 6 &&
               isa<sec::ArithmeticErrorFromReasonOp>(failureBlock->front()) &&
               (isa<cf::BranchOp>(failureBlock->getTerminator()) ||
                isa<cf::CondBranchOp>(failureBlock->getTerminator()) ||
                isa<func::ReturnOp>(failureBlock->getTerminator()) ||
                // A handler may diverge: `Err(_) => { panic "..." }`.
                isa<sec::FailPanicOp>(failureBlock->getTerminator()))) {
      auto mapping = cast<sec::ArithmeticErrorFromReasonOp>(&failureBlock->front());
      if (mapping.getReason() != failureBlock->getArgument(0))
        return operation->emitOpError(
                   "local handler failure mapping must consume block reason"),
               WalkResult::interrupt();
    } else if (schema >= 5) {
    auto returnOp = dyn_cast<func::ReturnOp>(failureBlock->getTerminator());
    if (!returnOp || returnOp.getNumOperands() != 1 ||
      failureBlock->getOperations().size() != 3)
      return operation->emitOpError(
         "fallible failure successor must map reason, construct Result.err, and return"),
       WalkResult::interrupt();
    auto mapping = dyn_cast<sec::ArithmeticErrorFromReasonOp>(&failureBlock->front());
    auto resultErr = dyn_cast<sec::ResultErrOp>(mapping ? mapping->getNextNode() : nullptr);
    if (!mapping || !resultErr || mapping.getReason() != failureBlock->getArgument(0) ||
      resultErr->getNumOperands() != 1 || resultErr->getOperand(0) != mapping.getResult() ||
      returnOp.getOperand(0) != resultErr.getResult())
      return operation->emitOpError("invalid fallible arithmetic failure flow"),
       WalkResult::interrupt();
    } else {
    return operation->emitOpError("true successor must end in sec.fail.arithmetic"),
         WalkResult::interrupt();
    }
      if (!llvm::hasSingleElement(failureBlock->getPredecessors()))
        return operation->emitOpError(
                   "failure block must have exactly one predecessor"),
               WalkResult::interrupt();
      return WalkResult::advance();
  });
  return result.wasInterrupted() ? failure() : success();
}

LogicalResult sec::verifyResultGuards(func::FuncOp function) {
  WalkResult result = function.walk([&](sec::ResultIsErrOp test) {
    auto branch = dyn_cast_or_null<cf::CondBranchOp>(test->getNextNode());
    if (!branch || branch.getCondition() != test.getResult())
      return test.emitOpError(
                 "must be immediately followed by cf.cond_br on its result"),
             WalkResult::interrupt();
    if (!test.getResult().hasOneUse())
      return test.emitOpError("predicate must have exactly one use"),
             WalkResult::interrupt();

    if (test->hasAttr("sec.match_id")) {
      auto testID = test->getAttrOfType<IntegerAttr>("sec.match_id");
      auto testArm = test->getAttrOfType<IntegerAttr>("sec.match_arm_index");
      auto testStage = test->getAttrOfType<StringAttr>("sec.match_stage");
      auto branchID = branch->getAttrOfType<IntegerAttr>("sec.match_id");
      auto branchArm = branch->getAttrOfType<IntegerAttr>("sec.match_arm_index");
      auto branchStage = branch->getAttrOfType<StringAttr>("sec.match_stage");
      if (!testID || !testArm || !testStage || !branchID || !branchArm ||
          !branchStage || testID != branchID || testArm != branchArm ||
          testStage.getValue() != "pattern" ||
          branchStage.getValue() != "pattern")
        return test.emitOpError("has inconsistent match provenance"),
               WalkResult::interrupt();
      // A Result match arm may reverse the predicate edges for Ok and may
      // intentionally discard either payload. Match CFG and the unwrap ops
      // verify those paths without imposing try's fixed Err/Ok shape.
      return WalkResult::advance();
    }

    // A state test (`value is Ok`) answers which state is active and takes no
    // payload, so neither edge projects one.
    if (test->hasAttr("sec.state_test"))
      return WalkResult::advance();

    Block *errBlock = branch.getTrueDest();
    Block *okBlock = branch.getFalseDest();
    auto err = errBlock->empty()
                   ? sec::ResultUnwrapErrOp{}
                   : dyn_cast<sec::ResultUnwrapErrOp>(&errBlock->front());
    auto ok = okBlock->empty()
                  ? sec::ResultUnwrapOkOp{}
                  : dyn_cast<sec::ResultUnwrapOkOp>(&okBlock->front());
    if (!err || err.getValue() != test.getValue())
      return test.emitOpError(
                 "true successor must begin by unwrapping Err from the tested Result"),
             WalkResult::interrupt();
    auto resultType = cast<sec::ResultType>(test.getValue().getType());
    if (!isa<NoneType>(resultType.getSuccessType()) &&
        (!ok || ok.getValue() != test.getValue()))
      return test.emitOpError(
                 "false successor must begin by unwrapping Ok from the tested Result"),
             WalkResult::interrupt();
    return WalkResult::advance();
  });
  return result.wasInterrupted() ? failure() : success();
}

// Handler edges are grouped by their merge block. A guarded handler (MD-031)
// may fall through to later handlers, so it neither covers its variant nor
// ends the list; an unguarded catch-all or None handler ends it. A partial
// plan is not exhaustive: its edges carry sec.try_handler_residual and the
// function holds the residual func.return that propagates the rest.
LogicalResult sec::verifyTryHandlers(func::FuncOp function) {
  struct Group {
    std::set<std::string> variants;
    bool catchAll = false;
    int64_t catchAllIndex = -1;
    int64_t highestIndex = -1;
    bool exhaustive = false;
    bool residual = false;
  };
  std::map<Block *, Group> groups;
  bool residualReturn = false;
  WalkResult result = function.walk([&](Operation *operation) {
    auto kind = operation->getAttrOfType<StringAttr>("sec.try_handler_kind");
    if (!kind)
      return WalkResult::advance();
    auto index = operation->getAttrOfType<IntegerAttr>("sec.try_handler_index");
    if (!index || index.getInt() < -1)
      return operation->emitOpError(
                 "handler provenance requires sec.try_handler_index >= -1"),
             WalkResult::interrupt();
    StringRef name = kind.getValue();
    if (name != "ok" && name != "err-variant" && name != "err-catch-all" &&
        name != "none" && name != "residual" && name != "merge")
      return operation->emitOpError("invalid sec.try_handler_kind"),
             WalkResult::interrupt();
    if (name == "residual") {
      if (!isa<func::ReturnOp>(operation) || index.getInt() != -1)
        return operation->emitOpError(
                   "residual try propagation must be a func.return with index -1"),
               WalkResult::interrupt();
      residualReturn = true;
      return WalkResult::advance();
    }

    if (auto test = dyn_cast<sec::CoreErrorIsVariantOp>(operation)) {
      if (name != "err-variant")
        return test.emitOpError("variant test must be an err-variant handler"),
               WalkResult::interrupt();
      auto variant = operation->getAttrOfType<StringAttr>(
          "sec.try_handler_variant");
      if (!variant || variant.getValue() != test.getVariant())
        return test.emitOpError(
                   "handler variant provenance must match tested variant"),
               WalkResult::interrupt();
    }

    auto branch = dyn_cast<cf::BranchOp>(operation);
    if (!branch || (name != "err-variant" && name != "err-catch-all" && name != "none"))
      return WalkResult::advance();
    Group &group = groups[branch.getDest()];
    if (auto exhaustive = operation->getAttrOfType<BoolAttr>(
            "sec.try_handler_exhaustive"))
      group.exhaustive = group.exhaustive || exhaustive.getValue();
    if (auto residual = operation->getAttrOfType<BoolAttr>(
            "sec.try_handler_residual"))
      group.residual = group.residual || residual.getValue();
    auto guarded = operation->getAttrOfType<BoolAttr>("sec.try_handler_guarded");
    if (group.catchAll && index.getInt() > group.catchAllIndex)
      return branch.emitOpError("try handler follows an unguarded catch-all"),
             WalkResult::interrupt();
    group.highestIndex = std::max(group.highestIndex, index.getInt());
    if (guarded && guarded.getValue())
      return WalkResult::advance();
    if (name == "err-catch-all" || name == "none") {
      if (group.catchAll)
        return branch.emitOpError("duplicate Err catch-all for try merge"),
               WalkResult::interrupt();
      group.catchAll = true;
      group.catchAllIndex = index.getInt();
    } else {
      auto variant = operation->getAttrOfType<StringAttr>(
          "sec.try_handler_variant");
      if (!variant || !group.variants.insert(variant.getValue().str()).second)
        return branch.emitOpError("duplicate or missing Err variant provenance"),
               WalkResult::interrupt();
    }
    return WalkResult::advance();
  });
  if (result.wasInterrupted())
    return failure();
  for (const auto &[merge, group] : groups) {
    if (group.catchAll && group.catchAllIndex < group.highestIndex)
      return merge->getParentOp()->emitError(
          "Err catch-all must follow all specific handlers for a try merge");
    if (group.residual && !residualReturn)
      return merge->getParentOp()->emitError(
          "partial try handlers need a residual func.return");
    int64_t schema = 0;
    if (auto module = function->getParentOfType<ModuleOp>())
      if (auto version =
              module->getAttrOfType<IntegerAttr>("sec.dialect_version"))
        schema = version.getInt();
    if (schema >= 7 && !group.exhaustive && !group.residual)
      return merge->getParentOp()->emitError(
          "try handlers require exhaustive Sema provenance");
    if (schema < 7 && !group.catchAll &&
        group.variants !=
            std::set<std::string>{"Overflow", "DivisionByZero",
                                  "InvalidShift"})
      return merge->getParentOp()->emitError(
          "ArithmeticError handlers must be exhaustive");
  }
  return success();
}

LogicalResult sec::verifyUnionGuards(func::FuncOp function) {
  WalkResult result = function.walk([&](Operation *operation) {
    if (auto test = dyn_cast<sec::UnionIsVariantOp>(operation)) {
      auto branch = dyn_cast_or_null<cf::CondBranchOp>(operation->getNextNode());
      if (!branch || branch.getCondition() != test.getResult())
        return test.emitOpError(
                   "must immediately feed a conditional branch"),
               WalkResult::interrupt();
      return WalkResult::advance();
    }
    auto payload = dyn_cast<sec::UnionUnwrapPayloadOp>(operation);
    auto field = dyn_cast<sec::UnionUnwrapFieldOp>(operation);
    if (!payload && !field)
      return WalkResult::advance();

    Value value = payload ? payload.getValue() : field.getValue();
    int64_t variant = payload ? payload.getVariantAttr().getInt()
                              : field.getVariantAttr().getInt();
    // The projection is dominated by the true edge of a matching test: walk
    // single-predecessor blocks up to it, e.g. through a match guard that
    // reads the candidate payload before the arm commits its move.
    Block *matchingBlock = operation->getBlock();
    for (unsigned depth = 0; depth < 32; ++depth) {
      Block *predecessor = matchingBlock->getSinglePredecessor();
      auto branch = predecessor
                        ? dyn_cast<cf::CondBranchOp>(predecessor->getTerminator())
                        : cf::CondBranchOp();
      if (!branch)
        break;
      auto test = branch.getCondition().getDefiningOp<sec::UnionIsVariantOp>();
      bool matching = test && test.getValue() == value &&
                      test.getVariantAttr().getInt() == variant &&
                      test->getNextNode() == branch.getOperation();
      if (matching && branch.getTrueDest() == matchingBlock &&
          branch.getFalseDest() != matchingBlock)
        return WalkResult::advance();
      if (matching)
        break;
      matchingBlock = predecessor;
    }
    return operation->emitOpError(
               "must be in the true successor of a matching union.is_variant guard on the same SSA value"),
           WalkResult::interrupt();
  });
  return result.wasInterrupted() ? failure() : success();
}

// Returns the canonical storage Place observed by an empty-aware union match.
// Rules: rules/control-flow/flowcontrol_match.md sections 3(3), 11;
// rules/compiler/semantic_ir.md sections 23, 69. Each arm proves initialization
// before loading; distinct SSA observations may still test the same subject Place.
static Value matchSubjectStorage(Value subject) {
  if (auto load = subject.getDefiningOp<sec::StorageLoadOp>())
    return load.getStorage();
  if (auto read = subject.getDefiningOp<sec::PlaceReadOp>())
    if (auto place = read.getPlace().getDefiningOp<sec::PlaceStorageOp>())
      return place.getStorage();
  return {};
}

LogicalResult sec::verifyMatchCFG(func::FuncOp function) {
  struct Group {
    int64_t lastArm = -1;
    int64_t catchAllArm = -1;
    Block *merge = nullptr;
    Value subject;
    std::optional<unsigned> mergeArity;
    std::set<int64_t> guardedArms;
    bool hasPattern = false;
    bool hasBodyExit = false;
    bool hasResidual = false;
    bool hasCatchAll = false;
  };
  std::map<int64_t, Group> groups;
  WalkResult result = function.walk([&](Operation *operation) {
    auto id = operation->getAttrOfType<IntegerAttr>("sec.match_id");
    auto arm = operation->getAttrOfType<IntegerAttr>("sec.match_arm_index");
    auto stage = operation->getAttrOfType<StringAttr>("sec.match_stage");
    auto kind = operation->getAttrOfType<StringAttr>("sec.match_pattern_kind");
    if (!id && !arm && !stage && !kind)
      return WalkResult::advance();
    if (!id || !arm || !stage || !kind)
      return operation->emitOpError("incomplete Sec match provenance"),
             WalkResult::interrupt();
    Group &group = groups[id.getInt()];
    if (arm.getInt() < group.lastArm)
      return operation->emitOpError("match arm provenance is not source ordered"),
             WalkResult::interrupt();
    if (group.catchAllArm >= 0 && arm.getInt() > group.catchAllArm &&
        group.guardedArms.count(group.catchAllArm) == 0)
      return operation->emitOpError("match arm follows an unguarded catch-all"),
             WalkResult::interrupt();
    group.lastArm = arm.getInt();
    if (stage.getValue() == "pattern") {
      group.hasPattern = true;
      if (kind.getValue() == "catch-all") {
        group.hasCatchAll = true;
        group.catchAllArm = arm.getInt();
      }
      // A result-err-variant arm (v11.41.4) tests the variant of the error
      // unwrapped from the one Result subject after its sec.result.is_err.
      auto unwrapsSubjectError = [&](Value tested) {
        if (!group.subject)
          return false;
        // An arm on the open root `error` first narrows to the concrete error
        // type it names (errorhandling.md section 27.2b): the active payload
        // of a core::error value, or of its Place.
        auto openRoot = [](Type type) {
          auto open = dyn_cast<sec::UnionType>(type);
          return open && open.getIdentity().getValue() == "core::error";
        };
        if (auto narrowed = tested.getDefiningOp<sec::UnionUnwrapPayloadOp>();
            narrowed && openRoot(narrowed.getValue().getType()))
          tested = narrowed.getValue();
        if (auto unwrap = tested.getDefiningOp<sec::ResultUnwrapErrOp>())
          return unwrap->getOperand(0) == group.subject;
        // A subject held in a Place (destruction.md section 8(8)) is observed
        // through that Place, and its error through the Err payload Place.
        auto read = tested.getDefiningOp<sec::PlaceReadOp>();
        auto payload = read ? read.getPlace().getDefiningOp<sec::PlaceUnionPayloadOp>()
                            : sec::PlaceUnionPayloadOp();
        if (payload) {
          auto base = dyn_cast<sec::PlaceType>(payload.getBase().getType());
          if (base && openRoot(base.getElementType()))
            payload = payload.getBase().getDefiningOp<sec::PlaceUnionPayloadOp>();
        }
        auto subject = group.subject.getDefiningOp<sec::PlaceReadOp>();
        return payload && subject && payload.getVariant() == 1 &&
               payload.getBase() == subject.getPlace();
      };
      bool errorVariant = kind.getValue() == "result-err-variant";
      if (errorVariant && isa<sec::EnumCmpOp, sec::UnionIsVariantOp>(operation)) {
        Value tested = isa<sec::EnumCmpOp>(operation)
                           ? cast<sec::EnumCmpOp>(operation).getLeft()
                           : cast<sec::UnionIsVariantOp>(operation).getValue();
        if (!unwrapsSubjectError(tested))
          return operation->emitOpError(
                     "error variant test must use the error unwrapped from "
                     "the match subject"),
                 WalkResult::interrupt();
        auto branch =
            dyn_cast_or_null<cf::CondBranchOp>(operation->getNextNode());
        if (!branch || branch.getCondition() != operation->getResult(0))
          return operation->emitOpError(
                     "error variant test must immediately feed cf.cond_br"),
                 WalkResult::interrupt();
      } else if (auto compare = dyn_cast<sec::EnumCmpOp>(operation)) {
        if (group.subject && group.subject != compare.getLeft())
          return compare.emitOpError("match tests must reuse one enum subject"),
                 WalkResult::interrupt();
        group.subject = compare.getLeft();
        auto branch = dyn_cast_or_null<cf::CondBranchOp>(operation->getNextNode());
        if (!branch || branch.getCondition() != compare.getResult())
          return compare.emitOpError(
                     "enum match comparison must immediately feed cf.cond_br"),
                 WalkResult::interrupt();
      } else if (auto test = dyn_cast<sec::UnionIsVariantOp>(operation)) {
        if (group.subject && group.subject != test.getValue() &&
            (!matchSubjectStorage(group.subject) ||
             matchSubjectStorage(group.subject) != matchSubjectStorage(test.getValue())))
          return test.emitOpError("match tests must reuse one union subject value or Place"),
                 WalkResult::interrupt();
        group.subject = test.getValue();
        auto branch = dyn_cast_or_null<cf::CondBranchOp>(operation->getNextNode());
        if (!branch || branch.getCondition() != test.getResult())
          return test.emitOpError(
                     "union match test must immediately feed cf.cond_br"),
                 WalkResult::interrupt();
      } else if (auto test = dyn_cast<sec::ResultIsErrOp>(operation)) {
        if (group.subject && group.subject != test.getValue())
          return test.emitOpError("match tests must reuse one Result subject"),
                 WalkResult::interrupt();
        group.subject = test.getValue();
        auto branch = dyn_cast_or_null<cf::CondBranchOp>(operation->getNextNode());
        if (!branch || branch.getCondition() != test.getResult())
          return test.emitOpError(
                     "Result match test must immediately feed cf.cond_br"),
                 WalkResult::interrupt();
      }
    } else if (stage.getValue() == "guard") {
      if (!isa<cf::CondBranchOp>(operation))
        return operation->emitOpError("match guard must be cf.cond_br"),
               WalkResult::interrupt();
      group.guardedArms.insert(arm.getInt());
    } else if (stage.getValue() == "body-exit") {
      auto branch = dyn_cast<cf::BranchOp>(operation);
      auto returning = dyn_cast<func::ReturnOp>(operation);
      // An arm may also end in any operation that never continues, such as
      // `panic` (match.md, errorhandling.md: a diverging arm has no value).
      bool diverges = operation->hasTrait<OpTrait::IsTerminator>() && operation->getNumSuccessors() == 0;
      if (!branch && !returning && !diverges)
        return operation->emitOpError(
                   "match body exit must branch or terminate"),
               WalkResult::interrupt();
      if (branch) {
        if (group.merge && group.merge != branch.getDest())
          return branch.emitOpError("match body exits must share one merge"),
                 WalkResult::interrupt();
        if (group.mergeArity &&
            *group.mergeArity != branch.getDestOperands().size())
          return branch.emitOpError("match body exits must share merge arity"),
                 WalkResult::interrupt();
        group.merge = branch.getDest();
        group.mergeArity = branch.getDestOperands().size();
      }
      group.hasBodyExit = true;
    } else if (stage.getValue() == "residual") {
      auto unreachable = dyn_cast<sec::UnreachableOp>(operation);
      if (!unreachable || unreachable.getReason() !=
                              "exhaustive-match-fallthrough")
        return operation->emitOpError(
                   "match residual must be exhaustive sec.unreachable"),
               WalkResult::interrupt();
      group.hasResidual = true;
    }
    return WalkResult::advance();
  });
  if (result.wasInterrupted())
    return failure();
  for (const auto &[id, group] : groups)
    if (!group.hasPattern || !group.hasBodyExit ||
        (!group.hasResidual && !group.hasCatchAll))
      return function.emitError()
             << "match " << id
             << " lacks pattern, body-exit, or exhaustive residual provenance";
  return success();
}

// verifyArrayIndexGuards checks the cross-block safety contract for high-level
// fixed-array projections and replacements. A runtime operation is legal only
// below the exclusive true edge of a matching predicate; a proven operation
// instead carries one of Sema's closed proof-provenance values.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package14.md sections 68 and 101
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v10.md sections 16 and 18-20
//   - rules/mlir/lowering-versions/sec_mlir_lowering_v10.md sections 7-9
LogicalResult sec::verifyArrayIndexGuards(func::FuncOp function) {
  SmallVector<sec::ArrayIndexInBoundsOp> predicates;
  function.walk([&](sec::ArrayIndexInBoundsOp predicate) {
    predicates.push_back(predicate);
  });
  DominanceInfo dominance(function);

  WalkResult result = function.walk([&](Operation *operation) {
    auto extract = dyn_cast<sec::ArrayExtractOp>(operation);
    auto replace = dyn_cast<sec::ArrayReplaceOp>(operation);
    if (!extract && !replace)
      return WalkResult::advance();

    StringRef boundsKind = extract ? extract.getBoundsKind()
                                   : replace.getBoundsKind();
    StringRef boundsProof = extract ? extract.getBoundsProof()
                                    : replace.getBoundsProof();
    if (boundsKind == "proven-safe") {
      if (!llvm::is_contained(
              {StringRef("constant"), StringRef("range"),
               StringRef("branch"), StringRef("contract"),
               StringRef("analysis")},
              boundsProof))
        return operation->emitOpError(
                   "proven-safe array operation requires constant, range, branch, contract, or analysis proof provenance"),
               WalkResult::interrupt();
      return WalkResult::advance();
    }
    if (boundsKind != "runtime-check" || boundsProof != "guarded")
      return operation->emitOpError(
                 "array bounds metadata is neither proven-safe nor runtime guarded"),
             WalkResult::interrupt();

    Value array = extract ? extract.getArray() : replace.getArray();
    Value index = extract ? extract.getIndex() : replace.getIndex();
    bool guarded = llvm::any_of(predicates, [&](auto predicate) {
      if (predicate.getArray() != array || predicate.getIndex() != index ||
          !predicate.getResult().hasOneUse())
        return false;
      auto branch = dyn_cast_or_null<cf::CondBranchOp>(
          predicate->getNextNode());
      if (!branch || branch.getCondition() != predicate.getResult() ||
          branch.getTrueDest() == branch.getFalseDest())
        return false;

      // A dedicated true successor turns block dominance into edge dominance:
      // no path can enter the guarded region without traversing this true edge.
      Block *trueBlock = branch.getTrueDest();
      if (trueBlock->getSinglePredecessor() != branch->getBlock())
        return false;
      return dominance.dominates(trueBlock, operation->getBlock());
    });
    if (!guarded)
      return operation->emitOpError(
                 "runtime-check array operation requires a dominating true edge from sec.array.index_in_bounds on the same array and index SSA values"),
             WalkResult::interrupt();
    return WalkResult::advance();
  });
  return result.wasInterrupted() ? failure() : success();
}

namespace {

class VerifyCheckedIntegerGuardsPass final
    : public sec::impl::SecVerifyCheckedIntegerGuardsBase<
          VerifyCheckedIntegerGuardsPass> {
public:
  void runOnOperation() override {
    if (failed(sec::verifyCheckedIntegerGuards(getOperation())))
      signalPassFailure();
  }
};

class VerifyResultGuardsPass final
    : public sec::impl::SecVerifyResultGuardsBase<VerifyResultGuardsPass> {
public:
  void runOnOperation() override {
    if (failed(sec::verifyResultGuards(getOperation())))
      signalPassFailure();
  }
};

class VerifyTryHandlersPass final
    : public sec::impl::SecVerifyTryHandlersBase<VerifyTryHandlersPass> {
public:
  void runOnOperation() override {
    if (failed(sec::verifyTryHandlers(getOperation())))
      signalPassFailure();
  }
};

class VerifyUnionGuardsPass final
    : public sec::impl::SecVerifyUnionGuardsBase<VerifyUnionGuardsPass> {
public:
  void runOnOperation() override {
    if (failed(sec::verifyUnionGuards(getOperation())))
      signalPassFailure();
  }
};

class VerifyMatchCFGPass final
    : public sec::impl::SecVerifyMatchCFGBase<VerifyMatchCFGPass> {
public:
  void runOnOperation() override {
    if (failed(sec::verifyMatchCFG(getOperation())))
      signalPassFailure();
  }
};

class VerifyArrayIndexGuardsPass final
    : public sec::impl::SecVerifyArrayIndexGuardsBase<
          VerifyArrayIndexGuardsPass> {
public:
  void runOnOperation() override {
    if (failed(sec::verifyArrayIndexGuards(getOperation())))
      signalPassFailure();
  }
};

} // namespace

std::unique_ptr<mlir::Pass> sec::createSecVerifyCheckedIntegerGuardsPass() {
  return std::make_unique<VerifyCheckedIntegerGuardsPass>();
}

std::unique_ptr<mlir::Pass> sec::createSecVerifyResultGuardsPass() {
  return std::make_unique<VerifyResultGuardsPass>();
}

std::unique_ptr<mlir::Pass> sec::createSecVerifyTryHandlersPass() {
  return std::make_unique<VerifyTryHandlersPass>();
}

std::unique_ptr<mlir::Pass> sec::createSecVerifyUnionGuardsPass() {
  return std::make_unique<VerifyUnionGuardsPass>();
}

std::unique_ptr<mlir::Pass> sec::createSecVerifyMatchCFGPass() {
  return std::make_unique<VerifyMatchCFGPass>();
}

std::unique_ptr<mlir::Pass> sec::createSecVerifyArrayIndexGuardsPass() {
  return std::make_unique<VerifyArrayIndexGuardsPass>();
}
