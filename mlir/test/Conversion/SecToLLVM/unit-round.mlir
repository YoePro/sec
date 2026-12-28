// RUN: sec-mlir-opt %s --sec-lower-decimals | FileCheck %s
// Rules: rules/types/units.md §§ 22.5, 30: the exact value is one wide integer
// quotient, so no float operation or second rounding computes the candidate.

// CHECK-LABEL: func.func @round
// CHECK-NOT: sec.unit.
// CHECK-NOT: arith.mulf
// CHECK-NOT: arith.divf
// CHECK: return

module {
  func.func @round(%d: !sec.decimal, %f: f64) -> (f64, i1, f64) {
    %0, %f0, %o0 = "sec.unit.round"(%d) <{factor = "1/3600", failures = ["OutOfRange"], mode = "nearest-even", offset = "0"}> : (!sec.decimal) -> (f64, i1, i1)
    %1 = "sec.unit.round"(%f) <{factor = "1/10", failures = [], mode = "exact", offset = "0"}> : (f64) -> f64
    return %0, %f0, %1 : f64, i1, f64
  }

  // A fixed scale rounds value * 10^2 once to the integer coefficient.
  // CHECK-LABEL: func.func @fixed_scale
  // CHECK-NOT: sec.unit.
  // CHECK-NOT: arith.mulf
  // CHECK: return
  func.func @fixed_scale(%d: !sec.decimal) -> (!sec.decimal, i1) {
    %0, %f0, %o0 = "sec.unit.round"(%d) <{factor = "1", failures = ["OutOfRange"], fixed_scale = 2 : i32, mode = "nearest-even", offset = "0"}> : (!sec.decimal) -> (!sec.decimal, i1, i1)
    return %0, %f0 : !sec.decimal, i1
  }
}
