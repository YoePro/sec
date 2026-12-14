// RUN: sec-mlir-opt %s -split-input-file -verify-diagnostics | FileCheck %s
// Rules: rules/compiler/semantic_ir.md § 20(5)-(6), rules/types/units.md
// §§ 28-30: explicit unit conversion plans on numeric carriers. unit.convert
// is an implicit conversion Sema proved exact (a decimal one also yields
// failed and reason); unit.to_integer rounds the exact transform once and
// reports OutOfRange; its mode "exact" (temporal.md § 5.7(2)) may add
// PrecisionLoss after it.

// CHECK-LABEL: func.func @accepted
// CHECK: "sec.unit.convert"(%{{.*}}) <{factor = "1000", offset = "0", proof = "integer-value-range", source = "unit::int64<Meter>", target = "unit::int64<Milli>"}>
// CHECK: "sec.unit.convert"(%{{.*}}) <{factor = "1/1000", offset = "0", proof = "exact-decimal"}>
// CHECK: "sec.unit.convert"(%{{.*}}) <{factor = "2", offset = "0", proof = "floating-value-range"}>
// CHECK: "sec.unit.to_integer"(%{{.*}}) <{factor = "1", failures = ["OutOfRange"], mode = "nearest-even", offset = "5463/20"}>
// CHECK: "sec.unit.to_integer"(%{{.*}}) <{factor = "1000000000", failures = ["OutOfRange", "PrecisionLoss"], mode = "exact", offset = "0"}>
// CHECK: "sec.unit.to_integer"(%{{.*}}) <{factor = "1000000", failures = ["OutOfRange"], mode = "exact", offset = "0"}>
module {
  func.func @accepted(%i: si64, %d: !sec.decimal, %f: f64, %c: !sec.decimal) -> (si64, !sec.decimal, f64, si64) {
    %0 = "sec.unit.convert"(%i) <{factor = "1000", offset = "0", proof = "integer-value-range", source = "unit::int64<Meter>", target = "unit::int64<Milli>"}> : (si64) -> si64
    %1, %f1, %r1 = "sec.unit.convert"(%d) <{factor = "1/1000", offset = "0", proof = "exact-decimal"}> : (!sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
    %2 = "sec.unit.convert"(%f) <{factor = "2", offset = "0", proof = "floating-value-range"}> : (f64) -> f64
    %3, %f3, %r3 = "sec.unit.to_integer"(%c) <{factor = "1", failures = ["OutOfRange"], mode = "nearest-even", offset = "5463/20"}> : (!sec.decimal) -> (si64, i1, i1)
    %4, %f4, %o4, %p4 = "sec.unit.to_integer"(%d) <{factor = "1000000000", failures = ["OutOfRange", "PrecisionLoss"], mode = "exact", offset = "0"}> : (!sec.decimal) -> (si64, i1, i1, i1)
    %5, %f5, %o5 = "sec.unit.to_integer"(%i) <{factor = "1000000", failures = ["OutOfRange"], mode = "exact", offset = "0"}> : (si64) -> (si64, i1, i1)
    return %0, %1, %2, %3 : si64, !sec.decimal, f64, si64
  }
}

// -----

module {
  func.func @zero_factor(%i: si64) -> si64 {
    // expected-error @+1 {{requires an exact nonzero factor and an exact offset}}
    %0 = "sec.unit.convert"(%i) <{factor = "0", offset = "0", proof = "integer-value-range"}> : (si64) -> si64
    return %0 : si64
  }
}

// -----

module {
  func.func @bad_rational(%i: si64) -> si64 {
    // expected-error @+1 {{requires an exact nonzero factor and an exact offset}}
    %0 = "sec.unit.convert"(%i) <{factor = "1/0", offset = "0", proof = "integer-value-range"}> : (si64) -> si64
    return %0 : si64
  }
}

// -----

module {
  func.func @wrong_proof(%i: si64) -> si64 {
    // expected-error @+1 {{on an integer carrier proves integer-value-range}}
    %0 = "sec.unit.convert"(%i) <{factor = "2", offset = "0", proof = "exact-decimal"}> : (si64) -> si64
    return %0 : si64
  }
}

// -----

module {
  func.func @integer_cannot_fail(%i: si64) -> si64 {
    // expected-error @+1 {{on an integer or float carrier cannot fail}}
    %0, %f = "sec.unit.convert"(%i) <{factor = "2", offset = "0", proof = "integer-value-range"}> : (si64) -> (si64, i1)
    return %0 : si64
  }
}

// -----

module {
  func.func @decimal_status(%d: !sec.decimal) -> !sec.decimal {
    // expected-error @+1 {{on a decimal carrier proves exact-decimal and yields failed and reason}}
    %0 = "sec.unit.convert"(%d) <{factor = "2", offset = "0", proof = "exact-decimal"}> : (!sec.decimal) -> !sec.decimal
    return %0 : !sec.decimal
  }
}

// -----

module {
  func.func @carrier_change(%i: si64) -> si32 {
    // expected-error @+1 {{keeps its numeric carrier}}
    %0 = "sec.unit.convert"(%i) <{factor = "2", offset = "0", proof = "integer-value-range"}> : (si64) -> si32
    return %0 : si32
  }
}

// -----

module {
  func.func @rounding(%d: !sec.decimal) -> si64 {
    // expected-error @+1 {{unknown rounding mode 'up'}}
    %0, %f, %r = "sec.unit.to_integer"(%d) <{factor = "1/60", failures = ["OutOfRange"], mode = "up", offset = "0"}> : (!sec.decimal) -> (si64, i1, i1)
    return %0 : si64
  }
}

// -----

module {
  func.func @float_source(%x: f64) -> si64 {
    // expected-error @+1 {{requires a plain integer or decimal value}}
    %0, %f, %r = "sec.unit.to_integer"(%x) <{factor = "1/60", failures = ["OutOfRange"], mode = "floor", offset = "0"}> : (f64) -> (si64, i1, i1)
    return %0 : si64
  }
}

// -----

module {
  func.func @failures(%d: !sec.decimal) -> si64 {
    // expected-error @+1 {{yields the OutOfRange reason, followed by PrecisionLoss only for an exact conversion}}
    %0, %f, %r = "sec.unit.to_integer"(%d) <{factor = "1/60", failures = ["PrecisionLoss"], mode = "floor", offset = "0"}> : (!sec.decimal) -> (si64, i1, i1)
    return %0 : si64
  }
}

// -----

module {
  func.func @rounded_precision(%d: !sec.decimal) -> si64 {
    // expected-error @+1 {{followed by PrecisionLoss only for an exact conversion}}
    %0, %f, %o, %p = "sec.unit.to_integer"(%d) <{factor = "1/60", failures = ["OutOfRange", "PrecisionLoss"], mode = "floor", offset = "0"}> : (!sec.decimal) -> (si64, i1, i1, i1)
    return %0 : si64
  }
}

// -----

module {
  func.func @exact_reasons(%d: !sec.decimal) -> si64 {
    // expected-error @+1 {{followed by PrecisionLoss only for an exact conversion}}
    %0, %f, %o = "sec.unit.to_integer"(%d) <{factor = "1000", failures = ["OutOfRange", "PrecisionLoss"], mode = "exact", offset = "0"}> : (!sec.decimal) -> (si64, i1, i1)
    return %0 : si64
  }
}
