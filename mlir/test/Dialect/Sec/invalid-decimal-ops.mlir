// RUN: not sec-mlir-opt --split-input-file %s 2>&1 | FileCheck %s

// P21 decimal operator verifiers (sec_mlir_dialect_v17.md §§ 6-7, 11;
// MD-066 §§ 3(2), 5; MD-067 § 7(3)).

// Multiplication prefers the sum of operand scales.
func.func @mul_scale(%a: !sec.decimal, %b: !sec.decimal) {
  %p, %f, %r = "sec.decimal.binary_checked"(%a, %b) <{coefficient_bits = 64 : i32, failures = ["scale-overflow", "precision-exhausted"], kind = "mul", preferred_scale = "max-operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  return
}
// CHECK: preferred_scale must be sum-of-operand-scales

// -----

// Only division rounds its quotient.
func.func @add_rounds(%a: !sec.decimal, %b: !sec.decimal) {
  %p, %f, %r = "sec.decimal.binary_checked"(%a, %b) <{coefficient_bits = 64 : i32, failures = ["scale-overflow"], kind = "add", preferred_scale = "max-operand-scale", quotient = "nearest-even", scale_policy = "nearest-exact"}> : (!sec.decimal, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  return
}
// CHECK: only div rounds its quotient

// -----

// Division must account for a runtime zero divisor.
func.func @div_zero(%a: !sec.decimal, %b: !sec.decimal) {
  %p, %f, %r = "sec.decimal.binary_checked"(%a, %b) <{coefficient_bits = 64 : i32, failures = ["scale-overflow"], kind = "div", preferred_scale = "max-operand-scale", quotient = "nearest-even", scale_policy = "nearest-exact"}> : (!sec.decimal, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  return
}
// CHECK: div and rem must list division-by-zero

// -----

// A rounded quotient is a success: precision-loss is no decimal reason.
func.func @precision_loss(%a: !sec.decimal, %b: !sec.decimal) {
  %p, %f, %r = "sec.decimal.binary_checked"(%a, %b) <{coefficient_bits = 64 : i32, failures = ["division-by-zero", "precision-loss"], kind = "div", preferred_scale = "max-operand-scale", quotient = "nearest-even", scale_policy = "nearest-exact"}> : (!sec.decimal, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  return
}
// CHECK: invalid decimal failure reason precision-loss

// -----

// The coefficient width follows the decimal type.
func.func @width(%a: !sec.decimal128) {
  %p, %f, %r = "sec.decimal.unary"(%a) <{coefficient_bits = 64 : i32, failures = ["scale-overflow"], kind = "neg", preferred_scale = "operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal128) -> (!sec.decimal128, i1, !sec.arithmetic_failure_reason)
  return
}
// CHECK: coefficient_bits must match the decimal type

// -----

// No binary-float decimal backend.
func.func @float(%a: f64, %b: f64) {
  %c = "sec.decimal.cmp"(%a, %b) <{predicate = "lt"}> : (f64, f64) -> i1
  return
}
// CHECK: operands must share one decimal type

// -----

// No implicit widening between decimal kinds.
func.func @mixed(%a: !sec.decimal, %b: !sec.decimal128) {
  %p, %f, %r = "sec.decimal.binary_checked"(%a, %b) <{coefficient_bits = 64 : i32, failures = ["scale-overflow"], kind = "sub", preferred_scale = "max-operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal, !sec.decimal128) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  return
}
// CHECK: operands must have one decimal type

// -----

// Decimal core members (core-library.md § 10.5) keep the operand's type.
func.func @abs_type(%a: !sec.decimal) {
  %r, %f = "sec.decimal.abs"(%a) : (!sec.decimal) -> (!sec.decimal128, i1)
  return
}
// CHECK: takes the absolute value of a plain decimal in its own type

// -----

func.func @round_to_scale(%a: !sec.decimal, %s: si64) {
  %r, %f = "sec.decimal.round_to"(%a, %s) <{mode = "floor"}> : (!sec.decimal, si64) -> (!sec.decimal, i1)
  return
}
// CHECK: requested scale must be the signed 32-bit scale

// -----

func.func @round_to_mode(%a: !sec.decimal, %s: si32) {
  %r, %f = "sec.decimal.round_to"(%a, %s) <{mode = "up"}> : (!sec.decimal, si32) -> (!sec.decimal, i1)
  return
}
// CHECK: unknown rounding mode 'up'

// -----

func.func @integral_mode(%a: !sec.decimal) {
  %r = "sec.decimal.integral"(%a) <{mode = "half-up"}> : (!sec.decimal) -> !sec.decimal
  return
}
// CHECK: unknown rounding mode 'half-up'

// -----

func.func @normalize_type(%a: !sec.decimal128) {
  %r = "sec.decimal.normalize"(%a) : (!sec.decimal128) -> !sec.decimal
  return
}
// CHECK: normalizes a plain decimal value to its own type

// -----

// types.md § 25: decimal.convert is proven exact or reports PrecisionLoss.
func.func @convert_failures(%v: si64) {
  %r, %f, %o = "sec.decimal.convert"(%v) <{failures = ["OutOfRange"]}> : (si64) -> (!sec.decimal, i1, i1)
  return
}
// CHECK: is proven exact without flags or yields (failed, PrecisionLoss)

// -----

func.func @convert_index(%v: index) {
  %r = "sec.decimal.convert"(%v) <{failures = []}> : (index) -> !sec.decimal
  return
}
// CHECK: converts an integer, binary-float or decimal value

// -----

// An exact decimal-to-integer conversion truncates.
func.func @to_integer_exact_mode(%a: !sec.decimal) {
  %c, %f, %r, %l = "sec.decimal.to_integer"(%a) <{failures = ["OutOfRange", "PrecisionLoss"], mode = "floor"}> : (!sec.decimal) -> (si32, i1, i1, i1)
  return
}
// CHECK: an exact conversion uses the truncate mode

// -----

// package21 § 31: the parts of a decimal are its coefficient width and i32.
func.func @parts_width(%a: !sec.decimal128) {
  %c, %s = "sec.decimal.parts"(%a) : (!sec.decimal128) -> (i64, i32)
  return
}
// CHECK: coefficient must be i128

// -----

func.func @parts_of_integer(%a: si64) {
  %c, %s = "sec.decimal.parts"(%a) : (si64) -> (i64, i32)
  return
}
// CHECK: splits a !sec.decimal or !sec.decimal128 value

// -----

func.func @from_parts_width(%c: i128, %s: i32) {
  %d = "sec.decimal.from_parts"(%c, %s) : (i128, i32) -> !sec.named<"main::Cents", !sec.decimal>
  return
}
// CHECK: coefficient must be i64

// -----

func.func @from_parts_result(%c: i64, %s: i32) {
  %d = "sec.decimal.from_parts"(%c, %s) : (i64, i32) -> f64
  return
}
// CHECK: builds a !sec.decimal or !sec.decimal128 value

// -----

// core-library.md § 10.6(2): an exact to_float rounds nearest-even.
func.func @to_float_exact_mode(%a: !sec.decimal) {
  %c, %f, %r, %l = "sec.decimal.to_float"(%a) <{failures = ["OutOfRange", "PrecisionLoss"], mode = "floor"}> : (!sec.decimal) -> (f64, i1, i1, i1)
  return
}
// CHECK: an exact conversion rounds nearest-even

// -----

func.func @to_float_integer(%a: !sec.decimal) {
  %c, %f, %r = "sec.decimal.to_float"(%a) <{failures = ["OutOfRange"], mode = "floor"}> : (!sec.decimal) -> (si64, i1, i1)
  return
}
// CHECK: candidate must be a binary float type

// -----

func.func @to_float_loss_only(%a: !sec.decimal) {
  %c, %f, %l = "sec.decimal.to_float"(%a) <{failures = ["PrecisionLoss"], mode = "nearest-even"}> : (!sec.decimal) -> (f64, i1, i1)
  return
}
// CHECK: yields failed and the OutOfRange reason, then PrecisionLoss for an exact conversion

// -----

// types.md § 25: a float source reports NonFinite before PrecisionLoss.
func.func @from_float_order(%v: f64) {
  %r, %f, %a, %b = "sec.decimal.convert"(%v) <{failures = ["PrecisionLoss", "NonFinite"]}> : (f64) -> (!sec.decimal, i1, i1, i1)
  return
}
// CHECK: from a binary float yields (failed, NonFinite, PrecisionLoss)
