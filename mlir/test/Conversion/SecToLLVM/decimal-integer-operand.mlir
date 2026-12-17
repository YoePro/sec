// RUN: sec-mlir-opt %s --sec-lower-decimal-core --sec-lower-decimals | FileCheck %s

// operators.md § 17(9a): the raw integer operand is widened inside the
// lowered operation (no sec.decimal op survives), and the comparison of a
// decimal with uint128 runs in a width that holds both exact values.

// CHECK-LABEL: func.func @widening
// CHECK-NOT: sec.decimal.binary_checked
// CHECK-NOT: sec.decimal.cmp
// CHECK: arith.cmpi
func.func @widening(%d: !sec.decimal, %n: ui64, %w: !sec.decimal, %m: ui128) -> (!sec.decimal, i1, i1) {
  %s, %sf, %sr = "sec.decimal.binary_checked"(%d, %n) <{coefficient_bits = 64 : i32, failures = ["scale-overflow", "precision-exhausted"], integer_operand = 1 : i32, kind = "add", preferred_scale = "max-operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal, ui64) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
  %b = "sec.decimal.cmp"(%w, %m) <{integer_operand = 1 : i32, predicate = "lt"}> : (!sec.decimal, ui128) -> i1
  return %s, %sf, %b : !sec.decimal, i1, i1
}
