#include "llvm/ADT/StringSwitch.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "OperationContracts.h"
#include "RegisterContracts.h"
#include "StaticDecimalInitializers.h"

#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/APInt.h"
#include "llvm/ADT/STLExtras.h"
#include "llvm/ADT/StringExtras.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/IR/BuiltinAttributes.h"
#include "mlir/IR/BuiltinTypes.h"
#include "mlir/IR/SymbolTable.h"
#include "mlir/IR/BuiltinOps.h"

#include <cctype>

using namespace mlir;
using namespace sec;
using namespace sec::detail;

#define GET_OP_CLASSES
#include "sec/Dialect/Sec/SecOps.cpp.inc"

namespace {

Type unwrapIdentityType(Type type) {
  while (true) {
    if (auto named = dyn_cast<NamedType>(type)) {
      type = named.getBase();
      continue;
    }
    if (auto distinct = dyn_cast<DistinctType>(type)) {
      type = distinct.getBase();
      continue;
    }
    return type;
  }
}

struct ParsedInteger {
  APInt magnitude;
  bool negative;
};

FailureOr<ParsedInteger> parseDecimalInteger(StringRef spelling) {
  bool negative = spelling.consume_front("-");
  spelling.consume_front("+");
  if (spelling.empty() ||
      !llvm::all_of(spelling, [](char value) {
        return std::isdigit(static_cast<unsigned char>(value));
      }))
    return failure();
  unsigned bits = std::max(1u, APInt::getBitsNeeded(spelling, 10));
  return ParsedInteger{APInt(bits, spelling, 10), negative};
}

bool fitsSigned(const ParsedInteger &value, unsigned width) {
  if (width == 0)
    return false;
  unsigned activeBits = value.magnitude.getActiveBits();
  if (!value.negative)
    return activeBits <= width - 1;
  if (activeBits < width)
    return true;
  return activeBits == width && value.magnitude.isPowerOf2();
}

bool fitsUnsigned(const ParsedInteger &value, unsigned width) {
  return !value.negative && value.magnitude.getActiveBits() <= width;
}

LogicalResult verifyUnaryInteger(Operation *operation, Value operand,
                                 Value result) {
  if (!isBuiltinIntegerSemanticType(namedIntegerCarrier(operand.getType())))
    return operation->emitOpError("operand must be a builtin Sec integer semantic type");
  if (operand.getType() != result.getType())
    return operation->emitOpError("operand and result types must match exactly");
  return success();
}

LogicalResult verifyBinaryInteger(Operation *operation, Value left, Value right,
                                  Value result) {
  if (!isBuiltinIntegerSemanticType(namedIntegerCarrier(left.getType())))
    return operation->emitOpError("operands must have a builtin Sec integer semantic type");
  if (left.getType() != right.getType() || left.getType() != result.getType())
    return operation->emitOpError("operand and result types must match exactly");
  return success();
}

int64_t schemaVersion(Operation *operation) {
  if (auto module = operation->getParentOfType<ModuleOp>())
    if (auto version = module->getAttrOfType<IntegerAttr>("sec.dialect_version"))
      return version.getInt();
  return 0;
}

LogicalResult verifyCheckedResultTuple(Operation *operation, Value operand) {
  const unsigned expected = schemaVersion(operation) >= 5 ? 3 : 2;
  if (operation->getNumResults() != expected)
    return operation->emitOpError()
           << "schema " << schemaVersion(operation) << " requires " << expected
           << " checked results";
  if (operand.getType() != operation->getResult(0).getType())
    return operation->emitOpError("operand and result types must match exactly");
  auto failed = dyn_cast<IntegerType>(operation->getResult(1).getType());
  if (!failed || failed.getWidth() != 1)
    return operation->emitOpError("failed result must be i1");
  if (expected == 3 &&
      !isa<ArithmeticFailureReasonType>(operation->getResult(2).getType()))
    return operation->emitOpError(
        "reason result must be !sec.arithmetic_failure_reason");
  return success();
}

LogicalResult verifyIntegerResult(Operation *operation, StringAttr valueAttr,
                                  Type resultType) {
  auto parsed = parseDecimalInteger(valueAttr.getValue());
  if (failed(parsed))
    return operation->emitOpError("value must be a base-10 integer string");

  Type base = unwrapIdentityType(resultType);
  if (isa<IntType>(base))
    return success();
  if (isa<UIntType, CharType, RuneType>(base)) {
    if (parsed->negative)
      return operation->emitOpError("unsigned result cannot contain a negative value");
    return success();
  }
  auto integer = dyn_cast<IntegerType>(base);
  if (!integer || integer.getWidth() == 1)
    return operation->emitOpError("result must have a Sec integer semantic type");
  if (integer.isUnsigned() && parsed->negative)
    return operation->emitOpError(
        "unsigned result cannot contain a negative value");
  bool fits = integer.isSigned()
                  ? fitsSigned(*parsed, integer.getWidth())
                  : integer.isUnsigned()
                        ? fitsUnsigned(*parsed, integer.getWidth())
                        : parsed->negative
                              ? fitsSigned(*parsed, integer.getWidth())
                              : fitsUnsigned(*parsed, integer.getWidth());
  if (!fits)
    return operation->emitOpError("integer value is not representable by result type");
  return success();
}

LogicalResult verifyStoragePair(Operation *operation, Value storage,
                                Value value) {
  auto storageType = dyn_cast<StorageType>(storage.getType());
  if (!storageType)
    return operation->emitOpError("storage operand must have !sec.storage type");
  if (storageType.getElementType() != value.getType())
    return operation->emitOpError("storage element and value types must match exactly");
  return success();
}

// Ordinary arguments are copied trivially; a direct reference argument is
// passed with the action of its reference kind (schema 11,
// sec-mlir-dialect_package15.md sections 59-60 and 87). A schema-12 slice is
// a bounded reference and reuses the same actions (sec_mlir_dialect.md v12.5;
// sec-mlir-dialect_package16.md sections 64-65); the type itself is gated to
// schema 12 elsewhere.
LogicalResult verifyArgumentActions(Operation *operation, unsigned arity,
                                    bool foreign = false) {
  auto actions = operation->getAttrOfType<ArrayAttr>("sec.argument_actions");
  if (!actions)
    return operation->emitOpError("requires sec.argument_actions array attribute");
  if (actions.size() != arity)
    return operation->emitOpError("argument action count must equal operand count");
  for (auto [action, operand] : llvm::zip(actions, operation->getOperands())) {
    if (failed(verifyHardwareInstanceCopy(operation, operand.getType())))
      return failure();
    auto string = dyn_cast<StringAttr>(action);
    StringRef expected = "copy-trivial";
    if (isa<RefType, SliceType, StringViewType>(operand.getType()))
      expected = "shared-reference";
    else if (isa<RefMutType, SliceMutType>(operand.getType()))
      expected = "mutable-reference";
    // P19 section 108: the forwarded hidden allocation context.
    else if (isa<AllocContextType>(operand.getType()))
      expected = "allocation-context";
    // Schema 13 lets an ordinary value transfer ownership into the callee
    // (rules/mlir/dialect-versions/sec_mlir_dialect_v13.md, section 25).
    auto module = operation->getParentOfType<ModuleOp>();
    auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
    // A foreign call never consumes an owned value: foreign consumption needs
    // FFI ownership contract metadata that does not exist, and ownership
    // moves to foreign code only through an owning Sec wrapper (section 25;
    // rules/platform/ffi.md sections 35-36).
    if (string && string.getValue() == "move" && foreign)
      return operation->emitOpError(
          "foreign call cannot consume an owned argument: ownership transfer "
          "to foreign code goes through an owning Sec wrapper");
    if (string && string.getValue() == "move" && expected == "copy-trivial" && version && version.getInt() >= 13)
      continue;
    if (!string || string.getValue() != expected)
      return operation->emitOpError()
             << "argument action must be " << expected
             << ": copy-trivial for ordinary values, shared-reference for !sec.ref and !sec.slice, mutable-reference for !sec.ref_mut and !sec.slice_mut";
    if (expected == "copy-trivial" &&
        failed(verifyExclusiveReferenceCopy(operation, operand.getType())))
      return failure();
  }
  return success();
}

template <typename CallOp>
LogicalResult verifyCall(CallOp call, bool requireExtern) {
  auto target = SymbolTable::lookupNearestSymbolFrom<func::FuncOp>(
      call, call.getCalleeAttr());
  if (!target)
    return call.emitOpError("callee must resolve to func.func");
  auto externAttr = target->template getAttrOfType<BoolAttr>("sec.extern");
  if (!externAttr)
    return call.emitOpError("callee func.func requires sec.extern");
  if (externAttr.getValue() != requireExtern)
    return call.emitOpError(requireExtern
                                ? "foreign call target must be extern"
                                : "direct call target must not be extern");
  FunctionType signature = target.getFunctionType();
  // A C variadic callee takes more operands than its declaration names
  // (ffi.md §§ 26-27).
  auto variadic = target->template getAttrOfType<BoolAttr>("sec.c_variadic");
  if (variadic && variadic.getValue() ? call->getNumOperands() < signature.getNumInputs() : call->getNumOperands() != signature.getNumInputs())
    return call.emitOpError("operand types must match callee inputs");
  if (!llvm::equal(call->getOperands().take_front(signature.getNumInputs()).getTypes(), signature.getInputs()))
    return call.emitOpError("operand types must match callee inputs");
  if (!llvm::equal(call->getResultTypes(), signature.getResults()))
    return call.emitOpError("result types must match callee results");
  return verifyArgumentActions(call, call->getNumOperands(), requireExtern);
}

} // namespace

LogicalResult ConstIntOp::verify() {
  return verifyIntegerResult(*this, getValueAttr(), getResult().getType());
}

LogicalResult ConstBoolOp::verify() {
  Type base = unwrapIdentityType(getResult().getType());
  auto integer = dyn_cast<IntegerType>(base);
  if (!integer || integer.getWidth() != 1)
    return emitOpError("result must be i1 or an identity wrapper over i1");
  return success();
}

LogicalResult ConstFloatOp::verify() {
  if (getLexeme().empty())
    return emitOpError("lexeme must not be empty");
  // P20 sections 73-74 (schema 16): a float constant carries its canonical
  // bit pattern; the lexeme is provenance only.
  auto module = (*this)->getParentOfType<ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr{};
  if (version && version.getInt() >= 16 && !getBitsAttr() && !getWideBitsAttr())
    return emitOpError("schema 16 requires the canonical bits of every float constant");
  Type base = unwrapIdentityType(getResult().getType());
  if (isWideFloat(base)) {
    if (getBitsAttr() || !canonicalBits(cast<mlir::FloatType>(base)))
      return emitOpError() << "a constant of " << base << " requires its hexadecimal wide_bits pattern within its format";
    return success();
  }
  if (getWideBitsAttr())
    return emitOpError("wide_bits belongs to f80 and f128");
  if (isa<sec::FloatType>(base))
    return success();
  auto builtin = dyn_cast<mlir::FloatType>(base);
  if (!builtin || (builtin.getWidth() != 32 && builtin.getWidth() != 64))
    return emitOpError("result must be !sec.float, f32, f64, f80, or f128");
  if (auto bits = getBitsAttr(); bits && builtin.getWidth() == 32 &&
      (bits.getInt() < 0 || bits.getInt() > 0xFFFFFFFFLL))
    return emitOpError("binary32 constant bits must fit in 32 bits");
  return success();
}

// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 17.
std::optional<llvm::APInt> ConstFloatOp::canonicalBits(mlir::FloatType format) {
  if (IntegerAttr bits = getBitsAttr(); bits && !isWideFloat(format))
    return llvm::APInt(64, static_cast<uint64_t>(bits.getInt())).zextOrTrunc(format.getWidth());
  StringAttr wide = getWideBitsAttr();
  if (!wide || !isWideFloat(format))
    return std::nullopt;
  StringRef digits = wide.getValue();
  llvm::APInt value;
  if (!digits.consume_front("0x") || digits.empty() || digits.getAsInteger(16, value) ||
      value.getActiveBits() > format.getWidth())
    return std::nullopt;
  return value.zextOrTrunc(format.getWidth());
}

// float, float32, float64 and C's wide long double, before or after scalar
// layout.
static bool isSecFloatSemanticType(Type type) {
  Type base = unwrapIdentityType(type);
  if (isa<sec::FloatType>(base))
    return true;
  return isBinaryFloat(base);
}

LogicalResult FloatNegOp::verify() {
  if (!isSecFloatSemanticType(getValue().getType()) ||
      getValue().getType() != getResult().getType())
    return emitOpError("operand and result must have the same Sec float type");
  return success();
}

LogicalResult FloatBinaryOp::verify() {
  if (!isOneOf(getKind(), {"add", "sub", "mul", "div", "rem"}))
    return emitOpError("kind must be add, sub, mul, div, or rem");
  if (!isSecFloatSemanticType(getLeft().getType()) ||
      getLeft().getType() != getRight().getType() ||
      getLeft().getType() != getResult().getType())
    return emitOpError("operands and result must have the same Sec float type");
  return success();
}

LogicalResult FloatCmpOp::verify() {
  if (!isOneOf(getPredicate(), {"eq", "ne", "lt", "le", "gt", "ge"}))
    return emitOpError("invalid floating comparison predicate");
  if (!isSecFloatSemanticType(getLeft().getType()) ||
      getLeft().getType() != getRight().getType())
    return emitOpError("operands must have the same Sec float type");
  return success();
}

LogicalResult FloatToBoolOp::verify() {
  if (!isSecFloatSemanticType(getValue().getType()))
    return emitOpError("operand must be a Sec float type");
  return success();
}

LogicalResult FloatAbsOp::verify() {
  if (!isSecFloatSemanticType(getValue().getType()) ||
      getValue().getType() != getResult().getType())
    return emitOpError("operand and result must have the same Sec float type");
  return success();
}

static LogicalResult verifyFloatExtremum(Operation *op, Value left,
                                         Value right, Value result) {
  if (!isSecFloatSemanticType(left.getType()) ||
      left.getType() != right.getType() || left.getType() != result.getType())
    return op->emitOpError(
        "operands and result must have the same Sec float type");
  return success();
}

LogicalResult FloatMinimumOp::verify() {
  return verifyFloatExtremum(*this, getLeft(), getRight(), getResult());
}

LogicalResult FloatMaximumOp::verify() {
  return verifyFloatExtremum(*this, getLeft(), getRight(), getResult());
}

LogicalResult FloatClassifyOp::verify() {
  if (!isOneOf(getKind(), {"finite", "infinite", "nan", "normal", "subnormal"}))
    return emitOpError(
        "kind must be finite, infinite, nan, normal, or subnormal");
  if (!isSecFloatSemanticType(getValue().getType()))
    return emitOpError("operand must have a Sec float type");
  return success();
}

LogicalResult FloatRoundOp::verify() {
  if (!isOneOf(getKind(), {"floor", "ceiling", "truncate", "nearest-even",
                           "nearest-away", "away-from-zero"}))
    return emitOpError("kind must be floor, ceiling, truncate, nearest-even, "
                       "nearest-away, or away-from-zero");
  if (!isSecFloatSemanticType(getValue().getType()) ||
      getValue().getType() != getResult().getType())
    return emitOpError("operand and result must have the same Sec float type");
  return success();
}

LogicalResult FloatClampCheckedOp::verify() {
  Type type = getValue().getType();
  if (!isSecFloatSemanticType(type) || getMinimum().getType() != type ||
      getMaximum().getType() != type || getResult().getType() != type)
    return emitOpError(
        "value, bounds and result must have the same Sec float type");
  return success();
}

LogicalResult FloatPropertyOp::verify() {
  if (!isOneOf(getKind(), {"min", "max", "epsilon", "infinity",
                           "negative-infinity", "nan"}))
    return emitOpError("kind must be min, max, epsilon, infinity, "
                       "negative-infinity, or nan");
  if (!isSecFloatSemanticType(getResult().getType()))
    return emitOpError("result must have a Sec float type");
  return success();
}

LogicalResult ConstDecimalOp::verify() {
  if (failed(parseDecimalInteger(getCoefficient())))
    return emitOpError("coefficient must be a base-10 integer string");
  // The scale is a signed i32 over its whole domain (dialect v3 § 22;
  // MD-066: negative decimal scales are legal). The non-negative scale of
  // schema v2 (dialect v2 § 21) stays local to modules declaring schema 2
  // (sec_mlir_dialect.md § 44(1)); it never constrains a current module.
  if (getScaleAttr().getValue().isNegative())
    if (auto module = (*this)->getParentOfType<ModuleOp>())
      if (auto version = module->getAttrOfType<IntegerAttr>("sec.dialect_version");
          version && version.getInt() == 2)
        return emitOpError("schema 2 requires a non-negative decimal scale (dialect v2 section 21)");
  if (getLexeme().empty())
    return emitOpError("lexeme must not be empty");
  Type carrier = unwrapIdentityType(getResult().getType());
  if (!isa<DecimalType, Decimal128Type>(carrier))
    return emitOpError(
        "result must be !sec.decimal, !sec.decimal128, or an identity wrapper");
  // The coefficient is a signed 64- or 128-bit integer (layout.md section 19,
  // package21 section 27): a constant never widens or wraps silently.
  if (!fitsSigned(*parseDecimalInteger(getCoefficient()), isa<DecimalType>(carrier) ? 64 : 128))
    return emitOpError("coefficient does not fit the signed ")
           << (isa<DecimalType>(carrier) ? 64 : 128) << "-bit decimal coefficient";
  return success();
}

LogicalResult ConstStringOp::verify() {
  if (!isa<StringType>(unwrapIdentityType(getResult().getType())))
    return emitOpError("result must be !sec.string or an identity wrapper");
  return success();
}

LogicalResult StorageDeclareOp::verify() {
  if (!isa<StorageType>(getStorage().getType()))
    return emitOpError("result must have !sec.storage type");
  auto id = (*this)->getAttrOfType<IntegerAttr>("sec.storage_id");
  auto idType = id ? dyn_cast<IntegerType>(id.getType()) : IntegerType{};
  if (!id || !idType || idType.getWidth() != 32 || id.getInt() <= 0)
    return emitOpError("sec.storage_id must be a positive i32 integer");
  auto name = (*this)->getAttrOfType<StringAttr>("sec.source_name");
  auto synthesized = (*this)->getAttrOfType<BoolAttr>("sec.synthesized");
  if (!name || (name.getValue().empty() &&
                (!synthesized || !synthesized.getValue())))
    return emitOpError("sec.source_name must be non-empty unless synthesized");
  auto storageClass =
      (*this)->getAttrOfType<StringAttr>("sec.storage_class");
  if (!storageClass || storageClass.getValue() != "local-automatic")
    return emitOpError("sec.storage_class must be local-automatic");
  if (!(*this)->getAttrOfType<BoolAttr>("sec.mutable"))
    return emitOpError("requires sec.mutable boolean attribute");
  return success();
}

LogicalResult StorageInitOp::verify() {
  return verifyStoragePair(*this, getStorage(), getValue());
}

LogicalResult StorageLoadOp::verify() {
  if (failed(verifyHardwareInstanceCopy(*this, getResult().getType())) ||
      failed(verifyExclusiveReferenceCopy(*this, getResult().getType())))
    return failure();
  auto storageType = dyn_cast<StorageType>(getStorage().getType());
  if (!storageType)
    return emitOpError("operand must have !sec.storage type");
  if (storageType.getElementType() != getResult().getType())
    return emitOpError("storage element and result types must match exactly");
  return success();
}

LogicalResult StorageStoreOp::verify() {
  return verifyStoragePair(*this, getStorage(), getValue());
}

LogicalResult CallDirectOp::verify() { return verifyCall(*this, false); }

LogicalResult CallForeignOp::verify() { return verifyCall(*this, true); }

LogicalResult IntUnaryPlusOp::verify() {
  return verifyUnaryInteger(*this, getValue(), getResult());
}

LogicalResult IntNegCheckedOp::verify() {
  if (!isSignedIntegerSemanticType(namedIntegerCarrier(getValue().getType())))
    return emitOpError("operand must be a signed builtin Sec integer semantic type");
  if (failed(verifyCheckedResultTuple(*this, getValue())))
    return failure();
  return verifyUnaryInteger(*this, getValue(), (*this)->getResult(0));
}

LogicalResult IntBinaryCheckedOp::verify() {
  if (!isOneOf(getKind(), {"add", "subtract", "multiply", "divide", "remainder"}))
    return emitOpError("kind must be add, subtract, multiply, divide, or remainder");
  if (failed(verifyCheckedResultTuple(*this, getLeft())))
    return failure();
  return verifyBinaryInteger(*this, getLeft(), getRight(), (*this)->getResult(0));
}

// P21 decimal operators (sec_mlir_dialect_v17.md §§ 3, 6-7, 11): primitive
// decimal operands of one type, the plan's coefficient width, the MD-066
// preferred-scale rule of the kind, nearest-even rounding only for div,
// truncation only for rem, and MD-067 reasons only where they can occur.
namespace {
bool isPrimitiveDecimal(Type type) {
  return isa<DecimalType, Decimal128Type>(type);
}

LogicalResult verifyDecimalPlan(Operation *operation, Type operand,
                                StringRef kind, uint32_t bits,
                                ArrayAttr failures, StringRef preferred,
                                StringRef policy, bool rounds,
                                bool truncates, bool fixedScale) {
  if (!isPrimitiveDecimal(operand))
    return operation->emitOpError("operands must be !sec.decimal or !sec.decimal128");
  // New in P21: always the (candidate, failed, reason) tuple, never the
  // schema<5 two-result integer form.
  auto failedFlag = operation->getNumResults() == 3
                        ? dyn_cast<IntegerType>(operation->getResult(1).getType())
                        : IntegerType();
  if (operation->getNumResults() != 3 || operation->getResult(0).getType() != operand ||
      !failedFlag || failedFlag.getWidth() != 1 ||
      !isa<ArithmeticFailureReasonType>(operation->getResult(2).getType()))
    return operation->emitOpError(
        "requires (candidate of the operand type, i1 failed, "
        "!sec.arithmetic_failure_reason) results");
  if (bits != (isa<Decimal128Type>(operand) ? 128u : 64u))
    return operation->emitOpError("coefficient_bits must match the decimal type");
  StringRef wantScale = kind == "neg"   ? "operand-scale"
                        : kind == "mul" ? "sum-of-operand-scales"
                                        : "max-operand-scale";
  if (preferred != wantScale)
    return operation->emitOpError() << "preferred_scale must be " << wantScale;
  // MD-049 section 12(4): a fixed-scale operation places its exact result on
  // the grid fixed_scale and never rounds or overflows the scale.
  if (policy != (fixedScale ? "fixed-scale" : "nearest-exact"))
    return operation->emitOpError(fixedScale ? "scale_policy must be fixed-scale with fixed_scale"
                                             : "scale_policy must be nearest-exact");
  if (rounds != (kind == "div" && !fixedScale))
    return operation->emitOpError("only div rounds its quotient (nearest-even), never on a fixed scale");
  if (truncates != (kind == "rem"))
    return operation->emitOpError("only rem is a truncating remainder");
  bool divides = kind == "div" || kind == "rem";
  bool zero = false;
  for (Attribute failure : failures) {
    StringRef reason = cast<StringAttr>(failure).getValue();
    if (reason == "division-by-zero") {
      if (!divides)
        return operation->emitOpError("only div and rem divide by zero");
      zero = true;
    } else if (fixedScale && reason != "precision-exhausted") {
      return operation->emitOpError() << "a fixed-scale operation cannot report " << reason;
    } else if (reason == "overflow") {
      if (kind != "div")
        return operation->emitOpError("only div reports generic overflow");
    } else if (reason != "scale-overflow" && reason != "precision-exhausted") {
      return operation->emitOpError() << "invalid decimal failure reason " << reason;
    }
  }
  if (divides && !zero)
    return operation->emitOpError("div and rem must list division-by-zero");
  return success();
}
} // namespace

// operators.md section 17(9a): the integer_operand of a decimal operator or
// comparison is a typed builtin integer (si/ui, never an index or i1) at
// position 0 or 1; the other operand fixes the decimal type.
static FailureOr<Type> decimalOperandWithInteger(Operation *operation, std::optional<uint32_t> integerOperand,
                                                 Value left, Value right) {
  if (!integerOperand) {
    if (left.getType() != right.getType())
      return operation->emitOpError("operands must have one decimal type");
    return left.getType();
  }
  if (*integerOperand > 1)
    return operation->emitOpError("integer_operand must be 0 (left) or 1 (right)");
  Value integer = *integerOperand == 0 ? left : right;
  Value decimal = *integerOperand == 0 ? right : left;
  auto type = dyn_cast<IntegerType>(integer.getType());
  if (!type || type.isSignless() || !isPrimitiveDecimal(decimal.getType()))
    return operation->emitOpError("integer_operand must name a signed or unsigned builtin integer beside a primitive decimal");
  return decimal.getType();
}

LogicalResult DecimalBinaryCheckedOp::verify() {
  if (!isOneOf(getKind(), {"add", "sub", "mul", "div", "rem"}))
    return emitOpError("kind must be add, sub, mul, div, or rem");
  FailureOr<Type> operand = decimalOperandWithInteger(*this, getIntegerOperand(), getLeft(), getRight());
  if (failed(operand))
    return failure();
  if (getIntegerOperand()) {
    // The widening classifies an integer with no exact coefficient as
    // PrecisionExhausted (operators.md section 27.4(2)).
    if (getFixedScale())
      return emitOpError("integer_operand never combines with a fixed-scale operation");
    if (!llvm::any_of(getFailures(), [](Attribute reason) {
          return cast<StringAttr>(reason).getValue() == "precision-exhausted";
        }))
      return emitOpError("an integer_operand widening must list precision-exhausted");
  }
  if (getQuotient() && *getQuotient() != "nearest-even")
    return emitOpError("quotient rounding must be nearest-even");
  if (getRemainder() && *getRemainder() != "truncating")
    return emitOpError("remainder must be truncating");
  return verifyDecimalPlan(*this, *operand, getKind(),
                           getCoefficientBits(), getFailures(),
                           getPreferredScale(), getScalePolicy(),
                           getQuotient().has_value(),
                           getRemainder().has_value(), getFixedScale().has_value());
}

LogicalResult DecimalUnaryOp::verify() {
  if (getKind() != "neg")
    return emitOpError("kind must be neg");
  return verifyDecimalPlan(*this, getValue().getType(), getKind(),
                           getCoefficientBits(), getFailures(),
                           getPreferredScale(), getScalePolicy(), false,
                           false, getFixedScale().has_value());
}

LogicalResult DecimalCmpOp::verify() {
  if (!isOneOf(getPredicate(), {"eq", "ne", "lt", "le", "gt", "ge"}))
    return emitOpError("predicate must be eq, ne, lt, le, gt, or ge");
  // A named decimal (a fixed-scale type T) compares by its carrier's
  // mathematical value (layout.md section 18).
  if (getIntegerOperand())
    return failure(failed(decimalOperandWithInteger(*this, getIntegerOperand(), getLeft(), getRight())));
  if (!isPrimitiveDecimal(namedIntegerCarrier(getLeft().getType())) ||
      getLeft().getType() != getRight().getType())
    return emitOpError("operands must share one decimal type");
  return success();
}

// DecimalWidenOp::verify: decimal to decimal128 only (operators.md 17(7)).
LogicalResult DecimalWidenOp::verify() {
  if (!isa<DecimalType>(getValue().getType()) || !isa<Decimal128Type>(getResult().getType()))
    return emitOpError("widens !sec.decimal to !sec.decimal128");
  return success();
}

// The coefficient width of a decimal-family type behind named and distinct
// identities; 0 for any other type.
static unsigned decimalCoefficientWidth(Type type) {
  Type base = unwrapIdentityType(type);
  if (isa<DecimalType>(base))
    return 64;
  if (isa<Decimal128Type>(base))
    return 128;
  return 0;
}

// DecimalPartsOp::verify and DecimalFromPartsOp::verify: the signless
// coefficient has exactly the decimal's coefficient width (i64 or i128) and
// the scale is the whole int32 domain (package21 sections 30-31).
LogicalResult DecimalPartsOp::verify() {
  unsigned width = decimalCoefficientWidth(getValue().getType());
  if (!width)
    return emitOpError("splits a !sec.decimal or !sec.decimal128 value");
  if (getCoefficient().getType().getIntOrFloatBitWidth() != width)
    return emitOpError("coefficient must be i") << width;
  return success();
}

LogicalResult DecimalFromPartsOp::verify() {
  unsigned width = decimalCoefficientWidth(getResult().getType());
  if (!width)
    return emitOpError("builds a !sec.decimal or !sec.decimal128 value");
  if (getCoefficient().getType().getIntOrFloatBitWidth() != width)
    return emitOpError("coefficient must be i") << width;
  return success();
}

// DecimalScaleOp::verify: one decimal-family value (possibly named), an
// int32 result (core-library.md sections 10.1, 10.4).
LogicalResult DecimalScaleOp::verify() {
  Type value = getValue().getType();
  while (auto named = dyn_cast<NamedType>(value))
    value = named.getBase();
  if (!isa<DecimalType, Decimal128Type>(value))
    return emitOpError("reads the scale of a !sec.decimal or !sec.decimal128 value");
  auto result = dyn_cast<IntegerType>(getResult().getType());
  if (!result || result.getWidth() != 32 || !result.isSigned())
    return emitOpError("result must be the signed 32-bit scale");
  return success();
}

// DecimalRescaleOp::verify: a plain decimal value and its own type as the
// result, rescaled to a signed 32-bit scale (core-library.md section 10.1).
LogicalResult DecimalRescaleOp::verify() {
  Type value = getValue().getType();
  if (!isa<DecimalType, Decimal128Type>(namedIntegerCarrier(value)) || getResult().getType() != value)
    return emitOpError("rescales a decimal value to its own type");
  auto scale = dyn_cast<IntegerType>(getScale().getType());
  if (!scale || scale.getWidth() != 32 || !scale.isSigned())
    return emitOpError("requested scale must be the signed 32-bit scale");
  return success();
}

// The six canonical RoundingMode kinds (core-library.md section 10.3).
static bool isDecimalRoundingMode(StringRef mode) {
  return llvm::is_contained(ArrayRef<StringRef>{"nearest-even", "nearest-away", "truncate", "away-from-zero", "ceiling", "floor"}, mode);
}

// DecimalAbsOp::verify: Abs() of a plain decimal value to its own type; the
// flag is OverflowError.Overflow (core-library.md section 10.5(1)).
LogicalResult DecimalAbsOp::verify() {
  Type value = getValue().getType();
  if (!isa<DecimalType, Decimal128Type>(value) || getResult().getType() != value)
    return emitOpError("takes the absolute value of a plain decimal in its own type");
  return success();
}

// DecimalRoundToOp::verify: RoundTo(scale[, mode]) of a plain decimal value
// to its own type at a signed 32-bit scale; the flag is PrecisionExhausted
// (core-library.md sections 10.2, 10.5(2)-(3)).
LogicalResult DecimalRoundToOp::verify() {
  Type value = getValue().getType();
  if (!isa<DecimalType, Decimal128Type>(value) || getResult().getType() != value)
    return emitOpError("rounds a plain decimal value to its own type");
  auto scale = dyn_cast<IntegerType>(getScale().getType());
  if (!scale || scale.getWidth() != 32 || !scale.isSigned())
    return emitOpError("requested scale must be the signed 32-bit scale");
  if (!isDecimalRoundingMode(getMode()))
    return emitOpError("unknown rounding mode '") << getMode() << "'";
  return success();
}

// DecimalIntegralOp::verify: Floor/Ceiling/Truncate/Round of a plain decimal
// value to its own type (core-library.md section 10.5(4)).
LogicalResult DecimalIntegralOp::verify() {
  Type value = getValue().getType();
  if (!isa<DecimalType, Decimal128Type>(value) || getResult().getType() != value)
    return emitOpError("rounds a plain decimal value to an integer of its own type");
  if (!isDecimalRoundingMode(getMode()))
    return emitOpError("unknown rounding mode '") << getMode() << "'";
  return success();
}

// DecimalNormalizeOp::verify: Normalize() of a plain decimal value to its own
// type (core-library.md section 10.5(5)).
LogicalResult DecimalNormalizeOp::verify() {
  Type value = getValue().getType();
  if (!isa<DecimalType, Decimal128Type>(value) || getResult().getType() != value)
    return emitOpError("normalizes a plain decimal value to its own type");
  return success();
}

// units.md § 30: one decimal operand, a known rounding, an integer
// candidate and exactly the OutOfRange reason flag.
// Rules: rules/types/units.md — § 30; rules/library/core-library.md — § 10.3.
LogicalResult DecimalToIntegerOp::verify() {
  if (!isa<DecimalType, Decimal128Type>(namedIntegerCarrier(getValue().getType())))
    return emitOpError("requires a decimal or decimal128 value");
  if (!llvm::is_contained(ArrayRef<StringRef>{"nearest-even", "nearest-away", "truncate", "away-from-zero", "ceiling", "floor"}, getMode()))
    return emitOpError("unknown rounding mode '") << getMode() << "'";
  Type candidate = getCandidate().getType();
  if (!isa<IntType, UIntType>(candidate) && !isa<IntegerType>(candidate))
    return emitOpError("candidate must be an integer type");
  // An exact conversion (no mode) truncates and fails with PrecisionLoss
  // when the value is not integral (types.md section 25).
  ArrayAttr failures = getFailures();
  bool exact = failures.size() == 2 && cast<StringAttr>(failures[1]).getValue() == "PrecisionLoss";
  if (failures.empty() || cast<StringAttr>(failures[0]).getValue() != "OutOfRange" ||
      (failures.size() != 1 && !exact) || getReasons().size() != failures.size())
    return emitOpError("yields the OutOfRange reason, then PrecisionLoss for an exact conversion");
  if (exact && getMode() != "truncate")
    return emitOpError("an exact conversion uses the truncate mode");
  return success();
}

// DecimalConvertOp::verify: an integer, binary-float or decimal source and a
// plain decimal result. It is either proven exact (no failures, no flags)
// or PrecisionLoss with the (failed, PrecisionLoss) flags; a float source
// fails with NonFinite first (types.md section 25).
LogicalResult DecimalConvertOp::verify() {
  Type source = getValue().getType();
  if (!isa<DecimalType, Decimal128Type>(getResult().getType()))
    return emitOpError("converts into a plain decimal or decimal128");
  bool floating = isa<sec::FloatType, Float32Type, Float64Type>(source);
  if (!floating && !isa<DecimalType, Decimal128Type, IntType, UIntType, IntegerType>(source))
    return emitOpError("converts an integer, binary-float or decimal value");
  SmallVector<StringRef> want = {"PrecisionLoss"};
  if (floating)
    want.insert(want.begin(), "NonFinite");
  ArrayAttr failures = getFailures();
  if (failures.empty())
    return getFlags().empty() ? success() : emitOpError("is proven exact without flags");
  bool valid = failures.size() == want.size() && getFlags().size() == want.size() + 1;
  for (unsigned index = 0; valid && index < want.size(); ++index)
    valid = cast<StringAttr>(failures[index]).getValue() == want[index];
  if (!valid)
    return emitOpError(floating ? "from a binary float yields (failed, NonFinite, PrecisionLoss)"
                                : "is proven exact without flags or yields (failed, PrecisionLoss)");
  return success();
}

// DecimalToFloatOp::verify: one decimal value, a plain binary-float
// candidate, a known rounding mode and the failures of core-library.md
// section 10.6(2): [] (no flags), ["OutOfRange"] or the exact
// ["OutOfRange", "PrecisionLoss"] with nearest-even, plus the failed flag.
LogicalResult DecimalToFloatOp::verify() {
  if (!isa<DecimalType, Decimal128Type>(namedIntegerCarrier(getValue().getType())))
    return emitOpError("requires a decimal or decimal128 value");
  if (!isa<sec::FloatType, Float32Type, Float64Type>(getCandidate().getType()))
    return emitOpError("candidate must be a binary float type");
  if (!isDecimalRoundingMode(getMode()))
    return emitOpError("unknown rounding mode '") << getMode() << "'";
  ArrayAttr failures = getFailures();
  auto name = [&](unsigned index) { return cast<StringAttr>(failures[index]).getValue(); };
  if (failures.empty())
    return getFlags().empty() ? success() : emitOpError("is proven exact without flags");
  bool exact = failures.size() == 2 && name(0) == "OutOfRange" && name(1) == "PrecisionLoss";
  bool rounded = failures.size() == 1 && name(0) == "OutOfRange";
  if ((!exact && !rounded) || getFlags().size() != failures.size() + 1)
    return emitOpError("yields failed and the OutOfRange reason, then PrecisionLoss for an exact conversion");
  if (exact && getMode() != "nearest-even")
    return emitOpError("an exact conversion rounds nearest-even");
  return success();
}

// An exact plan rational "p" or "p/q" (q > 0); zero reports through isZero.
// Rules: rules/compiler/semantic_ir.md — § 20(5).
static bool isPlanRational(StringRef text, bool &isZero) {
  auto [numerator, denominator] = text.split('/');
  numerator.consume_front("-");
  auto digits = [](StringRef part) {
    return !part.empty() && llvm::all_of(part, [](char c) { return c >= '0' && c <= '9'; });
  };
  if (!digits(numerator) || (text.contains('/') && (!digits(denominator) || denominator.trim('0').empty())))
    return false;
  isZero = numerator.trim('0').empty();
  return true;
}

static bool isRoundingKind(StringRef mode) {
  return llvm::is_contained(ArrayRef<StringRef>{"nearest-even", "nearest-away", "truncate", "away-from-zero", "ceiling", "floor"}, mode);
}

// semantic_ir.md § 20(5)-(6), units.md §§ 28-29: an exact plan on one plain
// numeric carrier whose proof matches it; an integer or float conversion
// cannot fail, a decimal one yields failed and the arithmetic reason.
// Rules: rules/compiler/semantic_ir.md — § 20(5)-(6); rules/types/units.md — §§ 28-29.
LogicalResult UnitConvertOp::verify() {
  bool zero = false, offsetZero = false;
  if (!isPlanRational(getFactor(), zero) || zero || !isPlanRational(getOffset(), offsetZero))
    return emitOpError("requires an exact nonzero factor and an exact offset");
  Type carrier = getValue().getType();
  if (carrier != getResult().getType())
    return emitOpError("keeps its numeric carrier");
  StringRef proof = getProof();
  if (isa<DecimalType, Decimal128Type>(carrier)) {
    if (proof != "exact-decimal" || getStatus().size() != 2 ||
        !getStatus()[0].getType().isInteger(1) ||
        !isa<ArithmeticFailureReasonType>(getStatus()[1].getType()))
      return emitOpError("on a decimal carrier proves exact-decimal and yields failed and reason");
    return success();
  }
  if (!getStatus().empty())
    return emitOpError("on an integer or float carrier cannot fail");
  if (isSecFloatSemanticType(carrier))
    return proof == "floating-value-range" ? success() : emitOpError("on a float carrier proves floating-value-range");
  if (isBuiltinIntegerSemanticType(carrier))
    return proof == "integer-value-range" ? success() : emitOpError("on an integer carrier proves integer-value-range");
  return emitOpError("requires a plain numeric carrier");
}

// units.md § 30: one plain integer or decimal carrier, an exact transform, a
// known rounding, an integer candidate and the OutOfRange reason. The mode
// "exact" (a duration conversion without a RoundingMode, temporal.md
// § 5.7(2)) may add PrecisionLoss after it.
// Rules: rules/types/units.md — § 30; rules/types/temporal.md — § 5.7; rules/compiler/semantic_ir.md — § 20(5)-(6).
LogicalResult UnitToIntegerOp::verify() {
  bool zero = false, offsetZero = false;
  if (!isPlanRational(getFactor(), zero) || zero || !isPlanRational(getOffset(), offsetZero))
    return emitOpError("requires an exact nonzero factor and an exact offset");
  Type value = getValue().getType();
  if (!isa<DecimalType, Decimal128Type>(value) && !isBuiltinIntegerSemanticType(value))
    return emitOpError("requires a plain integer or decimal value");
  bool exact = getMode() == "exact";
  if (!exact && !isRoundingKind(getMode()))
    return emitOpError("unknown rounding mode '") << getMode() << "'";
  Type candidate = getCandidate().getType();
  if (!isa<IntType, UIntType>(candidate) && !isa<IntegerType>(candidate))
    return emitOpError("candidate must be an integer type");
  ArrayAttr failures = getFailures();
  bool outOfRange = failures.size() == 1 && cast<StringAttr>(failures[0]).getValue() == "OutOfRange";
  bool withPrecision = exact && failures.size() == 2 && cast<StringAttr>(failures[0]).getValue() == "OutOfRange" &&
                       cast<StringAttr>(failures[1]).getValue() == "PrecisionLoss";
  if ((!outOfRange && !withPrecision) || getReasons().size() != failures.size())
    return emitOpError("yields the OutOfRange reason, followed by PrecisionLoss only for an exact conversion");
  return success();
}

// units.md §§ 22.5, 30: a plain numeric value and candidate that unit.convert
// and unit.to_integer do not cover, an exact transform, a known mode and the
// one failure list of the pair (or none for a proven conversion).
// Rules: rules/types/units.md — §§ 22.5, 30; rules/compiler/semantic_ir.md — § 20(5)-(6).
LogicalResult UnitRoundOp::verify() {
  bool zero = false, offsetZero = false;
  if (!isPlanRational(getFactor(), zero) || zero || !isPlanRational(getOffset(), offsetZero))
    return emitOpError("requires an exact nonzero factor and an exact offset");
  auto isDecimal = [](Type type) { return isa<DecimalType, Decimal128Type>(type); };
  Type value = getValue().getType(), candidate = getCandidate().getType();
  bool fromFloat = isSecFloatSemanticType(value), toFloat = isSecFloatSemanticType(candidate);
  if (!fromFloat && !isDecimal(value) && !isBuiltinIntegerSemanticType(value))
    return emitOpError("requires a plain integer, decimal or binary-float value");
  if (!toFloat && !isDecimal(candidate) && !(fromFloat && isBuiltinIntegerSemanticType(candidate)))
    return emitOpError("candidate must be a plain decimal or binary float, or an integer from a binary float");
  bool exact = getMode() == "exact";
  if (!exact && !isRoundingKind(getMode()))
    return emitOpError("unknown rounding mode '") << getMode() << "'";
  if (getFixedScaleAttr() && (exact || !isDecimal(candidate)))
    return emitOpError("a fixed scale requires a rounded decimal candidate");
  ArrayAttr failures = getFailures();
  if (failures.empty())
    return getFlags().empty() ? success() : emitOpError("is proven to succeed without flags");
  SmallVector<StringRef> want;
  if (fromFloat && !toFloat)
    want.push_back("NonFinite");
  if (!exact || !isDecimal(candidate))
    want.push_back("OutOfRange");
  if (exact)
    want.push_back("PrecisionLoss");
  bool same = failures.size() == want.size() && getFlags().size() == want.size() + 1;
  for (unsigned index = 0; same && index < want.size(); ++index)
    same = cast<StringAttr>(failures[index]).getValue() == want[index];
  if (!same)
    return emitOpError("yields failed and one flag for each of ") << llvm::join(want, ", ");
  return success();
}

LogicalResult NumericConvertExactOp::verify() {
  // P20 extends the early integer form to the binary float family: any pair
  // of builtin integer and Sec float types the frontend proved exact
  // (sec-mlir-dialect_package20.md §§ 44–55, 70).
  auto numeric = [](Type type) {
    return isIntegerFamilyConversionType(type) || isSecFloatSemanticType(type);
  };
  if (!numeric(getValue().getType()) || !numeric(getResult().getType()))
    return emitOpError(
        "admits only builtin Sec integer and float operand and result types");
  return verifyConversionProof(*this);
}

// Whether two aggregate types differ only in nominal identity: a named struct
// or union repeats the fields or variants of the type it names (types.md
// § 22.1; layout.md § 18), including the synthetic structs of its payloads.
static bool sameAggregateShape(Type left, Type right) {
  if (left == right)
    return true;
  if (auto first = dyn_cast_or_null<StructType>(left)) {
    auto second = dyn_cast_or_null<StructType>(right);
    if (!second || first.getFields().size() != second.getFields().size())
      return false;
    for (auto [a, b] : llvm::zip_equal(first.getFields(), second.getFields())) {
      auto fieldA = cast<StructFieldAttr>(a), fieldB = cast<StructFieldAttr>(b);
      if (fieldA.getName() != fieldB.getName() || fieldA.getType() != fieldB.getType())
        return false;
    }
    return true;
  }
  auto first = dyn_cast_or_null<UnionType>(left), second = dyn_cast_or_null<UnionType>(right);
  if (!first || !second || first.getVariants().size() != second.getVariants().size())
    return false;
  for (auto [a, b] : llvm::zip_equal(first.getVariants(), second.getVariants())) {
    auto variantA = cast<UnionVariantAttr>(a), variantB = cast<UnionVariantAttr>(b);
    if (variantA.getName() != variantB.getName() || variantA.getKind() != variantB.getKind() ||
        variantA.getFields() != variantB.getFields() || !variantA.getPayload() != !variantB.getPayload() ||
        (variantA.getPayload() && !sameAggregateShape(variantA.getPayload(), variantB.getPayload())))
      return false;
  }
  return true;
}

LogicalResult NamedConvertOp::verify() {
  Type source = getValue().getType();
  Type result = getResult().getType();
  if (isa<StructType, UnionType>(source) || isa<StructType, UnionType>(result)) {
    if (source == result || !sameAggregateShape(source, result))
      return emitOpError("must change only the nominal identity of its aggregate operand");
    return success();
  }
  if (source == result || (!isa<NamedType>(source) && !isa<NamedType>(result)))
    return emitOpError("must change the nominal identity of its operand");
  // The carrier is a builtin integer or, since P22, a binary float; a
  // fixed-scale decimal type reads and publishes its decimal carrier (MD-049
  // section 12(4)); a named string reads and publishes its builtin string
  // (P23 section 6); a constrained named fixed array reads and publishes its
  // array (contracts.md section 9); a constrained named enum reads and
  // publishes its enum (contracts.md section 5); a named raw pointer its
  // address (raw_pointers.md section 3); a named bool, char or rune its scalar
  // (types.md section 22.1), and a named function type its function value.
  Type carrier = namedIntegerCarrier(source);
  if (!(isBuiltinIntegerSemanticType(carrier) || isSecFloatSemanticType(carrier) ||
        carrier.isInteger(1) || isa<CharType, RuneType, DecimalType, Decimal128Type, StringType, ArrayType, EnumType, RawPtrType, CallableType>(carrier)) ||
      carrier != namedIntegerCarrier(result))
    return emitOpError("operand and result must share one builtin Sec integer or float carrier");
  return success();
}

LogicalResult NumericConvertCheckedOp::verify() {
  if (std::optional<ArrayAttr> failures = getFailures()) {
    // The P20 binary-float form (sec-mlir-dialect_package20.md §§ 41, 47–56).
    if (getFailure())
      return emitOpError("has either failure or failures, not both");
    auto numeric = [](Type type) {
      return isBuiltinIntegerSemanticType(type) || isSecFloatSemanticType(type);
    };
    Type source = getValue().getType(), candidate = getCandidate().getType();
    if (!numeric(source) || !numeric(candidate) ||
        (!isSecFloatSemanticType(source) && !isSecFloatSemanticType(candidate)))
      return emitOpError("float form needs numeric operand and candidate types, one of them a Sec float");
    if (failures->empty() || failures->size() != getReasons().size())
      return emitOpError("needs one reason flag per listed failure");
    int previous = -1;
    for (Attribute attribute : *failures) {
      int priority = llvm::StringSwitch<int>(cast<StringAttr>(attribute).getValue())
                         .Case("NonFinite", 0)
                         .Case("OutOfRange", 1)
                         .Case("PrecisionLoss", 2)
                         .Default(-1);
      if (priority <= previous)
        return emitOpError("failures must be distinct NonFinite, OutOfRange, "
                           "PrecisionLoss in priority order");
      previous = priority;
    }
    return success();
  }
  if (!getReasons().empty())
    return emitOpError("the integer form has no reason flags");
  // A rune candidate fails as InvalidScalar; every other integer-family
  // candidate as OutOfRange.
  // After scalar layout a rune is its ui32 carrier, which keeps the
  // InvalidScalar failure that names its Unicode scalar domain.
  Type candidate = getCandidate().getType();
  bool rune = isa<RuneType>(candidate);
  auto carrier = dyn_cast<IntegerType>(candidate);
  bool runeCarrier = carrier && carrier.isUnsigned() && carrier.getWidth() == 32;
  if (rune ? getFailure() != "InvalidScalar"
           : getFailure() != "OutOfRange" &&
                 !(runeCarrier && getFailure() == "InvalidScalar"))
    return emitOpError("failure must be OutOfRange for integer targets and "
                       "InvalidScalar for rune targets");
  if (!isIntegerFamilyConversionType(getValue().getType()) ||
      !isIntegerFamilyConversionType(getCandidate().getType()))
    return emitOpError(
        "admits only builtin Sec integer operand and candidate types");
  return success();
}

LogicalResult IntBitNotOp::verify() {
  return verifyUnaryInteger(*this, getValue(), getResult());
}

LogicalResult IntBitwiseOp::verify() {
  if (!isOneOf(getKind(), {"and", "or", "xor"}))
    return emitOpError("kind must be and, or, or xor");
  return verifyBinaryInteger(*this, getLeft(), getRight(), getResult());
}

LogicalResult IntShiftCheckedOp::verify() {
  if (!isOneOf(getKind(), {"left_unsigned", "left_signed", "right_unsigned", "right_signed"}))
    return emitOpError("invalid checked shift kind");
  if (!isBuiltinIntegerSemanticType(namedIntegerCarrier(getValue().getType())) ||
      !isBuiltinIntegerSemanticType(getCount().getType()))
    return emitOpError("value and count must be builtin Sec integer semantic types");
  if (failed(verifyCheckedResultTuple(*this, getValue())))
    return failure();
  if (getValue().getType() != (*this)->getResult(0).getType())
    return emitOpError("value and result types must match exactly");
  bool signedKind = getKind().contains("_signed");
  if (signedKind != isSignedIntegerSemanticType(namedIntegerCarrier(getValue().getType())))
    return emitOpError("shift kind signedness must match value type");
  return success();
}

LogicalResult IntCmpOp::verify() {
  if (!isOneOf(getPredicate(), {"eq", "ne", "lt", "le", "gt", "ge"}))
    return emitOpError("invalid integer comparison predicate");
  // char and rune compare unsigned by code value; scalar layout resolves
  // them to ui8/ui32 before integer lowering (MD-105).
  if (!(isBuiltinIntegerSemanticType(namedIntegerCarrier(getLeft().getType())) ||
        isa<CharType, RuneType>(getLeft().getType())) ||
      getLeft().getType() != getRight().getType())
    return emitOpError("comparison operands must have the same builtin Sec integer, char or rune semantic type");
  return success();
}

LogicalResult FailArithmeticOp::verify() {
  if (schemaVersion(*this) >= 5) {
    if ((*this)->getNumOperands() != 1 ||
        !isa<ArithmeticFailureReasonType>((*this)->getOperand(0).getType()))
      return emitOpError(
          "schema 5 requires one !sec.arithmetic_failure_reason operand");
    if ((*this)->hasAttr("category"))
      return emitOpError("schema 5 does not use category attribute");
  if (auto constant = (*this)->getOperand(0).getDefiningOp<
      ArithmeticFailureReasonConstantOp>())
    if (constant.getValue() == "none")
    return emitOpError("cannot consume the none arithmetic failure reason");
  } else {
    auto category = (*this)->getAttrOfType<StringAttr>("category");
    if ((*this)->getNumOperands() != 0 || !category ||
        !isOneOf(category.getValue(),
                 {"overflow", "division", "remainder", "shift"}))
      return emitOpError("schema 4 requires a valid arithmetic category");
  }
  auto sourceOperator = (*this)->getAttrOfType<StringAttr>("sec.operator");
  if (!sourceOperator || sourceOperator.getValue().empty())
    return emitOpError("requires non-empty sec.operator string attribute");
  return success();
}

LogicalResult ArithmeticFailureReasonConstantOp::verify() {
  if (!isa<ArithmeticFailureReasonType>(getResult().getType()))
    return emitOpError("result must be !sec.arithmetic_failure_reason");
  if (!isOneOf(getValue(), {"none", "overflow", "division-by-zero",
                            "invalid-shift", "scale-overflow",
                            "precision-exhausted"}))
    return emitOpError("invalid arithmetic failure reason");
  return success();
}

LogicalResult ArithmeticErrorFromReasonOp::verify() {
  if (!isa<ArithmeticFailureReasonType>(getReason().getType()))
    return emitOpError("operand must be !sec.arithmetic_failure_reason");
  bool arithmeticError = false;
  if (auto legacy = dyn_cast<CoreErrorType>(getResult().getType()))
    arithmeticError = legacy.getIdentity().getValue() == "core::ArithmeticError";
  if (auto enumType = dyn_cast<EnumType>(getResult().getType()))
    arithmeticError = enumType.getIdentity().getValue() == "core::ArithmeticError";
  // After sec-lower-integer-enums the result is the enum's integer carrier
  // and the case values travel by name until the reason code is selected.
  if (isa<IntegerType>(getResult().getType()) &&
      (*this)->getAttrOfType<DictionaryAttr>("sec.arithmetic_error_cases"))
    arithmeticError = true;
  if (!arithmeticError)
    return emitOpError(
        "result must be the canonical core::ArithmeticError semantic type");
  if (auto constant = getReason().getDefiningOp<
      ArithmeticFailureReasonConstantOp>())
    if (constant.getValue() == "none")
    return emitOpError("cannot map the none arithmetic failure reason");
  return success();
}

template <typename ResultOp>
LogicalResult verifyResultConstructor(ResultOp operation, bool successValue) {
  auto result = dyn_cast<ResultType>(operation.getResult().getType());
  if (!result)
    return operation.emitOpError("result must have !sec.result type");
  Type expected = successValue ? result.getSuccessType() : result.getErrorType();
  // Dialect v5 § 7: Ok of a void-success Result has no success operand.
  if (successValue && isa<NoneType>(expected)) {
    if (operation->getNumOperands() != 0)
      return operation.emitOpError("Ok of a void-success Result takes no payload");
    return success();
  }
  if (operation->getNumOperands() != 1 ||
      operation->getOperand(0).getType() != expected)
    return operation.emitOpError("payload type must exactly match Result component");
  return success();
}

LogicalResult ResultOkOp::verify() {
  return verifyResultConstructor(*this, true);
}

LogicalResult ResultErrOp::verify() {
  return verifyResultConstructor(*this, false);
}

LogicalResult ResultIsErrOp::verify() {
  if (!isa<ResultType>(getValue().getType()))
    return emitOpError("operand must have !sec.result type");
  return success();
}

LogicalResult ResultUnwrapOkOp::verify() {
  auto result = dyn_cast<ResultType>(getValue().getType());
  if (!result)
    return emitOpError("operand must have !sec.result type");
  if (isa<NoneType>(result.getSuccessType()))
    return emitOpError("a void-success Result has no Ok payload to unwrap");
  if (getResult().getType() != result.getSuccessType())
    return emitOpError("result type must exactly match Result success type");
  return success();
}

LogicalResult ResultUnwrapErrOp::verify() {
  auto result = dyn_cast<ResultType>(getValue().getType());
  if (!result)
    return emitOpError("operand must have !sec.result type");
  if (getResult().getType() != result.getErrorType())
    return emitOpError("result type must exactly match Result error type");
  return success();
}

LogicalResult CoreErrorIsVariantOp::verify() {
  auto error = dyn_cast<CoreErrorType>(getValue().getType());
  if (!error || error.getIdentity().getValue() != "core::ArithmeticError")
    return emitOpError(
        "operand must be !sec.core_error<\"core::ArithmeticError\">");
  // MD-067: the five canonical variants of core::ArithmeticError.
  if (!isOneOf(getVariant(), {"Overflow", "DivisionByZero", "InvalidShift",
                              "ScaleOverflow", "PrecisionExhausted"}))
    return emitOpError("unknown ArithmeticError variant");
  return success();
}

namespace {
FailureOr<UnionVariantAttr> lookupUnionVariant(Type type, IntegerAttr index,
                                               Operation *operation) {
  auto unionType = dyn_cast<UnionType>(type);
  if (!unionType)
    return operation->emitOpError("value must have !sec.union type");
  int64_t ordinal = index.getInt();
  if (ordinal < 0 || static_cast<uint64_t>(ordinal) >= unionType.getVariants().size())
    return operation->emitOpError("union variant index is out of range");
  auto variant = dyn_cast<UnionVariantAttr>(unionType.getVariants()[ordinal]);
  if (!variant)
    return operation->emitOpError("union variant table contains an invalid attribute");
  if (variant.getIndex() != static_cast<uint32_t>(ordinal))
    return operation->emitOpError("union variant table is not canonical");
  return variant;
}

LogicalResult verifyCopyTrivialAction(Operation *operation, StringRef action) {
  if (action != "copy-trivial")
    return operation->emitOpError(
        "Package 11 union payload action must be copy-trivial");
  return success();
}
} // namespace

LogicalResult EnumConstantOp::verify() {
  auto enumType = dyn_cast<EnumType>(getResult().getType());
  if (!enumType)
    return emitOpError("result must have !sec.enum type");
  int64_t ordinal = getCaseOrdinalAttr().getInt();
  if (ordinal < 0 || static_cast<uint64_t>(ordinal) >= enumType.getCases().size())
    return emitOpError("case ordinal is out of range for result enum");
  auto enumCase = dyn_cast<EnumCaseAttr>(enumType.getCases()[ordinal]);
  if (!enumCase || enumCase.getOrdinal() != static_cast<uint32_t>(ordinal))
    return emitOpError("result enum case table is not canonical");
  return success();
}

LogicalResult EnumFromIntegerOp::verify() {
  auto enumType = dyn_cast<EnumType>(getResult().getType());
  if (!enumType)
    return emitOpError("result must have !sec.enum type");
  if (!isBuiltinIntegerSemanticType(getValue().getType()))
    return emitOpError("operand must have an integer semantic type");
  return success();
}

LogicalResult EnumIsDeclaredOp::verify() {
  auto type = dyn_cast<EnumType>(getEnumType());
  if (type && type.getRepresentation() == "string") {
    if (!isa<StringType>(getValue().getType()))
      return emitOpError("operand of a string-backed enum must be !sec.string");
    return success();
  }
  if (!type || type.getRepresentation() != "integer")
    return emitOpError("enum_type must be a closed !sec.enum");
  if (!isBuiltinIntegerSemanticType(getValue().getType()))
    return emitOpError("operand must have an integer semantic type");
  return success();
}

LogicalResult EnumToIntegerOp::verify() {
  if (!isa<EnumType>(getValue().getType()))
    return emitOpError("operand must have !sec.enum type");
  if (!isBuiltinIntegerSemanticType(getResult().getType()))
    return emitOpError("result must have an integer semantic type");
  auto module = (*this)->getParentOfType<ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr();
  // Schema 7–10 remain readable, but binary lowering still requires proof.
  return verifyConversionProof(*this, version && version.getInt() < 11);
}

LogicalResult EnumFromStringOp::verify() {
  auto type = dyn_cast<EnumType>(getResult().getType());
  if (!type || type.getRepresentation() != "string")
    return emitOpError("result must be a string-backed !sec.enum");
  if (!isa<StringType>(getValue().getType()))
    return emitOpError("operand must be !sec.string");
  // Rules: rules/declarations/enums.md section 12.6.
  if (auto proven = getProven()) {
    if (proven->empty())
      return emitOpError("proven must list at least one declared value");
    for (Attribute text : *proven)
      if (llvm::none_of(type.getCases(), [&](Attribute member) {
            return cast<EnumCaseAttr>(member).getValue().getValue() == cast<StringAttr>(text).getValue();
          }))
        return emitOpError("proven value ") << text << " is not declared by the enum";
  }
  return success();
}

LogicalResult EnumToStringOp::verify() {
  auto type = dyn_cast<EnumType>(getValue().getType());
  if (!type || type.getRepresentation() != "string")
    return emitOpError("operand must be a string-backed !sec.enum");
  if (!isa<StringType>(getResult().getType()))
    return emitOpError("result must be !sec.string");
  return success();
}

LogicalResult EnumCmpOp::verify() {
  // A constrained named enum compares as its enum (contracts.md section 5).
  if (!isa<EnumType>(namedIntegerCarrier(getLeft().getType())) ||
      getLeft().getType() != getRight().getType())
    return emitOpError("operands must have the same !sec.enum type");
  if (getPredicate() != "eq" && getPredicate() != "ne")
    return emitOpError("predicate must be eq or ne");
  return success();
}

LogicalResult UnionConstructOp::verify() {
  for (Value payload : getPayloads())
    if (failed(verifyHardwareInstanceCopy(*this, payload.getType())) ||
        failed(verifyExclusiveReferenceCopy(*this, payload.getType())))
      return failure();
  auto variant = lookupUnionVariant(getResult().getType(), getVariantAttr(), *this);
  if (failed(variant))
    return failure();
  if (getPayloadActions().size() != getPayloads().size())
    return emitOpError("payload action count must equal payload count");
  for (Attribute action : getPayloadActions()) {
    auto string = dyn_cast<StringAttr>(action);
    if (!string)
      return emitOpError("payload action must be a string");
    if (string.getValue() != "construct-direct" &&
        failed(verifyCopyTrivialAction(*this, string.getValue())))
      return failure();
  }
  StringRef kind = variant->getKind().getValue();
  if (kind == "empty") {
    if (!getPayloads().empty() || !getFieldNames().empty())
      return emitOpError("empty variant must not have payloads or field names");
  } else if (kind == "single") {
    if (getPayloads().size() != 1 || !getFieldNames().empty() ||
        getPayloads()[0].getType() != variant->getPayload())
      return emitOpError("single variant payload type must match exactly");
  } else {
    if (getPayloads().size() != variant->getFields().size() ||
        getFieldNames().size() != variant->getFields().size())
      return emitOpError("fields variant payload arity must match exactly");
    for (auto [position, attribute] : llvm::enumerate(variant->getFields())) {
      auto field = cast<UnionFieldAttr>(attribute);
      auto name = dyn_cast<StringAttr>(getFieldNames()[position]);
      if (!name || name.getValue() != field.getName().getValue() ||
          getPayloads()[position].getType() != field.getType())
        return emitOpError(
            "fields variant operands must use declaration order and exact types");
    }
  }
  return success();
}

LogicalResult UnionIsVariantOp::verify() {
  if (failed(lookupUnionVariant(getValue().getType(), getVariantAttr(), *this)))
    return failure();
  return success();
}

LogicalResult UnionUnwrapPayloadOp::verify() {
  if (failed(verifyHardwareInstanceCopy(*this, getResult().getType())) ||
      failed(verifyExclusiveReferenceCopy(*this, getResult().getType())))
    return failure();
  auto variant = lookupUnionVariant(getValue().getType(), getVariantAttr(), *this);
  if (failed(variant))
    return failure();
  if (variant->getKind().getValue() != "single" ||
      variant->getPayload() != getResult().getType())
    return emitOpError("projection requires matching single-payload variant");
  if (getPayloadAction() == "move")
    return success();
  return verifyCopyTrivialAction(*this, getPayloadAction());
}

LogicalResult UnionUnwrapFieldOp::verify() {
  if (failed(verifyHardwareInstanceCopy(*this, getResult().getType())) ||
      failed(verifyExclusiveReferenceCopy(*this, getResult().getType())))
    return failure();
  auto variant = lookupUnionVariant(getValue().getType(), getVariantAttr(), *this);
  if (failed(variant))
    return failure();
  if (variant->getKind().getValue() != "fields")
    return emitOpError("field projection requires a fields variant");
  if (failed(verifyCopyTrivialAction(*this, getPayloadAction())))
    return failure();
  for (Attribute attribute : variant->getFields()) {
    auto field = cast<UnionFieldAttr>(attribute);
    if (field.getName().getValue() == getField() &&
        field.getType() == getResult().getType())
      return success();
  }
  return emitOpError("field does not exist with the projected result type");
}


namespace {
FailureOr<APInt> parseCanonicalArrayLength(Attribute attribute,
                                           Operation *operation) {
  auto string = dyn_cast<StringAttr>(attribute);
  if (!string)
    return operation->emitOpError(
        "array segment lengths must be string attributes");
  StringRef spelling = string.getValue();
  if (spelling.empty() ||
      (spelling.size() > 1 && spelling.front() == '0') ||
      !llvm::all_of(spelling, [](char value) {
        return value >= '0' && value <= '9';
      }))
    return operation->emitOpError(
        "array segment lengths must be canonical unsigned decimal");
  APInt value;
  if (spelling.getAsInteger(10, value))
    return operation->emitOpError("array segment length is not decimal");
  return value;
}

APInt addUnsignedExact(APInt left, const APInt &right) {
  unsigned width = std::max(left.getBitWidth(), right.getBitWidth()) + 1;
  return left.zext(width) + right.zext(width);
}
} // namespace

// ArrayConstructOp::verify enforces compact source-ordered fixed-array
// construction without expanding spreads. Rules:
// rules/mlir/packages/sec-mlir-dialect_package14.md sections 62-63 and
// rules/mlir/dialect-versions/sec_mlir_dialect_v10.md sections 7-10.
LogicalResult ArrayConstructOp::verify() {
  auto resultType = dyn_cast<ArrayType>(getResult().getType());
  if (!resultType)
    return emitOpError("result must have !sec.array type");
  if (getSegmentKinds().size() != getSegments().size() ||
      getSegmentLengths().size() != getSegments().size() ||
      getSegmentActions().size() != getSegments().size())
    return emitOpError(
        "segment operands, kinds, lengths, and actions must have equal counts");

  APInt total(1, 0);
  for (auto [index, operand] : llvm::enumerate(getSegments())) {
    auto kind = dyn_cast<StringAttr>(getSegmentKinds()[index]);
    auto action = dyn_cast<StringAttr>(getSegmentActions()[index]);
    if (!kind || !action)
      return emitOpError("array segment kinds and actions must be strings");
    auto length = parseCanonicalArrayLength(getSegmentLengths()[index], *this);
    if (failed(length))
      return failure();

    if (kind.getValue() == "element") {
      // Schema 13 elements may move; spread stays a copy
      // (rules/mlir/dialect-versions/sec_mlir_dialect_v13.md, section 29;
      // semantic copies are retired by sec_mlir_dialect.md amendment v11.41.8).
      auto schema = (*this)->getParentOfType<ModuleOp>()->getAttrOfType<IntegerAttr>("sec.dialect_version");
      bool owning = schema && schema.getInt() >= 13 &&
                    action.getValue() == "move";
      if (action.getValue() != "construct-direct" && !owning)
        return emitOpError(
            "element segment action must be construct-direct");
      if (*length != 1)
        return emitOpError("element segment length must be 1");
      if (operand.getType() != resultType.getElementType())
        return emitOpError(
            "element segment type must match the result element type");
    } else if (kind.getValue() == "spread") {
      if (failed(verifyHardwareInstanceCopy(*this, operand.getType())) ||
          failed(verifyExclusiveReferenceCopy(*this, operand.getType())))
        return failure();
      if (action.getValue() != "copy-trivial")
        return emitOpError("spread segment action must be copy-trivial");
      auto spreadType = dyn_cast<ArrayType>(operand.getType());
      if (!spreadType ||
          spreadType.getElementType() != resultType.getElementType())
        return emitOpError(
            "spread segment must be an array of the result element type");
      auto spreadLength =
          parseCanonicalArrayLength(spreadType.getLength(), *this);
      if (failed(spreadLength))
        return failure();
      if (*length != *spreadLength)
        return emitOpError(
            "spread segment length must match its operand array length");
    } else {
      return emitOpError("array segment kind must be element or spread");
    }
    total = addUnsignedExact(std::move(total), *length);
  }

  auto expected = parseCanonicalArrayLength(resultType.getLength(), *this);
  if (failed(expected))
    return failure();
  unsigned width = std::max(total.getBitWidth(), expected->getBitWidth());
  if (total.zext(width) != expected->zext(width))
    return emitOpError(
        "exact segment length sum must match the result array length");
  return success();
}

// The fixed-array operation verifiers below implement the local schema-v10
// contracts from rules/mlir/packages/sec-mlir-dialect_package14.md sections
// 64-69. Cross-block guard dominance and true-edge use belong to P14-58.
LogicalResult ArrayDefaultOp::verify() {
  auto resultType = dyn_cast<ArrayType>(getResult().getType());
  if (!resultType)
    return emitOpError("result must have !sec.array type");
  if (Value element = getElementDefault()) {
    if (element.getType() != resultType.getElementType())
      return emitOpError("element default must have the result element type");
    FailureOr<APInt> length = parseCanonicalArrayLength(resultType.getLength(), *this);
    if (failed(length))
      return failure();
    if (length->isZero())
      return emitOpError("a zero-length array default constructs no element and takes no element default");
  }
  return success();
}

// ArrayFillOp::verify: contextual fill(value) copies one element-typed value
// into every element; the copy is trivial (no hardware instance or exclusive
// reference holder). Rules: rules/compiler/compiler_known_members.md
// "Contextual fill"; rules/mlir/dialect-versions/sec_mlir_dialect_v10.md
// section 10A.
LogicalResult ArrayFillOp::verify() {
  auto resultType = dyn_cast<ArrayType>(getResult().getType());
  if (!resultType)
    return emitOpError("result must have !sec.array type");
  if (getValue().getType() != resultType.getElementType())
    return emitOpError("value type must match the result element type");
  if (failed(parseCanonicalArrayLength(resultType.getLength(), *this)))
    return failure();
  if (failed(verifyHardwareInstanceCopy(*this, getValue().getType())) ||
      failed(verifyExclusiveReferenceCopy(*this, getValue().getType())))
    return failure();
  return success();
}

LogicalResult ArrayLenOp::verify() {
  if (!isa<ArrayType>(getArray().getType()))
    return emitOpError("operand must have !sec.array type");
  Type result = getResult().getType();
  if (isa<UIntType>(result))
    return success();
  auto integer = dyn_cast<IntegerType>(result);
  if (!integer || !integer.isUnsigned() ||
      (integer.getWidth() != 32 && integer.getWidth() != 64))
    return emitOpError(
        "result must be !sec.uint or resolved unsigned pointer-width integer");
  return success();
}

namespace {
LogicalResult verifyArrayIndex(Operation *operation, Value array, Value index,
                               bool *signedIndex = nullptr) {
  if (!isa<ArrayType>(array.getType()))
    return operation->emitOpError("array operand must have !sec.array type");
  if (!isBuiltinIntegerSemanticType(index.getType()))
    return operation->emitOpError(
        "index must have a builtin Sec integer semantic type");
  if (signedIndex)
    *signedIndex = isSignedIntegerSemanticType(index.getType());
  return success();
}

} // namespace

LogicalResult ArrayIndexInBoundsOp::verify() {
  bool signedIndex = false;
  if (failed(verifyArrayIndex(*this, getArray(), getIndex(), &signedIndex)))
    return failure();
  if (getIndexSigned() != signedIndex)
    return emitOpError("index_signed must match the index semantic type");
  return success();
}

LogicalResult ArrayExtractOp::verify() {
  if (failed(verifyHardwareInstanceCopy(*this, getResult().getType())) ||
      failed(verifyExclusiveReferenceCopy(*this, getResult().getType())))
    return failure();
  if (failed(verifyArrayIndex(*this, getArray(), getIndex())))
    return failure();
  auto array = cast<ArrayType>(getArray().getType());
  if (getResult().getType() != array.getElementType())
    return emitOpError("result type must match the array element type");
  // An element that owns something is only observed: compared, never taken.
  if (getAction() != "copy-trivial" && getAction() != "observe")
    return emitOpError("action must be copy-trivial or observe");
  return verifyArrayBoundsMetadata(*this, getBoundsKind(), getBoundsProof());
}

LogicalResult ArrayReplaceOp::verify() {
  if (failed(verifyHardwareInstanceCopy(*this, getArray().getType())) ||
      failed(verifyExclusiveReferenceCopy(*this, getArray().getType())))
    return failure();
  if (failed(verifyArrayIndex(*this, getArray(), getIndex())))
    return failure();
  auto array = cast<ArrayType>(getArray().getType());
  if (getNewValue().getType() != array.getElementType())
    return emitOpError("new value type must match the array element type");
  if (getResult().getType() != getArray().getType())
    return emitOpError("result type must exactly match the source array type");
  return verifyArrayBoundsMetadata(*this, getBoundsKind(), getBoundsProof());
}

LogicalResult UnreachableOp::verify() {
  auto synthesized = (*this)->getAttrOfType<BoolAttr>("sec.synthesized");
  if (!synthesized || !synthesized.getValue())
    return emitOpError("requires sec.synthesized = true");
  if (getReason().empty())
    return emitOpError("requires a non-empty reason");
  return success();
}

// ---------------------------------------------------------------------------
// Schema 11 (SEC-MLIR-P15) Place and direct-reference operations. Each op
// checks its local type, authority and metadata contract; guard dominance,
// borrow semantics and Place escapes are checked by the dedicated passes.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v11.md sections 6-29;
// rules/mlir/packages/sec-mlir-dialect_package15.md sections 63-82.

namespace {
FailureOr<PlaceType> requirePlace(Operation *operation, Type type,
                                  StringRef role) {
  auto place = dyn_cast<PlaceType>(type);
  if (!place)
    return operation->emitOpError() << role << " must have !sec.place type";
  return place;
}

bool isReadWrite(PlaceType place) {
  return place.getAuthority().getValue() == "rw";
}

LogicalResult verifyPlaceRootMetadata(Operation *operation,
                                      uint32_t rootID, uint32_t storageID,
                                      StringRef addressSpace) {
  if (rootID == 0)
    return operation->emitOpError("place_root_id must be non-zero");
  if (addressSpace != "ordinary" && addressSpace != "mmio")
    return operation->emitOpError("address_space must be ordinary or mmio");
  (void)storageID;
  return success();
}


// A derived reference names a source borrow distinct from its own borrow.
template <typename OpT>
LogicalResult verifyDerivedBorrow(OpT op) {
  if (!op.getSourceBorrow() || *op.getSourceBorrow() == 0 ||
      *op.getSourceBorrow() == op.getBorrowId())
    return op.emitOpError(
        "a reborrow derives a new borrow_id from a distinct non-zero source_borrow");
  return success();
}

FailureOr<Type> referentOf(Type type, bool *mutableReference) {
  if (auto shared = dyn_cast<RefType>(type)) {
    *mutableReference = false;
    return shared.getElementType();
  }
  if (auto exclusive = dyn_cast<RefMutType>(type)) {
    *mutableReference = true;
    return exclusive.getElementType();
  }
  return failure();
}
} // namespace

LogicalResult PlaceValueOp::verify() {
  auto place = requirePlace(*this, getPlace().getType(), "result");
  if (failed(place))
    return failure();
  if (isReadWrite(*place))
    return emitOpError("a value Place root is read-only");
  if (place->getElementType() != getValue().getType())
    return emitOpError("Place element type must match the rooted value type");
  return verifyPlaceRootMetadata(*this, getPlaceRootId(), getStorageIdentity(),
                                 getAddressSpace());
}

LogicalResult PlaceStorageOp::verify() {
  auto storage = dyn_cast<StorageType>(getStorage().getType());
  if (!storage)
    return emitOpError("operand must have !sec.storage type");
  auto place = requirePlace(*this, getPlace().getType(), "result");
  if (failed(place))
    return failure();
  if (place->getElementType() != storage.getElementType())
    return emitOpError("Place element type must match the storage element type");
  // The root authority cannot exceed the declared storage mutability
  // (sec-mlir-dialect_package15.md section 64).
  if (auto declare = getStorage().getDefiningOp<StorageDeclareOp>()) {
    auto mutableAttr = declare->getAttrOfType<BoolAttr>("sec.mutable");
    if (isReadWrite(*place) && mutableAttr && !mutableAttr.getValue())
      return emitOpError("a rw Place root requires mutable storage");
  }
  return verifyPlaceRootMetadata(*this, getPlaceRootId(), getStorageIdentity(),
                                 getAddressSpace());
}

// A static Place root resolves its symbol to exactly one sec.static.global
// carrying an explicit sec.static_id and the address-taken marker, with the
// same element type and no more authority than the declaration (MD-116 §§ 3-5).
LogicalResult PlaceStaticOp::verify() {
  auto place = requirePlace(*this, getPlace().getType(), "result");
  if (failed(place))
    return failure();
  Operation *symbol =
      SymbolTable::lookupNearestSymbolFrom(*this, getGlobalAttr());
  auto global = dyn_cast_or_null<StaticGlobalOp>(symbol);
  if (!global)
    return emitOpError("global must name a sec.static.global");
  // P6 resolves the declaration and its roots together (MD-116 § 3(3)).
  if (place->getElementType() != global.getType())
    return emitOpError("Place element type must match the static's type");
  if (isReadWrite(*place) && !global.getIsMutable())
    return emitOpError("a rw Place root requires a mutable static");
  if (!global->getAttrOfType<IntegerAttr>("sec.static_id"))
    return emitOpError("the referenced static requires sec.static_id");
  auto addressTaken = global->getAttrOfType<BoolAttr>("sec.address_taken");
  if (!addressTaken || !addressTaken.getValue())
    return emitOpError(
        "the referenced static requires sec.address_taken = true");
  if (failed(verifyPlaceRootMetadata(*this, getPlaceRootId(), getStorageIdentity(),
                                     getAddressSpace()))) return failure();
  return verifyStaticPlaceIdentity(*this);
}

LogicalResult PlaceFieldOp::verify() {
  auto base = requirePlace(*this, getBase().getType(), "base");
  auto place = requirePlace(*this, getPlace().getType(), "result");
  if (failed(base) || failed(place))
    return failure();
  auto structType = dyn_cast<StructType>(base->getElementType());
  if (!structType)
    return emitOpError("base Place must denote a !sec.struct");
  auto field = lookupStructField(structType, getFieldAttr(), *this);
  if (failed(field))
    return failure();
  if (place->getElementType() != field->getType())
    return emitOpError("result Place must denote the selected field type");
  if (isReadWrite(*place) && !isReadWrite(*base))
    return emitOpError("a field Place cannot exceed its base authority");
  return success();
}

// A named array has the elements of the array it names (types.md section 22.1).
static Type namedArrayCarrier(Type type) {
  while (auto named = dyn_cast<NamedType>(type))
    type = named.getBase();
  return type;
}

LogicalResult PlaceArrayIndexInBoundsOp::verify() {
  auto base = requirePlace(*this, getBase().getType(), "base");
  if (failed(base))
    return failure();
  if (!isa<ArrayType>(namedArrayCarrier(base->getElementType())))
    return emitOpError("base Place must denote a fixed !sec.array");
  if (!isBuiltinIntegerSemanticType(getIndex().getType()))
    return emitOpError("index must have a builtin Sec integer semantic type");
  if (getIndexSigned() != isSignedIntegerSemanticType(getIndex().getType()))
    return emitOpError("index_signed must match the index semantic type");
  return success();
}

LogicalResult PlaceArrayElementOp::verify() {
  auto base = requirePlace(*this, getBase().getType(), "base");
  auto place = requirePlace(*this, getPlace().getType(), "result");
  if (failed(base) || failed(place))
    return failure();
  auto array = dyn_cast<ArrayType>(namedArrayCarrier(base->getElementType()));
  if (!array)
    return emitOpError("base Place must denote a fixed !sec.array");
  if (!isBuiltinIntegerSemanticType(getIndex().getType()))
    return emitOpError("index must have a builtin Sec integer semantic type");
  if (place->getElementType() != array.getElementType())
    return emitOpError("result Place must denote the array element type");
  if (place->getAuthority() != base->getAuthority())
    return emitOpError("an element Place keeps its base authority");
  return verifyArrayBoundsMetadata(*this, getBoundsKind(), getBoundsProof());
}

LogicalResult PlaceUnionPayloadOp::verify() {
  auto base = requirePlace(*this, getBase().getType(), "base");
  auto place = requirePlace(*this, getPlace().getType(), "result");
  if (failed(base) || failed(place))
    return failure();
  if (place->getAuthority() != base->getAuthority())
    return emitOpError("a payload Place keeps its base authority");
  Type payload;
  if (auto result = dyn_cast<ResultType>(base->getElementType())) {
    int64_t variant = getVariantAttr().getInt();
    if (variant != 0 && variant != 1)
      return emitOpError("a Result payload variant is 0 (Ok) or 1 (Err)");
    payload = variant == 0 ? result.getSuccessType() : result.getErrorType();
  } else {
    auto variant =
        lookupUnionVariant(base->getElementType(), getVariantAttr(), *this);
    if (failed(variant))
      return failure();
    StringRef kind = variant->getKind().getValue();
    if (kind == "single") {
      payload = variant->getPayload();
    } else if (kind == "fields") {
      // A struct-like payload is addressed as its canonical synthetic
      // payload struct: the same fields in declaration order.
      auto structType = dyn_cast<StructType>(place->getElementType());
      ArrayAttr fields = variant->getFields();
      if (!structType || structType.getFields().size() != fields.size())
        return emitOpError(
            "a fields payload Place must denote its synthetic payload struct");
      for (auto [index, attribute] : llvm::enumerate(fields)) {
        auto unionField = cast<UnionFieldAttr>(attribute);
        auto structField = cast<StructFieldAttr>(structType.getFields()[index]);
        if (unionField.getName() != structField.getName() ||
            unionField.getType() != structField.getType())
          return emitOpError(
              "a fields payload Place must denote its synthetic payload struct");
      }
      return success();
    } else {
      return emitOpError("the selected variant has no payload");
    }
  }
  if (place->getElementType() != payload)
    return emitOpError("result Place must denote the variant payload type");
  return success();
}

LogicalResult PlaceDerefOp::verify() {
  bool mutableReference = false;
  auto referent = referentOf(getReference().getType(), &mutableReference);
  if (failed(referent))
    return emitOpError("operand must be !sec.ref or !sec.ref_mut");
  auto place = requirePlace(*this, getPlace().getType(), "result");
  if (failed(place))
    return failure();
  if (place->getElementType() != *referent)
    return emitOpError("result Place must denote the referent type");
  if (isReadWrite(*place) != mutableReference)
    return emitOpError(
        "!sec.ref dereferences to a ro Place and !sec.ref_mut to a rw Place");
  return success();
}

// movesHeldSlice accepts a mutable slice moved out of a field of an aggregate
// value: no other Place names that aggregate (dialect v25 § 14).
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md — § 14.
static bool movesHeldSlice(PlaceReadOp read, Operation *user) {
  if (!isa<SliceMoveMutOp>(user))
    return false;
  auto module = read->getParentOfType<ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr();
  if (!version || version.getInt() < 25)
    return false;
  Operation *place = read.getPlace().getDefiningOp();
  bool field = false;
  while (auto step = dyn_cast_or_null<PlaceFieldOp>(place)) {
    field = true;
    place = step->getOperand(0).getDefiningOp();
  }
  return field && isa_and_nonnull<PlaceValueOp>(place);
}

LogicalResult PlaceReadOp::verify() {
  // A holder read takes a reference holder out of its own Place (mutable
  // storage, or a defer capture of a dynamic-epoch holder) with the facts of
  // that read; it only feeds validation, dereference, reborrow, shared copy
  // or comparison and never copies a mutable reference as a value (P17).
  if (getAction() == "holder") {
    auto place = requirePlace(*this, getPlace().getType(), "operand");
    if (failed(place))
      return failure();
    if (getResult().getType() != place->getElementType() ||
        !isa<RefType, RefMutType, SliceType, SliceMutType, StringViewType>(getResult().getType()))
      return emitOpError("a holder read yields the reference, slice or view its Place holds");
    if (!(*this)->getAttrOfType<DictionaryAttr>("sec.reference"))
      return emitOpError("a holder read carries the sec.reference facts of its point");
    for (Operation *user : getResult().getUsers())
      if (!isa<RefIsValidOp, PlaceDerefOp, LoweredTypedAddressOp, LoweredRebaseReferenceOp, RefReborrowSharedOp, RefReborrowMutOp, InterfaceViewOp, InterfaceUpcastOp,
               RefCopySharedOp, RefCompareOp, RefEndBorrowOp, SliceLenOp, SliceDataPtrOp, SliceFillOp,
               SliceIndexInBoundsOp, SliceElementPlaceOp, SliceReborrowSharedOp,
               SliceReborrowMutOp, SliceCopySharedOp, StringViewByteLenOp, StringViewTextOp,
               StringViewDecodeNextOp, SliceRangeNormalizeOp, SliceRangeCheckOp>(user) &&
          !movesHeldSlice(*this, user))
        return emitOpError("a holder read may only be validated, dereferenced, reborrowed, copied when shared or compared");
    return success();
  }
  // An observation copies nothing: its result only answers an active-variant test.
  if (getAction() == "observe" || getAction() == "candidate") {
    // A candidate is the payload a match guard may inspect before the arm commits
    // its move, so it also reads fields and roots borrows.
    for (Operation *user : getResult().getUsers()) {
      if (isa<UnionIsVariantOp, ResultIsErrOp>(user))
        continue;
      if (getAction() == "observe")
        return emitOpError("an observing read may only feed an active-variant test");
      if (!isa<StructExtractOp, PlaceValueOp>(user))
        return emitOpError("a guard candidate may only be inspected");
    }
    auto place = requirePlace(*this, getPlace().getType(), "operand");
    if (failed(place))
      return failure();
    if (getResult().getType() != place->getElementType())
      return emitOpError("result type must match the Place element type");
    return success();
  }
  if (failed(verifyHardwareInstanceCopy(*this, getResult().getType())) ||
      failed(verifyExclusiveReferenceCopy(*this, getResult().getType())))
    return failure();
  auto place = requirePlace(*this, getPlace().getType(), "operand");
  if (failed(place))
    return failure();
  if (getResult().getType() != place->getElementType())
    return emitOpError("result type must match the Place element type");
  if (getAction() != "copy-trivial")
    return emitOpError("schema-11 Place reads are copy-trivial");
  return success();
}

LogicalResult PlaceWriteOp::verify() {
  auto place = requirePlace(*this, getPlace().getType(), "operand");
  if (failed(place))
    return failure();
  if (!isReadWrite(*place))
    return emitOpError("a write requires a rw Place");
  if (getValue().getType() != place->getElementType())
    return emitOpError("value type must match the Place element type");
  return success();
}

LogicalResult RefBorrowSharedOp::verify() {
  auto place = requirePlace(*this, getPlace().getType(), "operand");
  if (failed(place))
    return failure();
  auto reference = dyn_cast<RefType>(getReference().getType());
  if (!reference || reference.getElementType() != place->getElementType())
    return emitOpError("result must be !sec.ref of the Place element type");
  return verifyReferenceMetadata(*this);
}

LogicalResult RefBorrowMutOp::verify() {
  auto place = requirePlace(*this, getPlace().getType(), "operand");
  if (failed(place))
    return failure();
  if (!isReadWrite(*place))
    return emitOpError("a mutable borrow requires a rw Place");
  auto reference = dyn_cast<RefMutType>(getReference().getType());
  if (!reference || reference.getElementType() != place->getElementType())
    return emitOpError("result must be !sec.ref_mut of the Place element type");
  return verifyReferenceMetadata(*this);
}

LogicalResult RefCopySharedOp::verify() {
  if (!isa<RefType>(getSource().getType()) ||
      getSource().getType() != getReference().getType())
    return emitOpError("copies a !sec.ref to the same !sec.ref type; !sec.ref_mut is never copied");
  return verifyReferenceMetadata(*this);
}

LogicalResult RefMoveOp::verify() {
  if (!isa<RefMutType>(getSource().getType()) ||
      getSource().getType() != getReference().getType())
    return emitOpError("moves a !sec.ref_mut to the same !sec.ref_mut type");
  return verifyReferenceMetadata(*this);
}

LogicalResult RefReborrowSharedOp::verify() {
  auto reference = dyn_cast<RefType>(getReference().getType());
  if (!reference)
    return emitOpError("result must be !sec.ref");
  Type source = getSource().getType();
  bool mutableSource = false;
  if (auto referent = referentOf(source, &mutableSource); succeeded(referent)) {
    if (*referent != reference.getElementType())
      return emitOpError("a reborrow of a reference keeps its referent type");
  } else if (auto place = dyn_cast<PlaceType>(source)) {
    if (place.getElementType() != reference.getElementType())
      return emitOpError("a sub-Place reborrow denotes the Place element type");
  } else {
    return emitOpError("source must be a reference or a dereferenced sub-Place");
  }
  if (failed(verifyDerivedBorrow(*this)))
    return failure();
  return verifyReferenceMetadata(*this);
}

LogicalResult RefReborrowMutOp::verify() {
  auto reference = dyn_cast<RefMutType>(getReference().getType());
  if (!reference)
    return emitOpError("result must be !sec.ref_mut");
  Type source = getSource().getType();
  bool mutableSource = false;
  if (auto referent = referentOf(source, &mutableSource); succeeded(referent)) {
    if (!mutableSource)
      return emitOpError("no shared-to-mutable reborrow");
    if (*referent != reference.getElementType())
      return emitOpError("a reborrow of a reference keeps its referent type");
  } else if (auto place = dyn_cast<PlaceType>(source)) {
    if (!isReadWrite(place))
      return emitOpError("a mutable sub-Place reborrow requires a rw Place");
    if (place.getElementType() != reference.getElementType())
      return emitOpError("a sub-Place reborrow denotes the Place element type");
  } else {
    return emitOpError("source must be a reference or a dereferenced sub-Place");
  }
  if (failed(verifyDerivedBorrow(*this)))
    return failure();
  return verifyReferenceMetadata(*this);
}

LogicalResult RefFromRawOp::verify() {
  auto module = (*this)->getParentOfType<ModuleOp>();
  auto version = module ? module->getAttrOfType<IntegerAttr>("sec.dialect_version") : IntegerAttr();
  if (!version || version.getInt() < 20)
    return emitOpError("raw-pointer operations require schema 20");
  auto pointer = dyn_cast<RawPtrType>(getPointer().getType());
  bool isMutable = false;
  auto referent = referentOf(getReference().getType(), &isMutable);
  if (!pointer || failed(referent) || *referent != pointer.getElementType())
    return emitOpError("forms a direct reference to the pointee type of a !sec.raw_ptr");
  if (getValidityPolicy() != "proven" || getValidityProof().value_or("") != "unsafe-caller-contract")
    return emitOpError("validity rests on the unsafe caller: validity_proof must be \"unsafe-caller-contract\"");
  return verifyReferenceMetadata(*this);
}

LogicalResult RefCompareOp::verify() {
  if (getPredicate() != "eq" && getPredicate() != "ne")
    return emitOpError("predicate must be eq or ne");
  bool leftMutable = false, rightMutable = false;
  auto left = referentOf(getLhs().getType(), &leftMutable);
  auto right = referentOf(getRhs().getType(), &rightMutable);
  if (failed(left) || failed(right) || *left != *right)
    return emitOpError("compares direct references to the same referent type");
  return success();
}

// verifyStaticComponent checks one compile-time initializer component of a
// static aggregate: a decimal integer or bool leaf, or an array of a struct's
// fields in declaration order or a fixed array's elements
// (compile_time_evaluation.md section 32).
// P20 sections 74 and 76: a static float is its canonical bit pattern,
// "bits:<unsigned decimal>", within the width of its binary format (plain
// !sec.float resolves to 32 or 64 bits later, so it admits 64).
static bool isStaticFloatType(Type type) {
  return isa<sec::FloatType>(type) || isBinaryFloat(type);
}

static LogicalResult verifyStaticFloatBits(Operation *op, Type type, StringRef text) {
  unsigned width = isa<sec::FloatType>(type) ? 64 : type.getIntOrFloatBitWidth();
  StringRef digits = text;
  llvm::APInt bits;
  if (!digits.consume_front("bits:") || digits.empty() ||
      !llvm::all_of(digits, [](char c) { return c >= '0' && c <= '9'; }) ||
      digits.getAsInteger(10, bits) || bits.getActiveBits() > width)
    return op->emitOpError("float static requires its canonical bit pattern \"bits:<decimal>\" within its binary format");
  return success();
}

// The canonical axis mapping of a dimension: sorted, unique axis identities
// with non-zero exponents (units.md § 18(9)).
static LogicalResult verifyDimensionAxes(Operation *op, ArrayAttr axes) {
  StringRef previous;
  bool first = true;
  for (Attribute entry : axes) {
    auto axis = dyn_cast<DictionaryAttr>(entry);
    auto name = axis ? axis.getAs<StringAttr>("axis") : StringAttr{};
    auto exponent = axis ? axis.getAs<IntegerAttr>("exponent") : IntegerAttr{};
    if (!axis || axis.size() != 2 || !name || !exponent || name.getValue().empty())
      return op->emitOpError("each axis is exactly {axis, exponent}");
    if (exponent.getValue().isZero())
      return op->emitOpError() << "axis " << name.getValue() << " has a zero exponent";
    if (!first && previous >= name.getValue())
      return op->emitOpError("axes must be sorted and unique by axis identity");
    previous = name.getValue();
    first = false;
  }
  return success();
}

// A static dimension leaf is {dimension = axes}, and {axis_count, bytes,
// literal} over its descriptor global after sec-lower-unit-dimensions.
static LogicalResult verifyStaticDimension(Operation *op, Attribute value) {
  auto leaf = dyn_cast<DictionaryAttr>(value);
  auto axes = leaf && leaf.size() == 1 ? leaf.getAs<ArrayAttr>("dimension") : ArrayAttr{};
  if (!axes)
    return op->emitOpError("UnitDimension static requires exactly {dimension = axes}");
  return verifyDimensionAxes(op, axes);
}

// After sec-lower-strings a string static is the plan's descriptor struct and
// its leaf names the literal global: {bytes, literal}, or {bytes = 0}.
static bool isStringDescriptorType(Type type) {
  return type.getDialect().getNamespace() == "llvm" && !sec::staticDecimalBits(type);
}

static LogicalResult verifyStaticStringDescriptor(Operation *op, Attribute value) {
  auto leaf = dyn_cast<DictionaryAttr>(value);
  // A decimal field or element is its carrier struct after
  // sec-lower-decimals; its exact pair stays the leaf.
  if (leaf && leaf.contains("decimal"))
    return sec::verifyStaticDecimalPair(op, value, 128);
  if (leaf && leaf.contains("axis_count"))
    return success(leaf.getAs<IntegerAttr>("axis_count") && leaf.getAs<IntegerAttr>("bytes") &&
                   leaf.size() == (leaf.getAs<FlatSymbolRefAttr>("literal") ? 3u : 2u));
  auto bytes = leaf ? leaf.getAs<IntegerAttr>("bytes") : IntegerAttr{};
  auto literal = leaf ? leaf.getAs<FlatSymbolRefAttr>("literal") : FlatSymbolRefAttr{};
  if (!bytes || bytes.getInt() < 0 || leaf.size() != (literal ? 2u : 1u) || static_cast<bool>(literal) != (bytes.getInt() != 0))
    return op->emitOpError("string descriptor static carries its byte count and its literal global");
  return success();
}

static LogicalResult verifyStaticComponent(Operation *op, Type type, Attribute value) {
  // An atomic component is initialized like its element (atomics.md § 11(4)).
  if (auto atomic = dyn_cast<AtomicType>(type))
    type = atomic.getElementType();
  // semantic_ir.md §§ 7(4)-(5), 28: validate the selected representation
  // without erasing the declaration's nominal identity from the global.
  if (sec::staticDecimalBits(type))
    return sec::verifyStaticDecimalInitializer(op, type, value);
  type = unwrapIdentityType(type);
  if (isa<UnitDimensionType>(type))
    return verifyStaticDimension(op, value);
  if (isStringDescriptorType(type))
    return verifyStaticStringDescriptor(op, value);
  if (auto structType = dyn_cast<StructType>(type)) {
    auto components = dyn_cast<ArrayAttr>(value);
    if (!components || components.size() != structType.getFields().size())
      return op->emitOpError("struct static initializer lists every field in declaration order");
    for (auto [field, component] : llvm::zip(structType.getFields(), components)) {
      auto fieldAttr = dyn_cast<StructFieldAttr>(field);
      if (!fieldAttr || failed(verifyStaticComponent(op, fieldAttr.getType(), component)))
        return failure();
    }
    return success();
  }
  // A detached register is its stored bytes (layout.md § 17(6)-(8)).
  if (isa<RegisterType>(type)) {
    auto definition = sec::detail::lookupRegister(op, type);
    auto bytes = dyn_cast<ArrayAttr>(value);
    if (!definition || !bytes || bytes.size() != (definition.getWidth() + 7) / 8)
      return op->emitOpError("register static initializer lists every stored byte");
    for (Attribute entry : bytes) {
      auto text = dyn_cast<StringAttr>(entry);
      unsigned byte = 0;
      if (!text || text.getValue().getAsInteger(10, byte) || byte > 255)
        return op->emitOpError("register static initializer component must be a byte");
    }
    return success();
  }
  if (auto arrayType = dyn_cast<ArrayType>(type)) {
    auto components = dyn_cast<ArrayAttr>(value);
    unsigned long long length = 0;
    if (!components || arrayType.getLength().getValue().getAsInteger(10, length) || components.size() != length)
      return op->emitOpError("array static initializer lists every element");
    for (Attribute component : components)
      if (failed(verifyStaticComponent(op, arrayType.getElementType(), component)))
        return failure();
    return success();
  }
  // SVV-2: a union, Option or Result value names its active variant and
  // carries the payload that variant declares (compile_time_evaluation.md
  // § 32(3)); an enum names a declared case and a string carries its text.
  auto dictionaryEntry = [&](StringRef key) -> Attribute {
    auto dictionary = dyn_cast<DictionaryAttr>(value);
    return dictionary ? dictionary.get(key) : Attribute{};
  };
  auto verifyVariantPayload = [&](StringRef variant, Type payload, ArrayAttr fields) -> LogicalResult {
    auto dictionary = dyn_cast<DictionaryAttr>(value);
    Attribute component = dictionary.get("payload");
    if (dictionary.size() != (component ? 2u : 1u))
      return op->emitOpError() << "variant " << variant << " static initializer has only variant and payload entries";
    if (fields && !fields.empty()) {
      auto components = dyn_cast_or_null<ArrayAttr>(component);
      if (!components || components.size() != fields.size())
        return op->emitOpError() << "variant " << variant << " static initializer lists every payload field";
      for (auto [field, item] : llvm::zip(fields, components)) {
        auto fieldAttr = dyn_cast<UnionFieldAttr>(field);
        if (!fieldAttr || failed(verifyStaticComponent(op, fieldAttr.getType(), item)))
          return failure();
      }
      return success();
    }
    if (!payload || isa<NoneType>(payload)) {
      if (component)
        return op->emitOpError() << "variant " << variant << " has no payload";
      return success();
    }
    if (!component)
      return op->emitOpError() << "variant " << variant << " static initializer requires its payload";
    return verifyStaticComponent(op, payload, component);
  };
  if (auto unionType = dyn_cast<UnionType>(type)) {
    auto name = dyn_cast_or_null<StringAttr>(dictionaryEntry("variant"));
    if (!name)
      return op->emitOpError("union static initializer names its active variant");
    for (Attribute attribute : unionType.getVariants())
      if (auto variant = dyn_cast<UnionVariantAttr>(attribute); variant && variant.getName() == name)
        return verifyVariantPayload(name.getValue(), variant.getPayload(), variant.getFields());
    return op->emitOpError() << "union static initializer names unknown variant " << name.getValue();
  }
  if (auto resultType = dyn_cast<ResultType>(type)) {
    auto name = dyn_cast_or_null<StringAttr>(dictionaryEntry("variant"));
    if (!name || (name.getValue() != "Ok" && name.getValue() != "Err"))
      return op->emitOpError("Result static initializer names Ok or Err");
    Type payload = name.getValue() == "Ok" ? resultType.getSuccessType() : resultType.getErrorType();
    return verifyVariantPayload(name.getValue(), payload, ArrayAttr{});
  }
  if (auto enumType = dyn_cast<EnumType>(type)) {
    auto name = dyn_cast_or_null<StringAttr>(dictionaryEntry("enum"));
    if (!name || cast<DictionaryAttr>(value).size() != 1)
      return op->emitOpError("enum static initializer names exactly one case");
    for (Attribute attribute : enumType.getCases())
      if (auto enumCase = dyn_cast<EnumCaseAttr>(attribute); enumCase && enumCase.getName() == name)
        return success();
    return op->emitOpError() << "enum static initializer names unknown case " << name.getValue();
  }
  if (isa<StringType>(type)) {
    auto text = dyn_cast_or_null<StringAttr>(dictionaryEntry("string"));
    if (!text || cast<DictionaryAttr>(value).size() != 1)
      return op->emitOpError("string static initializer carries exactly its text");
    return success();
  }
  auto leaf = dyn_cast<StringAttr>(value);
  if (!leaf)
    return op->emitOpError("static initializer leaf must be a decimal or bool string");
  if (type.isInteger(1))
    return leaf.getValue() == "true" || leaf.getValue() == "false"
               ? success()
               : op->emitOpError("bool static component must be true or false");
  if (isStaticFloatType(type))
    return verifyStaticFloatBits(op, type, leaf.getValue());
  // A char or rune leaf is its numeric value (static.md; layout.md § 20).
  if (!isBuiltinIntegerSemanticType(type) && !isa<CharType, RuneType>(type))
    return op->emitOpError("static aggregate components are builtin integers, characters, bools or aggregates of them");
  StringRef digits = leaf.getValue().starts_with("-") ? leaf.getValue().drop_front() : leaf.getValue();
  if (digits.empty() || !llvm::all_of(digits, [](char c) { return c >= '0' && c <= '9'; }))
    return op->emitOpError("integer static component requires a decimal value");
  return success();
}

// MD-062 § 7: a constant is the canonical mapping, one {axis, exponent}
// entry per non-zero axis in strictly ascending axis-identity order.
LogicalResult UnitDimensionConstantOp::verify() {
  if (!isa<UnitDimensionType>(getResult().getType()))
    return emitOpError("result must be !sec.unit_dimension");
  return verifyDimensionAxes(*this, getAxes());
}

LogicalResult UnitDimensionCompareOp::verify() {
  if (!isa<UnitDimensionType>(getLeft().getType()) || !isa<UnitDimensionType>(getRight().getType()))
    return emitOpError("operands must be !sec.unit_dimension");
  if (getPredicate() != "eq" && getPredicate() != "ne")
    return emitOpError("predicate must be eq or ne");
  return success();
}

LogicalResult ClockReadUTCOp::verify() {
  auto days = dyn_cast<IntegerType>(getEpochDays().getType());
  auto nanoseconds = dyn_cast<IntegerType>(getNanoseconds().getType());
  if (!days || !days.isSigned() || days.getWidth() != 32)
    return emitOpError("epoch days must be si32");
  if (!nanoseconds || !nanoseconds.isUnsigned() || nanoseconds.getWidth() != 64)
    return emitOpError("nanoseconds since midnight must be ui64");
  return success();
}

LogicalResult UnitDimensionAxisCountOp::verify() {
  if (!isa<UnitDimensionType>(getValue().getType()))
    return emitOpError("operand must be !sec.unit_dimension");
  // Like array.len, scalar layout resolution may select the plan's unsigned
  // pointer-width integer (MD-062 § 7(2)).
  Type result = getResult().getType();
  if (isa<UIntType>(result))
    return success();
  auto integer = dyn_cast<IntegerType>(result);
  if (!integer || !integer.isUnsigned() ||
      (integer.getWidth() != 32 && integer.getWidth() != 64))
    return emitOpError(
        "AxisCount result must be !sec.uint or resolved unsigned pointer-width integer");
  return success();
}

LogicalResult UnitDimensionIsDimensionlessOp::verify() {
  if (!isa<UnitDimensionType>(getValue().getType()))
    return emitOpError("operand must be !sec.unit_dimension");
  return success();
}

LogicalResult StaticGlobalOp::verify() {
  // semantic_ir.md §§ 7(4)-(5), 28; static.md §§ 15-16: an initializer
  // has the nominal type's representation; identity survives verification.
  Type type = unwrapIdentityType(getType());
  // An atomic static is initialized like its element (atomics.md § 11(4)).
  if (auto atomic = dyn_cast<AtomicType>(type))
    type = unwrapIdentityType(atomic.getElementType());
  StringRef treeKind = sec::staticDecimalBits(type) ? "decimal"
                       : isa<StructType, ArrayType, RegisterType>(type) ? "aggregate"
                       : isa<UnionType, ResultType>(type) ? "variant"
                       : isa<EnumType>(type)              ? "enum"
                       : isa<UnitDimensionType>(type)     ? "dimension"
                       : isa<StringType>(type) || isStringDescriptorType(type) ? "string"
                                                          : "";
  // A lowered dimension is a descriptor struct like a lowered string.
  if (treeKind == "string" && getInitial() == "dimension" && isStringDescriptorType(type))
    treeKind = "dimension";
  if (!treeKind.empty()) {
    if (getInitial() != treeKind)
      return emitOpError() << "static of this type requires initial = \"" << treeKind << "\"";
    auto components = (*this)->getAttr("sec.static_initializer");
    if (!components)
      return emitOpError() << treeKind << " static requires its sec.static_initializer tree";
    if (failed(verifyStaticComponent(*this, type, components)))
      return failure();
  } else {
  bool isBool = type.isInteger(1);
  if (isStaticFloatType(type)) {
    if (failed(verifyStaticFloatBits(*this, type, getInitial())))
      return failure();
  } else {
  if (!isBool && !isBuiltinIntegerSemanticType(type) && !isa<CharType, RuneType>(type))
    return emitOpError("static storage supports builtin integer, character and bool types");
  StringRef initial = getInitial();
  if (isBool && initial != "true" && initial != "false")
    return emitOpError("bool static requires initial value true or false");
  if (!isBool) {
    StringRef digits = initial.starts_with("-") ? initial.drop_front() : initial;
    if (digits.empty() || !llvm::all_of(digits, [](char c) { return c >= '0' && c <= '9'; }))
      return emitOpError("integer static requires a decimal initial value");
  }
  }
  }
  // sec.static_id is the module-local StaticID; two statics never share it
  // (MD-116 § 2(4)). Only earlier siblings are compared so a duplicate is
  // reported once.
  if (auto id = (*this)->getAttrOfType<IntegerAttr>("sec.static_id"))
    for (Operation *sibling = (*this)->getPrevNode(); sibling;
         sibling = sibling->getPrevNode())
      if (auto other = dyn_cast<StaticGlobalOp>(sibling))
        if (auto otherID = other->getAttrOfType<IntegerAttr>("sec.static_id");
            otherID && otherID.getInt() == id.getInt())
          return emitOpError() << "duplicate sec.static_id " << id.getInt();
  return success();
}

LogicalResult FailPanicOp::verify() {
  if (getReason().empty())
    return emitOpError("requires a registered panic reason");
  return success();
}

// TestEventOp::verify keeps test events inside explicit test entries or
// subtest bodies with a known logical kind (testing.md §§ 10.3, 22, 33.2,
// 36.1). A subtest event's `assertion` is the subtest's compact site id.
LogicalResult TestEventOp::verify() {
  StringRef kind = getKind();
  bool subtest = kind == "subtest-started" || kind == "subtest-finished";
  if (!subtest && kind != "expect-failed" && kind != "require-failed" &&
      kind != "fail" && kind != "skip" && kind != "log" &&
      kind != "unexpected-error")
    return emitOpError() << "has unknown test event kind \"" << kind << "\"";
  if (getAssertion() < 1)
    return emitOpError(subtest ? "requires a compact subtest site >= 1"
                               : "requires a compact AssertionId >= 1");
  size_t operands =
      kind == "unexpected-error" || kind == "subtest-finished" ? 1 : 0;
  // The runtime message of an assertion event or the runtime name of a
  // started subtest is one trailing string (testing.md §§ 12-18, 22.3).
  OperandRange values = getValue();
  if (values.size() % 2 == 1 && operands == 0 && isa<StringType>(values.back().getType()))
    values = values.drop_back();
  // An equality failure may carry its expected and actual values: two
  // scalars of one type (testing.md §§ 18.6, 19.1-19.3).
  auto isScalar = [](Type type) {
    for (;;) {
      if (auto named = dyn_cast<NamedType>(type))
        type = named.getBase();
      else if (auto distinct = dyn_cast<DistinctType>(type))
        type = distinct.getBase();
      else
        break;
    }
    return isa<IntegerType, mlir::FloatType, CharType, RuneType, EnumType, IntType, UIntType>(type);
  };
  bool equality = (kind == "expect-failed" || kind == "require-failed") &&
                  values.size() == 2;
  if (equality) {
    if (values[1].getType() != values[0].getType() ||
        (!isScalar(values[0].getType()) && !isa<StringType>(values[0].getType())))
      return emitOpError("equality values must be two scalars or strings of one type");
    operands = 2;
  }
  // A union error reports its variant index and, for a scalar payload, that
  // payload (testing.md §§ 10.3, 19.1-19.3).
  if (kind == "unexpected-error" && getValue().size() == 2) {
    if (!isa<IntegerType>(getValue()[0].getType()) || !isScalar(getValue()[1].getType()))
      return emitOpError("an unexpected-error payload follows an integer identity and is a scalar");
    operands = 2;
  }
  if (values.size() != operands)
    return emitOpError() << "kind \"" << kind << "\" takes " << operands
                         << " operand(s)";
  if (kind == "subtest-finished") {
    auto outcome = dyn_cast<IntegerType>(getValue().front().getType());
    if (!outcome || outcome.getWidth() != 8)
      return emitOpError("subtest-finished carries the child's 8-bit outcome");
  }
  auto function = (*this)->getParentOfType<func::FuncOp>();
  if (!function || (!function->getAttrOfType<DictionaryAttr>("sec.test_entry") &&
                    !function->getAttrOfType<DictionaryAttr>("sec.subtest")))
    return emitOpError("must be inside a function with sec.test_entry or sec.subtest");
  return success();
}

LogicalResult FailReferenceGenerationOp::verify() {
  if (getReason() != "panic.invalid-reference-generation")
    return emitOpError("reason must be panic.invalid-reference-generation");
  return success();
}

bool sec::isReferenceDependentStorage(Value storage) {
  if (auto declare = storage.getDefiningOp<StorageDeclareOp>())
    if (auto addressTaken =
            declare->getAttrOfType<BoolAttr>("sec.address_taken");
        addressTaken && addressTaken.getValue())
      return true;
  return llvm::any_of(storage.getUsers(), [](Operation *user) {
    return isa<PlaceStorageOp>(user);
  });
}

bool sec::hasPlaceOrReferenceType(Operation *operation) {
  auto placeOrReference = [](Type type) {
    return isa<PlaceType, RefType, RefMutType>(type);
  };
  return llvm::any_of(operation->getOperandTypes(), placeOrReference) ||
         llvm::any_of(operation->getResultTypes(), placeOrReference);
}
