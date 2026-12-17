// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics | FileCheck %s

// operators.md § 17(9a): a typed integer whose values are not all exact in
// the coefficient stays raw; integer_operand (0 left, 1 right) tells the
// checked operation or comparison to widen it, failing with
// precision-exhausted for a value with no exact coefficient.

// CHECK-LABEL: @widening
// CHECK: integer_operand = 1 : i32
// CHECK: integer_operand = 0 : i32
// CHECK: "sec.decimal.cmp"(%{{.*}}, %{{.*}}) <{integer_operand = 1 : i32, predicate = "lt"}> : (!sec.decimal128, ui128) -> i1
func.func @widening(%d: !sec.decimal, %n: ui64, %w: !sec.decimal128, %m: ui128) -> i1 {
  %s, %sf, %sr = "sec.decimal.binary_checked"(%d, %n) <{coefficient_bits = 64 : i32, failures = ["scale-overflow", "precision-exhausted"], integer_operand = 1 : i32, kind = "add", preferred_scale = "max-operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal, ui64) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  %q, %qf, %qr = "sec.decimal.binary_checked"(%n, %d) <{coefficient_bits = 64 : i32, failures = ["division-by-zero", "scale-overflow", "precision-exhausted", "overflow"], integer_operand = 0 : i32, kind = "div", preferred_scale = "max-operand-scale", quotient = "nearest-even", scale_policy = "nearest-exact"}> : (ui64, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  %b = "sec.decimal.cmp"(%w, %m) <{integer_operand = 1 : i32, predicate = "lt"}> : (!sec.decimal128, ui128) -> i1
  return %b : i1
}

// -----

func.func @position(%d: !sec.decimal, %n: ui64) {
  // expected-error @+1 {{integer_operand must be 0 (left) or 1 (right)}}
  %s, %f, %r = "sec.decimal.binary_checked"(%d, %n) <{coefficient_bits = 64 : i32, failures = ["precision-exhausted"], integer_operand = 2 : i32, kind = "add", preferred_scale = "max-operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal, ui64) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  return
}

// -----

func.func @signless(%d: !sec.decimal, %n: i64) {
  // expected-error @+1 {{integer_operand must name a signed or unsigned builtin integer beside a primitive decimal}}
  %s, %f, %r = "sec.decimal.binary_checked"(%d, %n) <{coefficient_bits = 64 : i32, failures = ["precision-exhausted"], integer_operand = 1 : i32, kind = "add", preferred_scale = "max-operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal, i64) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  return
}

// -----

func.func @wrong_side(%d: !sec.decimal, %n: ui64) {
  // expected-error @+1 {{integer_operand must name a signed or unsigned builtin integer}}
  %s, %f, %r = "sec.decimal.binary_checked"(%d, %n) <{coefficient_bits = 64 : i32, failures = ["precision-exhausted"], integer_operand = 0 : i32, kind = "add", preferred_scale = "max-operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal, ui64) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  return
}

// -----

func.func @missing_reason(%d: !sec.decimal, %n: ui64) {
  // expected-error @+1 {{an integer_operand widening must list precision-exhausted}}
  %s, %f, %r = "sec.decimal.binary_checked"(%d, %n) <{coefficient_bits = 64 : i32, failures = ["scale-overflow"], integer_operand = 1 : i32, kind = "add", preferred_scale = "max-operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal, ui64) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  return
}

// -----

func.func @fixed(%d: !sec.decimal, %n: ui64) {
  // expected-error @+1 {{integer_operand never combines with a fixed-scale operation}}
  %s, %f, %r = "sec.decimal.binary_checked"(%d, %n) <{coefficient_bits = 64 : i32, failures = ["precision-exhausted"], fixed_scale = 2 : i32, integer_operand = 1 : i32, kind = "add", preferred_scale = "max-operand-scale", scale_policy = "fixed-scale"}> : (!sec.decimal, ui64) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  return
}

// -----

func.func @mixed_without_attribute(%d: !sec.decimal, %n: ui64) {
  // expected-error @+1 {{operands must have one decimal type}}
  %s, %f, %r = "sec.decimal.binary_checked"(%d, %n) <{coefficient_bits = 64 : i32, failures = ["precision-exhausted"], kind = "add", preferred_scale = "max-operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal, ui64) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  return
}

// -----

func.func @compare(%d: !sec.decimal, %n: !sec.decimal) -> i1 {
  // expected-error @+1 {{integer_operand must name a signed or unsigned builtin integer}}
  %b = "sec.decimal.cmp"(%d, %n) <{integer_operand = 1 : i32, predicate = "lt"}> : (!sec.decimal, !sec.decimal) -> i1
  return %b : i1
}
