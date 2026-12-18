// Lower the schema-18 named-contract operations once
// --sec-verify-named-contracts has accepted them (SEC-MLIR-P22 § 25). The
// predicate of each check is already expanded into its accepted flag, so a
// check becomes that flag and a validated construction the nominal
// sec.named.convert on its verified success edge; the contract origin and
// ordinal have done their work as compiler metadata.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 24-25
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — §§ 3-4, 6

#include "sec/Conversion/SecToLLVM/Passes.h"
#include "mlir/IR/Builders.h"
#include "mlir/IR/BuiltinOps.h"
#include "sec/Dialect/Sec/SecOps.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERNAMEDCONTRACTPREDICATES
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

class LowerNamedContractPredicates final
    : public sec::impl::SecLowerNamedContractPredicatesBase<LowerNamedContractPredicates> {
  void runOnOperation() override {
    SmallVector<sec::ContractValidatedNamedOp> constructions;
    SmallVector<sec::ContractCheckOp> checks;
    getOperation().walk([&](Operation *operation) {
      if (auto construct = dyn_cast<sec::ContractValidatedNamedOp>(operation))
        constructions.push_back(construct);
      else if (auto check = dyn_cast<sec::ContractCheckOp>(operation))
        checks.push_back(check);
    });
    // Constructions first: they name check results as operands.
    for (sec::ContractValidatedNamedOp construct : constructions) {
      OpBuilder builder(construct);
      auto convert = sec::NamedConvertOp::create(builder, construct.getLoc(), construct.getResult().getType(),
                                                         construct.getValue());
      construct.getResult().replaceAllUsesWith(convert.getResult());
      construct.erase();
    }
    for (sec::ContractCheckOp check : checks) {
      check.getResult().replaceAllUsesWith(check.getAccepted());
      check.erase();
    }
  }
};

} // namespace
