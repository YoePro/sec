// RUN: sec-mlir-opt %s -split-input-file -verify-diagnostics | FileCheck %s
// Rules: rules/types/units.md §§ 22.5, 30: unit.round is the exact transform
// rounded once into a decimal or binary-float carrier, or from a binary float
// into an integer. A proven conversion has no flags; any other yields failed
// and one flag for each reason of its carriers and mode.

// CHECK-LABEL: func.func @accepted
// CHECK: "sec.unit.round"(%{{.*}}) <{factor = "1/3600", failures = ["PrecisionLoss"], mode = "exact", offset = "0"}>
// CHECK: "sec.unit.round"(%{{.*}}) <{factor = "1/10", failures = [], mode = "exact", offset = "0"}>
// CHECK: "sec.unit.round"(%{{.*}}) <{factor = "60", failures = ["NonFinite", "OutOfRange"], mode = "floor", offset = "0"}>
module {
  func.func @accepted(%d: !sec.decimal, %f: f64) -> (!sec.decimal, f64, si64) {
    %0, %f0, %p0 = "sec.unit.round"(%d) <{factor = "1/3600", failures = ["PrecisionLoss"], mode = "exact", offset = "0"}> : (!sec.decimal) -> (!sec.decimal, i1, i1)
    %1 = "sec.unit.round"(%f) <{factor = "1/10", failures = [], mode = "exact", offset = "0"}> : (f64) -> f64
    %2, %f2, %n2, %o2 = "sec.unit.round"(%f) <{factor = "60", failures = ["NonFinite", "OutOfRange"], mode = "floor", offset = "0"}> : (f64) -> (si64, i1, i1, i1)
    return %0, %1, %2 : !sec.decimal, f64, si64
  }
}

// -----

module {
  func.func @zero_factor(%f: f64) -> f64 {
    // expected-error @+1 {{requires an exact nonzero factor and an exact offset}}
    %0 = "sec.unit.round"(%f) <{factor = "0", failures = [], mode = "exact", offset = "0"}> : (f64) -> f64
    return %0 : f64
  }
}

// -----

module {
  func.func @unknown_mode(%f: f64) -> f64 {
    // expected-error @+1 {{unknown rounding mode 'sideways'}}
    %0 = "sec.unit.round"(%f) <{factor = "2", failures = [], mode = "sideways", offset = "0"}> : (f64) -> f64
    return %0 : f64
  }
}

// -----

module {
  func.func @integer_pair(%i: si64) -> si64 {
    // expected-error @+1 {{candidate must be a plain decimal or binary float, or an integer from a binary float}}
    %0 = "sec.unit.round"(%i) <{factor = "2", failures = [], mode = "exact", offset = "0"}> : (si64) -> si64
    return %0 : si64
  }
}

// -----

module {
  func.func @missing_reason(%f: f64) -> si64 {
    // expected-error @+1 {{yields failed and one flag for each of NonFinite, OutOfRange}}
    %0, %f0, %o0 = "sec.unit.round"(%f) <{factor = "2", failures = ["OutOfRange"], mode = "floor", offset = "0"}> : (f64) -> (si64, i1, i1)
    return %0 : si64
  }
}

// -----

module {
  func.func @proven_with_flag(%f: f64) -> f64 {
    // expected-error @+1 {{is proven to succeed without flags}}
    %0, %f0 = "sec.unit.round"(%f) <{factor = "2", failures = [], mode = "exact", offset = "0"}> : (f64) -> (f64, i1)
    return %0 : f64
  }
}

// -----

// A fixed scale is the grid of a rounded decimal candidate only.
module {
  func.func @fixed_scale_exact(%d: !sec.decimal) -> !sec.decimal {
    // expected-error @+1 {{a fixed scale requires a rounded decimal candidate}}
    %0, %f0, %p0 = "sec.unit.round"(%d) <{factor = "1", failures = ["PrecisionLoss"], fixed_scale = 2 : i32, mode = "exact", offset = "0"}> : (!sec.decimal) -> (!sec.decimal, i1, i1)
    return %0 : !sec.decimal
  }
}

// -----

module {
  func.func @fixed_scale_float(%d: !sec.decimal) -> f64 {
    // expected-error @+1 {{a fixed scale requires a rounded decimal candidate}}
    %0, %f0, %o0 = "sec.unit.round"(%d) <{factor = "1", failures = ["OutOfRange"], fixed_scale = 2 : i32, mode = "floor", offset = "0"}> : (!sec.decimal) -> (f64, i1, i1)
    return %0 : f64
  }
}
