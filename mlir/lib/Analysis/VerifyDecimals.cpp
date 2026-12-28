// The P21 decimal verification passes (sec-mlir-dialect_package21.md §§ 27-30,
// 33; dialect v17 §§ 6-11):
//   - sec-verify-decimal-values: a decimal value never passes through a
//     binary float, and no operation other than widen/convert changes the
//     decimal kind (decimal128 identity is never lost).
//     A value of a fixed-scale named decimal type (module table
//     sec.decimal_fixed_scales, MD-049) carries exactly its frozen scale:
//     its constants and statics, every nominal conversion into it and the
//     operands of a fixed-scale operation are proved on that grid.
//   - sec-verify-decimal-guards: the candidate of every checked decimal
//     operation is used only on its success edge, its reasons only on its
//     failure edge, also when the (candidate, failed, reasons) tuple is
//     forwarded to a join block first.
//   - sec-verify-decimal-conversions: an unchecked decimal.convert is a
//     proven-exact widening, never an unproved narrowing, and the failure
//     edge of a checked decimal conversion tests its reasons in priority
//     order and constructs exactly the matching ConversionError variants.

#include "sec/Analysis/Passes.h"
#include "ReferenceFacts.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/Dominance.h"
#include "mlir/Interfaces/CallInterfaces.h"
#include "mlir/Interfaces/ControlFlowInterfaces.h"
#include "sec/Dialect/Sec/SecAttributes.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/DenseSet.h"

namespace sec {
#define GEN_PASS_DEF_SECVERIFYDECIMALVALUES
#define GEN_PASS_DEF_SECVERIFYDECIMALGUARDS
#define GEN_PASS_DEF_SECVERIFYDECIMALCONVERSIONS
#include "sec/Analysis/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

// The decimal kind under named/distinct identity wrappers: 64, 128 or 0.
unsigned decimalKind(Type type) {
  while (true) {
    if (auto named = dyn_cast<sec::NamedType>(type)) {
      type = named.getBase();
      continue;
    }
    if (auto distinct = dyn_cast<sec::DistinctType>(type)) {
      type = distinct.getBase();
      continue;
    }
    break;
  }
  if (isa<sec::DecimalType>(type))
    return 64;
  if (isa<sec::Decimal128Type>(type))
    return 128;
  return 0;
}

bool isBinaryFloat(Type type) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  return isa<Float32Type, Float64Type, sec::FloatType>(type);
}

// Control transfer and calls forward values unchanged; they are no
// decimal intermediates.
bool forwardsValues(Operation *operation) {
  return isa<BranchOpInterface, CallOpInterface, RegionBranchTerminatorOpInterface>(operation) ||
         operation->hasTrait<OpTrait::ReturnLike>() ||
         operation->getName().getStringRef().starts_with("sec.call.");
}

// The frozen scale of a fixed-scale named decimal type, if the module table
// records one for its nominal identity (sec_mlir_dialect.md § 44(2)).
std::optional<int64_t> fixedScaleOf(DictionaryAttr table, Type type) {
  auto named = dyn_cast<sec::NamedType>(type);
  if (!table || !named)
    return std::nullopt;
  if (auto scale = table.getAs<IntegerAttr>(named.getIdentity().getValue()))
    return scale.getValue().getSExtValue();
  return std::nullopt;
}

std::optional<int64_t> integerConstant(Value value) {
  auto constant = value.getDefiningOp<sec::ConstIntOp>();
  int64_t number = 0;
  if (!constant || constant.getValue().getAsInteger(10, number))
    return std::nullopt;
  return number;
}

// Whether value provably carries scale `want`: a constant at that scale, the
// candidate of a fixed-scale operation or of a rescale/round to a constant
// scale, a scale-preserving operation over such a value, a value of a
// fixed-scale type with that scale, or a join all of whose incoming values
// prove it (a cycle is assumed to keep the scale its entries prove).
bool provesScale(DictionaryAttr table, Value value, int64_t want, llvm::DenseSet<Value> &visiting) {
  if (auto scale = fixedScaleOf(table, value.getType()))
    return *scale == want;
  if (auto argument = dyn_cast<BlockArgument>(value)) {
    Block *block = argument.getOwner();
    if (block->isEntryBlock() || !visiting.insert(value).second)
      return !block->isEntryBlock();
    unsigned index = argument.getArgNumber();
    for (Block *predecessor : block->getPredecessors()) {
      Operation *terminator = predecessor->getTerminator();
      SmallVector<Value> incoming;
      if (auto branch = dyn_cast<cf::BranchOp>(terminator)) {
        incoming.push_back(branch.getDestOperands()[index]);
      } else if (auto branch = dyn_cast<cf::CondBranchOp>(terminator)) {
        if (branch.getTrueDest() == block)
          incoming.push_back(branch.getTrueDestOperands()[index]);
        if (branch.getFalseDest() == block)
          incoming.push_back(branch.getFalseDestOperands()[index]);
      } else {
        return false;
      }
      for (Value forwarded : incoming)
        if (!provesScale(table, forwarded, want, visiting))
          return false;
    }
    return true;
  }
  Operation *producer = value.getDefiningOp();
  if (!producer || producer->getNumResults() == 0 || producer->getResult(0) != value)
    return false;
  if (auto constant = dyn_cast<sec::ConstDecimalOp>(producer))
    return constant.getScaleAttr().getValue().getSExtValue() == want;
  if (auto binary = dyn_cast<sec::DecimalBinaryCheckedOp>(producer))
    return binary.getFixedScaleAttr() && binary.getFixedScaleAttr().getValue().getSExtValue() == want;
  if (auto unary = dyn_cast<sec::DecimalUnaryOp>(producer)) {
    if (unary.getFixedScaleAttr())
      return unary.getFixedScaleAttr().getValue().getSExtValue() == want;
    return provesScale(table, unary.getValue(), want, visiting);
  }
  if (auto rescale = dyn_cast<sec::DecimalRescaleOp>(producer))
    return integerConstant(rescale.getScale()) == want;
  if (auto round = dyn_cast<sec::DecimalRoundToOp>(producer))
    return integerConstant(round.getScale()) == want;
  if (auto rounded = dyn_cast<sec::UnitRoundOp>(producer))
    return rounded.getFixedScaleAttr() && rounded.getFixedScaleAttr().getInt() == want;
  if (auto abs = dyn_cast<sec::DecimalAbsOp>(producer))
    return provesScale(table, abs.getValue(), want, visiting);
  if (auto widen = dyn_cast<sec::DecimalWidenOp>(producer))
    return provesScale(table, widen.getValue(), want, visiting);
  if (auto convert = dyn_cast<sec::DecimalConvertOp>(producer)) {
    Type source = convert.getValue().getType();
    if (decimalKind(source))
      return provesScale(table, convert.getValue(), want, visiting);
    return isa<IntegerType>(source) && want == 0;
  }
  if (auto named = dyn_cast<sec::NamedConvertOp>(producer))
    return provesScale(table, named.getValue(), want, visiting);
  return false;
}

// The first decimal leaf of a static initializer tree whose fixed-scale type
// records another scale, as (found, want); the tree follows the static
// component shapes (sec_mlir_dialect.md § 44(3)): struct fields and array
// elements in order, and the payload of the active union or Result variant.
std::optional<std::pair<int64_t, int64_t>> offGridStatic(DictionaryAttr table, Type type, Attribute value) {
  if (!value)
    return std::nullopt;
  if (auto want = fixedScaleOf(table, type)) {
    auto outer = dyn_cast<DictionaryAttr>(value);
    auto pair = outer ? outer.getAs<DictionaryAttr>("decimal") : DictionaryAttr{};
    auto scale = pair ? pair.getAs<IntegerAttr>("scale") : IntegerAttr{};
    if (scale && scale.getValue().getSExtValue() != *want)
      return std::make_pair(scale.getValue().getSExtValue(), *want);
    return std::nullopt;
  }
  while (true) {
    if (auto named = dyn_cast<sec::NamedType>(type)) {
      type = named.getBase();
      continue;
    }
    if (auto distinct = dyn_cast<sec::DistinctType>(type)) {
      type = distinct.getBase();
      continue;
    }
    break;
  }
  auto components = dyn_cast<ArrayAttr>(value);
  if (auto structType = dyn_cast<sec::StructType>(type)) {
    if (!components)
      return std::nullopt;
    for (auto [field, component] : llvm::zip(structType.getFields(), components))
      if (auto fieldAttr = dyn_cast<sec::StructFieldAttr>(field))
        if (auto found = offGridStatic(table, fieldAttr.getType(), component))
          return found;
    return std::nullopt;
  }
  if (auto arrayType = dyn_cast<sec::ArrayType>(type)) {
    if (!components)
      return std::nullopt;
    for (Attribute component : components)
      if (auto found = offGridStatic(table, arrayType.getElementType(), component))
        return found;
    return std::nullopt;
  }
  auto dictionary = dyn_cast<DictionaryAttr>(value);
  auto variant = dictionary ? dictionary.getAs<StringAttr>("variant") : StringAttr{};
  Attribute payload = dictionary ? dictionary.get("payload") : Attribute{};
  if (!variant || !payload)
    return std::nullopt;
  if (auto unionType = dyn_cast<sec::UnionType>(type)) {
    for (Attribute attribute : unionType.getVariants()) {
      auto declared = dyn_cast<sec::UnionVariantAttr>(attribute);
      if (!declared || declared.getName() != variant)
        continue;
      if (ArrayAttr fields = declared.getFields(); fields && !fields.empty()) {
        auto items = dyn_cast<ArrayAttr>(payload);
        if (!items)
          return std::nullopt;
        for (auto [field, item] : llvm::zip(fields, items))
          if (auto fieldAttr = dyn_cast<sec::UnionFieldAttr>(field))
            if (auto found = offGridStatic(table, fieldAttr.getType(), item))
              return found;
        return std::nullopt;
      }
      return declared.getPayload() ? offGridStatic(table, declared.getPayload(), payload) : std::nullopt;
    }
    return std::nullopt;
  }
  if (auto resultType = dyn_cast<sec::ResultType>(type))
    return offGridStatic(table, variant.getValue() == "Ok" ? resultType.getSuccessType() : resultType.getErrorType(), payload);
  return std::nullopt;
}

// MD-049 § 44(2): constants, statics and nominal conversions of a fixed-scale
// type and the operands of a fixed-scale operation stay on the frozen grid;
// an unproved nominal conversion into such a type is an unchecked cast.
LogicalResult verifyFixedScales(ModuleOp module) {
  auto table = module->getAttrOfType<DictionaryAttr>("sec.decimal_fixed_scales");
  if (!table)
    return success();
  WalkResult result = module.walk([&](Operation *operation) {
    llvm::DenseSet<Value> visiting;
    if (auto constant = dyn_cast<sec::ConstDecimalOp>(operation)) {
      auto want = fixedScaleOf(table, constant.getResult().getType());
      int64_t scale = constant.getScaleAttr().getValue().getSExtValue();
      if (want && scale != *want) {
        constant.emitOpError() << "constant of a fixed-scale type has scale " << scale << ", want " << *want;
        return WalkResult::interrupt();
      }
    } else if (auto global = dyn_cast<sec::StaticGlobalOp>(operation)) {
      if (auto found = offGridStatic(table, global.getType(), operation->getAttr("sec.static_initializer"))) {
        global.emitOpError() << "static of a fixed-scale type has scale " << found->first << ", want " << found->second;
        return WalkResult::interrupt();
      }
    } else if (auto convert = dyn_cast<sec::NamedConvertOp>(operation)) {
      auto want = fixedScaleOf(table, convert.getResult().getType());
      if (want && !provesScale(table, convert.getValue(), *want, visiting)) {
        convert.emitOpError() << "converts into fixed-scale " << cast<sec::NamedType>(convert.getResult().getType()).getIdentity()
                              << " without proving scale " << *want;
        return WalkResult::interrupt();
      }
    } else if (isa<sec::DecimalBinaryCheckedOp, sec::DecimalUnaryOp>(operation)) {
      auto fixed = operation->getAttrOfType<IntegerAttr>("fixed_scale");
      if (!fixed)
        return WalkResult::advance();
      int64_t want = fixed.getValue().getSExtValue();
      for (Value operand : operation->getOperands())
        if (!provesScale(table, operand, want, visiting)) {
          operation->emitOpError() << "fixed-scale operand is not proved at scale " << want;
          return WalkResult::interrupt();
        }
    }
    return WalkResult::advance();
  });
  return failure(result.wasInterrupted());
}

// § 30: no decimal value becomes or comes from a binary float, and only an
// explicit widening or conversion changes the decimal kind.
LogicalResult verifyValues(ModuleOp module) {
  WalkResult result = module.walk([&](Operation *operation) {
    if (forwardsValues(operation))
      return WalkResult::advance();
    // § 39: every decimal semantic operation keeps its source provenance;
    // failures and diagnostics point back at the source expression.
    if (isa<sec::DecimalBinaryCheckedOp, sec::DecimalUnaryOp, sec::DecimalRescaleOp, sec::DecimalRoundToOp,
            sec::DecimalAbsOp, sec::DecimalConvertOp, sec::DecimalToIntegerOp, sec::DecimalToFloatOp, sec::UnitRoundOp>(operation) &&
        isa<UnknownLoc>(operation->getLoc())) {
      operation->emitOpError("decimal operation has no source provenance");
      return WalkResult::interrupt();
    }
    unsigned operandKind = 0, resultKind = 0;
    bool floatOperand = false, floatResult = false;
    for (Value operand : operation->getOperands()) {
      operandKind = std::max(operandKind, decimalKind(operand.getType()));
      floatOperand |= isBinaryFloat(operand.getType());
    }
    for (Value value : operation->getResults()) {
      resultKind = std::max(resultKind, decimalKind(value.getType()));
      floatResult |= isBinaryFloat(value.getType());
    }
    // The explicit conversions decimal.to_float, unit.round and
    // decimal.convert from a float are the one sanctioned boundary (types.md § 25): they convert
    // the exact value, never pass it through an intermediate float.
    bool explicitFloatConversion =
        isa<sec::DecimalToFloatOp, sec::UnitRoundOp>(operation) ||
        (isa<sec::DecimalConvertOp>(operation) && floatOperand);
    if (!explicitFloatConversion && ((operandKind && floatResult) || (floatOperand && resultKind))) {
      operation->emitOpError("decimal values never pass through a binary float");
      return WalkResult::interrupt();
    }
    if (operandKind && resultKind && operandKind != resultKind &&
        !isa<sec::DecimalWidenOp, sec::DecimalConvertOp, sec::UnitRoundOp>(operation)) {
      operation->emitOpError("changes the decimal kind; only decimal.widen, decimal.convert or unit.round may");
      return WalkResult::interrupt();
    }
    return WalkResult::advance();
  });
  return failure(result.wasInterrupted());
}

// The (candidate, failed, reasons) results of a checked decimal operation.
struct CheckedTuple {
  Value candidate, failed;
  SmallVector<Value> reasons;
};

std::optional<CheckedTuple> checkedTuple(Operation *operation) {
  if (!isa<sec::DecimalBinaryCheckedOp, sec::DecimalUnaryOp, sec::DecimalRescaleOp, sec::DecimalRoundToOp,
           sec::DecimalAbsOp, sec::DecimalConvertOp, sec::DecimalToIntegerOp, sec::DecimalToFloatOp, sec::UnitRoundOp>(operation) ||
      operation->getNumResults() < 2)
    return std::nullopt;
  CheckedTuple tuple{operation->getResult(0), operation->getResult(1), {}};
  for (Value reason : operation->getResults().drop_front(2))
    tuple.reasons.push_back(reason);
  return tuple;
}

// Maps a forwarded tuple through branch to its destination arguments; the
// failed flag must travel with the candidate.
std::optional<CheckedTuple> forwardTuple(cf::BranchOp branch, const CheckedTuple &tuple) {
  auto position = [&](Value value) -> std::optional<unsigned> {
    for (auto [index, operand] : llvm::enumerate(branch.getDestOperands()))
      if (operand == value)
        return index;
    return std::nullopt;
  };
  auto failed = position(tuple.failed);
  auto candidate = position(tuple.candidate);
  if (!failed || !candidate)
    return std::nullopt;
  Block *dest = branch.getDest();
  CheckedTuple forwarded{dest->getArgument(*candidate), dest->getArgument(*failed), {}};
  for (Value reason : tuple.reasons) {
    auto index = position(reason);
    if (!index)
      return std::nullopt;
    forwarded.reasons.push_back(dest->getArgument(*index));
  }
  return forwarded;
}

// § 39: only the success edge consumes the candidate and only the failure
// edge the reasons; a tuple may first join through block arguments.
LogicalResult verifyGuards(func::FuncOp function) {
  DominanceInfo dominance(function);
  WalkResult result = function.walk([&](Operation *operation) {
    std::optional<CheckedTuple> start = checkedTuple(operation);
    if (!start)
      return WalkResult::advance();
    SmallVector<CheckedTuple> worklist{*start};
    llvm::DenseSet<Value> visited;
    while (!worklist.empty()) {
      CheckedTuple tuple = worklist.pop_back_val();
      if (!visited.insert(tuple.candidate).second)
        continue;
      auto forwarded = [&](Operation *user) {
        auto branch = dyn_cast<cf::BranchOp>(user);
        if (!branch)
          return false;
        std::optional<CheckedTuple> next = forwardTuple(branch, tuple);
        if (next)
          worklist.push_back(*next);
        return next.has_value();
      };
      // The guarding branch itself may pass the candidate to its success
      // successor and the reasons to its failure successor.
      auto passedOn = [&](Operation *user, Value value, bool trueEdge) {
        auto branch = dyn_cast<cf::CondBranchOp>(user);
        if (!branch || branch.getCondition() != tuple.failed)
          return false;
        bool wrong = llvm::is_contained(trueEdge ? branch.getFalseDestOperands() : branch.getTrueDestOperands(), value);
        return !wrong && llvm::is_contained(trueEdge ? branch.getTrueDestOperands() : branch.getFalseDestOperands(), value);
      };
      for (Operation *user : tuple.candidate.getUsers())
        if (!sec::detail::guardedBy(dominance, tuple.failed, false, user) && !passedOn(user, tuple.candidate, false) &&
            !forwarded(user)) {
          operation->emitOpError("decimal candidate must be confined to the success edge");
          return WalkResult::interrupt();
        }
      for (Value reason : tuple.reasons)
        for (Operation *user : reason.getUsers())
          if (!sec::detail::guardedBy(dominance, tuple.failed, true, user) && !passedOn(user, reason, true) &&
              !forwarded(user)) {
            operation->emitOpError("decimal failure reasons may only be used on the failure edge");
            return WalkResult::interrupt();
          }
    }
    return WalkResult::advance();
  });
  return failure(result.wasInterrupted());
}

// The union identity and variant name a block constructs first, if any.
std::optional<std::pair<StringRef, StringRef>> constructedVariant(Block *block) {
  auto construct = dyn_cast<sec::UnionConstructOp>(&block->front());
  if (!construct)
    return std::nullopt;
  auto union_ = dyn_cast<sec::UnionType>(construct.getResult().getType());
  if (!union_)
    return std::nullopt;
  for (Attribute attribute : union_.getVariants()) {
    auto variant = cast<sec::UnionVariantAttr>(attribute);
    if (variant.getIndex() == construct.getVariant())
      return std::make_pair(union_.getIdentity().getValue(), variant.getName().getValue());
  }
  return std::nullopt;
}

// The conditional branch that guards a checked tuple: immediately after the
// operation, or the first operation of the block a branch forwards it to.
std::optional<std::pair<cf::CondBranchOp, CheckedTuple>> guardOf(Operation *operation, CheckedTuple tuple) {
  if (auto branch = dyn_cast_or_null<cf::CondBranchOp>(operation->getNextNode()))
    if (branch.getCondition() == tuple.failed)
      return std::make_pair(branch, tuple);
  for (int hop = 0; hop < 4; ++hop) {
    std::optional<CheckedTuple> next;
    for (Operation *user : tuple.failed.getUsers())
      if (auto forward = dyn_cast<cf::BranchOp>(user))
        if ((next = forwardTuple(forward, tuple)))
          break;
    if (!next)
      return std::nullopt;
    tuple = *next;
    Block *block = cast<BlockArgument>(tuple.failed).getOwner();
    if (auto branch = dyn_cast<cf::CondBranchOp>(&block->front()))
      if (branch.getCondition() == tuple.failed)
        return std::make_pair(branch, tuple);
  }
  return std::nullopt;
}

// § 33: an unchecked decimal.convert is exact by its types; a checked
// conversion maps each reason to its ConversionError variant in order.
LogicalResult verifyConversions(ModuleOp module) {
  WalkResult result = module.walk([&](Operation *operation) {
    if (auto convert = dyn_cast<sec::DecimalConvertOp>(operation); convert && convert.getFlags().empty()) {
      unsigned target = decimalKind(convert.getResult().getType());
      Type source = convert.getValue().getType();
      if (unsigned kind = decimalKind(source); kind > target) {
        convert.emitOpError("narrowing decimal128 to decimal needs its PrecisionLoss check");
        return WalkResult::interrupt();
      }
      // A float source is exact only for a known constant (Sema's proof).
      if (isBinaryFloat(source) && !convert.getValue().getDefiningOp<sec::ConstFloatOp>()) {
        convert.emitOpError("a binary-float source needs its NonFinite and PrecisionLoss checks");
        return WalkResult::interrupt();
      }
      if (auto integer = dyn_cast<IntegerType>(source)) {
        unsigned magnitude = integer.getWidth() - (integer.isUnsigned() ? 0 : 1);
        if (magnitude > target - 1) {
          convert.emitOpError("an integer wider than the decimal coefficient needs its PrecisionLoss check");
          return WalkResult::interrupt();
        }
      }
      return WalkResult::advance();
    }
    if (auto toFloat = dyn_cast<sec::DecimalToFloatOp>(operation); toFloat && toFloat.getFlags().empty()) {
      if (!toFloat.getValue().getDefiningOp<sec::ConstDecimalOp>()) {
        toFloat.emitOpError("a runtime decimal needs its OutOfRange check");
        return WalkResult::interrupt();
      }
      return WalkResult::advance();
    }
    if (auto round = dyn_cast<sec::UnitRoundOp>(operation); round && round.getFlags().empty()) {
      // Sema proves an integer interval or the range of a float format; a
      // decimal only keeps its value in a type that is at least as wide.
      Type source = round.getValue().getType(), candidate = round.getCandidate().getType();
      unsigned kind = decimalKind(source);
      bool widened = kind && !round.getFixedScaleAttr() && decimalKind(candidate) >= kind && round.getFactor() == "1" && round.getOffset() == "0";
      if ((kind && !widened) || (isBinaryFloat(source) && !isBinaryFloat(candidate))) {
        round.emitOpError("a runtime decimal or binary-float source needs its failure checks");
        return WalkResult::interrupt();
      }
      return WalkResult::advance();
    }
    if (!isa<sec::DecimalConvertOp, sec::DecimalToIntegerOp, sec::DecimalToFloatOp, sec::UnitRoundOp>(operation))
      return WalkResult::advance();
    std::optional<CheckedTuple> tuple = checkedTuple(operation);
    auto failures = operation->getAttrOfType<ArrayAttr>("failures");
    if (!tuple || !failures || failures.size() != tuple->reasons.size()) {
      operation->emitOpError("checked decimal conversion needs one reason flag per failure");
      return WalkResult::interrupt();
    }
    auto guard = guardOf(operation, *tuple);
    if (!guard) {
      operation->emitOpError("checked decimal conversion requires a branch on its failed flag");
      return WalkResult::interrupt();
    }
    auto [branch, guarded] = *guard;
    Block *block = branch.getTrueDest();
    for (unsigned index = 0; index < failures.size(); ++index) {
      Block *reasonBlock = block;
      if (index + 1 < failures.size()) {
        auto dispatch = dyn_cast<cf::CondBranchOp>(&block->front());
        if (!dispatch || dispatch.getCondition() != guarded.reasons[index]) {
          operation->emitOpError("the failure edge must test the reasons in priority order");
          return WalkResult::interrupt();
        }
        reasonBlock = dispatch.getTrueDest();
        block = dispatch.getFalseDest();
      }
      auto constructed = constructedVariant(reasonBlock);
      StringRef failure = cast<StringAttr>(failures[index]).getValue();
      if (!constructed)
        continue;
      if (!constructed->first.ends_with("::ConversionError")) {
        operation->emitOpError("the failure edge must construct ConversionError, not ") << constructed->first;
        return WalkResult::interrupt();
      }
      if (constructed->second != failure) {
        operation->emitOpError("reason ") << failure << " maps to ConversionError." << constructed->second;
        return WalkResult::interrupt();
      }
    }
    return WalkResult::advance();
  });
  return failure(result.wasInterrupted());
}

class VerifyDecimalValuesPass final
    : public sec::impl::SecVerifyDecimalValuesBase<VerifyDecimalValuesPass> {
  void runOnOperation() override {
    if (failed(verifyValues(getOperation())) || failed(verifyFixedScales(getOperation())))
      signalPassFailure();
  }
};

class VerifyDecimalGuardsPass final
    : public sec::impl::SecVerifyDecimalGuardsBase<VerifyDecimalGuardsPass> {
  void runOnOperation() override {
    if (failed(verifyGuards(getOperation())))
      signalPassFailure();
  }
};

class VerifyDecimalConversionsPass final
    : public sec::impl::SecVerifyDecimalConversionsBase<VerifyDecimalConversionsPass> {
  void runOnOperation() override {
    if (failed(verifyConversions(getOperation())))
      signalPassFailure();
  }
};
} // namespace

// Register the P21 decimal verification boundary (package21 § 33).
std::unique_ptr<Pass> sec::createSecVerifyDecimalValuesPass() {
  return std::make_unique<VerifyDecimalValuesPass>();
}

std::unique_ptr<Pass> sec::createSecVerifyDecimalGuardsPass() {
  return std::make_unique<VerifyDecimalGuardsPass>();
}

std::unique_ptr<Pass> sec::createSecVerifyDecimalConversionsPass() {
  return std::make_unique<VerifyDecimalConversionsPass>();
}
