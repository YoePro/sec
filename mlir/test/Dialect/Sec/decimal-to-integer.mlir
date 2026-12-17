// RUN: sec-mlir-opt %s -split-input-file -verify-diagnostics | FileCheck %s
// Rules: rules/types/units.md § 30, rules/library/core-library.md § 10.3:
// the rounded conversion of a decimal runtime source rounds exactly to an
// integral value by the mode and reports the checked integer range as the
// one OutOfRange reason.

// CHECK-LABEL: func.func @accepted
// CHECK: "sec.decimal.to_integer"(%{{.*}}) <{failures = ["OutOfRange"], mode = "nearest-even"}>
// CHECK: "sec.decimal.to_integer"(%{{.*}}) <{failures = ["OutOfRange"], mode = "floor"}>
module {
  func.func @accepted(%a: !sec.decimal, %b: !sec.decimal128) -> (si32, ui8) {
    %x, %f0, %r0 = "sec.decimal.to_integer"(%a) <{failures = ["OutOfRange"], mode = "nearest-even"}> : (!sec.decimal) -> (si32, i1, i1)
    %y, %f1, %r1 = "sec.decimal.to_integer"(%b) <{failures = ["OutOfRange"], mode = "floor"}> : (!sec.decimal128) -> (ui8, i1, i1)
    return %x, %y : si32, ui8
  }
}

// -----

module {
  func.func @unknown_mode(%a: !sec.decimal) -> si32 {
    // expected-error @+1 {{unknown rounding mode 'up'}}
    %x, %f, %r = "sec.decimal.to_integer"(%a) <{failures = ["OutOfRange"], mode = "up"}> : (!sec.decimal) -> (si32, i1, i1)
    return %x : si32
  }
}

// -----

module {
  func.func @not_decimal(%a: f64) -> si32 {
    // expected-error @+1 {{requires a decimal or decimal128 value}}
    %x, %f, %r = "sec.decimal.to_integer"(%a) <{failures = ["OutOfRange"], mode = "truncate"}> : (f64) -> (si32, i1, i1)
    return %x : si32
  }
}

// -----

module {
  func.func @not_integer(%a: !sec.decimal) -> f64 {
    // expected-error @+1 {{candidate must be an integer type}}
    %x, %f, %r = "sec.decimal.to_integer"(%a) <{failures = ["OutOfRange"], mode = "truncate"}> : (!sec.decimal) -> (f64, i1, i1)
    return %x : f64
  }
}

// -----

module {
  func.func @wrong_failures(%a: !sec.decimal) -> si32 {
    // expected-error @+1 {{yields the OutOfRange reason, then PrecisionLoss for an exact conversion}}
    %x, %f, %r = "sec.decimal.to_integer"(%a) <{failures = ["Overflow"], mode = "ceiling"}> : (!sec.decimal) -> (si32, i1, i1)
    return %x : si32
  }
}
