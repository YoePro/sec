// Schema-18 named-contract operations (SEC-MLIR-P22): sec.contract.check
// and sec.contract.validated_named, plus the module table
// sec.named_contracts that holds the immutable effective-contract plan of
// every constrained named type. The local checks here are structural; the
// table, control-flow and dominance rules are --sec-verify-named-contracts.
//
// Rules:
//   - rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 12, 14, 23-24, 26
//   - rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — §§ 1-8
//   - rules/types/contracts.md — §§ 6-10, 13.1
#include "sec/Dialect/Sec/SecOps.h"
#include "OperationContracts.h"
#include "mlir/IR/BuiltinOps.h"
#include "llvm/ADT/DenseSet.h"
#include "llvm/ADT/StringSwitch.h"

using namespace mlir;
using namespace sec;
using namespace sec::detail;

namespace {

// The value families a ContractKind applies to, after the named chain.
enum class ContractFamily { Numeric, Member, Integer, String, Text, Array, Float, Unknown };

// The core ContractKind case names (sec/core/error.sec) the schema admits.
// Regex has no resolved semantics before MD-010 and is never admitted.
// Rules: rules/types/contracts.md — §§ 6-10; dialect v18 § 7.
ContractFamily contractFamily(StringRef kind) {
  return llvm::StringSwitch<ContractFamily>(kind)
      .Case("Range", ContractFamily::Numeric)
      .Case("In", ContractFamily::Member)
      .Cases({"Odd", "Even", "MultipleOf"}, ContractFamily::Integer)
      .Cases({"MinByteLen", "MaxByteLen", "ExactByteLen"}, ContractFamily::String)
      .Cases({"MinLen", "MaxLen", "ExactLen", "NotEmpty"}, ContractFamily::Text)
      .Case("Unique", ContractFamily::Array)
      .Case("Finite", ContractFamily::Float)
      .Default(ContractFamily::Unknown);
}

bool isFloatCarrier(Type type) {
  if (isa<sec::FloatType>(type))
    return true;
  auto builtin = dyn_cast<mlir::FloatType>(type);
  return builtin && (builtin.getWidth() == 32 || builtin.getWidth() == 64);
}

bool isDecimalCarrier(Type type) { return isa<DecimalType, Decimal128Type>(type); }

// Whether kind applies to a constrained type over carrier. Collections are
// fixed arrays only; any other collection family is unsupported here.
// Rules: rules/types/contracts.md — §§ 6-10; package22.md § 26.
bool contractAppliesTo(StringRef kind, Type carrier) {
  switch (contractFamily(kind)) {
  case ContractFamily::Numeric:
    return isBuiltinIntegerSemanticType(carrier) || isFloatCarrier(carrier) || isDecimalCarrier(carrier);
  case ContractFamily::Member:
    // Membership uses the equality of the carrier, a fixed array included
    // (contracts.md § 5(3)).
    return true;
  case ContractFamily::Integer:
    return isBuiltinIntegerSemanticType(carrier);
  case ContractFamily::String:
    return isa<StringType>(carrier);
  case ContractFamily::Text:
    return isa<StringType, ArrayType>(carrier);
  case ContractFamily::Array:
    return isa<ArrayType>(carrier);
  case ContractFamily::Float:
    return isFloatCarrier(carrier) || isDecimalCarrier(carrier);
  case ContractFamily::Unknown:
    return false;
  }
  return false;
}

// P22 operations exist from schema 18 (dialect v18 § 1).
LogicalResult requireSchema18(Operation *operation) {
  auto module = operation->getParentOfType<ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
  if (!version || version.getInt() < 18)
    return operation->emitOpError("requires a schema-18 module");
  return success();
}

} // namespace

namespace sec::detail {

// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — §§ 3, 7.
bool isAdmittedContractKind(StringRef kind) {
  return contractFamily(kind) != ContractFamily::Unknown;
}

// Validate sec.named_contracts: a module dictionary from a nominal identity
// to its ordered effective contracts {kind, origin, declaration_index}, each
// (origin, declaration_index) at most once per type.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 9-12, 24, 26.
LogicalResult verifyNamedContractTable(Operation *operation, Attribute value) {
  auto module = dyn_cast<ModuleOp>(operation);
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
  auto table = dyn_cast<DictionaryAttr>(value);
  if (!module || !table)
    return operation->emitError("sec.named_contracts is a module dictionary");
  if (!version || version.getInt() < 18)
    return operation->emitError("sec.named_contracts requires a schema-18 module");
  for (NamedAttribute type : table) {
    auto contracts = dyn_cast<ArrayAttr>(type.getValue());
    if (type.getName().getValue().empty() || !contracts || contracts.empty())
      return operation->emitError("sec.named_contracts maps a nominal identity to its nonempty contract list");
    llvm::DenseSet<std::pair<StringRef, int64_t>> origins;
    for (Attribute item : contracts) {
      auto entry = dyn_cast<DictionaryAttr>(item);
      auto kind = entry ? entry.getAs<StringAttr>("kind") : StringAttr{};
      auto origin = entry ? entry.getAs<StringAttr>("origin") : StringAttr{};
      auto index = entry ? entry.getAs<IntegerAttr>("declaration_index") : IntegerAttr{};
      if (!entry || entry.size() != 3 || !kind || !origin || !index || origin.getValue().empty())
        return operation->emitError() << "sec.named_contracts entry of " << type.getName()
                                      << " needs exactly kind, origin and declaration_index";
      if (!isAdmittedContractKind(kind.getValue()))
        return operation->emitError() << "sec.named_contracts entry of " << type.getName()
                                      << " has unknown or unresolved contract kind \"" << kind.getValue() << "\"";
      if (index.getInt() < 0 || !origins.insert({origin.getValue(), index.getInt()}).second)
        return operation->emitError() << "sec.named_contracts entry of " << type.getName()
                                      << " has a negative or duplicate origin declaration index";
    }
  }
  return success();
}

} // namespace sec::detail

// A check reads the carrier of its constrained target, names an admitted
// kind that applies to that carrier and is a runtime check.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — §§ 3, 7;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 24, 26.
LogicalResult ContractCheckOp::verify() {
  if (failed(requireSchema18(*this)))
    return failure();
  auto target = dyn_cast<NamedType>(getContractTarget());
  if (!target)
    return emitOpError("contract_target must be a named type");
  Type carrier = namedIntegerCarrier(target);
  if (getValue().getType() != carrier)
    return emitOpError("checks a value of the carrier of its target");
  StringRef kind = getContractKind();
  if (!isAdmittedContractKind(kind))
    return emitOpError() << "has unknown or unresolved contract kind \"" << kind << "\"";
  if (!contractAppliesTo(kind, carrier))
    return emitOpError() << "contract kind " << kind << " does not apply to the carrier " << carrier;
  if (getContractOriginType().empty())
    return emitOpError("needs the declaring type");
  if (getContractDeclarationIndexAttr().getInt() < 0 || getContractPredicatePlanIdAttr().getInt() < 0)
    return emitOpError("declaration index and predicate plan must be non-negative");
  if (getContractProof() != "runtime-check")
    return emitOpError("contract_proof must be runtime-check; a proven contract has no check");
  return success();
}

// A validated construction builds a named type from its carrier with one
// ordered sequence entry per effective contract; each runtime entry names
// the check of the same contract over the same value.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v18.md — § 4;
// rules/mlir/packages/sec-mlir-dialect_package22.md — §§ 17-18, 23-24.
LogicalResult ContractValidatedNamedOp::verify() {
  if (failed(requireSchema18(*this)))
    return failure();
  auto target = dyn_cast<NamedType>(getResult().getType());
  if (!target || getValue().getType() != namedIntegerCarrier(target))
    return emitOpError("builds a named type from its carrier value");
  ArrayAttr sequence = getContractSequence();
  if (sequence.empty())
    return emitOpError("needs the ordered contract sequence of its type");
  unsigned next = 0;
  for (auto [position, item] : llvm::enumerate(sequence)) {
    auto entry = dyn_cast<DictionaryAttr>(item);
    auto index = entry ? entry.getAs<IntegerAttr>("index") : IntegerAttr{};
    auto kind = entry ? entry.getAs<StringAttr>("kind") : StringAttr{};
    auto proof = entry ? entry.getAs<StringAttr>("proof") : StringAttr{};
    if (!entry || entry.size() != 3 || !index || !kind || !proof)
      return emitOpError("sequence entries need exactly index, kind and proof");
    if (index.getInt() != int64_t(position))
      return emitOpError() << "sequence entry " << position << " is missing, duplicated or reordered";
    if (!isAdmittedContractKind(kind.getValue()))
      return emitOpError() << "sequence entry " << position << " has unknown or unresolved contract kind \""
                           << kind.getValue() << "\"";
    if (proof.getValue() == "proven-true")
      continue;
    if (proof.getValue() != "runtime-check")
      return emitOpError() << "sequence entry " << position << " has proof \"" << proof.getValue() << "\"";
    if (next >= getChecks().size())
      return emitOpError() << "runtime sequence entry " << position << " has no check operand";
    auto check = getChecks()[next++].getDefiningOp<ContractCheckOp>();
    if (!check || check.getContractTarget() != target ||
        check.getContractPredicatePlanIdAttr().getInt() != index.getInt() ||
        check.getContractKind() != kind.getValue())
      return emitOpError() << "runtime sequence entry " << position << " does not name the check of that contract";
    if (check.getValue() != getValue())
      return emitOpError() << "runtime sequence entry " << position << " checked another value";
  }
  if (next != getChecks().size())
    return emitOpError("has more check operands than runtime sequence entries");
  return success();
}
