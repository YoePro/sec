// Lower exact Sec decimals to their canonical carriers on the native track:
// !sec.decimal is the literal struct {i64 coefficient, i32 scale} and
// !sec.decimal128 is {i128 coefficient, i32 scale}. The value is
// coefficient × 10^(-scale) with the whole signed int32 scale domain.
// Constants, exact widening and comparison of mathematical values lower here;
// the values travel through function signatures, calls, branches, local
// storage and Result/union payloads unchanged.
//
// Rules:
//   - rules/types/types.md — § 12.1(1)-(3)
//   - rules/memory/layout.md — § 19 (decimal carriers {i64,i32}, {i128,i32})
//   - rules/foundations/operators.md — §§ 17(7) widening, 27.1(7) comparison
//   - rules/mlir/sec_mlir_lowering.md — staged lowering, no hidden fallback
//   - rules/mlir/packages/sec-mlir-dialect_package21.md — §§ 30-32 (core pass)
//   - rules/mlir/lowering-versions/sec_mlir_lowering_v17.md — §§ 3-9

#include "sec/Conversion/SecToLLVM/Passes.h"
#include "mlir/Dialect/Arith/IR/Arith.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlow.h"
#include "mlir/Dialect/ControlFlow/IR/ControlFlowOps.h"
#include "mlir/Dialect/Func/IR/FuncOps.h"
#include "mlir/Dialect/Func/Transforms/FuncConversions.h"
#include "mlir/Dialect/LLVMIR/LLVMDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Transforms/DialectConversion.h"
#include "sec/Dialect/Sec/SecOps.h"
#include "sec/Dialect/Sec/SecTypes.h"
#include "llvm/ADT/StringSwitch.h"
#include <limits>
#include "../SecToCore/ScalarContainers.h"
#include "DecimalStatics.h"

namespace sec {
#define GEN_PASS_DEF_SECLOWERDECIMALCORE
#define GEN_PASS_DEF_SECLOWERDECIMALS
#include "sec/Conversion/SecToLLVM/Passes.h.inc"
} // namespace sec

using namespace mlir;

namespace {

// The coefficient width of a decimal type, looking through named types; 0
// for any other type.
unsigned coefficientBits(Type type) {
  while (auto named = dyn_cast<sec::NamedType>(type))
    type = named.getBase();
  if (isa<sec::DecimalType>(type))
    return 64;
  if (isa<sec::Decimal128Type>(type))
    return 128;
  return 0;
}

LLVM::LLVMStructType carrierType(MLIRContext *context, unsigned bits) {
  return LLVM::LLVMStructType::getLiteral(
      context, {IntegerType::get(context, bits), IntegerType::get(context, 32)});
}

Value integerConstant(OpBuilder &builder, Location loc, unsigned bits,
                      const APInt &value) {
  auto type = IntegerType::get(builder.getContext(), bits);
  return arith::ConstantOp::create(builder, loc, type,
                                   builder.getIntegerAttr(type, value));
}

// --sec-lower-decimal-core (package21 § 31) rewrites one decimal operation at
// a time with the same exact sequences as the carrier lowering. While it does,
// a built decimal keeps its decimal type: the operation's own (possibly
// named) result type when the width agrees, otherwise the plain type of the
// width. The scope lives on the rewriting thread only.
struct CoreContext {
  bool active = false;
  Type result;
};
thread_local CoreContext coreContext;

class CoreScope {
public:
  explicit CoreScope(Type result) : saved(coreContext) { coreContext = {true, result}; }
  ~CoreScope() { coreContext = saved; }

private:
  CoreContext saved;
};

Value buildDecimal(OpBuilder &builder, Location loc, unsigned bits,
                   Value coefficient, Value scale) {
  if (coreContext.active) {
    Type type = coreContext.result;
    if (!type || coefficientBits(type) != bits)
      type = bits == 64 ? Type(sec::DecimalType::get(builder.getContext()))
                        : Type(sec::Decimal128Type::get(builder.getContext()));
    return sec::DecimalFromPartsOp::create(builder, loc, type, coefficient, scale);
  }
  Value value = LLVM::UndefOp::create(builder, loc,
                                      carrierType(builder.getContext(), bits));
  value = LLVM::InsertValueOp::create(builder, loc, value, coefficient,
                                      ArrayRef<int64_t>{0});
  return LLVM::InsertValueOp::create(builder, loc, value, scale,
                                     ArrayRef<int64_t>{1});
}

// The coefficient (0) or scale (1) of a decimal: a carrier field, or, before
// physical layout, a sec.decimal.parts result.
Value field(OpBuilder &builder, Location loc, Value decimal, int64_t index) {
  if (!isa<LLVM::LLVMStructType>(decimal.getType())) {
    auto parts = sec::DecimalPartsOp::create(
        builder, loc, builder.getIntegerType(coefficientBits(decimal.getType())),
        builder.getI32Type(), decimal);
    return parts->getResult(index);
  }
  return LLVM::ExtractValueOp::create(builder, loc, decimal,
                                      ArrayRef<int64_t>{index});
}

std::optional<arith::CmpIPredicate> comparePredicate(StringRef predicate) {
  return llvm::StringSwitch<std::optional<arith::CmpIPredicate>>(predicate)
      .Case("eq", arith::CmpIPredicate::eq)
      .Case("ne", arith::CmpIPredicate::ne)
      .Case("lt", arith::CmpIPredicate::slt)
      .Case("le", arith::CmpIPredicate::sle)
      .Case("gt", arith::CmpIPredicate::sgt)
      .Case("ge", arith::CmpIPredicate::sge)
      .Default(std::nullopt);
}

// 10^exponent in `wide` bits for 0 <= exponent < 128 by binary
// exponentiation; every partial product is at most the final power, which
// the callers keep within the wide domain.
Value powerOfTen(OpBuilder &builder, Location loc, unsigned wide,
                 Value exponent) {
  auto expType = cast<IntegerType>(exponent.getType());
  Value result = integerConstant(builder, loc, wide, APInt(wide, 1));
  APInt factor(wide, 10);
  for (unsigned bit = 0; bit < 7; ++bit) {
    Value mask = integerConstant(builder, loc, expType.getWidth(),
                                 APInt(expType.getWidth(), 1ull << bit));
    Value set = arith::CmpIOp::create(
        builder, loc, arith::CmpIPredicate::ne,
        arith::AndIOp::create(builder, loc, exponent, mask),
        integerConstant(builder, loc, expType.getWidth(),
                        APInt(expType.getWidth(), 0)));
    Value multiplied = arith::MulIOp::create(
        builder, loc, result, integerConstant(builder, loc, wide, factor));
    result = arith::SelectOp::create(builder, loc, set, multiplied, result);
    factor = factor * factor;
  }
  return result;
}

// Exact comparison of a = ca·10^-sa and b = cb·10^-sb (operators.md
// § 27.1(7)). The operand with the smaller scale is brought to the larger
// one in twice the coefficient width. A scale distance beyond
// L = 19 (i64) or 38 (i128) digits makes the scaled side dominate every
// coefficient magnitude, so it is replaced by signum(c)·10^(L+1); otherwise
// |c|·10^d < 2^(2W-1) and the product is exact.
Value compareExactParts(OpBuilder &builder, Location loc, unsigned wide, unsigned limit,
                        arith::CmpIPredicate predicate, Value ca, Value sa, Value cb, Value sb);

Value compareDecimals(OpBuilder &builder, Location loc, unsigned bits,
                      arith::CmpIPredicate predicate, Value left, Value right) {
  unsigned wide = 2 * bits;
  unsigned limit = bits == 64 ? 19 : 38;
  auto i64 = builder.getI64Type();
  auto wideType = IntegerType::get(builder.getContext(), wide);
  Value ca = arith::ExtSIOp::create(builder, loc, wideType, field(builder, loc, left, 0));
  Value cb = arith::ExtSIOp::create(builder, loc, wideType, field(builder, loc, right, 0));
  Value sa = arith::ExtSIOp::create(builder, loc, i64, field(builder, loc, left, 1));
  Value sb = arith::ExtSIOp::create(builder, loc, i64, field(builder, loc, right, 1));
  return compareExactParts(builder, loc, wide, limit, predicate, ca, sa, cb, sb);
}

// The comparison of ca·10^-sa with cb·10^-sb for coefficients of `wide`
// bits whose magnitudes stay below 10^limit, where |c|·10^limit fits `wide`.
Value compareExactParts(OpBuilder &builder, Location loc, unsigned wide, unsigned limit,
                        arith::CmpIPredicate predicate, Value ca, Value sa, Value cb, Value sb) {
  Value zero64 = integerConstant(builder, loc, 64, APInt(64, 0));
  Value distance = arith::SubIOp::create(builder, loc, sa, sb);
  Value scaleRight = arith::CmpIOp::create(builder, loc, arith::CmpIPredicate::sgt, distance, zero64);
  Value scaleLeft = arith::CmpIOp::create(builder, loc, arith::CmpIPredicate::slt, distance, zero64);
  Value magnitude = arith::SelectOp::create(
      builder, loc, scaleLeft, arith::SubIOp::create(builder, loc, zero64, distance), distance);
  Value dominant = arith::CmpIOp::create(
      builder, loc, arith::CmpIPredicate::sgt, magnitude,
      integerConstant(builder, loc, 64, APInt(64, limit)));
  Value exponent = arith::SelectOp::create(builder, loc, dominant, zero64, magnitude);
  Value power = powerOfTen(builder, loc, wide, exponent);
  Value zero = integerConstant(builder, loc, wide, APInt(wide, 0));
  APInt bigValue(wide, 1);
  for (unsigned index = 0; index <= limit; ++index)
    bigValue = bigValue * APInt(wide, 10);
  Value big = integerConstant(builder, loc, wide, bigValue);
  Value negativeBig = arith::SubIOp::create(builder, loc, zero, big);
  auto scaled = [&](Value coefficient) {
    Value positive = arith::CmpIOp::create(builder, loc, arith::CmpIPredicate::sgt, coefficient, zero);
    Value negative = arith::CmpIOp::create(builder, loc, arith::CmpIPredicate::slt, coefficient, zero);
    Value bound = arith::SelectOp::create(
        builder, loc, positive, big,
        arith::SelectOp::create(builder, loc, negative, negativeBig, zero));
    Value product = arith::MulIOp::create(builder, loc, coefficient, power);
    return arith::SelectOp::create(builder, loc, dominant, bound, product);
  };
  Value lhs = arith::SelectOp::create(builder, loc, scaleLeft, scaled(ca), ca);
  Value rhs = arith::SelectOp::create(builder, loc, scaleRight, scaled(cb), cb);
  return arith::CmpIOp::create(builder, loc, predicate, lhs, rhs);
}

// The exact working domain of one decimal operation (operators.md
// §§ 27-28). `bits` is the coefficient width W, `wide` the working width,
// `digits` the most decimal digits a W-bit coefficient can have (19 or 39)
// and `farLimit` the operand scale distance beyond which an addition of two
// nonzero operands cannot have a representable exact result (2·digits).
struct DecimalDomain {
  unsigned bits, wide, digits, farLimit;
};

DecimalDomain domainFor(unsigned bits) {
  if (bits == 64)
    return {64, 256, 19, 38};
  return {128, 512, 39, 78};
}

Value i64Constant(OpBuilder &builder, Location loc, int64_t value) {
  return integerConstant(builder, loc, 64, APInt(64, value, true));
}

Value selectValue(OpBuilder &builder, Location loc, Value condition, Value yes, Value no) {
  return arith::SelectOp::create(builder, loc, condition, yes, no);
}

Value compare(OpBuilder &builder, Location loc, arith::CmpIPredicate predicate,
              Value left, Value right) {
  return arith::CmpIOp::create(builder, loc, predicate, left, right);
}

Value minimum(OpBuilder &builder, Location loc, Value left, Value right) {
  return selectValue(builder, loc, compare(builder, loc, arith::CmpIPredicate::slt, left, right), left, right);
}

Value maximum(OpBuilder &builder, Location loc, Value left, Value right) {
  return selectValue(builder, loc, compare(builder, loc, arith::CmpIPredicate::sgt, left, right), left, right);
}

// Whether a wide value lies in the signed W-bit coefficient domain,
// including the asymmetric minimum (§ 27.1(4)).
Value fitsCoefficient(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                      Value value) {
  APInt minimumValue = APInt::getSignedMinValue(domain.bits).sext(domain.wide);
  APInt maximumValue = APInt::getSignedMaxValue(domain.bits).sext(domain.wide);
  Value low = compare(builder, loc, arith::CmpIPredicate::sge, value,
                      integerConstant(builder, loc, domain.wide, minimumValue));
  Value high = compare(builder, loc, arith::CmpIPredicate::sle, value,
                       integerConstant(builder, loc, domain.wide, maximumValue));
  return arith::AndIOp::create(builder, loc, low, high);
}

// The representation of an exact value N·10^(-s0) (N in the wide domain)
// at the scale closest to the preferred scale P (§ 27.1(3)-(5)), with the
// failure classification of § 27.4(2): PrecisionExhausted when the minimal
// coefficient does not fit, otherwise ScaleOverflow when no int32 scale
// represents the value.
struct DecimalOutcome {
  Value value, precisionExhausted, scaleOverflow;
};

DecimalOutcome representExact(OpBuilder &builder, Location loc,
                              const DecimalDomain &domain, Value exact,
                              Value exactScale, Value preferred) {
  unsigned wide = domain.wide;
  Value zero = integerConstant(builder, loc, wide, APInt(wide, 0));
  Value isZero = compare(builder, loc, arith::CmpIPredicate::eq, exact, zero);
  // Remove every factor of ten, largest power-of-two digit groups first.
  Value stripped = exact;
  Value removed = i64Constant(builder, loc, 0);
  for (unsigned group = 128; group >= 1; group /= 2) {
    APInt power(wide, 1);
    bool fits = true;
    for (unsigned index = 0; index < group && fits; ++index) {
      bool overflow = false;
      power = power.smul_ov(APInt(wide, 10), overflow);
      fits = !overflow;
    }
    if (!fits)
      continue;
    Value divisor = integerConstant(builder, loc, wide, power);
    Value divisible = compare(builder, loc, arith::CmpIPredicate::eq,
                              arith::RemSIOp::create(builder, loc, stripped, divisor), zero);
    stripped = selectValue(builder, loc, divisible,
                           arith::DivSIOp::create(builder, loc, stripped, divisor), stripped);
    removed = selectValue(builder, loc, divisible,
                          arith::AddIOp::create(builder, loc, removed, i64Constant(builder, loc, group)),
                          removed);
  }
  Value minimalScale = arith::SubIOp::create(builder, loc, exactScale, removed);
  Value fits = fitsCoefficient(builder, loc, domain, stripped);
  Value nonzero = arith::XOrIOp::create(builder, loc, isZero,
                                        integerConstant(builder, loc, 1, APInt(1, 1)));
  Value precision = arith::AndIOp::create(
      builder, loc, nonzero,
      arith::XOrIOp::create(builder, loc, fits, integerConstant(builder, loc, 1, APInt(1, 1))));
  // The finest exact scale appends as many digits as the coefficient holds.
  Value extra = i64Constant(builder, loc, 0);
  APInt power(wide, 1);
  for (unsigned digit = 1; digit <= domain.digits; ++digit) {
    power = power * APInt(wide, 10);
    Value scaled = arith::MulIOp::create(builder, loc, stripped,
                                         integerConstant(builder, loc, wide, power));
    extra = selectValue(builder, loc, fitsCoefficient(builder, loc, domain, scaled),
                        i64Constant(builder, loc, digit), extra);
  }
  Value finestScale = arith::AddIOp::create(builder, loc, minimalScale, extra);
  Value int32Min = i64Constant(builder, loc, std::numeric_limits<int32_t>::min());
  Value int32Max = i64Constant(builder, loc, std::numeric_limits<int32_t>::max());
  Value low = maximum(builder, loc, minimalScale, int32Min);
  Value high = minimum(builder, loc, finestScale, int32Max);
  Value noScale = compare(builder, loc, arith::CmpIPredicate::sgt, low, high);
  Value scaleOverflow = arith::AndIOp::create(
      builder, loc, arith::AndIOp::create(builder, loc, nonzero, fits), noScale);
  Value selected = maximum(builder, loc, low, minimum(builder, loc, preferred, high));
  Value zeroScale = maximum(builder, loc, int32Min, minimum(builder, loc, preferred, int32Max));
  Value exponent = arith::SubIOp::create(builder, loc, selected, minimalScale);
  Value coefficient = arith::MulIOp::create(builder, loc, stripped,
                                            powerOfTen(builder, loc, wide, exponent));
  coefficient = selectValue(builder, loc, isZero, zero, coefficient);
  Value scale = selectValue(builder, loc, isZero, zeroScale, selected);
  auto coefficientType = IntegerType::get(builder.getContext(), domain.bits);
  Value result = buildDecimal(builder, loc, domain.bits,
                              arith::TruncIOp::create(builder, loc, coefficientType, coefficient),
                              arith::TruncIOp::create(builder, loc, builder.getI32Type(), scale));
  return {result, precision, scaleOverflow};
}

Value reasonConstant(OpBuilder &builder, Location loc, StringRef reason) {
  return sec::ArithmeticFailureReasonConstantOp::create(
      builder, loc, sec::ArithmeticFailureReasonType::get(builder.getContext()),
      builder.getStringAttr(reason));
}

// (candidate, failed, reason) of a checked decimal operation.
SmallVector<Value> checkedResults(OpBuilder &builder, Location loc, const DecimalOutcome &outcome,
                                  Value divisionByZero = Value()) {
  Value failed = arith::OrIOp::create(builder, loc, outcome.precisionExhausted,
                                      outcome.scaleOverflow);
  Value reason = selectValue(
      builder, loc, outcome.precisionExhausted, reasonConstant(builder, loc, "precision-exhausted"),
      selectValue(builder, loc, outcome.scaleOverflow, reasonConstant(builder, loc, "scale-overflow"),
                  reasonConstant(builder, loc, "none")));
  if (divisionByZero) {
    failed = arith::OrIOp::create(builder, loc, failed, divisionByZero);
    reason = selectValue(builder, loc, divisionByZero,
                         reasonConstant(builder, loc, "division-by-zero"), reason);
  }
  return {outcome.value, failed, reason};
}

// A widened operand. `nominal` is the scale the preferred-scale rule reads:
// the operand's own scale, or 0 for a typed integer operand that the
// representation had to carry at a negative scale (operators.md § 17(9a)).
struct Operand {
  Value coefficient, scale, isZero, nominal;
};

Operand widen(OpBuilder &builder, Location loc, const DecimalDomain &domain, Value decimal) {
  auto wideType = IntegerType::get(builder.getContext(), domain.wide);
  Value coefficient = arith::ExtSIOp::create(builder, loc, wideType, field(builder, loc, decimal, 0));
  Value scale = arith::ExtSIOp::create(builder, loc, builder.getI64Type(), field(builder, loc, decimal, 1));
  Value isZero = compare(builder, loc, arith::CmpIPredicate::eq, coefficient,
                         integerConstant(builder, loc, domain.wide, APInt(domain.wide, 0)));
  return {coefficient, scale, isZero, scale};
}

Value extendInteger(OpBuilder &builder, Location loc, Value value, unsigned wide);

// operators.md § 17(9a), § 27.4(2): a typed integer operand as the exact
// decimal nearest scale 0 (scale 0 when its coefficient fits, otherwise the
// least negative scale that holds it). precisionExhausted reports an
// integer whose minimal coefficient does not fit; ScaleOverflow cannot occur.
DecimalOutcome representExact(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                              Value exact, Value exactScale, Value preferred);

DecimalOutcome widenIntegerOperand(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                                   Value integer) {
  DecimalDomain wider = domain;
  unsigned width = cast<IntegerType>(integer.getType()).getWidth();
  wider.wide = std::max(domain.wide, (width + 1 + 63) / 64 * 64);
  Value zero = i64Constant(builder, loc, 0);
  return representExact(builder, loc, wider, extendInteger(builder, loc, integer, wider.wide), zero, zero);
}

// The operands of a binary decimal operation; an integer side is widened
// with its nominal scale 0 and its widening failure flag returned.
std::pair<Operand, Operand> operandsOf(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                                       Value left, Value right, std::optional<uint32_t> integerSide,
                                       Value &integerFailed) {
  Value values[2] = {left, right};
  if (integerSide) {
    DecimalOutcome widened = widenIntegerOperand(builder, loc, domain, values[*integerSide]);
    values[*integerSide] = widened.value;
    integerFailed = widened.precisionExhausted;
  }
  Operand a = widen(builder, loc, domain, values[0]), b = widen(builder, loc, domain, values[1]);
  Value zero = i64Constant(builder, loc, 0);
  if (integerSide)
    (*integerSide == 0 ? a : b).nominal = zero;
  return {a, b};
}

// a ± b exactly (§ 27.1): both operands at P = max(sa, sb). A zero operand
// contributes nothing, so the other keeps its own exact representation; two
// nonzero operands farther apart than `farLimit` digits need more digits
// than the coefficient holds (PrecisionExhausted).
DecimalOutcome addOrSubtract(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                             bool subtract, Operand a, Operand b) {
  Value preferred = maximum(builder, loc, a.scale, b.scale);
  Value nominal = maximum(builder, loc, a.nominal, b.nominal);
  Value leftShift = arith::SubIOp::create(builder, loc, preferred, a.scale);
  Value rightShift = arith::SubIOp::create(builder, loc, preferred, b.scale);
  Value limit = i64Constant(builder, loc, domain.farLimit);
  Value far = compare(builder, loc, arith::CmpIPredicate::sgt,
                      arith::AddIOp::create(builder, loc, leftShift, rightShift), limit);
  Value scaledLeft = arith::MulIOp::create(
      builder, loc, a.coefficient, powerOfTen(builder, loc, domain.wide, minimum(builder, loc, leftShift, limit)));
  Value scaledRight = arith::MulIOp::create(
      builder, loc, b.coefficient, powerOfTen(builder, loc, domain.wide, minimum(builder, loc, rightShift, limit)));
  auto combine = [&](Value x, Value y) -> Value {
    if (subtract)
      return arith::SubIOp::create(builder, loc, x, y);
    return arith::AddIOp::create(builder, loc, x, y);
  };
  Value zero = integerConstant(builder, loc, domain.wide, APInt(domain.wide, 0));
  Value exact = selectValue(builder, loc, a.isZero, combine(zero, b.coefficient),
                            selectValue(builder, loc, b.isZero, a.coefficient,
                                        combine(scaledLeft, scaledRight)));
  Value exactScale = selectValue(builder, loc, a.isZero, b.scale,
                                 selectValue(builder, loc, b.isZero, a.scale, preferred));
  DecimalOutcome outcome = representExact(builder, loc, domain, exact, exactScale, nominal);
  Value bothNonzero = arith::AndIOp::create(
      builder, loc, arith::XOrIOp::create(builder, loc, a.isZero, integerConstant(builder, loc, 1, APInt(1, 1))),
      arith::XOrIOp::create(builder, loc, b.isZero, integerConstant(builder, loc, 1, APInt(1, 1))));
  Value tooFar = arith::AndIOp::create(builder, loc, far, bothNonzero);
  outcome.precisionExhausted = arith::OrIOp::create(builder, loc, outcome.precisionExhausted, tooFar);
  outcome.scaleOverflow = arith::AndIOp::create(
      builder, loc, outcome.scaleOverflow,
      arith::XOrIOp::create(builder, loc, tooFar, integerConstant(builder, loc, 1, APInt(1, 1))));
  return outcome;
}

// a · b: exact product at sa + sb, an exactly zero product at max(sa, sb)
// (§ 27.1(5a)).
DecimalOutcome multiply(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                        Operand a, Operand b) {
  Value exact = arith::MulIOp::create(builder, loc, a.coefficient, b.coefficient);
  Value sum = arith::AddIOp::create(builder, loc, a.scale, b.scale);
  Value productIsZero = arith::OrIOp::create(builder, loc, a.isZero, b.isZero);
  Value preferred = selectValue(builder, loc, productIsZero, maximum(builder, loc, a.nominal, b.nominal),
                                arith::AddIOp::create(builder, loc, a.nominal, b.nominal));
  return representExact(builder, loc, domain, exact, sum, preferred);
}

// The value-based forms used by unit conversions: plain decimal operands.
DecimalOutcome multiply(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                        Value left, Value right) {
  return multiply(builder, loc, domain, widen(builder, loc, domain, left), widen(builder, loc, domain, right));
}

DecimalOutcome addOrSubtract(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                             bool subtract, Value left, Value right) {
  return addOrSubtract(builder, loc, domain, subtract, widen(builder, loc, domain, left),
                       widen(builder, loc, domain, right));
}

DecimalOutcome negate(OpBuilder &builder, Location loc, const DecimalDomain &domain, Value value) {
  Operand a = widen(builder, loc, domain, value);
  Value exact = arith::SubIOp::create(
      builder, loc, integerConstant(builder, loc, domain.wide, APInt(domain.wide, 0)), a.coefficient);
  return representExact(builder, loc, domain, exact, a.scale, a.scale);
}

Value notValue(OpBuilder &builder, Location loc, Value value) {
  return arith::XOrIOp::create(builder, loc, value, integerConstant(builder, loc, 1, APInt(1, 1)));
}

Value absolute(OpBuilder &builder, Location loc, Value value) {
  auto type = cast<IntegerType>(value.getType());
  Value zero = integerConstant(builder, loc, type.getWidth(), APInt(type.getWidth(), 0));
  return selectValue(builder, loc, compare(builder, loc, arith::CmpIPredicate::slt, value, zero),
                     arith::SubIOp::create(builder, loc, zero, value), value);
}

// Remove every factor `base` from a positive wide value, largest
// power-of-two groups first; returns the rest and the removed count.
std::pair<Value, Value> removeFactor(OpBuilder &builder, Location loc, unsigned wide,
                                     Value value, unsigned base) {
  Value zero = integerConstant(builder, loc, wide, APInt(wide, 0));
  Value count = i64Constant(builder, loc, 0);
  for (unsigned group = 128; group >= 1; group /= 2) {
    APInt power(wide, 1);
    bool fits = true;
    for (unsigned index = 0; index < group && fits; ++index) {
      bool overflow = false;
      power = power.smul_ov(APInt(wide, base), overflow);
      fits = !overflow;
    }
    if (!fits)
      continue;
    Value divisor = integerConstant(builder, loc, wide, power);
    Value divisible = compare(builder, loc, arith::CmpIPredicate::eq,
                              arith::RemSIOp::create(builder, loc, value, divisor), zero);
    value = selectValue(builder, loc, divisible, arith::DivSIOp::create(builder, loc, value, divisor), value);
    count = selectValue(builder, loc, divisible,
                        arith::AddIOp::create(builder, loc, count, i64Constant(builder, loc, group)), count);
  }
  return {value, count};
}

// base^exponent for 0 <= exponent < 128 in `wide` bits.
Value powerOf(OpBuilder &builder, Location loc, unsigned wide, unsigned base, Value exponent) {
  Value result = integerConstant(builder, loc, wide, APInt(wide, 1));
  APInt factor(wide, base);
  for (unsigned bit = 0; bit < 7; ++bit) {
    Value set = compare(builder, loc, arith::CmpIPredicate::ne,
                        arith::AndIOp::create(builder, loc, exponent, i64Constant(builder, loc, 1ll << bit)),
                        i64Constant(builder, loc, 0));
    result = selectValue(builder, loc, set,
                         arith::MulIOp::create(builder, loc, result, integerConstant(builder, loc, wide, factor)),
                         result);
    factor = factor * factor;
  }
  return result;
}

// round(ca·10^e / cb) with NearestEven (§ 27.2(2)) for |e| <= farLimit and
// cb != 0; the dividend and divisor stay exact in the wide domain.
Value roundedQuotient(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                      Value ca, Value cb, Value exponent) {
  unsigned wide = domain.wide;
  Value zero64 = i64Constant(builder, loc, 0);
  Value up = maximum(builder, loc, exponent, zero64);
  Value down = maximum(builder, loc, arith::SubIOp::create(builder, loc, zero64, exponent), zero64);
  Value numerator = arith::MulIOp::create(builder, loc, ca, powerOfTen(builder, loc, wide, up));
  Value denominator = arith::MulIOp::create(builder, loc, cb, powerOfTen(builder, loc, wide, down));
  Value quotient = arith::DivSIOp::create(builder, loc, numerator, denominator);
  Value remainder = arith::RemSIOp::create(builder, loc, numerator, denominator);
  Value twice = arith::ShLIOp::create(builder, loc, absolute(builder, loc, remainder),
                                      integerConstant(builder, loc, wide, APInt(wide, 1)));
  Value magnitude = absolute(builder, loc, denominator);
  Value beyond = compare(builder, loc, arith::CmpIPredicate::sgt, twice, magnitude);
  Value tie = compare(builder, loc, arith::CmpIPredicate::eq, twice, magnitude);
  Value zero = integerConstant(builder, loc, wide, APInt(wide, 0));
  Value odd = compare(builder, loc, arith::CmpIPredicate::ne,
                      arith::AndIOp::create(builder, loc, quotient, integerConstant(builder, loc, wide, APInt(wide, 1))),
                      zero);
  Value away = arith::OrIOp::create(builder, loc, beyond, arith::AndIOp::create(builder, loc, tie, odd));
  Value negative = arith::XOrIOp::create(
      builder, loc, compare(builder, loc, arith::CmpIPredicate::slt, numerator, zero),
      compare(builder, loc, arith::CmpIPredicate::slt, denominator, zero));
  Value step = selectValue(builder, loc, negative, integerConstant(builder, loc, wide, APInt::getAllOnes(wide)),
                           integerConstant(builder, loc, wide, APInt(wide, 1)));
  return selectValue(builder, loc, away, arith::AddIOp::create(builder, loc, quotient, step), quotient);
}

// a / b (§§ 27.2-27.4). A zero divisor is DivisionByZero. An exactly
// representable quotient (the divisor without its factors 2 and 5 divides
// the dividend, and the minimal coefficient fits at an int32 scale) keeps
// the result-scale rule. Otherwise the finest int32 scale whose
// NearestEven-rounded coefficient fits, keeping the whole-number part, is
// selected; a quotient whose whole part cannot be kept fails.
DecimalOutcome divide(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                      Operand a, Operand b, Value &divisionByZero) {
  unsigned wide = domain.wide;
  divisionByZero = b.isZero;
  Value one = integerConstant(builder, loc, wide, APInt(wide, 1));
  Value divisor = selectValue(builder, loc, b.isZero, one, b.coefficient);
  Value preferred = maximum(builder, loc, a.nominal, b.nominal);
  // Exact path: |cb| = 2^x·5^y·r with gcd(r, 10) = 1.
  auto [withoutTwos, twos] = removeFactor(builder, loc, wide, absolute(builder, loc, divisor), 2);
  auto [rest, fives] = removeFactor(builder, loc, wide, withoutTwos, 5);
  Value zero = integerConstant(builder, loc, wide, APInt(wide, 0));
  Value terminating = compare(builder, loc, arith::CmpIPredicate::eq,
                              arith::RemSIOp::create(builder, loc, a.coefficient, rest), zero);
  Value digits = maximum(builder, loc, twos, fives);
  Value exact = arith::MulIOp::create(
      builder, loc, arith::DivSIOp::create(builder, loc, a.coefficient, rest),
      arith::MulIOp::create(builder, loc,
                            powerOf(builder, loc, wide, 2, arith::SubIOp::create(builder, loc, digits, twos)),
                            powerOf(builder, loc, wide, 5, arith::SubIOp::create(builder, loc, digits, fives))));
  exact = selectValue(builder, loc, compare(builder, loc, arith::CmpIPredicate::slt, divisor, zero),
                      arith::SubIOp::create(builder, loc, zero, exact), exact);
  Value exactScale = arith::AddIOp::create(builder, loc, arith::SubIOp::create(builder, loc, a.scale, b.scale), digits);
  DecimalOutcome exactOutcome = representExact(builder, loc, domain, exact, exactScale, preferred);
  Value useExact = arith::AndIOp::create(
      builder, loc, terminating,
      notValue(builder, loc, arith::OrIOp::create(builder, loc, exactOutcome.precisionExhausted,
                                                  exactOutcome.scaleOverflow)));
  // Rounded path: the largest exponent e (scale e + sa - sb) in
  // [-farLimit, farLimit] whose rounded coefficient fits, by binary search
  // (fitting is monotone in e; at -farLimit the quotient rounds to 0 or ±1).
  auto fitsAt = [&](Value exponent) {
    return fitsCoefficient(builder, loc, domain,
                           roundedQuotient(builder, loc, domain, a.coefficient, divisor, exponent));
  };
  Value zero64 = i64Constant(builder, loc, 0);
  Value limit = i64Constant(builder, loc, domain.farLimit);
  Value lowest = i64Constant(builder, loc, -static_cast<int64_t>(domain.farLimit));
  Value found = lowest;
  for (int bit = 7; bit >= 0; --bit) {
    Value candidate = arith::AddIOp::create(builder, loc, found, i64Constant(builder, loc, 1ll << bit));
    Value inRange = compare(builder, loc, arith::CmpIPredicate::sle, candidate, limit);
    Value safe = minimum(builder, loc, candidate, limit);
    found = selectValue(builder, loc, arith::AndIOp::create(builder, loc, inRange, fitsAt(safe)), candidate, found);
  }
  Value distance = arith::SubIOp::create(builder, loc, a.scale, b.scale);
  Value int32Max = i64Constant(builder, loc, std::numeric_limits<int32_t>::max());
  Value int32Min = i64Constant(builder, loc, std::numeric_limits<int32_t>::min());
  Value cap = arith::SubIOp::create(builder, loc, int32Max, distance);
  // Beyond the finest scale the quotient's magnitude is below half a unit:
  // it rounds to zero at int32.Max (§ 27.2(3)-(4)).
  Value belowRange = compare(builder, loc, arith::CmpIPredicate::slt, cap, lowest);
  Value exponent = maximum(builder, loc, minimum(builder, loc, found, cap), lowest);
  Value scale = arith::AddIOp::create(builder, loc, exponent, distance);
  Value coarse = compare(builder, loc, arith::CmpIPredicate::slt, scale, int32Min);
  // A negative scale keeps the whole-number part only when every dropped
  // whole digit is zero: 10^-scale divides trunc(V), V = ca·10^n / cb with
  // n = sb - sa (§ 27.2(3)). Beyond farLimit digits that never holds for a
  // quotient without an exact representation.
  Value negativeScale = compare(builder, loc, arith::CmpIPredicate::slt, scale, zero64);
  Value wholeShift = arith::SubIOp::create(builder, loc, zero64, distance);
  Value wholeInRange = compare(builder, loc, arith::CmpIPredicate::sle, wholeShift, limit);
  Value whole = arith::DivSIOp::create(
      builder, loc,
      arith::MulIOp::create(builder, loc, a.coefficient,
                            powerOfTen(builder, loc, wide,
                                       maximum(builder, loc, minimum(builder, loc, wholeShift, limit), zero64))),
      divisor);
  Value dropped = powerOfTen(builder, loc, wide,
                             minimum(builder, loc, maximum(builder, loc, arith::SubIOp::create(builder, loc, zero64, scale), zero64),
                                     limit));
  Value wholeKept = arith::AndIOp::create(
      builder, loc, wholeInRange,
      compare(builder, loc, arith::CmpIPredicate::eq, arith::RemSIOp::create(builder, loc, whole, dropped), zero));
  Value admissible = arith::OrIOp::create(builder, loc, notValue(builder, loc, negativeScale), wholeKept);
  Value rounded = roundedQuotient(builder, loc, domain, a.coefficient, divisor, exponent);
  rounded = selectValue(builder, loc, belowRange, zero, rounded);
  scale = selectValue(builder, loc, belowRange, int32Max, maximum(builder, loc, scale, int32Min));
  auto coefficientType = IntegerType::get(builder.getContext(), domain.bits);
  Value roundedValue = buildDecimal(builder, loc, domain.bits,
                                    arith::TruncIOp::create(builder, loc, coefficientType, rounded),
                                    arith::TruncIOp::create(builder, loc, builder.getI32Type(), scale));
  Value lostWhole = notValue(builder, loc, admissible);
  Value roundFails = arith::AndIOp::create(builder, loc, notValue(builder, loc, belowRange),
                                           arith::OrIOp::create(builder, loc, lostWhole, coarse));
  Value fails = arith::AndIOp::create(builder, loc, notValue(builder, loc, useExact), roundFails);
  // § 27.4(2): an exact quotient keeps its own classification; a whole part
  // that cannot be kept needs more coefficient digits; a whole part kept
  // only beyond int32.Min needs a scale outside int32.
  Value precisionClass = arith::OrIOp::create(
      builder, loc, arith::AndIOp::create(builder, loc, terminating, exactOutcome.precisionExhausted),
      arith::AndIOp::create(builder, loc, lostWhole,
                            notValue(builder, loc, arith::AndIOp::create(builder, loc, terminating,
                                                                         exactOutcome.scaleOverflow))));
  Value precision = arith::AndIOp::create(builder, loc, fails, precisionClass);
  Value scaleOverflow = arith::AndIOp::create(builder, loc, fails, notValue(builder, loc, precisionClass));
  Value value = selectValue(builder, loc, useExact, exactOutcome.value, roundedValue);
  Value valid = notValue(builder, loc, b.isZero);
  return {value, arith::AndIOp::create(builder, loc, precision, valid),
          arith::AndIOp::create(builder, loc, scaleOverflow, valid)};
}

// 10^exponent mod modulus for 0 <= exponent < 2^33 and 0 < modulus, by
// square and multiply; every product stays below modulus^2.
Value powerOfTenModulo(OpBuilder &builder, Location loc, unsigned wide, Value exponent, Value modulus) {
  Value result = arith::RemSIOp::create(builder, loc, integerConstant(builder, loc, wide, APInt(wide, 1)), modulus);
  Value base = arith::RemSIOp::create(builder, loc, integerConstant(builder, loc, wide, APInt(wide, 10)), modulus);
  for (unsigned bit = 0; bit < 34; ++bit) {
    Value set = compare(builder, loc, arith::CmpIPredicate::ne,
                        arith::AndIOp::create(builder, loc, exponent, i64Constant(builder, loc, 1ll << bit)),
                        i64Constant(builder, loc, 0));
    Value multiplied = arith::RemSIOp::create(builder, loc, arith::MulIOp::create(builder, loc, result, base), modulus);
    result = selectValue(builder, loc, set, multiplied, result);
    base = arith::RemSIOp::create(builder, loc, arith::MulIOp::create(builder, loc, base, base), modulus);
  }
  return result;
}

// a % b with truncation (§ 28): both operands exactly at P = max(sa, sb),
// remainder = a' - trunc(a'/b')·b' with the dividend's sign. A divisor
// scaled past every dividend magnitude leaves the dividend unchanged; a
// dividend scaled by 10^d is reduced modulo |b| first.
DecimalOutcome remainder(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                         Operand a, Operand b, Value &divisionByZero) {
  unsigned wide = domain.wide;
  divisionByZero = b.isZero;
  Value one = integerConstant(builder, loc, wide, APInt(wide, 1));
  Value divisor = selectValue(builder, loc, b.isZero, one, b.coefficient);
  Value preferred = maximum(builder, loc, a.scale, b.scale);
  Value zero64 = i64Constant(builder, loc, 0);
  Value digitLimit = i64Constant(builder, loc, domain.digits);
  // sa >= sb: the divisor moves up by d = sa - sb digits.
  Value divisorShift = arith::SubIOp::create(builder, loc, a.scale, b.scale);
  Value divisorShifted = compare(builder, loc, arith::CmpIPredicate::sgt, divisorShift, zero64);
  Value divisorDominates = compare(builder, loc, arith::CmpIPredicate::sgt, divisorShift, digitLimit);
  Value scaledDivisor = arith::MulIOp::create(
      builder, loc, divisor,
      powerOfTen(builder, loc, wide, minimum(builder, loc, maximum(builder, loc, divisorShift, zero64), digitLimit)));
  Value divisorCase = selectValue(builder, loc, divisorDominates, a.coefficient,
                                  arith::RemSIOp::create(builder, loc, a.coefficient, scaledDivisor));
  // sa < sb: the dividend moves up by d = sb - sa digits, reduced modulo |b|.
  Value modulus = absolute(builder, loc, divisor);
  Value dividendShift = arith::SubIOp::create(builder, loc, b.scale, a.scale);
  Value factor = powerOfTenModulo(builder, loc, wide, maximum(builder, loc, dividendShift, zero64), modulus);
  Value magnitude = arith::RemSIOp::create(
      builder, loc,
      arith::MulIOp::create(builder, loc,
                            arith::RemSIOp::create(builder, loc, absolute(builder, loc, a.coefficient), modulus),
                            factor),
      modulus);
  Value zero = integerConstant(builder, loc, wide, APInt(wide, 0));
  Value dividendCase = selectValue(builder, loc,
                                   compare(builder, loc, arith::CmpIPredicate::slt, a.coefficient, zero),
                                   arith::SubIOp::create(builder, loc, zero, magnitude), magnitude);
  Value exact = selectValue(builder, loc, divisorShifted, divisorCase,
                            selectValue(builder, loc,
                                        compare(builder, loc, arith::CmpIPredicate::slt, divisorShift, zero64),
                                        dividendCase,
                                        arith::RemSIOp::create(builder, loc, a.coefficient, divisor)));
  DecimalOutcome outcome = representExact(builder, loc, domain, exact, preferred,
                                          maximum(builder, loc, a.nominal, b.nominal));
  Value valid = notValue(builder, loc, b.isZero);
  outcome.precisionExhausted = arith::AndIOp::create(builder, loc, outcome.precisionExhausted, valid);
  outcome.scaleOverflow = arith::AndIOp::create(builder, loc, outcome.scaleOverflow, valid);
  return outcome;
}

APInt powerOfTenConstant(unsigned wide, int64_t exponent) {
  APInt result(wide, 1);
  for (int64_t index = 0; index < exponent; ++index)
    result = result * APInt(wide, 10);
  return result;
}

// T op T on the fixed grid S of a fixed-scale decimal type (MD-049
// §§ 12(1), 12(4), 15(4)). Every operand of T already has scale S, so the
// exact result's coefficient at S is a rational N / D computed from the
// coefficients: a ± b is ca ± cb, a·b is ca·cb·10^-S, a / b is ca·10^S / cb
// and a % b is the truncating ca % cb. A nonintegral N / D or one outside
// the coefficient width is PrecisionExhausted; nothing is rounded and the
// scale never overflows. S is a compile-time constant, so every power of
// ten is a constant; a distance beyond the coefficient's digits makes any
// nonzero result fail without materializing a larger power.
DecimalOutcome fixedScale(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                          StringRef kind, int64_t scale, ValueRange operands,
                          Value &divisionByZero) {
  Operand a = widen(builder, loc, domain, operands[0]);
  Value zero = integerConstant(builder, loc, domain.wide, APInt(domain.wide, 0));
  Value one = integerConstant(builder, loc, domain.wide, APInt(domain.wide, 1));
  Value falseValue = arith::ConstantOp::create(builder, loc, builder.getBoolAttr(false));
  Value numerator, exhausted = falseValue;
  auto power = [&](int64_t exponent) {
    return integerConstant(builder, loc, domain.wide, powerOfTenConstant(domain.wide, exponent));
  };
  auto nonzero = [&](Value value) { return compare(builder, loc, arith::CmpIPredicate::ne, value, zero); };
  // numerator / denominator must be an integer; the caller checks its width.
  auto exactQuotient = [&](Value dividend, Value divisor) {
    Value rest = arith::RemSIOp::create(builder, loc, dividend, divisor);
    exhausted = arith::OrIOp::create(builder, loc, exhausted, nonzero(rest));
    return arith::DivSIOp::create(builder, loc, dividend, divisor).getResult();
  };
  if (kind == "neg") {
    numerator = arith::SubIOp::create(builder, loc, zero, a.coefficient);
  } else {
    Operand b = widen(builder, loc, domain, operands[1]);
    if (kind == "add" || kind == "sub") {
      numerator = kind == "add" ? arith::AddIOp::create(builder, loc, a.coefficient, b.coefficient).getResult()
                                : arith::SubIOp::create(builder, loc, a.coefficient, b.coefficient).getResult();
    } else if (kind == "mul") {
      Value product = arith::MulIOp::create(builder, loc, a.coefficient, b.coefficient);
      if (scale > static_cast<int64_t>(domain.farLimit) || -scale > static_cast<int64_t>(domain.digits)) {
        exhausted = nonzero(product);
        numerator = zero;
      } else if (scale >= 0) {
        numerator = exactQuotient(product, power(scale));
      } else {
        numerator = arith::MulIOp::create(builder, loc, product, power(-scale));
      }
    } else {
      divisionByZero = b.isZero;
      Value divisor = selectValue(builder, loc, b.isZero, one, b.coefficient);
      if (kind == "rem") {
        numerator = arith::RemSIOp::create(builder, loc, a.coefficient, divisor);
      } else if (scale > static_cast<int64_t>(domain.farLimit) || -scale > static_cast<int64_t>(domain.digits)) {
        exhausted = nonzero(a.coefficient);
        numerator = zero;
      } else if (scale >= 0) {
        numerator = exactQuotient(arith::MulIOp::create(builder, loc, a.coefficient, power(scale)), divisor);
      } else {
        numerator = exactQuotient(a.coefficient, arith::MulIOp::create(builder, loc, divisor, power(-scale)));
      }
    }
  }
  exhausted = arith::OrIOp::create(builder, loc, exhausted,
                                   notValue(builder, loc, fitsCoefficient(builder, loc, domain, numerator)));
  if (divisionByZero)
    exhausted = arith::AndIOp::create(builder, loc, exhausted, notValue(builder, loc, divisionByZero));
  auto coefficientType = IntegerType::get(builder.getContext(), domain.bits);
  Value result = buildDecimal(builder, loc, domain.bits,
                              arith::TruncIOp::create(builder, loc, coefficientType, numerator),
                              integerConstant(builder, loc, 32, APInt(32, scale, true)));
  return {result, exhausted, falseValue};
}

class DecimalBinaryLowering : public OpConversionPattern<sec::DecimalBinaryCheckedOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalBinaryCheckedOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    unsigned bits = op.getNumResults() == 3 ? coefficientBits(op->getResult(0).getType()) : 0;
    StringRef kind = op.getKind();
    if (!bits || op.getNumResults() != 3)
      return rewriter.notifyMatchFailure(op, "requires a checked decimal operation");
    DecimalDomain domain = domainFor(bits);
    Location loc = op.getLoc();
    Value divisionByZero;
    DecimalOutcome outcome;
    if (IntegerAttr fixed = op.getFixedScaleAttr()) {
      outcome = fixedScale(rewriter, loc, domain, kind, fixed.getInt(),
                           ValueRange{adaptor.getLeft(), adaptor.getRight()}, divisionByZero);
      rewriter.replaceOp(op, checkedResults(rewriter, loc, outcome, divisionByZero));
      return success();
    }
    // operators.md § 17(9a): a typed integer operand widens before the
    // operation; an integer with no exact coefficient fails the operation
    // with PrecisionExhausted (§ 27.4(2)) ahead of any operation failure.
    Value integerFailed;
    auto [a, b] = operandsOf(rewriter, loc, domain, adaptor.getLeft(), adaptor.getRight(),
                             op.getIntegerOperand(), integerFailed);
    if (kind == "mul")
      outcome = multiply(rewriter, loc, domain, a, b);
    else if (kind == "add" || kind == "sub")
      outcome = addOrSubtract(rewriter, loc, domain, kind == "sub", a, b);
    else if (kind == "div")
      outcome = divide(rewriter, loc, domain, a, b, divisionByZero);
    else if (kind == "rem")
      outcome = remainder(rewriter, loc, domain, a, b, divisionByZero);
    else
      return rewriter.notifyMatchFailure(op, "unknown decimal arithmetic kind");
    if (integerFailed) {
      Value kept = notValue(rewriter, loc, integerFailed);
      outcome.precisionExhausted = arith::OrIOp::create(rewriter, loc, outcome.precisionExhausted, integerFailed);
      outcome.scaleOverflow = arith::AndIOp::create(rewriter, loc, outcome.scaleOverflow, kept);
      if (divisionByZero)
        divisionByZero = arith::AndIOp::create(rewriter, loc, divisionByZero, kept);
    }
    rewriter.replaceOp(op, checkedResults(rewriter, loc, outcome, divisionByZero));
    return success();
  }
};

class DecimalUnaryLowering : public OpConversionPattern<sec::DecimalUnaryOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalUnaryOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    unsigned bits = coefficientBits(op.getValue().getType());
    if (!bits || op.getKind() != "neg" || op.getNumResults() != 3)
      return rewriter.notifyMatchFailure(op, "requires decimal negation");
    Location loc = op.getLoc();
    if (IntegerAttr fixed = op.getFixedScaleAttr()) {
      Value none;
      rewriter.replaceOp(op, checkedResults(rewriter, loc,
                                            fixedScale(rewriter, loc, domainFor(bits), "neg", fixed.getInt(),
                                                       ValueRange{adaptor.getValue()}, none)));
      return success();
    }
    rewriter.replaceOp(op, checkedResults(rewriter, loc,
                                          negate(rewriter, loc, domainFor(bits), adaptor.getValue())));
    return success();
  }
};

class ConstDecimalLowering : public OpConversionPattern<sec::ConstDecimalOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::ConstDecimalOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    unsigned bits = coefficientBits(op.getResult().getType());
    if (!bits)
      return rewriter.notifyMatchFailure(op, "requires a decimal result");
    StringRef text = op.getCoefficient();
    // The verifier admits only a signed decimal integer in the domain.
    APInt coefficient(bits, text, 10);
    Location loc = op.getLoc();
    Value scale = integerConstant(rewriter, loc, 32,
                                  APInt(32, static_cast<uint32_t>(op.getScale())));
    rewriter.replaceOp(op, buildDecimal(rewriter, loc, bits,
                                        integerConstant(rewriter, loc, bits, coefficient),
                                        scale));
    return success();
  }
};

class DecimalWidenLowering : public OpConversionPattern<sec::DecimalWidenOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalWidenOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Value coefficient = arith::ExtSIOp::create(
        rewriter, loc, rewriter.getIntegerType(128), field(rewriter, loc, adaptor.getValue(), 0));
    rewriter.replaceOp(op, buildDecimal(rewriter, loc, 128, coefficient,
                                        field(rewriter, loc, adaptor.getValue(), 1)));
    return success();
  }
};

// value.Scale is the carrier's int32 scale field, bridged to the semantic
// si32 result; the bridge reconciles with the checked-integer lowering.
class DecimalScaleLowering : public OpConversionPattern<sec::DecimalScaleOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalScaleOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    Value scale = field(rewriter, loc, adaptor.getValue(), 1);
    Type result = op.getResult().getType();
    if (scale.getType() != result)
      scale = rewriter.create<UnrealizedConversionCastOp>(loc, result, scale).getResult(0);
    rewriter.replaceOp(op, scale);
    return success();
  }
};

// `try value.Scale = s` (core-library.md § 10.1; MD-066 §§ 2(4), 8(5)):
// with d = s - e, a finer scale multiplies the coefficient by 10^d and is
// PrecisionExhausted when the product leaves the coefficient domain; a
// coarser one divides by 10^-d and is PrecisionLoss when a dropped digit is
// not zero. Zero rescales to every scale. A distance beyond `digits` makes
// any nonzero coefficient fail, so the power stays below 10^(digits+1).
// On failure the original value is returned and the caller keeps it.
class DecimalRescaleLowering : public OpConversionPattern<sec::DecimalRescaleOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalRescaleOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    unsigned bits = coefficientBits(op.getValue().getType());
    if (!bits)
      return rewriter.notifyMatchFailure(op, "requires a decimal value");
    Location loc = op.getLoc();
    DecimalDomain domain = domainFor(bits);
    Value value = adaptor.getValue();
    Operand a = widen(rewriter, loc, domain, value);
    Value requested = adaptor.getScale();
    auto i32 = rewriter.getI32Type();
    if (requested.getType() != i32)
      requested = rewriter.create<UnrealizedConversionCastOp>(loc, i32, requested).getResult(0);
    Value target = arith::ExtSIOp::create(rewriter, loc, rewriter.getI64Type(), requested);
    Value distance = arith::SubIOp::create(rewriter, loc, target, a.scale);
    Value zero64 = i64Constant(rewriter, loc, 0);
    Value finer = compare(rewriter, loc, arith::CmpIPredicate::sge, distance, zero64);
    Value magnitude = selectValue(rewriter, loc, finer, distance,
                                  arith::SubIOp::create(rewriter, loc, zero64, distance));
    Value limit = i64Constant(rewriter, loc, domain.digits);
    Value far = compare(rewriter, loc, arith::CmpIPredicate::sgt, magnitude, limit);
    Value power = powerOfTen(rewriter, loc, domain.wide, minimum(rewriter, loc, magnitude, limit));
    Value product = arith::MulIOp::create(rewriter, loc, a.coefficient, power);
    Value quotient = arith::DivSIOp::create(rewriter, loc, a.coefficient, power);
    Value remainder = arith::RemSIOp::create(rewriter, loc, a.coefficient, power);
    Value wideZero = integerConstant(rewriter, loc, domain.wide, APInt(domain.wide, 0));
    Value nonzero = notValue(rewriter, loc, a.isZero);
    Value farNonzero = arith::AndIOp::create(rewriter, loc, far, nonzero);
    Value exhausted = arith::AndIOp::create(
        rewriter, loc, finer,
        arith::OrIOp::create(rewriter, loc, farNonzero,
                             notValue(rewriter, loc, fitsCoefficient(rewriter, loc, domain, product))));
    Value lossy = arith::AndIOp::create(
        rewriter, loc, notValue(rewriter, loc, finer),
        arith::OrIOp::create(rewriter, loc, farNonzero,
                             compare(rewriter, loc, arith::CmpIPredicate::ne, remainder, wideZero)));
    Value failed = arith::OrIOp::create(rewriter, loc, exhausted, lossy);
    Value coefficient = selectValue(rewriter, loc, a.isZero, wideZero,
                                    selectValue(rewriter, loc, finer, product, quotient));
    coefficient = arith::TruncIOp::create(rewriter, loc, rewriter.getIntegerType(bits), coefficient);
    Value rescaled = buildDecimal(rewriter, loc, bits, coefficient, requested);
    Value result = selectValue(rewriter, loc, failed, value, rescaled);
    rewriter.replaceOp(op, ValueRange{result, failed, exhausted});
    return success();
  }
};

// round(numerator / divisor) once by a canonical rounding kind; defined
// with the unit conversions below.
FailureOr<Value> roundedQuotient(OpBuilder &builder, Location loc, unsigned wide, Value numerator,
                                 Value divisor, StringRef mode, Value *inexactOut);

// RoundTo(scale[, mode]) (core-library.md § 10.5(2)-(3)): with d = t - s, a
// finer target multiplies the coefficient by 10^d and is PrecisionExhausted
// when it leaves the coefficient domain; a coarser one divides by 10^-d and
// rounds once by the mode (a distance beyond digits+1 behaves like digits+1,
// whose divisor already exceeds twice every coefficient), which always fits.
// Zero rounds to every scale. The result carries exactly the requested scale.
class DecimalRoundToLowering : public OpConversionPattern<sec::DecimalRoundToOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalRoundToOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    unsigned bits = coefficientBits(op.getValue().getType());
    if (!bits)
      return rewriter.notifyMatchFailure(op, "requires a decimal value");
    Location loc = op.getLoc();
    DecimalDomain domain = domainFor(bits);
    Operand a = widen(rewriter, loc, domain, adaptor.getValue());
    Value requested = adaptor.getScale();
    auto i32 = rewriter.getI32Type();
    if (requested.getType() != i32)
      requested = rewriter.create<UnrealizedConversionCastOp>(loc, i32, requested).getResult(0);
    Value target = arith::ExtSIOp::create(rewriter, loc, rewriter.getI64Type(), requested);
    Value distance = arith::SubIOp::create(rewriter, loc, target, a.scale);
    Value zero64 = i64Constant(rewriter, loc, 0);
    Value finer = compare(rewriter, loc, arith::CmpIPredicate::sge, distance, zero64);
    Value magnitude = selectValue(rewriter, loc, finer, distance,
                                  arith::SubIOp::create(rewriter, loc, zero64, distance));
    Value limit = i64Constant(rewriter, loc, domain.digits + 1);
    Value far = compare(rewriter, loc, arith::CmpIPredicate::sgt, magnitude, limit);
    Value power = powerOfTen(rewriter, loc, domain.wide, minimum(rewriter, loc, magnitude, limit));
    Value product = arith::MulIOp::create(rewriter, loc, a.coefficient, power);
    FailureOr<Value> rounded = roundedQuotient(rewriter, loc, domain.wide, a.coefficient, power, op.getMode(), nullptr);
    if (failed(rounded))
      return rewriter.notifyMatchFailure(op, "unknown rounding");
    Value wideZero = integerConstant(rewriter, loc, domain.wide, APInt(domain.wide, 0));
    Value nonzero = notValue(rewriter, loc, a.isZero);
    Value exhausted = arith::AndIOp::create(
        rewriter, loc, arith::AndIOp::create(rewriter, loc, finer, nonzero),
        arith::OrIOp::create(rewriter, loc, far,
                             notValue(rewriter, loc, fitsCoefficient(rewriter, loc, domain, product))));
    Value coefficient = selectValue(rewriter, loc, a.isZero, wideZero,
                                    selectValue(rewriter, loc, finer, product, *rounded));
    coefficient = selectValue(rewriter, loc, exhausted, wideZero, coefficient);
    coefficient = arith::TruncIOp::create(rewriter, loc, rewriter.getIntegerType(bits), coefficient);
    Value result = buildDecimal(rewriter, loc, bits, coefficient, requested);
    rewriter.replaceOp(op, ValueRange{result, exhausted});
    return success();
  }
};

// Abs() (core-library.md § 10.5(1)): the coefficient's magnitude at the
// same scale; only the minimum coefficient has no magnitude in the domain and
// fails with OverflowError.Overflow.
class DecimalAbsLowering : public OpConversionPattern<sec::DecimalAbsOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalAbsOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    unsigned bits = coefficientBits(op.getValue().getType());
    if (!bits)
      return rewriter.notifyMatchFailure(op, "requires a decimal value");
    Location loc = op.getLoc();
    DecimalDomain domain = domainFor(bits);
    Operand a = widen(rewriter, loc, domain, adaptor.getValue());
    Value wideZero = integerConstant(rewriter, loc, domain.wide, APInt(domain.wide, 0));
    Value negative = compare(rewriter, loc, arith::CmpIPredicate::slt, a.coefficient, wideZero);
    Value magnitude = selectValue(rewriter, loc, negative,
                                  arith::SubIOp::create(rewriter, loc, wideZero, a.coefficient), a.coefficient);
    Value failed = notValue(rewriter, loc, fitsCoefficient(rewriter, loc, domain, magnitude));
    Value coefficient = selectValue(rewriter, loc, failed, wideZero, magnitude);
    coefficient = arith::TruncIOp::create(rewriter, loc, rewriter.getIntegerType(bits), coefficient);
    Value scale = arith::TruncIOp::create(rewriter, loc, rewriter.getI32Type(), a.scale);
    rewriter.replaceOp(op, ValueRange{buildDecimal(rewriter, loc, bits, coefficient, scale), failed});
    return success();
  }
};

// Floor/Ceiling/Truncate/Round (core-library.md § 10.5(4)): a fractional
// value (s > 0) rounds once by the mode to an integer, which always fits at
// scale 0 because a fractional coefficient has fewer whole digits than the
// coefficient holds; an already integral value (s <= 0) is unchanged. Either
// way the result prefers scale 0 and otherwise takes the nearest exact scale.
class DecimalIntegralLowering : public OpConversionPattern<sec::DecimalIntegralOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalIntegralOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    unsigned bits = coefficientBits(op.getValue().getType());
    if (!bits)
      return rewriter.notifyMatchFailure(op, "requires a decimal value");
    Location loc = op.getLoc();
    DecimalDomain domain = domainFor(bits);
    Operand a = widen(rewriter, loc, domain, adaptor.getValue());
    Value zero64 = i64Constant(rewriter, loc, 0);
    Value fractional = compare(rewriter, loc, arith::CmpIPredicate::sgt, a.scale, zero64);
    Value down = minimum(rewriter, loc, maximum(rewriter, loc, a.scale, zero64), i64Constant(rewriter, loc, domain.digits + 1));
    FailureOr<Value> rounded = roundedQuotient(rewriter, loc, domain.wide, a.coefficient,
                                               powerOfTen(rewriter, loc, domain.wide, down), op.getMode(), nullptr);
    if (failed(rounded))
      return rewriter.notifyMatchFailure(op, "unknown rounding");
    Value exact = selectValue(rewriter, loc, fractional, *rounded, a.coefficient);
    Value exactScale = selectValue(rewriter, loc, fractional, zero64, a.scale);
    DecimalOutcome outcome = representExact(rewriter, loc, domain, exact, exactScale, zero64);
    rewriter.replaceOp(op, outcome.value);
    return success();
  }
};

// Normalize() (core-library.md § 10.5(5)): the minimal exact scale, never
// below int32.Min, and coefficient zero at scale zero for any zero.
class DecimalNormalizeLowering : public OpConversionPattern<sec::DecimalNormalizeOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalNormalizeOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    unsigned bits = coefficientBits(op.getValue().getType());
    if (!bits)
      return rewriter.notifyMatchFailure(op, "requires a decimal value");
    Location loc = op.getLoc();
    DecimalDomain domain = domainFor(bits);
    Operand a = widen(rewriter, loc, domain, adaptor.getValue());
    Value lowest = i64Constant(rewriter, loc, std::numeric_limits<int32_t>::min());
    Value zero64 = i64Constant(rewriter, loc, 0);
    DecimalOutcome outcome = representExact(rewriter, loc, domain, a.coefficient, a.scale, lowest);
    // representExact keeps a zero at the clamped preferred scale; Normalize
    // puts every zero at scale zero.
    Value zero = buildDecimal(rewriter, loc, bits,
                              integerConstant(rewriter, loc, bits, APInt(bits, 0)),
                              arith::TruncIOp::create(rewriter, loc, rewriter.getI32Type(), zero64));
    rewriter.replaceOp(op, selectValue(rewriter, loc, a.isZero, zero, outcome.value));
    return success();
  }
};

// The decimal digits of 2^bits, at least those of every value of a
// bits-wide integer: 39 for 128 bits and 78 for 256 bits.
unsigned targetDecimalDigits(unsigned bits) { return bits * 30103 / 100000 + 1; }

// units.md § 30 (MD-047): the decimal c·10^-s rounds once to an integer and
// is range-checked against the integer candidate. For s <= 0 the value is
// already integral: c·10^min(-s, upCap) in the wide domain (a nonzero value
// with -s at least the target's decimal digits + 1 exceeds its range). For s > 0 the quotient
// truncates toward zero and the mode decides one step away from zero from
// the remainder; a scale beyond digits+1 behaves like digits+1 because the
// divisor already exceeds twice every coefficient.
class DecimalToIntegerLowering : public OpConversionPattern<sec::DecimalToIntegerOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalToIntegerOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    unsigned bits = coefficientBits(op.getValue().getType());
    auto target = dyn_cast<IntegerType>(getTypeConverter()->convertType(op.getCandidate().getType()));
    if (!bits || !target)
      return rewriter.notifyMatchFailure(op, "requires a decimal value and a resolved integer candidate");
    Location loc = op.getLoc();
    // A nonzero c·10^-s with -s >= upCap exceeds every value of the target
    // (40 for targets of at most 128 bits, 79 for 256 bits). The wide domain
    // holds the coefficient times 10^upCap with a sign bit, and so every
    // candidate value.
    unsigned upCap = targetDecimalDigits(target.getWidth()) + 1;
    DecimalDomain domain = domainFor(bits);
    domain.wide = std::max(domain.wide, (bits + 4 * upCap + 1 + 63) / 64 * 64);
    unsigned wide = domain.wide;
    Operand a = widen(rewriter, loc, domain, adaptor.getValue());
    Value zero64 = i64Constant(rewriter, loc, 0);
    Value wideZero = integerConstant(rewriter, loc, wide, APInt(wide, 0));
    Value wideOne = integerConstant(rewriter, loc, wide, APInt(wide, 1));
    Value fractional = compare(rewriter, loc, arith::CmpIPredicate::sgt, a.scale, zero64);
    // s <= 0: multiply by 10^min(-s, upCap).
    Value up = minimum(rewriter, loc, arith::SubIOp::create(rewriter, loc, zero64, a.scale), i64Constant(rewriter, loc, upCap));
    up = maximum(rewriter, loc, up, zero64);
    Value product = arith::MulIOp::create(rewriter, loc, a.coefficient, powerOfTen(rewriter, loc, wide, up));
    // s > 0: divide by 10^min(s, digits + 1) and round by the mode.
    Value down = minimum(rewriter, loc, maximum(rewriter, loc, a.scale, zero64), i64Constant(rewriter, loc, domain.digits + 1));
    Value divisor = powerOfTen(rewriter, loc, wide, down);
    Value quotient = arith::DivSIOp::create(rewriter, loc, a.coefficient, divisor);
    Value remainder = arith::RemSIOp::create(rewriter, loc, a.coefficient, divisor);
    Value inexact = compare(rewriter, loc, arith::CmpIPredicate::ne, remainder, wideZero);
    Value negative = compare(rewriter, loc, arith::CmpIPredicate::slt, a.coefficient, wideZero);
    Value twice = arith::ShLIOp::create(rewriter, loc, absolute(rewriter, loc, remainder), wideOne);
    Value aboveHalf = compare(rewriter, loc, arith::CmpIPredicate::sgt, twice, divisor);
    Value atHalf = compare(rewriter, loc, arith::CmpIPredicate::eq, twice, divisor);
    Value odd = compare(rewriter, loc, arith::CmpIPredicate::ne,
                        arith::AndIOp::create(rewriter, loc, quotient, wideOne), wideZero);
    Value step;
    StringRef rounding = op.getMode();
    if (rounding == "truncate")
      step = integerConstant(rewriter, loc, 1, APInt(1, 0));
    else if (rounding == "away-from-zero")
      step = inexact;
    else if (rounding == "ceiling")
      step = arith::AndIOp::create(rewriter, loc, inexact, notValue(rewriter, loc, negative));
    else if (rounding == "floor")
      step = arith::AndIOp::create(rewriter, loc, inexact, negative);
    else if (rounding == "nearest-away")
      step = arith::OrIOp::create(rewriter, loc, aboveHalf, atHalf);
    else if (rounding == "nearest-even")
      step = arith::OrIOp::create(rewriter, loc, aboveHalf, arith::AndIOp::create(rewriter, loc, atHalf, odd));
    else
      return rewriter.notifyMatchFailure(op, "unknown rounding");
    Value away = selectValue(rewriter, loc, negative, arith::SubIOp::create(rewriter, loc, quotient, wideOne),
                             arith::AddIOp::create(rewriter, loc, quotient, wideOne));
    Value rounded = selectValue(rewriter, loc, step, away, quotient);
    Value integral = selectValue(rewriter, loc, fractional, rounded, product);
    // The range of the integer candidate, in the wide domain.
    unsigned width = target.getWidth();
    APInt low = target.isUnsigned() ? APInt(wide, 0) : APInt::getSignedMinValue(width).sext(wide);
    APInt high = target.isUnsigned() ? APInt::getMaxValue(width).zext(wide) : APInt::getSignedMaxValue(width).sext(wide);
    Value fits = arith::AndIOp::create(
        rewriter, loc,
        compare(rewriter, loc, arith::CmpIPredicate::sge, integral, integerConstant(rewriter, loc, wide, low)),
        compare(rewriter, loc, arith::CmpIPredicate::sle, integral, integerConstant(rewriter, loc, wide, high)));
    Value outOfRange = notValue(rewriter, loc, fits);
    Value candidate = arith::TruncIOp::create(rewriter, loc, IntegerType::get(rewriter.getContext(), width), integral);
    if (candidate.getType() != target)
      candidate = rewriter.create<UnrealizedConversionCastOp>(loc, target, candidate).getResult(0);
    if (op.getReasons().size() == 2) {
      // Exact conversion: a fractional remainder is PrecisionLoss, reported
      // only when the integral part is in range (OutOfRange first).
      Value loss = arith::AndIOp::create(rewriter, loc, arith::AndIOp::create(rewriter, loc, fractional, inexact), fits);
      Value failed = arith::OrIOp::create(rewriter, loc, outOfRange, loss);
      rewriter.replaceOp(op, ValueRange{candidate, failed, outOfRange, loss});
      return success();
    }
    rewriter.replaceOp(op, ValueRange{candidate, outOfRange, outOfRange});
    return success();
  }
};

// Exact explicit conversion into a decimal (types.md § 25): an integer
// source is N·10^0, a decimal source c·10^-s; the result is the exact value
// at the nearest exact scale to the source scale in the target domain, and a
// value whose minimal coefficient does not fit is PrecisionLoss. A proven
// exact conversion has no flags.
// A builtin Sec integer as a signless wide value; defined below.
Value extendInteger(OpBuilder &builder, Location loc, Value value, unsigned wide);

// Binary-float conversions (core-library.md § 10.6(2), types.md § 25,
// lowering v17 § 6). Every step is exact integer arithmetic on the decimal's
// coefficient and scale and on the float's bit fields; no host float, helper
// or libm call is involved.
//
// A binary format is its total bits, precision P (with the hidden bit), the
// normal exponent range [emin, emax] and its bias. powerLimit is the
// smallest k with 10^k beyond the finite range, and tinyExponent the
// smallest t with 10^-t below half the least subnormal.
struct BinaryFormat {
  unsigned bits, precision;
  int64_t emin, emax, bias, powerLimit, tinyExponent;
};

std::optional<BinaryFormat> binaryFormat(Type type) {
  if (type.isF32())
    return BinaryFormat{32, 24, -126, 127, 127, 39, 46};
  if (type.isF64())
    return BinaryFormat{64, 53, -1022, 1023, 1023, 309, 325};
  return std::nullopt;
}

// The bits needed to hold the unsigned value n.
unsigned bitsFor(uint64_t n) { return n == 0 ? 1 : 64 - llvm::countl_zero(n); }

// base^exponent for 0 <= exponent < 2^exponentBits in `wide` bits.
Value powerIn(OpBuilder &builder, Location loc, unsigned wide, unsigned base, Value exponent,
              unsigned exponentBits) {
  Value result = integerConstant(builder, loc, wide, APInt(wide, 1));
  APInt factor(wide, base);
  for (unsigned bit = 0; bit < exponentBits; ++bit) {
    Value set = compare(builder, loc, arith::CmpIPredicate::ne,
                        arith::AndIOp::create(builder, loc, exponent, i64Constant(builder, loc, 1ll << bit)),
                        i64Constant(builder, loc, 0));
    result = selectValue(builder, loc, set,
                         arith::MulIOp::create(builder, loc, result, integerConstant(builder, loc, wide, factor)),
                         result);
    factor = factor * factor;
  }
  return result;
}

// A non-negative i64 amount as a `wide`-bit shift amount.
Value shiftAmount(OpBuilder &builder, Location loc, unsigned wide, Value amount) {
  return arith::ExtUIOp::create(builder, loc, builder.getIntegerType(wide), amount);
}

// The number of significant bits of the unsigned `wide`-bit value, as i64.
Value bitLength(OpBuilder &builder, Location loc, unsigned wide, Value value) {
  Value zero = integerConstant(builder, loc, wide, APInt(wide, 0));
  Value length = i64Constant(builder, loc, 0);
  unsigned step = 1;
  while (step * 2 < wide)
    step *= 2;
  for (; step >= 1; step /= 2) {
    Value shifted = arith::ShRUIOp::create(builder, loc, value,
                                           integerConstant(builder, loc, wide, APInt(wide, step)));
    Value nonzero = compare(builder, loc, arith::CmpIPredicate::ne, shifted, zero);
    value = selectValue(builder, loc, nonzero, shifted, value);
    length = selectValue(builder, loc, nonzero,
                         arith::AddIOp::create(builder, loc, length, i64Constant(builder, loc, step)), length);
  }
  Value last = compare(builder, loc, arith::CmpIPredicate::ne, value, zero);
  return arith::AddIOp::create(builder, loc, length,
                               arith::ExtUIOp::create(builder, loc, builder.getI64Type(), last));
}

// The IEEE bits of magnitude·2^exponent (plus a nonzero tail below its last
// bit when sticky), rounded once by mode at precision P with subnormals.
// overflow reports a rounded value beyond the finite range; inexact any
// discarded bit. A negative value keeps its sign, also when it rounds to
// zero. The caller guarantees magnitude < 2^(wide-2) and, when sticky can
// hold, at least P+2 significant bits.
struct BinaryOutcome {
  Value bits, overflow, inexact;
};

FailureOr<BinaryOutcome> roundToBinary(OpBuilder &builder, Location loc, unsigned wide,
                                       const BinaryFormat &format, Value magnitude, Value exponent,
                                       Value sticky, Value negative, StringRef mode) {
  auto c = [&](int64_t value) { return i64Constant(builder, loc, value); };
  auto w = [&](const APInt &value) { return integerConstant(builder, loc, wide, value); };
  Value zeroW = w(APInt(wide, 0)), oneW = w(APInt(wide, 1));
  Value isZero = compare(builder, loc, arith::CmpIPredicate::eq, magnitude, zeroW);
  Value length = bitLength(builder, loc, wide, magnitude);
  Value top = arith::AddIOp::create(builder, loc, arith::SubIOp::create(builder, loc, length, c(1)), exponent);
  Value precision = c(format.precision);
  Value normal = compare(builder, loc, arith::CmpIPredicate::sge, top, c(format.emin));
  Value keep = selectValue(builder, loc, normal, precision,
                           arith::SubIOp::create(builder, loc, precision,
                                                 arith::SubIOp::create(builder, loc, c(format.emin), top)));
  keep = maximum(builder, loc, keep, c(-1));
  Value shift = arith::SubIOp::create(builder, loc, length, keep);
  Value positive = compare(builder, loc, arith::CmpIPredicate::sgt, shift, c(0));
  Value down = maximum(builder, loc, shift, c(0));
  Value up = maximum(builder, loc, arith::SubIOp::create(builder, loc, c(0), shift), c(0));
  Value kept = selectValue(builder, loc, positive,
                           arith::ShRUIOp::create(builder, loc, magnitude, shiftAmount(builder, loc, wide, down)),
                           arith::ShLIOp::create(builder, loc, magnitude, shiftAmount(builder, loc, wide, up)));
  Value mask = arith::SubIOp::create(
      builder, loc, arith::ShLIOp::create(builder, loc, oneW, shiftAmount(builder, loc, wide, down)), oneW);
  Value remainder = arith::AndIOp::create(builder, loc, magnitude, mask);
  Value half = selectValue(
      builder, loc, positive,
      arith::ShLIOp::create(builder, loc, oneW,
                            shiftAmount(builder, loc, wide, maximum(builder, loc, arith::SubIOp::create(builder, loc, down, c(1)), c(0)))),
      zeroW);
  Value notSticky = notValue(builder, loc, sticky);
  Value atHalf = arith::AndIOp::create(builder, loc, positive,
                                       compare(builder, loc, arith::CmpIPredicate::eq, remainder, half));
  Value above = arith::AndIOp::create(
      builder, loc, positive,
      arith::OrIOp::create(builder, loc, compare(builder, loc, arith::CmpIPredicate::ugt, remainder, half),
                           arith::AndIOp::create(builder, loc, atHalf, sticky)));
  Value tie = arith::AndIOp::create(builder, loc, atHalf, notSticky);
  Value inexact = arith::OrIOp::create(
      builder, loc,
      arith::AndIOp::create(builder, loc, positive, compare(builder, loc, arith::CmpIPredicate::ne, remainder, zeroW)),
      sticky);
  Value odd = compare(builder, loc, arith::CmpIPredicate::ne, arith::AndIOp::create(builder, loc, kept, oneW), zeroW);
  Value increment;
  if (mode == "nearest-even")
    increment = arith::OrIOp::create(builder, loc, above, arith::AndIOp::create(builder, loc, tie, odd));
  else if (mode == "nearest-away")
    increment = arith::OrIOp::create(builder, loc, above, tie);
  else if (mode == "truncate")
    increment = integerConstant(builder, loc, 1, APInt(1, 0));
  else if (mode == "away-from-zero")
    increment = inexact;
  else if (mode == "ceiling")
    increment = arith::AndIOp::create(builder, loc, inexact, notValue(builder, loc, negative));
  else if (mode == "floor")
    increment = arith::AndIOp::create(builder, loc, inexact, negative);
  else
    return failure();
  kept = arith::AddIOp::create(builder, loc, kept,
                               arith::ExtUIOp::create(builder, loc, builder.getIntegerType(wide), increment));
  Value hidden = w(APInt(wide, 1).shl(format.precision - 1));
  Value full = w(APInt(wide, 1).shl(format.precision));
  Value carry = arith::AndIOp::create(builder, loc, normal,
                                      compare(builder, loc, arith::CmpIPredicate::eq, kept, full));
  top = arith::AddIOp::create(builder, loc, top, arith::ExtUIOp::create(builder, loc, builder.getI64Type(), carry));
  kept = selectValue(builder, loc, carry, hidden, kept);
  Value biased = arith::AddIOp::create(builder, loc, top, c(format.bias));
  Value normalBits = arith::OrIOp::create(
      builder, loc,
      arith::ShLIOp::create(builder, loc, shiftAmount(builder, loc, wide, biased),
                            w(APInt(wide, format.precision - 1))),
      arith::SubIOp::create(builder, loc, kept, hidden));
  Value bits = selectValue(builder, loc, normal, normalBits, kept);
  bits = selectValue(builder, loc, isZero, zeroW, bits);
  bits = selectValue(builder, loc, negative,
                     arith::OrIOp::create(builder, loc, bits, w(APInt(wide, 1).shl(format.bits - 1))), bits);
  Value nonzero = notValue(builder, loc, isZero);
  Value overflow = arith::AndIOp::create(
      builder, loc, arith::AndIOp::create(builder, loc, nonzero, normal),
      compare(builder, loc, arith::CmpIPredicate::sgt, top, c(format.emax)));
  return BinaryOutcome{arith::TruncIOp::create(builder, loc, builder.getIntegerType(format.bits), bits), overflow,
                       arith::AndIOp::create(builder, loc, inexact, nonzero)};
}

// decimal.to_float: c·10^-s rounded once by the mode. For s <= 0 the value is
// the integer |c|·10^min(-s, powerLimit); beyond the limit every nonzero
// value is out of range already. For s > 0 it is the quotient
// floor(|c|·2^K / 10^min(s, S)) with the remainder as sticky bit, where
// S = digits + tinyExponent puts every nonzero value below half the least
// subnormal (a larger scale rounds the same way) and K keeps at least P+2
// significant quotient bits.
class DecimalToFloatLowering : public OpConversionPattern<sec::DecimalToFloatOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalToFloatOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    unsigned bits = coefficientBits(op.getValue().getType());
    Type floatType = getTypeConverter()->convertType(op.getCandidate().getType());
    std::optional<BinaryFormat> format = floatType ? binaryFormat(floatType) : std::nullopt;
    if (!bits || !format)
      return rewriter.notifyMatchFailure(op, "requires a decimal value and a resolved f32/f64 candidate");
    Location loc = op.getLoc();
    DecimalDomain domain = domainFor(bits);
    int64_t tiny = domain.digits + format->tinyExponent;
    int64_t quotientShift = (tiny * 3322) / 1000 + 1 + format->precision + 2;
    unsigned wide = std::max<unsigned>(bits + quotientShift, bits + (format->powerLimit * 3322) / 1000 + 1) + 4;
    wide = (wide + 63) / 64 * 64;
    auto c = [&](int64_t value) { return i64Constant(rewriter, loc, value); };
    Value coefficient = field(rewriter, loc, adaptor.getValue(), 0);
    Value scale = arith::ExtSIOp::create(rewriter, loc, rewriter.getI64Type(), field(rewriter, loc, adaptor.getValue(), 1));
    Value negative = compare(rewriter, loc, arith::CmpIPredicate::slt, coefficient,
                             integerConstant(rewriter, loc, bits, APInt(bits, 0)));
    Value wideCoefficient = arith::ExtSIOp::create(rewriter, loc, rewriter.getIntegerType(wide), coefficient);
    Value zeroW = integerConstant(rewriter, loc, wide, APInt(wide, 0));
    Value magnitude = selectValue(rewriter, loc, negative,
                                  arith::SubIOp::create(rewriter, loc, zeroW, wideCoefficient), wideCoefficient);
    Value fractional = compare(rewriter, loc, arith::CmpIPredicate::sgt, scale, c(0));
    Value up = minimum(rewriter, loc, maximum(rewriter, loc, arith::SubIOp::create(rewriter, loc, c(0), scale), c(0)),
                       c(format->powerLimit));
    Value integral = arith::MulIOp::create(rewriter, loc, magnitude,
                                           powerIn(rewriter, loc, wide, 10, up, bitsFor(format->powerLimit)));
    Value down = minimum(rewriter, loc, maximum(rewriter, loc, scale, c(0)), c(tiny));
    Value numerator = arith::ShLIOp::create(rewriter, loc, magnitude,
                                            integerConstant(rewriter, loc, wide, APInt(wide, quotientShift)));
    Value denominator = powerIn(rewriter, loc, wide, 10, down, bitsFor(tiny));
    Value quotient = arith::DivUIOp::create(rewriter, loc, numerator, denominator);
    Value remainder = arith::RemUIOp::create(rewriter, loc, numerator, denominator);
    Value sticky = arith::AndIOp::create(rewriter, loc, fractional,
                                         compare(rewriter, loc, arith::CmpIPredicate::ne, remainder, zeroW));
    FailureOr<BinaryOutcome> outcome = roundToBinary(
        rewriter, loc, wide, *format, selectValue(rewriter, loc, fractional, quotient, integral),
        selectValue(rewriter, loc, fractional, c(-quotientShift), c(0)), sticky, negative, op.getMode());
    if (failed(outcome))
      return rewriter.notifyMatchFailure(op, "unknown rounding");
    Value candidate = arith::BitcastOp::create(rewriter, loc, floatType, outcome->bits);
    if (candidate.getType() != op.getCandidate().getType())
      candidate = rewriter.create<UnrealizedConversionCastOp>(loc, op.getCandidate().getType(), candidate).getResult(0);
    switch (op.getFailures().size()) {
    case 0:
      rewriter.replaceOp(op, candidate);
      return success();
    case 1:
      rewriter.replaceOp(op, ValueRange{candidate, outcome->overflow, outcome->overflow});
      return success();
    default: {
      // Exact float(d): OutOfRange first, then any lost bit.
      Value loss = arith::AndIOp::create(rewriter, loc, outcome->inexact, notValue(rewriter, loc, outcome->overflow));
      Value failedFlag = arith::OrIOp::create(rewriter, loc, outcome->overflow, loss);
      rewriter.replaceOp(op, ValueRange{candidate, failedFlag, outcome->overflow, loss});
      return success();
    }
    }
  }
};

// The exact binary rational of an IEEE value as m·2^e with m odd (or zero),
// in i64, and whether the value is NaN or infinite.
struct BinaryRational {
  Value significand, exponent, negative, nonFinite;
};

BinaryRational unpackBinary(OpBuilder &builder, Location loc, const BinaryFormat &format, Value value) {
  auto c = [&](int64_t v) { return i64Constant(builder, loc, v); };
  Value raw = arith::BitcastOp::create(builder, loc, builder.getIntegerType(format.bits), value);
  if (format.bits < 64)
    raw = arith::ExtUIOp::create(builder, loc, builder.getI64Type(), raw);
  int64_t fractionBits = format.precision - 1;
  int64_t exponentMask = (1ll << (format.bits - format.precision)) - 1;
  Value negative = compare(builder, loc, arith::CmpIPredicate::ne,
                           arith::ShRUIOp::create(builder, loc, raw, c(format.bits - 1)), c(0));
  Value field = arith::AndIOp::create(builder, loc, arith::ShRUIOp::create(builder, loc, raw, c(fractionBits)),
                                      c(exponentMask));
  Value fraction = arith::AndIOp::create(builder, loc, raw, c((1ll << fractionBits) - 1));
  Value nonFinite = compare(builder, loc, arith::CmpIPredicate::eq, field, c(exponentMask));
  Value subnormal = compare(builder, loc, arith::CmpIPredicate::eq, field, c(0));
  Value significand = selectValue(builder, loc, subnormal, fraction,
                                  arith::OrIOp::create(builder, loc, fraction, c(1ll << fractionBits)));
  Value exponent = arith::SubIOp::create(builder, loc, selectValue(builder, loc, subnormal, c(1), field),
                                         c(format.bias + fractionBits));
  for (int64_t group : {32, 16, 8, 4, 2, 1}) {
    Value low = arith::AndIOp::create(builder, loc, significand, c((1ll << group) - 1));
    Value strip = arith::AndIOp::create(builder, loc, compare(builder, loc, arith::CmpIPredicate::eq, low, c(0)),
                                        compare(builder, loc, arith::CmpIPredicate::ne, significand, c(0)));
    significand = selectValue(builder, loc, strip, arith::ShRUIOp::create(builder, loc, significand, c(group)), significand);
    exponent = selectValue(builder, loc, strip, arith::AddIOp::create(builder, loc, exponent, c(group)), exponent);
  }
  return {significand, exponent, negative, nonFinite};
}

class DecimalConvertLowering : public OpConversionPattern<sec::DecimalConvertOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalConvertOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    unsigned bits = coefficientBits(op.getResult().getType());
    if (!bits)
      return rewriter.notifyMatchFailure(op, "requires a decimal result");
    Location loc = op.getLoc();
    DecimalDomain domain = domainFor(bits);
    Value exact, scale;
    if (unsigned sourceBits = coefficientBits(op.getValue().getType())) {
      Operand a = widen(rewriter, loc, domainFor(sourceBits), adaptor.getValue());
      auto wideType = rewriter.getIntegerType(domain.wide);
      unsigned sourceWide = cast<IntegerType>(a.coefficient.getType()).getWidth();
      exact = sourceWide < domain.wide ? arith::ExtSIOp::create(rewriter, loc, wideType, a.coefficient).getResult()
              : sourceWide > domain.wide ? arith::TruncIOp::create(rewriter, loc, wideType, a.coefficient).getResult()
                                         : a.coefficient;
      scale = a.scale;
    } else if (auto integer = dyn_cast<IntegerType>(adaptor.getValue().getType())) {
      // An integer source keeps its value and sign in the wide domain:
      // int256/uint256 into a 64-bit coefficient need more than i256.
      domain.wide = std::max(domain.wide, (integer.getWidth() + 1 + 63) / 64 * 64);
      exact = extendInteger(rewriter, loc, adaptor.getValue(), domain.wide);
      scale = i64Constant(rewriter, loc, 0);
    } else if (std::optional<BinaryFormat> format = binaryFormat(adaptor.getValue().getType())) {
      return convertBinary(op, *format, adaptor.getValue(), domain, rewriter);
    } else {
      return rewriter.notifyMatchFailure(op, "requires an integer, binary-float or decimal source");
    }
    DecimalOutcome outcome = representExact(rewriter, loc, domain, exact, scale, scale);
    if (op.getFlags().empty()) {
      rewriter.replaceOp(op, outcome.value);
      return success();
    }
    // No int32 scale holding the value is a loss of the value as well.
    Value lost = arith::OrIOp::create(rewriter, loc, outcome.precisionExhausted, outcome.scaleOverflow);
    rewriter.replaceOp(op, ValueRange{outcome.value, lost, lost});
    return success();
  }

private:
  // A binary float m·2^e (m odd) is exact in the decimal at the nearest
  // exact scale to 0, as constant folding chooses (NearestDecimal):
  //   - for e >= 0 it is m·2^e at scale 0;
  //   - for e < 0 it is m·5^-e at scale -e.
  // m·2^e with e > coefficient bits + 24 cannot fit: m has at most 22
  // factors of five to trade for tens. m·5^k with k > bits/2 cannot fit
  // either. Both are PrecisionLoss without forming the value. NaN and
  // infinity are NonFinite.
  LogicalResult convertBinary(sec::DecimalConvertOp op, const BinaryFormat &format, Value value,
                              const DecimalDomain &domain, ConversionPatternRewriter &rewriter) const {
    Location loc = op.getLoc();
    auto c = [&](int64_t v) { return i64Constant(rewriter, loc, v); };
    unsigned wide = domain.wide;
    BinaryRational rational = unpackBinary(rewriter, loc, format, value);
    int64_t twos = domain.bits + 24, fives = domain.bits / 2;
    Value significand = arith::ExtUIOp::create(rewriter, loc, rewriter.getIntegerType(wide), rational.significand);
    Value integral = compare(rewriter, loc, arith::CmpIPredicate::sge, rational.exponent, c(0));
    Value up = minimum(rewriter, loc, maximum(rewriter, loc, rational.exponent, c(0)), c(twos));
    Value fraction = arith::SubIOp::create(rewriter, loc, c(0), rational.exponent);
    Value down = minimum(rewriter, loc, maximum(rewriter, loc, fraction, c(0)), c(fives));
    Value exact = selectValue(
        rewriter, loc, integral,
        arith::ShLIOp::create(rewriter, loc, significand, shiftAmount(rewriter, loc, wide, up)),
        arith::MulIOp::create(rewriter, loc, significand, powerIn(rewriter, loc, wide, 5, down, bitsFor(fives))));
    Value zeroW = integerConstant(rewriter, loc, wide, APInt(wide, 0));
    exact = selectValue(rewriter, loc, rational.negative, arith::SubIOp::create(rewriter, loc, zeroW, exact), exact);
    Value scale = selectValue(rewriter, loc, integral, c(0), down);
    Value beyond = arith::AndIOp::create(
        rewriter, loc, compare(rewriter, loc, arith::CmpIPredicate::ne, rational.significand, c(0)),
        selectValue(rewriter, loc, integral, compare(rewriter, loc, arith::CmpIPredicate::sgt, rational.exponent, c(twos)),
                    compare(rewriter, loc, arith::CmpIPredicate::sgt, fraction, c(fives))));
    DecimalOutcome outcome = representExact(rewriter, loc, domain, exact, scale, c(0));
    if (op.getFlags().empty()) {
      rewriter.replaceOp(op, outcome.value);
      return success();
    }
    Value lost = arith::OrIOp::create(
        rewriter, loc, beyond, arith::OrIOp::create(rewriter, loc, outcome.precisionExhausted, outcome.scaleOverflow));
    lost = arith::AndIOp::create(rewriter, loc, lost, notValue(rewriter, loc, rational.nonFinite));
    Value failedFlag = arith::OrIOp::create(rewriter, loc, rational.nonFinite, lost);
    rewriter.replaceOp(op, ValueRange{outcome.value, failedFlag, rational.nonFinite, lost});
    return success();
  }
};

// An exact plan rational p/q (q > 0) of a unit conversion
// (semantic_ir.md § 20(5)); both parts are sign-correct APInts.
struct PlanRational {
  APInt numerator, denominator;
};

std::optional<PlanRational> parsePlanRational(StringRef text) {
  auto [num, den] = text.split('/');
  if (den.empty())
    den = "1";
  auto parse = [](StringRef digits) -> std::optional<APInt> {
    bool negative = digits.consume_front("-");
    if (digits.empty() || !llvm::all_of(digits, [](char c) { return c >= '0' && c <= '9'; }))
      return std::nullopt;
    unsigned width = APInt::getBitsNeeded(digits, 10) + 2;
    APInt value(width, digits, 10);
    return negative ? -value : value;
  };
  std::optional<APInt> n = parse(num), d = parse(den);
  if (!n || !d || d->isNonPositive())
    return std::nullopt;
  return PlanRational{*n, *d};
}

// Magnitude bits of a signed APInt.
unsigned magnitudeBits(const APInt &value) { return value.abs().getActiveBits() + 1; }

// Decimal digits of |value| (at least 1).
unsigned decimalDigits(const APInt &value) {
  return static_cast<unsigned>(llvm::toString(value.abs(), 10, false).size());
}

Value wideConstant(OpBuilder &builder, Location loc, unsigned wide, const APInt &value) {
  return integerConstant(builder, loc, wide, value.sextOrTrunc(wide));
}

// A builtin Sec integer (si/ui after scalar layout) as a signless value of
// `wide` bits, extended by its signedness.
Value extendInteger(OpBuilder &builder, Location loc, Value value, unsigned wide) {
  auto type = cast<IntegerType>(value.getType());
  auto signless = IntegerType::get(builder.getContext(), type.getWidth());
  Value raw = value;
  if (!type.isSignless())
    raw = UnrealizedConversionCastOp::create(builder, loc, signless, value).getResult(0);
  if (type.isUnsigned())
    return arith::ExtUIOp::create(builder, loc, IntegerType::get(builder.getContext(), wide), raw);
  return arith::ExtSIOp::create(builder, loc, IntegerType::get(builder.getContext(), wide), raw);
}

// Truncates a wide integral value to an integer type of the carrier, casting
// back to a signed or unsigned builtin when needed.
Value narrowInteger(OpBuilder &builder, Location loc, Value wide, IntegerType target) {
  Value candidate = arith::TruncIOp::create(builder, loc, IntegerType::get(builder.getContext(), target.getWidth()), wide);
  if (candidate.getType() != target)
    candidate = UnrealizedConversionCastOp::create(builder, loc, target, candidate).getResult(0);
  return candidate;
}

// round(numerator / divisor) once by `mode` for divisor > 0 (units.md
// § 30(4)): the quotient truncates toward zero and the mode decides one step
// away from zero from the remainder.
FailureOr<Value> roundedQuotient(OpBuilder &builder, Location loc, unsigned wide, Value numerator,
                                 Value divisor, StringRef mode, Value *inexactOut = nullptr) {
  Value zero = integerConstant(builder, loc, wide, APInt(wide, 0));
  Value one = integerConstant(builder, loc, wide, APInt(wide, 1));
  Value quotient = arith::DivSIOp::create(builder, loc, numerator, divisor);
  Value remainder = arith::RemSIOp::create(builder, loc, numerator, divisor);
  Value inexact = compare(builder, loc, arith::CmpIPredicate::ne, remainder, zero);
  Value negative = compare(builder, loc, arith::CmpIPredicate::slt, numerator, zero);
  Value twice = arith::ShLIOp::create(builder, loc, absolute(builder, loc, remainder), one);
  Value aboveHalf = compare(builder, loc, arith::CmpIPredicate::sgt, twice, divisor);
  Value atHalf = compare(builder, loc, arith::CmpIPredicate::eq, twice, divisor);
  Value odd = compare(builder, loc, arith::CmpIPredicate::ne, arith::AndIOp::create(builder, loc, quotient, one), zero);
  if (inexactOut)
    *inexactOut = inexact;
  Value step;
  if (mode == "truncate")
    step = integerConstant(builder, loc, 1, APInt(1, 0));
  else if (mode == "away-from-zero")
    step = inexact;
  else if (mode == "ceiling")
    step = arith::AndIOp::create(builder, loc, inexact, notValue(builder, loc, negative));
  else if (mode == "floor")
    step = arith::AndIOp::create(builder, loc, inexact, negative);
  else if (mode == "nearest-away")
    step = arith::OrIOp::create(builder, loc, aboveHalf, atHalf);
  else if (mode == "nearest-even")
    step = arith::OrIOp::create(builder, loc, aboveHalf, arith::AndIOp::create(builder, loc, atHalf, odd));
  else
    return failure();
  Value away = selectValue(builder, loc, negative, arith::SubIOp::create(builder, loc, quotient, one),
                           arith::AddIOp::create(builder, loc, quotient, one));
  return selectValue(builder, loc, step, away, quotient);
}

// units.md § 30, semantic_ir.md § 20(5)-(6): the exact rational
// value*a/b + c/d of an integer or decimal carrier rounds once by the mode
// (or, for "exact", reports a fractional result as PrecisionLoss)
// and is range-checked against the integer candidate. For an integer x the
// quotient is (x·a·d + c·b) / (b·d). A decimal k·10^-s gives
// (k·a·d + c·b·10^s) / (b·d·10^s) for s > 0 and (k·10^-s·a·d + c·b) / (b·d)
// for s <= 0. A scale beyond `cap` contributes a term of the same sign below
// 1/(2d), which rounds exactly like any smaller such term, so it is capped;
// a negative scale beyond `capNegative` makes every nonzero value exceed each
// target range, so it is capped as well.
class UnitToIntegerLowering : public OpConversionPattern<sec::UnitToIntegerOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::UnitToIntegerOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    auto target = dyn_cast<IntegerType>(getTypeConverter()->convertType(op.getCandidate().getType()));
    std::optional<PlanRational> factor = parsePlanRational(op.getFactor());
    std::optional<PlanRational> offset = parsePlanRational(op.getOffset());
    if (!target || !factor || !offset || factor->numerator.isZero())
      return rewriter.notifyMatchFailure(op, "requires an integer candidate and an exact plan");
    Location loc = op.getLoc();
    unsigned bits = coefficientBits(op.getValue().getType());
    unsigned sourceBits = bits ? bits : cast<IntegerType>(adaptor.getValue().getType()).getWidth() + 1;
    const APInt &a = factor->numerator, &b = factor->denominator, &c = offset->numerator, &d = offset->denominator;
    unsigned digits = bits ? domainFor(bits).digits : 0;
    unsigned cap = digits + decimalDigits(a) + decimalDigits(d) + 2;
    unsigned capNegative = targetDecimalDigits(target.getWidth()) + 2 + decimalDigits(b) + decimalDigits(c) + 1;
    unsigned tens = bits ? 4 * std::max(cap, capNegative) : 0;
    unsigned wide = sourceBits + magnitudeBits(a) + magnitudeBits(b) + magnitudeBits(c) + magnitudeBits(d) + tens + 16;
    wide = (wide + 63) / 64 * 64;
    Value A = wideConstant(rewriter, loc, wide, a), B = wideConstant(rewriter, loc, wide, b);
    Value C = wideConstant(rewriter, loc, wide, c), D = wideConstant(rewriter, loc, wide, d);
    Value AD = arith::MulIOp::create(rewriter, loc, A, D);
    Value CB = arith::MulIOp::create(rewriter, loc, C, B);
    Value BD = arith::MulIOp::create(rewriter, loc, B, D);
    Value numerator, divisor;
    if (!bits) {
      Value x = extendInteger(rewriter, loc, adaptor.getValue(), wide);
      numerator = arith::AddIOp::create(rewriter, loc, arith::MulIOp::create(rewriter, loc, x, AD), CB);
      divisor = BD;
    } else {
      auto wideType = IntegerType::get(rewriter.getContext(), wide);
      Value k = arith::ExtSIOp::create(rewriter, loc, wideType, field(rewriter, loc, adaptor.getValue(), 0));
      Value scale = arith::ExtSIOp::create(rewriter, loc, rewriter.getI64Type(), field(rewriter, loc, adaptor.getValue(), 1));
      Value zero64 = i64Constant(rewriter, loc, 0);
      Value fractional = compare(rewriter, loc, arith::CmpIPredicate::sgt, scale, zero64);
      Value down = minimum(rewriter, loc, maximum(rewriter, loc, scale, zero64), i64Constant(rewriter, loc, cap));
      Value up = minimum(rewriter, loc, maximum(rewriter, loc, arith::SubIOp::create(rewriter, loc, zero64, scale), zero64),
                         i64Constant(rewriter, loc, capNegative));
      Value tenDown = powerOfTen(rewriter, loc, wide, down);
      Value tenUp = powerOfTen(rewriter, loc, wide, up);
      Value kAD = arith::MulIOp::create(rewriter, loc, k, AD);
      Value fractionalNumerator = arith::AddIOp::create(rewriter, loc, kAD, arith::MulIOp::create(rewriter, loc, CB, tenDown));
      Value integralNumerator = arith::AddIOp::create(rewriter, loc, arith::MulIOp::create(rewriter, loc, kAD, tenUp), CB);
      numerator = selectValue(rewriter, loc, fractional, fractionalNumerator, integralNumerator);
      divisor = selectValue(rewriter, loc, fractional, arith::MulIOp::create(rewriter, loc, BD, tenDown), BD);
    }
    // "exact" (temporal.md § 5.7(2)) does not round: the truncated quotient
    // is the candidate and a nonzero remainder is PrecisionLoss, reported
    // after OutOfRange. The capped scales above keep a fractional value
    // fractional (the capped term stays below 1/(100d) and nonzero).
    bool exact = op.getMode() == "exact";
    Value inexact;
    FailureOr<Value> integral =
        roundedQuotient(rewriter, loc, wide, numerator, divisor, exact ? StringRef("truncate") : op.getMode(), &inexact);
    if (failed(integral))
      return rewriter.notifyMatchFailure(op, "unknown rounding");
    unsigned width = target.getWidth();
    APInt low = target.isUnsigned() ? APInt(wide, 0) : APInt::getSignedMinValue(width).sext(wide);
    APInt high = target.isUnsigned() ? APInt::getMaxValue(width).zext(wide) : APInt::getSignedMaxValue(width).sext(wide);
    Value fits = arith::AndIOp::create(
        rewriter, loc,
        compare(rewriter, loc, arith::CmpIPredicate::sge, *integral, integerConstant(rewriter, loc, wide, low)),
        compare(rewriter, loc, arith::CmpIPredicate::sle, *integral, integerConstant(rewriter, loc, wide, high)));
    Value outOfRange = notValue(rewriter, loc, fits);
    Value candidate = narrowInteger(rewriter, loc, *integral, target);
    if (op.getReasons().size() == 2) {
      Value failedFlag = arith::OrIOp::create(rewriter, loc, outOfRange, inexact);
      Value precisionLoss = arith::AndIOp::create(rewriter, loc, inexact, fits);
      rewriter.replaceOp(op, ValueRange{candidate, failedFlag, outOfRange, precisionLoss});
      return success();
    }
    rewriter.replaceOp(op, ValueRange{candidate, outOfRange, outOfRange});
    return success();
  }
};

// The exact value of a carrier under a unit transform, as
// ±numerator / denominator · 10^-decimalExponent · 2^binaryExponent, with the
// operands non-negative and the denominator positive in `wide` bits. The
// exponents are 0 unless the target representation has one of its own, which
// keeps the wide domain bounded without changing the rounded result.
struct ExactQuotient {
  unsigned wide;
  Value numerator, denominator, negative;
  Value decimalExponent, binaryExponent, preferredScale;
  Value source, nonFinite, isNaN;
};

// Bits that hold 10^digits, and digits that hold 2^bits.
unsigned powerOfTenBits(unsigned digits) { return digits * 3322 / 1000 + 1; }
unsigned powerOfTenDigits(unsigned bits) { return bits * 302 / 1000 + 1; }

// units.md §§ 22.5(1)-(3), 30(4): value * a/b + c/d of an integer, decimal or
// binary-float carrier before its one rounding into a candidate with
// `targetBits` coefficient or integer bits, or in `targetFormat`.
//
// An extreme source exponent is capped where the rest no longer decides the
// result. A magnitude beyond every target value stays beyond it. A term too
// small to reach the nearest rounding boundary of c/d (at least 1/(2d) for
// an integer, 1/(d·2^q) at q fraction bits, 1/(2d) at the finest decimal
// scale) only decides on which side of it the value lies. Without an offset
// a decimal candidate keeps the excess in its own scale, so no value is lost.
FailureOr<ExactQuotient> exactQuotient(OpBuilder &builder, Location loc, Type sourceType, Value value,
                                       const PlanRational &factor, const PlanRational &offset,
                                       bool toDecimal, unsigned targetBits,
                                       const std::optional<BinaryFormat> &targetFormat) {
  auto c64 = [&](int64_t v) { return i64Constant(builder, loc, v); };
  const APInt &a = factor.numerator, &b = factor.denominator, &c = offset.numerator, &d = offset.denominator;
  bool hasOffset = !c.isZero();
  unsigned aBits = magnitudeBits(a), bBits = magnitudeBits(b), cBits = magnitudeBits(c), dBits = magnitudeBits(d);
  ExactQuotient result;
  result.decimalExponent = result.binaryExponent = result.preferredScale = c64(0);
  Value never = integerConstant(builder, loc, 1, APInt(1, 0));
  result.nonFinite = result.isNaN = never;
  result.source = value;

  // The powers applied to source and denominator, and their bit bounds.
  unsigned base = 0, sourceBits = 0, upBits = 0, downBits = 0, upLimit = 0, downLimit = 0;
  Value up, down;
  std::optional<BinaryRational> rational;
  if (unsigned bits = coefficientBits(sourceType)) {
    base = 10;
    sourceBits = bits;
    unsigned digits = domainFor(bits).digits, targetDigits = targetDecimalDigits(targetBits);
    if (targetFormat) {
      upLimit = targetFormat->powerLimit + decimalDigits(b) + decimalDigits(c) + 1;
      downLimit = digits + decimalDigits(a) + targetFormat->tinyExponent + 1;
      if (hasOffset)
        downLimit += decimalDigits(d) + powerOfTenDigits(dBits + targetFormat->precision + 2) + 2;
    } else {
      upLimit = targetDigits + 2 * decimalDigits(b) + decimalDigits(c) + 3;
      downLimit = digits + decimalDigits(a) + 1;
      if (hasOffset)
        downLimit += 2 * decimalDigits(d) + targetDigits + 4;
    }
    Value scale = arith::ExtSIOp::create(builder, loc, builder.getI64Type(), field(builder, loc, value, 1));
    result.preferredScale = scale;
    Value negated = arith::SubIOp::create(builder, loc, c64(0), scale);
    up = minimum(builder, loc, maximum(builder, loc, negated, c64(0)), c64(upLimit));
    down = minimum(builder, loc, maximum(builder, loc, scale, c64(0)), c64(downLimit));
    if (toDecimal) {
      Value rest = arith::SubIOp::create(builder, loc, scale, arith::SubIOp::create(builder, loc, down, up));
      // Beside an offset a capped small term is only its sign, and zero has
      // no scale of its own.
      if (hasOffset) {
        Value coefficient = field(builder, loc, value, 0);
        Value isZero = compare(builder, loc, arith::CmpIPredicate::eq, coefficient,
                               integerConstant(builder, loc, bits, APInt(bits, 0)));
        rest = selectValue(builder, loc, isZero, c64(0), minimum(builder, loc, rest, c64(0)));
      }
      result.decimalExponent = rest;
    }
    upBits = powerOfTenBits(upLimit);
    downBits = powerOfTenBits(downLimit);
  } else if (std::optional<BinaryFormat> format = binaryFormat(value.getType())) {
    base = 2;
    sourceBits = format->precision + 1;
    rational = unpackBinary(builder, loc, *format, value);
    result.nonFinite = rational->nonFinite;
    result.isNaN = arith::CmpFOp::create(builder, loc, arith::CmpFPredicate::UNO, value, value);
    if (targetFormat && !hasOffset) {
      result.binaryExponent = rational->exponent;
    } else {
      unsigned largest = format->emax + 1, smallest = format->bias + format->precision - 1;
      if (targetFormat) {
        upLimit = targetFormat->emax + bBits + cBits + 4;
        downLimit = sourceBits + aBits + 2 * dBits + targetFormat->precision + 6;
      } else if (toDecimal) {
        upLimit = targetBits + 4 * (sourceBits + aBits + bBits + cBits + dBits);
        downLimit = smallest;
      } else {
        upLimit = targetBits + bBits + cBits + 4;
        downLimit = sourceBits + aBits + dBits + 4;
      }
      upLimit = std::min(upLimit, largest);
      downLimit = std::min(downLimit, smallest);
      Value negated = arith::SubIOp::create(builder, loc, c64(0), rational->exponent);
      up = minimum(builder, loc, maximum(builder, loc, rational->exponent, c64(0)), c64(upLimit));
      down = minimum(builder, loc, maximum(builder, loc, negated, c64(0)), c64(downLimit));
      upBits = upLimit;
      downBits = downLimit;
    }
  } else if (auto integer = dyn_cast<IntegerType>(value.getType())) {
    sourceBits = integer.getWidth() + 1;
  } else {
    return failure();
  }

  unsigned bound = std::max({sourceBits + aBits + dBits + upBits, cBits + bBits + downBits, bBits + dBits + downBits}) + 4;
  // Room for the quotient digits the rounding step asks for.
  bound += targetFormat ? targetFormat->precision + 6 : targetBits + 16;
  unsigned wide = result.wide = std::max(128u, (bound + 63) / 64 * 64);
  auto wideType = IntegerType::get(builder.getContext(), wide);
  Value zero = integerConstant(builder, loc, wide, APInt(wide, 0));
  Value x;
  if (rational) {
    x = arith::ExtUIOp::create(builder, loc, wideType, rational->significand);
    x = selectValue(builder, loc, rational->negative, arith::SubIOp::create(builder, loc, zero, x), x);
  } else if (base == 10) {
    x = arith::ExtSIOp::create(builder, loc, wideType, field(builder, loc, value, 0));
  } else {
    x = extendInteger(builder, loc, value, wide);
  }
  auto scaled = [&](Value factorValue, Value exponent, unsigned limit) -> Value {
    if (!exponent || limit == 0)
      return factorValue;
    if (base == 2)
      return arith::ShLIOp::create(builder, loc, factorValue, shiftAmount(builder, loc, wide, exponent));
    return arith::MulIOp::create(builder, loc, factorValue, powerIn(builder, loc, wide, 10, exponent, bitsFor(limit)));
  };
  APInt ad = a.sextOrTrunc(wide) * d.sextOrTrunc(wide), cb = c.sextOrTrunc(wide) * b.sextOrTrunc(wide);
  APInt bd = b.sextOrTrunc(wide) * d.sextOrTrunc(wide);
  Value numerator = scaled(arith::MulIOp::create(builder, loc, x, integerConstant(builder, loc, wide, ad)), up, upLimit);
  if (hasOffset)
    numerator = arith::AddIOp::create(builder, loc, numerator, scaled(integerConstant(builder, loc, wide, cb), down, downLimit));
  result.denominator = scaled(integerConstant(builder, loc, wide, bd), down, downLimit);
  result.negative = compare(builder, loc, arith::CmpIPredicate::slt, numerator, zero);
  result.numerator = absolute(builder, loc, numerator);
  // A signed zero, and an infinity, keep the sign of the product.
  if (rational) {
    Value sign = a.isNegative() ? notValue(builder, loc, rational->negative) : rational->negative;
    Value keep = hasOffset ? result.nonFinite
                           : integerConstant(builder, loc, 1, APInt(1, 1));
    result.negative = selectValue(builder, loc, keep, sign, result.negative);
  }
  return result;
}

// Whether a truncated magnitude steps away from zero: `rest` of `unit` was
// dropped, and `sticky` reports a further nonzero tail below it. unit is the
// distance between two neighbors, never 1 unless rest is 0.
FailureOr<Value> stepsAway(OpBuilder &builder, Location loc, Value kept, Value rest, Value unit, Value sticky,
                           Value negative, StringRef mode) {
  unsigned bits = cast<IntegerType>(rest.getType()).getWidth();
  Value zero = integerConstant(builder, loc, bits, APInt(bits, 0)), one = integerConstant(builder, loc, bits, APInt(bits, 1));
  Value twice = arith::ShLIOp::create(builder, loc, rest, one);
  Value half = compare(builder, loc, arith::CmpIPredicate::eq, twice, unit);
  Value above = arith::OrIOp::create(builder, loc, compare(builder, loc, arith::CmpIPredicate::ugt, twice, unit),
                                     arith::AndIOp::create(builder, loc, half, sticky));
  Value tie = arith::AndIOp::create(builder, loc, half, notValue(builder, loc, sticky));
  Value inexact = arith::OrIOp::create(builder, loc, compare(builder, loc, arith::CmpIPredicate::ne, rest, zero), sticky);
  if (mode == "truncate" || mode == "exact")
    return integerConstant(builder, loc, 1, APInt(1, 0));
  if (mode == "away-from-zero")
    return inexact;
  if (mode == "ceiling")
    return arith::AndIOp::create(builder, loc, inexact, notValue(builder, loc, negative)).getResult();
  if (mode == "floor")
    return arith::AndIOp::create(builder, loc, inexact, negative).getResult();
  if (mode == "nearest-away")
    return arith::OrIOp::create(builder, loc, above, tie).getResult();
  if (mode != "nearest-even")
    return failure();
  Value odd = compare(builder, loc, arith::CmpIPredicate::ne, arith::AndIOp::create(builder, loc, kept, one), zero);
  return arith::OrIOp::create(builder, loc, above, arith::AndIOp::create(builder, loc, tie, odd)).getResult();
}

// The candidate of unit.round and its possible failures.
struct RoundedCandidate {
  Value value, outOfRange, inexact;
};

// The decimal candidate: an exactly representable value at the nearest exact
// scale to the source scale; otherwise the finest int32 scale whose once
// rounded coefficient fits. A value whose whole-number digits do not all fit
// is out of range (operators.md § 27.2(2)-(3), units.md § 30(5)).
//
// The quotient is first truncated at a scale S where it has more digits than
// any coefficient, with the remainder as sticky tail. Every coarser scale
// is one division of that short quotient by a power of ten.
FailureOr<RoundedCandidate> roundToDecimal(OpBuilder &builder, Location loc, const ExactQuotient &exact,
                                           unsigned bits, StringRef mode) {
  DecimalDomain domain = domainFor(bits);
  unsigned wide = exact.wide, small = domain.wide;
  auto c = [&](int64_t v) { return i64Constant(builder, loc, v); };
  auto s = [&](const APInt &v) { return integerConstant(builder, loc, small, v); };
  Value zeroW = integerConstant(builder, loc, wide, APInt(wide, 0)), zeroS = s(APInt(small, 0));
  Value isZero = compare(builder, loc, arith::CmpIPredicate::eq, exact.numerator, zeroW);
  // 2^bits <= numerator/denominator · 10^S < 2^(bits + 9):
  // S = floor((bits + 1 - (|n| - |d|)) · log10 2) + 2, by bit lengths.
  Value distance = arith::SubIOp::create(builder, loc, bitLength(builder, loc, wide, exact.numerator),
                                         bitLength(builder, loc, wide, exact.denominator));
  Value scaled = arith::MulIOp::create(builder, loc, arith::SubIOp::create(builder, loc, c(bits + 1), distance), c(315653));
  Value finest = arith::AddIOp::create(builder, loc, arith::ShRSIOp::create(builder, loc, scaled, c(20)), c(2));
  finest = selectValue(builder, loc, isZero, c(0), finest);
  unsigned exponentBits = bitsFor((wide + bits) * 302 / 1000 + 4);
  Value up = maximum(builder, loc, finest, c(0));
  Value down = maximum(builder, loc, arith::SubIOp::create(builder, loc, c(0), finest), c(0));
  Value numerator = arith::MulIOp::create(builder, loc, exact.numerator, powerIn(builder, loc, wide, 10, up, exponentBits));
  Value denominator = arith::MulIOp::create(builder, loc, exact.denominator, powerIn(builder, loc, wide, 10, down, exponentBits));
  Value wideQuotient = arith::DivUIOp::create(builder, loc, numerator, denominator);
  Value remainder = arith::RemUIOp::create(builder, loc, numerator, denominator);
  Value sticky = compare(builder, loc, arith::CmpIPredicate::ne, remainder, zeroW);
  auto smallType = IntegerType::get(builder.getContext(), small);
  Value quotient = small < wide ? arith::TruncIOp::create(builder, loc, smallType, wideQuotient).getResult()
                  : small > wide ? arith::ExtUIOp::create(builder, loc, smallType, wideQuotient).getResult()
                                 : wideQuotient;
  Value scaleOfQuotient = arith::AddIOp::create(builder, loc, finest, exact.decimalExponent);

  Value signedQuotient = selectValue(builder, loc, exact.negative, arith::SubIOp::create(builder, loc, zeroS, quotient), quotient);
  DecimalOutcome precise = representExact(builder, loc, domain, signedQuotient, scaleOfQuotient, exact.preferredScale);
  Value representable = notValue(builder, loc, arith::OrIOp::create(
      builder, loc, sticky, arith::OrIOp::create(builder, loc, precise.precisionExhausted, precise.scaleOverflow)));

  struct Rounding {
    Value magnitude, rest, away;
  };
  auto roundAt = [&](Value power) -> FailureOr<Rounding> {
    Value kept = arith::DivUIOp::create(builder, loc, quotient, power);
    Value rest = arith::RemUIOp::create(builder, loc, quotient, power);
    FailureOr<Value> away = stepsAway(builder, loc, kept, rest, power, sticky, exact.negative, mode);
    if (failed(away))
      return failure();
    return Rounding{arith::AddIOp::create(builder, loc, kept, arith::ExtUIOp::create(builder, loc, smallType, *away)), rest, *away};
  };
  Value largest = selectValue(builder, loc, exact.negative, s(APInt::getOneBitSet(small, bits - 1)),
                              s(APInt::getLowBitsSet(small, bits - 1)));
  // Four dropped digits always fit; the fewest that fit are taken.
  Value dropped = c(4);
  for (int64_t digits : {3, 2, 1}) {
    FailureOr<Rounding> attempt = roundAt(s(powerOfTenConstant(small, digits)));
    if (failed(attempt))
      return failure();
    dropped = selectValue(builder, loc, compare(builder, loc, arith::CmpIPredicate::ule, attempt->magnitude, largest),
                          c(digits), dropped);
  }
  // Beyond the finest int32 scale more digits go; the value rounds at int32.Max.
  Value int32Max = c(std::numeric_limits<int32_t>::max()), int32Min = c(std::numeric_limits<int32_t>::min());
  int64_t allDigits = domain.digits + 6;
  Value beyond = arith::SubIOp::create(builder, loc, scaleOfQuotient, int32Max);
  dropped = minimum(builder, loc, maximum(builder, loc, dropped, beyond), c(allDigits));
  FailureOr<Rounding> rounding = roundAt(powerIn(builder, loc, small, 10, dropped, bitsFor(allDigits)));
  if (failed(rounding))
    return failure();
  Value scale = minimum(builder, loc, arith::SubIOp::create(builder, loc, scaleOfQuotient, dropped), int32Max);
  // At a negative scale only a fraction may be lost: with S < 0 the dropped
  // digits are whole and the remainder holds whole units of the denominator;
  // with S >= 0 the dropped digits hold 10^S per whole unit. A step away
  // from zero would move the whole part by a complete unit of the scale.
  Value restIsWhole = compare(builder, loc, arith::CmpIPredicate::uge, rounding->rest,
                              powerIn(builder, loc, small, 10, minimum(builder, loc, up, c(allDigits)), bitsFor(allDigits)));
  Value tailIsWhole = arith::AndIOp::create(builder, loc, compare(builder, loc, arith::CmpIPredicate::slt, finest, c(0)),
                                            compare(builder, loc, arith::CmpIPredicate::uge, remainder, exact.denominator));
  Value lostWhole = arith::AndIOp::create(builder, loc, compare(builder, loc, arith::CmpIPredicate::slt, scale, c(0)),
                                          arith::OrIOp::create(builder, loc, rounding->away,
                                                               arith::OrIOp::create(builder, loc, restIsWhole, tailIsWhole)));
  Value coarse = compare(builder, loc, arith::CmpIPredicate::slt, scale, int32Min);
  Value magnitude = selectValue(builder, loc, exact.negative,
                                arith::SubIOp::create(builder, loc, zeroS, rounding->magnitude), rounding->magnitude);
  Value rounded = buildDecimal(builder, loc, bits, arith::TruncIOp::create(builder, loc, builder.getIntegerType(bits), magnitude),
                               arith::TruncIOp::create(builder, loc, builder.getI32Type(), scale));
  Value inexact = notValue(builder, loc, representable);
  return RoundedCandidate{selectValue(builder, loc, representable, precise.value, rounded),
                          arith::AndIOp::create(builder, loc, inexact, arith::OrIOp::create(builder, loc, lostWhole, coarse)),
                          inexact};
}

// The binary-float candidate: the quotient with at least precision + 2
// significant bits and its remainder as sticky tail, rounded once by
// roundToBinary. NaN and the infinities keep their category.
FailureOr<RoundedCandidate> roundToFloat(OpBuilder &builder, Location loc, const ExactQuotient &exact,
                                         const BinaryFormat &format, mlir::FloatType type, StringRef mode) {
  unsigned wide = exact.wide;
  auto c = [&](int64_t v) { return i64Constant(builder, loc, v); };
  Value distance = arith::SubIOp::create(builder, loc, bitLength(builder, loc, wide, exact.numerator),
                                         bitLength(builder, loc, wide, exact.denominator));
  Value shift = maximum(builder, loc, arith::SubIOp::create(builder, loc, c(format.precision + 3), distance), c(0));
  Value zero = integerConstant(builder, loc, wide, APInt(wide, 0));
  shift = selectValue(builder, loc, compare(builder, loc, arith::CmpIPredicate::eq, exact.numerator, zero), c(0), shift);
  Value numerator = arith::ShLIOp::create(builder, loc, exact.numerator, shiftAmount(builder, loc, wide, shift));
  Value quotient = arith::DivUIOp::create(builder, loc, numerator, exact.denominator);
  Value sticky = compare(builder, loc, arith::CmpIPredicate::ne,
                         arith::RemUIOp::create(builder, loc, numerator, exact.denominator), zero);
  FailureOr<BinaryOutcome> outcome =
      roundToBinary(builder, loc, wide, format, quotient, arith::SubIOp::create(builder, loc, exact.binaryExponent, shift),
                    sticky, exact.negative, mode == "exact" ? StringRef("nearest-even") : mode);
  if (failed(outcome))
    return failure();
  Value candidate = arith::BitcastOp::create(builder, loc, type, outcome->bits);
  if (isa<mlir::FloatType>(exact.source.getType())) {
    const llvm::fltSemantics &semantics = type.getFloatSemantics();
    auto constant = [&](const APFloat &value) -> Value {
      return arith::ConstantOp::create(builder, loc, type, builder.getFloatAttr(type, value));
    };
    Value infinity = selectValue(builder, loc, exact.negative, constant(APFloat::getInf(semantics, true)),
                                 constant(APFloat::getInf(semantics)));
    Value special = selectValue(builder, loc, exact.isNaN, constant(APFloat::getQNaN(semantics)), infinity);
    candidate = selectValue(builder, loc, exact.nonFinite, special, candidate);
  }
  return RoundedCandidate{candidate, outcome->overflow, outcome->inexact};
}

// The integer candidate of a binary-float source.
FailureOr<RoundedCandidate> roundToInteger(OpBuilder &builder, Location loc, const ExactQuotient &exact,
                                           IntegerType target, StringRef mode) {
  unsigned wide = exact.wide, width = target.getWidth();
  Value zero = integerConstant(builder, loc, wide, APInt(wide, 0));
  Value numerator = selectValue(builder, loc, exact.negative,
                                arith::SubIOp::create(builder, loc, zero, exact.numerator), exact.numerator);
  Value inexact;
  FailureOr<Value> integral = roundedQuotient(builder, loc, wide, numerator, exact.denominator,
                                              mode == "exact" ? StringRef("truncate") : mode, &inexact);
  if (failed(integral))
    return failure();
  APInt low = target.isUnsigned() ? APInt(wide, 0) : APInt::getSignedMinValue(width).sext(wide);
  APInt high = target.isUnsigned() ? APInt::getMaxValue(width).zext(wide) : APInt::getSignedMaxValue(width).sext(wide);
  Value outside = arith::OrIOp::create(
      builder, loc, compare(builder, loc, arith::CmpIPredicate::slt, *integral, integerConstant(builder, loc, wide, low)),
      compare(builder, loc, arith::CmpIPredicate::sgt, *integral, integerConstant(builder, loc, wide, high)));
  return RoundedCandidate{narrowInteger(builder, loc, *integral, target), outside, inexact};
}

// unit.round: one exact quotient, one rounding, and the flags the operation
// names in priority order.
class UnitRoundLowering : public OpConversionPattern<sec::UnitRoundOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::UnitRoundOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<PlanRational> factor = parsePlanRational(op.getFactor());
    std::optional<PlanRational> offset = parsePlanRational(op.getOffset());
    if (!factor || !offset || factor->numerator.isZero())
      return rewriter.notifyMatchFailure(op, "requires an exact plan");
    Location loc = op.getLoc();
    StringRef mode = op.getMode();
    unsigned bits = coefficientBits(op.getCandidate().getType());
    Type target = getTypeConverter()->convertType(op.getCandidate().getType());
    auto integer = dyn_cast_or_null<IntegerType>(target);
    std::optional<BinaryFormat> format = target ? binaryFormat(target) : std::nullopt;
    // A fixed scale s rounds value * 10^s once to the integer coefficient.
    IntegerAttr fixed = op.getFixedScaleAttr();
    if (fixed) {
      int64_t scale = fixed.getInt();
      APInt power = powerOfTenConstant(powerOfTenBits(std::abs(scale)) + 8, std::abs(scale));
      for (std::optional<PlanRational> *part : {&factor, &offset}) {
        APInt &scaled = scale < 0 ? (*part)->denominator : (*part)->numerator;
        unsigned width = scaled.getBitWidth() + power.getBitWidth() + 1;
        scaled = scaled.sext(width) * power.zext(width);
      }
      integer = rewriter.getIntegerType(bits);
    }
    if (!bits && !integer && !format)
      return rewriter.notifyMatchFailure(op, "requires a resolved numeric candidate");
    FailureOr<ExactQuotient> exact =
        exactQuotient(rewriter, loc, op.getValue().getType(), adaptor.getValue(), *factor, *offset, bits != 0 && !fixed,
                      bits ? bits : integer ? integer.getWidth() : 0, format);
    if (failed(exact))
      return rewriter.notifyMatchFailure(op, "requires a resolved numeric source");
    FailureOr<RoundedCandidate> rounded =
        fixed    ? roundToInteger(rewriter, loc, *exact, integer, mode)
        : bits   ? roundToDecimal(rewriter, loc, *exact, bits, mode)
        : format ? roundToFloat(rewriter, loc, *exact, *format, cast<mlir::FloatType>(target), mode)
                 : roundToInteger(rewriter, loc, *exact, integer, mode);
    if (failed(rounded))
      return rewriter.notifyMatchFailure(op, "unknown rounding");
    if (fixed)
      rounded->value = buildDecimal(rewriter, loc, bits, rounded->value,
                                    integerConstant(rewriter, loc, 32, APInt(32, fixed.getInt(), true)));
    if (op.getFailures().empty()) {
      rewriter.replaceOp(op, rounded->value);
      return success();
    }
    Value finite = notValue(rewriter, loc, exact->nonFinite);
    // An exact decimal conversion has no range: every loss is PrecisionLoss.
    bool ranged = !(bits && mode == "exact");
    Value outside = arith::AndIOp::create(rewriter, loc, finite, rounded->outOfRange);
    Value loss = arith::AndIOp::create(rewriter, loc, finite, rounded->inexact);
    if (ranged)
      loss = arith::AndIOp::create(rewriter, loc, loss, notValue(rewriter, loc, rounded->outOfRange));
    Value failedFlag;
    SmallVector<Value> results{rounded->value, Value()};
    for (Attribute failure : op.getFailures()) {
      Value reason = llvm::StringSwitch<Value>(cast<StringAttr>(failure).getValue())
                         .Case("NonFinite", exact->nonFinite)
                         .Case("OutOfRange", outside)
                         .Default(loss);
      results.push_back(reason);
      failedFlag = failedFlag ? arith::OrIOp::create(rewriter, loc, failedFlag, reason).getResult() : reason;
    }
    results[1] = failedFlag;
    rewriter.replaceOp(op, results);
    return success();
  }
};

// The finite decimal p/q (q = 2^i·5^j) as coefficient·10^-scale.
std::optional<std::pair<APInt, int32_t>> finiteDecimal(const PlanRational &value, unsigned bits) {
  APInt q = value.denominator;
  unsigned twos = 0, fives = 0;
  unsigned width = q.getBitWidth() + 8;
  APInt rest = q.zext(width), two(width, 2), five(width, 5);
  while (rest.urem(two).isZero()) { rest = rest.udiv(two); ++twos; }
  while (rest.urem(five).isZero()) { rest = rest.udiv(five); ++fives; }
  if (!rest.isOne())
    return std::nullopt;
  unsigned scale = std::max(twos, fives);
  unsigned wide = value.numerator.getBitWidth() + 4 * scale + 8;
  APInt coefficient = value.numerator.sext(wide);
  for (unsigned i = 0; i < scale; ++i)
    coefficient *= APInt(wide, 10);
  coefficient = coefficient.sdiv(value.denominator.zext(wide));
  if (coefficient.getSignificantBits() > bits)
    return std::nullopt;
  return std::make_pair(coefficient.sextOrTrunc(bits), static_cast<int32_t>(scale));
}

// semantic_ir.md § 20(5)-(6), units.md §§ 28-29: an implicit conversion Sema
// proved exact. An integer carrier computes (x·a·d + c·b) / (b·d) exactly in a
// wide domain (the proven interval fits the carrier). A float carrier
// multiplies by the binary factor or divides by its binary reciprocal and
// adds the binary offset, each step exact by Sema's proof. A decimal carrier
// is, by the owner's decision of 2026-12-14, value * factor + offset with the
// decimal operator rules: the product and sum report precision exhaustion
// and scale overflow as (failed, reason).
class UnitConvertLowering : public OpConversionPattern<sec::UnitConvertOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::UnitConvertOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<PlanRational> factor = parsePlanRational(op.getFactor());
    std::optional<PlanRational> offset = parsePlanRational(op.getOffset());
    if (!factor || !offset || factor->numerator.isZero())
      return rewriter.notifyMatchFailure(op, "requires an exact plan");
    Location loc = op.getLoc();
    Value value = adaptor.getValue();
    if (unsigned bits = coefficientBits(op.getValue().getType())) {
      auto factorDecimal = finiteDecimal(*factor, bits);
      auto offsetDecimal = finiteDecimal(*offset, bits);
      if (!factorDecimal || !offsetDecimal)
        return rewriter.notifyMatchFailure(op, "factor or offset is not a decimal of the carrier");
      DecimalDomain domain = domainFor(bits);
      auto constant = [&](const std::pair<APInt, int32_t> &decimal) {
        return buildDecimal(rewriter, loc, bits, integerConstant(rewriter, loc, bits, decimal.first),
                            integerConstant(rewriter, loc, 32, APInt(32, decimal.second, true)));
      };
      SmallVector<Value> product = checkedResults(rewriter, loc, multiply(rewriter, loc, domain, value, constant(*factorDecimal)));
      if (offset->numerator.isZero()) {
        rewriter.replaceOp(op, product);
        return success();
      }
      SmallVector<Value> sum = checkedResults(rewriter, loc,
                                              addOrSubtract(rewriter, loc, domain, false, product[0], constant(*offsetDecimal)));
      Value failedFlag = arith::OrIOp::create(rewriter, loc, product[1], sum[1]);
      Value reason = arith::SelectOp::create(rewriter, loc, product[1], product[2], sum[2]);
      rewriter.replaceOp(op, ValueRange{sum[0], failedFlag, reason});
      return success();
    }
    if (auto floating = dyn_cast<mlir::FloatType>(value.getType())) {
      auto binary = [&](const APInt &numerator, const APInt &denominator, Value &out) {
        APFloat result(floating.getFloatSemantics());
        APFloat n(floating.getFloatSemantics()), q(floating.getFloatSemantics());
        if (n.convertFromAPInt(numerator, true, APFloat::rmNearestTiesToEven) != APFloat::opOK ||
            q.convertFromAPInt(denominator, true, APFloat::rmNearestTiesToEven) != APFloat::opOK ||
            n.divide(q, APFloat::rmNearestTiesToEven) != APFloat::opOK)
          return false;
        out = arith::ConstantOp::create(rewriter, loc, floating, rewriter.getFloatAttr(floating, n));
        return true;
      };
      Value converted, constant;
      if (binary(factor->numerator, factor->denominator, constant))
        converted = arith::MulFOp::create(rewriter, loc, value, constant);
      else if (factor->numerator.isOne() && binary(factor->denominator, APInt(2, 1), constant))
        converted = arith::DivFOp::create(rewriter, loc, value, constant);
      else
        return rewriter.notifyMatchFailure(op, "factor is not a binary value or reciprocal");
      if (!offset->numerator.isZero()) {
        if (!binary(offset->numerator, offset->denominator, constant))
          return rewriter.notifyMatchFailure(op, "offset is not a binary value");
        converted = arith::AddFOp::create(rewriter, loc, converted, constant);
      }
      rewriter.replaceOp(op, converted);
      return success();
    }
    auto integer = dyn_cast<IntegerType>(value.getType());
    if (!integer)
      return rewriter.notifyMatchFailure(op, "requires a numeric carrier");
    const APInt &a = factor->numerator, &b = factor->denominator, &c = offset->numerator, &d = offset->denominator;
    unsigned wide = integer.getWidth() + 1 + magnitudeBits(a) + magnitudeBits(b) + magnitudeBits(c) + magnitudeBits(d) + 8;
    wide = (wide + 63) / 64 * 64;
    Value x = extendInteger(rewriter, loc, value, wide);
    Value A = wideConstant(rewriter, loc, wide, a), B = wideConstant(rewriter, loc, wide, b);
    Value C = wideConstant(rewriter, loc, wide, c), D = wideConstant(rewriter, loc, wide, d);
    Value numerator = arith::AddIOp::create(rewriter, loc, arith::MulIOp::create(rewriter, loc, x, arith::MulIOp::create(rewriter, loc, A, D)),
                                            arith::MulIOp::create(rewriter, loc, C, B));
    Value exact = arith::DivSIOp::create(rewriter, loc, numerator, arith::MulIOp::create(rewriter, loc, B, D));
    rewriter.replaceOp(op, narrowInteger(rewriter, loc, exact, integer));
    return success();
  }
};

// A fixed-scale decimal type and its decimal carrier share one physical
// struct (layout.md § 18), so reading or publishing T is the identity.
class DecimalNamedConvertLowering : public OpConversionPattern<sec::NamedConvertOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::NamedConvertOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!coefficientBits(op.getValue().getType()))
      return rewriter.notifyMatchFailure(op, "not a decimal carrier");
    rewriter.replaceOp(op, adaptor.getValue());
    return success();
  }
};

class DecimalCompareLowering : public OpConversionPattern<sec::DecimalCmpOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalCmpOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    std::optional<arith::CmpIPredicate> predicate = comparePredicate(op.getPredicate());
    if (std::optional<uint32_t> side = op.getIntegerOperand(); side && predicate) {
      // operators.md § 17(9a): the exact values of a decimal and a typed
      // integer, compared in a width that holds both magnitudes scaled by
      // the digits of the wider one.
      Value integer = *side == 0 ? adaptor.getLeft() : adaptor.getRight();
      Value decimal = *side == 0 ? adaptor.getRight() : adaptor.getLeft();
      unsigned decimalBits = coefficientBits((*side == 0 ? op.getRight() : op.getLeft()).getType());
      unsigned integerBits = cast<IntegerType>(integer.getType()).getWidth() + 1;
      unsigned maxBits = std::max(decimalBits, integerBits);
      unsigned limit = targetDecimalDigits(maxBits);
      unsigned wide = (maxBits + limit * 10 / 3 + 2 + 63) / 64 * 64;
      Location loc = op.getLoc();
      auto wideType = rewriter.getIntegerType(wide);
      Value cd = arith::ExtSIOp::create(rewriter, loc, wideType, field(rewriter, loc, decimal, 0));
      Value sd = arith::ExtSIOp::create(rewriter, loc, rewriter.getI64Type(), field(rewriter, loc, decimal, 1));
      Value ci = extendInteger(rewriter, loc, integer, wide);
      Value zero = i64Constant(rewriter, loc, 0);
      rewriter.replaceOp(op, *side == 0
                                 ? compareExactParts(rewriter, loc, wide, limit, *predicate, ci, zero, cd, sd)
                                 : compareExactParts(rewriter, loc, wide, limit, *predicate, cd, sd, ci, zero));
      return success();
    }
    unsigned bits = coefficientBits(op.getLeft().getType());
    if (!bits || bits != coefficientBits(op.getRight().getType()) || !predicate)
      return rewriter.notifyMatchFailure(op, "requires equal decimal operands");
    rewriter.replaceOp(op, compareDecimals(rewriter, op.getLoc(), bits, *predicate,
                                           adaptor.getLeft(), adaptor.getRight()));
    return success();
  }
};

bool isDecimalStorage(Value storage) {
  auto type = dyn_cast<sec::StorageType>(storage.getType());
  return type && coefficientBits(type.getElementType()) != 0;
}

// A mutable decimal binding is one stack slot of its carrier struct,
// allocated in the entry block so a declaration in a loop does not grow the
// stack per iteration (as for tagged values).
class DecimalStorageDeclareLowering
    : public OpConversionPattern<sec::StorageDeclareOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StorageDeclareOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isDecimalStorage(op.getStorage()))
      return failure();
    auto storage = cast<sec::StorageType>(op.getStorage().getType());
    Type element = getTypeConverter()->convertType(storage.getElementType());
    auto function = op->getParentOfType<func::FuncOp>();
    if (!element || !function)
      return failure();
    OpBuilder::InsertionGuard guard(rewriter);
    rewriter.setInsertionPointToStart(&function.getBody().front());
    Value count = LLVM::ConstantOp::create(rewriter, op.getLoc(), rewriter.getI64Type(),
                                           rewriter.getI64IntegerAttr(1));
    rewriter.replaceOpWithNewOp<LLVM::AllocaOp>(
        op, LLVM::LLVMPointerType::get(rewriter.getContext()), element, count);
    return success();
  }
};

template <typename Op>
class DecimalStorageWriteLowering : public OpConversionPattern<Op> {
public:
  using OpConversionPattern<Op>::OpConversionPattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isDecimalStorage(op.getStorage()))
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::StoreOp>(op, adaptor.getValue(), adaptor.getStorage());
    return success();
  }
};

class DecimalStorageLoadLowering : public OpConversionPattern<sec::StorageLoadOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::StorageLoadOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    if (!isDecimalStorage(op.getStorage()))
      return failure();
    Type element = getTypeConverter()->convertType(op.getResult().getType());
    if (!element)
      return failure();
    rewriter.replaceOpWithNewOp<LLVM::LoadOp>(op, element, adaptor.getStorage());
    return success();
  }
};

// Operations that only carry decimal values keep their semantics with the
// carrier type.
class DecimalTransportLowering : public ConversionPattern {
public:
  DecimalTransportLowering(TypeConverter &converter, MLIRContext *context,
                           StringRef name)
      : ConversionPattern(converter, name, 1, context) {}
  LogicalResult matchAndRewrite(Operation *op, ArrayRef<Value> operands,
                                ConversionPatternRewriter &rewriter) const override {
    SmallVector<Type> types;
    if (failed(getTypeConverter()->convertTypes(op->getResultTypes(), types)))
      return failure();
    OperationState state(op->getLoc(), op->getName());
    state.addOperands(operands);
    state.addTypes(types);
    state.addAttributes(op->getAttrs());
    state.addSuccessors(op->getSuccessors());
    Operation *replacement = rewriter.create(state);
    rewriter.replaceOp(op, replacement->getResults());
    return success();
  }
};

class DecimalFunctionLowering : public OpConversionPattern<func::FuncOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(func::FuncOp op, OpAdaptor,
                                ConversionPatternRewriter &rewriter) const override {
    TypeConverter::SignatureConversion signature(op.getNumArguments());
    SmallVector<Type> results;
    if (failed(getTypeConverter()->convertSignatureArgs(op.getArgumentTypes(), signature)) ||
        failed(getTypeConverter()->convertTypes(op.getResultTypes(), results)))
      return failure();
    if (!op.getBody().empty() &&
        failed(rewriter.convertRegionTypes(&op.getBody(), *getTypeConverter(), &signature)))
      return failure();
    rewriter.modifyOpInPlace(op, [&] {
      op.setType(FunctionType::get(rewriter.getContext(),
                                   signature.getConvertedTypes(), results));
    });
    return success();
  }
};

// The carrier of sec.decimal.parts / sec.decimal.from_parts.
class DecimalPartsLowering : public OpConversionPattern<sec::DecimalPartsOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalPartsOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Location loc = op.getLoc();
    rewriter.replaceOp(op, ValueRange{field(rewriter, loc, adaptor.getValue(), 0),
                                      field(rewriter, loc, adaptor.getValue(), 1)});
    return success();
  }
};

class DecimalFromPartsLowering : public OpConversionPattern<sec::DecimalFromPartsOp> {
public:
  using OpConversionPattern::OpConversionPattern;
  LogicalResult matchAndRewrite(sec::DecimalFromPartsOp op, OpAdaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    rewriter.replaceOp(op, buildDecimal(rewriter, op.getLoc(), coefficientBits(op.getResult().getType()),
                                        adaptor.getCoefficient(), adaptor.getScale()));
    return success();
  }
};

// One carrier pattern run in the core scope of its operation (package21
// §§ 30-31): the same exact sequence, over parts instead of carrier fields.
template <typename Op, typename Pattern>
class CorePattern : public Pattern {
public:
  using Pattern::Pattern;
  LogicalResult matchAndRewrite(Op op, typename Op::Adaptor adaptor,
                                ConversionPatternRewriter &rewriter) const override {
    Type result;
    for (Type type : op->getResultTypes())
      if (coefficientBits(type)) {
        result = type;
        break;
      }
    CoreScope scope(result);
    return Pattern::matchAndRewrite(op, adaptor, rewriter);
  }
};

// --sec-lower-decimal-core (package21 §§ 30-32, lowering v17 §§ 3-9): the
// exact decimal operations become checked signless integer sequences before
// physical layout. Types, constants, storage and transport are unchanged.
struct LowerDecimalCorePass : sec::impl::SecLowerDecimalCoreBase<LowerDecimalCorePass> {
  void runOnOperation() override {
    MLIRContext *context = &getContext();
    TypeConverter converter;
    converter.addConversion([](Type type) { return type; });
    ConversionTarget target(*context);
    target.markUnknownOpDynamicallyLegal([](Operation *) { return true; });
    target.addIllegalOp<sec::DecimalWidenOp, sec::DecimalCmpOp, sec::DecimalUnaryOp,
                        sec::DecimalBinaryCheckedOp, sec::DecimalScaleOp, sec::DecimalRescaleOp,
                        sec::DecimalToIntegerOp, sec::DecimalConvertOp, sec::DecimalToFloatOp, sec::DecimalAbsOp,
                        sec::DecimalRoundToOp, sec::DecimalIntegralOp, sec::DecimalNormalizeOp>();
    RewritePatternSet patterns(context);
    patterns.add<CorePattern<sec::DecimalWidenOp, DecimalWidenLowering>,
                 CorePattern<sec::DecimalCmpOp, DecimalCompareLowering>,
                 CorePattern<sec::DecimalUnaryOp, DecimalUnaryLowering>,
                 CorePattern<sec::DecimalBinaryCheckedOp, DecimalBinaryLowering>,
                 CorePattern<sec::DecimalScaleOp, DecimalScaleLowering>,
                 CorePattern<sec::DecimalRescaleOp, DecimalRescaleLowering>,
                 CorePattern<sec::DecimalToIntegerOp, DecimalToIntegerLowering>,
                 CorePattern<sec::DecimalConvertOp, DecimalConvertLowering>,
                 CorePattern<sec::DecimalToFloatOp, DecimalToFloatLowering>,
                 CorePattern<sec::DecimalAbsOp, DecimalAbsLowering>,
                 CorePattern<sec::DecimalRoundToOp, DecimalRoundToLowering>,
                 CorePattern<sec::DecimalIntegralOp, DecimalIntegralLowering>,
                 CorePattern<sec::DecimalNormalizeOp, DecimalNormalizeLowering>>(converter, context);
    if (failed(applyPartialConversion(getOperation(), target, std::move(patterns))))
      signalPassFailure();
  }
};

struct LowerDecimalsPass : sec::impl::SecLowerDecimalsBase<LowerDecimalsPass> {
  void runOnOperation() override {
    MLIRContext *context = &getContext();
    TypeConverter converter;
    converter.addConversion([](Type type) { return type; });
    sec::addScalarContainerConversions(converter, context);
    // Decimal storage is its stack slot; other storage keeps its identity
    // with a converted element (a Result of decimal stays for tagged values).
    converter.addConversion([&](sec::StorageType type) -> Type {
      if (coefficientBits(type.getElementType()))
        return LLVM::LLVMPointerType::get(context);
      return sec::StorageType::get(context, converter.convertType(type.getElementType()));
    });
    // Nominal identity and contracts of a named decimal have no physical
    // bits; the carrier is the base decimal's (layout.md § 18).
    converter.addConversion([context](sec::NamedType type) -> std::optional<Type> {
      unsigned bits = coefficientBits(type);
      if (!bits)
        return std::nullopt;
      return Type(carrierType(context, bits));
    });
    converter.addConversion([context](sec::DecimalType) -> Type {
      return carrierType(context, 64);
    });
    converter.addConversion([context](sec::Decimal128Type) -> Type {
      return carrierType(context, 128);
    });

    ConversionTarget target(*context);
    target.addLegalDialect<LLVM::LLVMDialect, arith::ArithDialect>();
    target.markUnknownOpDynamicallyLegal(
        [&](Operation *op) { return converter.isLegal(op); });
    // A select of whole decimals (sec-lower-decimal-core) takes the carrier.
    target.addDynamicallyLegalOp<arith::SelectOp>(
        [&](arith::SelectOp op) { return converter.isLegal(op.getOperation()); });
    target.addDynamicallyLegalOp<func::FuncOp>([&](func::FuncOp op) {
      return converter.isSignatureLegal(op.getFunctionType()) &&
             converter.isLegal(&op.getBody());
    });
    target.addIllegalOp<sec::ConstDecimalOp, sec::DecimalWidenOp, sec::DecimalCmpOp,
                        sec::DecimalUnaryOp, sec::DecimalBinaryCheckedOp, sec::DecimalScaleOp,
                        sec::DecimalRescaleOp, sec::DecimalToIntegerOp, sec::DecimalConvertOp, sec::DecimalAbsOp, sec::DecimalRoundToOp,
                        sec::DecimalIntegralOp, sec::DecimalNormalizeOp, sec::UnitConvertOp,
                        sec::UnitToIntegerOp, sec::UnitRoundOp, sec::DecimalPartsOp, sec::DecimalFromPartsOp,
                        sec::DecimalToFloatOp>();
    target.addDynamicallyLegalOp<sec::NamedConvertOp>(
        [](sec::NamedConvertOp op) { return coefficientBits(op.getValue().getType()) == 0; });
    // Decimal storage becomes a stack slot; storage of an aggregate that
    // carries decimal fields or elements keeps its storage identity but must
    // take the converted element type like any other transport (BUG-000082).
    target.addDynamicallyLegalOp<sec::StorageDeclareOp>([&](sec::StorageDeclareOp op) {
      return !isDecimalStorage(op.getStorage()) && converter.isLegal(op.getOperation());
    });
    target.addDynamicallyLegalOp<sec::StorageInitOp>([&](sec::StorageInitOp op) {
      return !isDecimalStorage(op.getStorage()) && converter.isLegal(op.getOperation());
    });
    target.addDynamicallyLegalOp<sec::StorageStoreOp>([&](sec::StorageStoreOp op) {
      return !isDecimalStorage(op.getStorage()) && converter.isLegal(op.getOperation());
    });
    target.addDynamicallyLegalOp<sec::StorageLoadOp>([&](sec::StorageLoadOp op) {
      return !isDecimalStorage(op.getStorage()) && converter.isLegal(op.getOperation());
    });

    RewritePatternSet patterns(context);
    if (failed(sec::prepareDecimalStaticLowering(getOperation(), converter, target, patterns)))
      return signalPassFailure();
    patterns.add<ConstDecimalLowering, DecimalWidenLowering, DecimalCompareLowering,
                 DecimalBinaryLowering, DecimalUnaryLowering, DecimalScaleLowering,
                 DecimalRescaleLowering, DecimalToIntegerLowering, DecimalConvertLowering, DecimalAbsLowering, DecimalRoundToLowering,
                 DecimalIntegralLowering, DecimalNormalizeLowering, UnitToIntegerLowering, UnitRoundLowering,
                 UnitConvertLowering, DecimalNamedConvertLowering,
                 DecimalPartsLowering, DecimalFromPartsLowering, DecimalToFloatLowering,
                 DecimalFunctionLowering>(converter, context);
    // Decimal storage becomes a stack slot; it outranks the generic
    // transport, which keeps storage of containers such as Result.
    patterns.add<DecimalStorageDeclareLowering,
                 DecimalStorageWriteLowering<sec::StorageInitOp>,
                 DecimalStorageWriteLowering<sec::StorageStoreOp>,
                 DecimalStorageLoadLowering>(converter, context, /*benefit=*/2);
    populateCallOpTypeConversionPattern(patterns, converter);
    populateReturnOpTypeConversionPattern(patterns, converter);
    for (StringRef name : {sec::StorageDeclareOp::getOperationName(),
                           sec::StorageInitOp::getOperationName(),
                           sec::StorageLoadOp::getOperationName(),
                           sec::StorageStoreOp::getOperationName(),
                           sec::StorageInitEmptyOp::getOperationName(),
                           sec::StorageIsEmptyOp::getOperationName(),
                           sec::CallDirectOp::getOperationName(),
                           sec::CallForeignOp::getOperationName(),
                           cf::BranchOp::getOperationName(),
                           cf::CondBranchOp::getOperationName(),
                           // sec-lower-decimal-core selects whole decimals.
                           arith::SelectOp::getOperationName(),
                           // A decimal ToString segment takes the carrier
                           // (sec-lower-strings writes its R text).
                           sec::StringMaterializeOp::getOperationName(),
                           sec::ResultOkOp::getOperationName(),
                           sec::ResultErrOp::getOperationName(),
                           sec::ResultIsErrOp::getOperationName(),
                           sec::ResultUnwrapOkOp::getOperationName(),
                           sec::ResultUnwrapErrOp::getOperationName(),
                           sec::UnionConstructOp::getOperationName(),
                           sec::UnionIsVariantOp::getOperationName(),
                           sec::UnionUnwrapPayloadOp::getOperationName(),
                           sec::UnionUnwrapFieldOp::getOperationName(),
                           // Struct and fixed-array values carry decimal
                           // fields and elements as their carrier struct.
                           sec::StructConstructOp::getOperationName(),
                           sec::ForeignUnionConstructOp::getOperationName(),
                           sec::StructExtractOp::getOperationName(),
                           sec::StructReplaceFieldOp::getOperationName(),
                           sec::StructSpreadFieldsOp::getOperationName(),
                           sec::ArrayConstructOp::getOperationName(),
                           sec::ArrayFillOp::getOperationName(),
                           sec::ArrayLenOp::getOperationName(),
                           sec::ArrayIndexInBoundsOp::getOperationName(),
                           sec::ArrayExtractOp::getOperationName(),
                           // P24-46: schema-20 storage Places and their
                           // representation operations carry the carrier too.
                           sec::PlaceStorageOp::getOperationName(),
                           sec::PlaceArrayIndexInBoundsOp::getOperationName(),
                           sec::ReprProjectFieldOp::getOperationName(),
                           sec::ReprProjectElementOp::getOperationName(),
                           sec::ReprProjectVariantOp::getOperationName(),
                           sec::ReprLoadValidatedOp::getOperationName(),
                           sec::ReprStoreValidatedOp::getOperationName(),
                           sec::ArrayReplaceOp::getOperationName(),
                           // An Arena allocation of a decimal-carrying referent
                           // and the validated uses of its reference.
                           sec::ArenaNewOp::getOperationName(),
                           sec::LoweredTypedAddressOp::getOperationName(), sec::LoweredRebaseReferenceOp::getOperationName(),
                           sec::RefIsValidOp::getOperationName(),
                           sec::PlaceValueOp::getOperationName(),
                           sec::PlaceDerefOp::getOperationName(),
                           sec::PlaceFieldOp::getOperationName(),
                           sec::PlaceArrayElementOp::getOperationName(),
                           sec::PlaceReadOp::getOperationName(),
                           sec::PlaceWriteOp::getOperationName(),
                           // Raw access to a decimal-carrying pointee moves
                           // the carrier; storage.address follows its slot.
                           sec::StorageAddressOp::getOperationName(),
                           sec::RawPtrReadOp::getOperationName(),
                           sec::RawPtrWriteOp::getOperationName()})
      patterns.add<DecimalTransportLowering>(converter, context, name);
    // A static struct, array, Result or union that holds decimals.
    patterns.add<DecimalTransportLowering>(converter, context, sec::StaticLoadOp::getOperationName());
    patterns.add<DecimalTransportLowering>(converter, context, sec::StaticStoreOp::getOperationName());
    if (failed(applyPartialConversion(getOperation(), target, std::move(patterns))))
      return signalPassFailure();
    sec::convertLayoutTableTypes(getOperation(), converter);
  }
};

} // namespace
