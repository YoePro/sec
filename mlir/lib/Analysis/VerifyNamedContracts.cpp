// sec-verify-named-contracts: the schema-18 named-contract invariants
// (SEC-MLIR-P22 § 26, dialect v18 §§ 3-8) over the module table
// sec.named_contracts:
//   - every sec.contract.check names a contract plan of its target with the
//     same kind, declaring type and declaration index;
//   - its result guards exactly one cf.cond_br ending its block (and may
//     name its validated construction); both edges enter blocks reached only
//     from there; the false edge panics with ContractFailure or builds
//     ContractError.Violation { Kind, DeclarationIndex } of that contract,
//     wrapped only in ConversionError.Contract, never another error;
//   - a check of a checked intrinsic conversion candidate runs only after
//     the intrinsic success edge;
//   - every sec.contract.validated_named lists exactly the plan's contracts
//     in order and is dominated by the success edge of each runtime check,
//     whose checks themselves run in effective order;
//   - no sec.named.convert creates a constrained value from a runtime value:
//     only constants, a widening from a type that already carries the
//     contracts, a Sema-prevalidated default or a fixed-scale decimal type
//     (MD-049, --sec-verify-decimal-values) may use it.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 11-13, 17-21, 26
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — §§ 3-8
//   - rules/types/contracts.md — §§ 12(2), 13.1

#include "sec/Analysis/Passes.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/Dominance.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/StringMap.h"
#include "llvm/ADT/StringSet.h"

namespace sec {
#define GEN_PASS_DEF_SECVERIFYNAMEDCONTRACTS
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

struct ContractPlan {
  StringRef kind;
  StringRef origin;
  int64_t declarationIndex;
};

using ContractTable = llvm::StringMap<SmallVector<ContractPlan>>;

ContractTable readTable(ModuleOp module) {
  ContractTable table;
  auto attribute = module->getAttrOfType<DictionaryAttr>("sec.named_contracts");
  if (!attribute)
    return table;
  for (NamedAttribute type : attribute) {
    auto &plans = table[type.getName().getValue()];
    for (Attribute item : cast<ArrayAttr>(type.getValue())) {
      auto entry = cast<DictionaryAttr>(item);
      plans.push_back({entry.getAs<StringAttr>("kind").getValue(),
                       entry.getAs<StringAttr>("origin").getValue(),
                       entry.getAs<IntegerAttr>("declaration_index").getInt()});
    }
  }
  return table;
}

// The cf.cond_br a check guards, when its uses are exactly that branch
// condition plus validated constructions naming it.
cf::CondBranchOp guardOf(sec::ContractCheckOp check) {
  cf::CondBranchOp guard;
  for (OpOperand &use : check.getResult().getUses()) {
    Operation *user = use.getOwner();
    if (auto branch = dyn_cast<cf::CondBranchOp>(user);
        branch && use.getOperandNumber() == 0 && !guard) {
      guard = branch;
      continue;
    }
    if (auto validated = dyn_cast<sec::ContractValidatedNamedOp>(user);
        validated && use.getOperandNumber() > 0)
      continue;
    return {};
  }
  return guard;
}

// Rules: rules/types/contracts.md — §§ 12(2), 13.1; package22.md § 19.
StringRef enumCaseName(sec::EnumConstantOp constant) {
  auto type = dyn_cast<sec::EnumType>(constant.getResult().getType());
  if (!type)
    return {};
  for (Attribute attribute : type.getCases())
    if (auto entry = dyn_cast<sec::EnumCaseAttr>(attribute);
        entry && entry.getOrdinal() == constant.getCaseOrdinal())
      return entry.getName().getValue();
  return {};
}

// The core union identity and variant name a construction builds.
std::pair<StringRef, StringRef> constructed(sec::UnionConstructOp construct) {
  auto type = dyn_cast<sec::UnionType>(construct.getResult().getType());
  if (!type)
    return {};
  for (Attribute attribute : type.getVariants())
    if (auto variant = dyn_cast<sec::UnionVariantAttr>(attribute);
        variant && variant.getIndex() == construct.getVariant())
      return {type.getIdentity().getValue(), variant.getName().getValue()};
  return {type.getIdentity().getValue(), {}};
}

// The false edge of a check: the ContractFailure panic without try, or the
// canonical ContractError.Violation of the check, wrapped at most in
// ConversionError.Contract. Any other core error built there substitutes
// the contract failure.
// Rules: rules/types/contracts.md — §§ 12(2), 13.1;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 19, 26.
LogicalResult verifyViolationBlock(sec::ContractCheckOp check, Block *block) {
  Value violation;
  for (Operation &operation : *block) {
    if (auto panic = dyn_cast<sec::FailPanicOp>(operation)) {
      if (panic.getReason() == "ContractFailure" && !violation)
        return success();
      return check.emitOpError("violation edge panics with ") << panic.getReason() << ", not ContractFailure";
    }
    auto construct = dyn_cast<sec::UnionConstructOp>(operation);
    if (!construct)
      continue;
    auto [identity, variant] = constructed(construct);
    if (identity == "core::ContractError") {
      if (variant != "Violation" || violation)
        return check.emitOpError("violation edge builds ContractError.") << variant << " instead of one Violation";
      Value kind, index;
      for (auto [name, payload] : llvm::zip(construct.getFieldNames(), construct.getPayloads())) {
        StringRef field = cast<StringAttr>(name).getValue();
        if (field == "Kind")
          kind = payload;
        else if (field == "DeclarationIndex")
          index = payload;
      }
      auto kindConstant = kind ? kind.getDefiningOp<sec::EnumConstantOp>() : sec::EnumConstantOp{};
      auto indexConstant = index ? index.getDefiningOp<sec::ConstIntOp>() : sec::ConstIntOp{};
      int64_t declared = -1;
      if (indexConstant && indexConstant.getValue().getAsInteger(10, declared))
        declared = -1;
      if (!kindConstant || enumCaseName(kindConstant) != check.getContractKind() ||
          declared != check.getContractDeclarationIndexAttr().getInt())
        return check.emitOpError("violation payload does not carry ")
               << check.getContractKind() << " at declaration index " << check.getContractDeclarationIndexAttr().getInt();
      violation = construct.getResult();
      continue;
    }
    if (identity == "core::ConversionError") {
      if (variant != "Contract" || !violation || construct.getPayloads().size() != 1 ||
          construct.getPayloads()[0] != violation)
        return check.emitOpError("violation edge builds ConversionError.") << variant
               << "; a contract failure is ConversionError.Contract(Violation)";
      continue;
    }
    if (identity.starts_with("core::"))
      return check.emitOpError("violation edge substitutes ") << identity << " for the contract failure";
  }
  if (violation)
    return success();
  return check.emitOpError("violation edge neither panics with ContractFailure nor builds ContractError.Violation");
}

// A check of a checked intrinsic candidate runs only on its success edge
// (intrinsic failure precedence, package22 § 13).
LogicalResult verifyIntrinsicSuccess(sec::ContractCheckOp check, DominanceInfo &dominance) {
  auto intrinsic = check.getValue().getDefiningOp<sec::NumericConvertCheckedOp>();
  if (!intrinsic)
    return success();
  for (Operation *user : intrinsic.getFailed().getUsers())
    if (auto branch = dyn_cast<cf::CondBranchOp>(user);
        branch && branch.getCondition() == intrinsic.getFailed() &&
        dominance.dominates(branch.getFalseDest(), check->getBlock()))
      return success();
  return check.emitOpError("checks an intrinsic conversion candidate before its success edge");
}

LogicalResult verifyCheck(sec::ContractCheckOp check, const ContractTable &table, DominanceInfo &dominance) {
  auto target = cast<sec::NamedType>(check.getContractTarget());
  auto plans = table.find(target.getIdentity().getValue());
  if (plans == table.end())
    return check.emitOpError("target ") << target.getIdentity() << " has no sec.named_contracts plan";
  int64_t id = check.getContractPredicatePlanIdAttr().getInt();
  if (id >= int64_t(plans->second.size()))
    return check.emitOpError("predicate plan ") << id << " is out of range for " << target.getIdentity();
  const ContractPlan &plan = plans->second[id];
  if (plan.kind != check.getContractKind() || plan.origin != check.getContractOriginType() ||
      plan.declarationIndex != check.getContractDeclarationIndexAttr().getInt())
    return check.emitOpError("kind, origin or declaration index does not match predicate plan ") << id;
  cf::CondBranchOp guard = guardOf(check);
  if (!guard || guard->getBlock() != check->getBlock())
    return check.emitOpError("result must guard exactly one cf.cond_br ending its block");
  Block *success = guard.getTrueDest(), *violation = guard.getFalseDest();
  if (success == violation || !success->getSinglePredecessor() || !violation->getSinglePredecessor() ||
      !guard.getTrueDestOperands().empty() || !guard.getFalseDestOperands().empty())
    return check.emitOpError("edges must enter distinct blocks reached only from its guard");
  if (failed(verifyViolationBlock(check, violation)))
    return failure();
  return verifyIntrinsicSuccess(check, dominance);
}

// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 17-18, 26.
LogicalResult verifyValidated(sec::ContractValidatedNamedOp construct, const ContractTable &table,
                              DominanceInfo &dominance) {
  auto target = cast<sec::NamedType>(construct.getResult().getType());
  auto plans = table.find(target.getIdentity().getValue());
  ArrayAttr sequence = construct.getContractSequence();
  if (plans == table.end() || plans->second.size() != sequence.size())
    return construct.emitOpError("sequence does not list the contract plan of ") << target.getIdentity();
  for (auto [plan, item] : llvm::zip(plans->second, sequence))
    if (cast<DictionaryAttr>(item).getAs<StringAttr>("kind").getValue() != plan.kind)
      return construct.emitOpError("sequence kinds do not match the contract plan of ") << target.getIdentity();
  Block *previous = nullptr;
  for (Value result : construct.getChecks()) {
    auto check = result.getDefiningOp<sec::ContractCheckOp>();
    cf::CondBranchOp guard = guardOf(check);
    if (!guard)
      return construct.emitOpError("names a check without its guard");
    if (!dominance.dominates(guard.getTrueDest(), construct->getBlock()))
      return construct.emitOpError("is not dominated by the success edge of contract ")
             << check.getContractPredicatePlanIdAttr().getInt();
    if (previous && !dominance.dominates(previous, check->getBlock()))
      return construct.emitOpError("contract ") << check.getContractPredicatePlanIdAttr().getInt()
             << " is checked before the success of an earlier contract";
    previous = guard.getTrueDest();
  }
  return success();
}

bool isConstantProducer(Operation *producer) {
  if (!producer)
    return false;
  if (isa<sec::ConstIntOp, sec::ConstBoolOp, sec::ConstFloatOp, sec::ConstDecimalOp, sec::ConstStringOp>(producer))
    return true;
  // A signed literal is the negation of its constant magnitude.
  if (auto negation = dyn_cast<sec::FloatNegOp>(producer))
    return isConstantProducer(negation.getValue().getDefiningOp());
  return false;
}

// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 17-18, 21, 26.
LogicalResult verifyNominalConstruction(sec::NamedConvertOp convert, const ContractTable &table,
                                        const llvm::StringSet<> &fixedScales) {
  auto target = dyn_cast<sec::NamedType>(convert.getResult().getType());
  if (!target || !table.contains(target.getIdentity().getValue()) ||
      fixedScales.contains(target.getIdentity().getValue()) || convert->hasAttr("sec.contract_proof") ||
      isConstantProducer(convert.getValue().getDefiningOp()))
    return success();
  // A value of a type derived from the target already satisfies its contracts.
  for (Type source = convert.getValue().getType(); auto named = dyn_cast<sec::NamedType>(source);
       source = named.getBase())
    if (named.getIdentity() == target.getIdentity())
      return success();
  return convert.emitOpError("unchecked nominal construction of constrained ")
         << target.getIdentity() << "; a runtime value needs sec.contract.validated_named";
}

class VerifyNamedContractsPass final
    : public sec::impl::SecVerifyNamedContractsBase<VerifyNamedContractsPass> {
  void runOnOperation() override {
    ModuleOp module = getOperation();
    ContractTable table = readTable(module);
    llvm::StringSet<> fixedScales;
    if (auto scales = module->getAttrOfType<DictionaryAttr>("sec.decimal_fixed_scales"))
      for (NamedAttribute entry : scales)
        fixedScales.insert(entry.getName().getValue());
    DominanceInfo dominance(module);
    WalkResult result = module.walk([&](Operation *operation) {
      LogicalResult verified = success();
      if (auto check = dyn_cast<sec::ContractCheckOp>(operation))
        verified = verifyCheck(check, table, dominance);
      else if (auto construct = dyn_cast<sec::ContractValidatedNamedOp>(operation))
        verified = verifyValidated(construct, table, dominance);
      else if (auto convert = dyn_cast<sec::NamedConvertOp>(operation))
        verified = verifyNominalConstruction(convert, table, fixedScales);
      return failed(verified) ? WalkResult::interrupt() : WalkResult::advance();
    });
    if (result.wasInterrupted())
      signalPassFailure();
  }
};

} // namespace

// Register the P22 named-contract verification boundary (package22 § 26).
std::unique_ptr<Pass> sec::createSecVerifyNamedContractsPass() {
  return std::make_unique<VerifyNamedContractsPass>();
}
