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

Value buildDecimal(OpBuilder &builder, Location loc, unsigned bits,
                   Value coefficient, Value scale) {
  Value value = LLVM::UndefOp::create(builder, loc,
                                      carrierType(builder.getContext(), bits));
  value = LLVM::InsertValueOp::create(builder, loc, value, coefficient,
                                      ArrayRef<int64_t>{0});
  return LLVM::InsertValueOp::create(builder, loc, value, scale,
                                     ArrayRef<int64_t>{1});
}

Value field(OpBuilder &builder, Location loc, Value decimal, int64_t index) {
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

struct Operand {
  Value coefficient, scale, isZero;
};

Operand widen(OpBuilder &builder, Location loc, const DecimalDomain &domain, Value decimal) {
  auto wideType = IntegerType::get(builder.getContext(), domain.wide);
  Value coefficient = arith::ExtSIOp::create(builder, loc, wideType, field(builder, loc, decimal, 0));
  Value scale = arith::ExtSIOp::create(builder, loc, builder.getI64Type(), field(builder, loc, decimal, 1));
  Value isZero = compare(builder, loc, arith::CmpIPredicate::eq, coefficient,
                         integerConstant(builder, loc, domain.wide, APInt(domain.wide, 0)));
  return {coefficient, scale, isZero};
}

// a ± b exactly (§ 27.1): both operands at P = max(sa, sb). A zero operand
// contributes nothing, so the other keeps its own exact representation; two
// nonzero operands farther apart than `farLimit` digits need more digits
// than the coefficient holds (PrecisionExhausted).
DecimalOutcome addOrSubtract(OpBuilder &builder, Location loc, const DecimalDomain &domain,
                             bool subtract, Value left, Value right) {
  Operand a = widen(builder, loc, domain, left), b = widen(builder, loc, domain, right);
  Value preferred = maximum(builder, loc, a.scale, b.scale);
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
  DecimalOutcome outcome = representExact(builder, loc, domain, exact, exactScale, preferred);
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
                        Value left, Value right) {
  Operand a = widen(builder, loc, domain, left), b = widen(builder, loc, domain, right);
  Value exact = arith::MulIOp::create(builder, loc, a.coefficient, b.coefficient);
  Value sum = arith::AddIOp::create(builder, loc, a.scale, b.scale);
  Value productIsZero = arith::OrIOp::create(builder, loc, a.isZero, b.isZero);
  Value preferred = selectValue(builder, loc, productIsZero, maximum(builder, loc, a.scale, b.scale), sum);
  return representExact(builder, loc, domain, exact, sum, preferred);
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
                      Value left, Value right, Value &divisionByZero) {
  unsigned wide = domain.wide;
  Operand a = widen(builder, loc, domain, left), b = widen(builder, loc, domain, right);
  divisionByZero = b.isZero;
  Value one = integerConstant(builder, loc, wide, APInt(wide, 1));
  Value divisor = selectValue(builder, loc, b.isZero, one, b.coefficient);
  Value preferred = maximum(builder, loc, a.scale, b.scale);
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
                         Value left, Value right, Value &divisionByZero) {
  unsigned wide = domain.wide;
  Operand a = widen(builder, loc, domain, left), b = widen(builder, loc, domain, right);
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
  DecimalOutcome outcome = representExact(builder, loc, domain, exact, preferred, preferred);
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
    unsigned bits = coefficientBits(op.getLeft().getType());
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
    if (kind == "mul")
      outcome = multiply(rewriter, loc, domain, adaptor.getLeft(), adaptor.getRight());
    else if (kind == "add" || kind == "sub")
      outcome = addOrSubtract(rewriter, loc, domain, kind == "sub", adaptor.getLeft(), adaptor.getRight());
    else if (kind == "div")
      outcome = divide(rewriter, loc, domain, adaptor.getLeft(), adaptor.getRight(), divisionByZero);
    else if (kind == "rem")
      outcome = remainder(rewriter, loc, domain, adaptor.getLeft(), adaptor.getRight(), divisionByZero);
    else
      return rewriter.notifyMatchFailure(op, "unknown decimal arithmetic kind");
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

// units.md § 30 (MD-047): the decimal c·10^-s rounds once to an integer and
// is range-checked against the integer candidate. For s <= 0 the value is
// already integral: c·10^min(-s, 40) in the wide domain (a nonzero value
// with -s > 39 exceeds every 128-bit target anyway). For s > 0 the quotient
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
    DecimalDomain domain = domainFor(bits);
    unsigned wide = domain.wide;
    Operand a = widen(rewriter, loc, domain, adaptor.getValue());
    Value zero64 = i64Constant(rewriter, loc, 0);
    Value wideZero = integerConstant(rewriter, loc, wide, APInt(wide, 0));
    Value wideOne = integerConstant(rewriter, loc, wide, APInt(wide, 1));
    Value fractional = compare(rewriter, loc, arith::CmpIPredicate::sgt, a.scale, zero64);
    // s <= 0: multiply by 10^min(-s, 40).
    Value up = minimum(rewriter, loc, arith::SubIOp::create(rewriter, loc, zero64, a.scale), i64Constant(rewriter, loc, 40));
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
    Value failed = notValue(rewriter, loc, fits);
    Value candidate = arith::TruncIOp::create(rewriter, loc, IntegerType::get(rewriter.getContext(), width), integral);
    if (candidate.getType() != target)
      candidate = rewriter.create<UnrealizedConversionCastOp>(loc, target, candidate).getResult(0);
    rewriter.replaceOp(op, ValueRange{candidate, failed, failed});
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
    unsigned capNegative = 41 + decimalDigits(b) + decimalDigits(c) + 1;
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
    unsigned bits = coefficientBits(op.getLeft().getType());
    std::optional<arith::CmpIPredicate> predicate = comparePredicate(op.getPredicate());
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
    target.addDynamicallyLegalOp<func::FuncOp>([&](func::FuncOp op) {
      return converter.isSignatureLegal(op.getFunctionType()) &&
             converter.isLegal(&op.getBody());
    });
    target.addIllegalOp<sec::ConstDecimalOp, sec::DecimalWidenOp, sec::DecimalCmpOp,
                        sec::DecimalUnaryOp, sec::DecimalBinaryCheckedOp, sec::DecimalScaleOp,
                        sec::DecimalRescaleOp, sec::DecimalToIntegerOp, sec::UnitConvertOp,
                        sec::UnitToIntegerOp>();
    target.addDynamicallyLegalOp<sec::NamedConvertOp>(
        [](sec::NamedConvertOp op) { return coefficientBits(op.getValue().getType()) == 0; });
    target.addDynamicallyLegalOp<sec::StorageDeclareOp>(
        [](sec::StorageDeclareOp op) { return !isDecimalStorage(op.getStorage()); });
    target.addDynamicallyLegalOp<sec::StorageInitOp>(
        [](sec::StorageInitOp op) { return !isDecimalStorage(op.getStorage()); });
    target.addDynamicallyLegalOp<sec::StorageStoreOp>(
        [](sec::StorageStoreOp op) { return !isDecimalStorage(op.getStorage()); });
    target.addDynamicallyLegalOp<sec::StorageLoadOp>(
        [](sec::StorageLoadOp op) { return !isDecimalStorage(op.getStorage()); });

    RewritePatternSet patterns(context);
    if (failed(sec::prepareDecimalStaticLowering(getOperation(), converter, target, patterns)))
      return signalPassFailure();
    patterns.add<ConstDecimalLowering, DecimalWidenLowering, DecimalCompareLowering,
                 DecimalBinaryLowering, DecimalUnaryLowering, DecimalScaleLowering,
                 DecimalRescaleLowering, DecimalToIntegerLowering, UnitToIntegerLowering,
                 UnitConvertLowering, DecimalNamedConvertLowering,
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
                           sec::CallDirectOp::getOperationName(),
                           cf::BranchOp::getOperationName(),
                           cf::CondBranchOp::getOperationName(),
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
                           sec::StructExtractOp::getOperationName(),
                           sec::StructReplaceFieldOp::getOperationName(),
                           sec::StructSpreadFieldsOp::getOperationName(),
                           sec::ArrayConstructOp::getOperationName(),
                           sec::ArrayFillOp::getOperationName(),
                           sec::ArrayLenOp::getOperationName(),
                           sec::ArrayIndexInBoundsOp::getOperationName(),
                           sec::ArrayExtractOp::getOperationName(),
                           sec::ArrayReplaceOp::getOperationName()})
      patterns.add<DecimalTransportLowering>(converter, context, name);
    if (failed(applyPartialConversion(getOperation(), target, std::move(patterns))))
      signalPassFailure();
  }
};

} // namespace
