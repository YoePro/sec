// RUN: not sec-mlir-opt %s --split-input-file --sec-verify-decimal-values 2>&1 | FileCheck %s

// P21 § 39: a decimal semantic operation keeps its source provenance.

func.func @lost(%a: !sec.decimal, %b: !sec.decimal) -> !sec.decimal {
  %p, %f, %r = "sec.decimal.binary_checked"(%a, %b) <{coefficient_bits = 64 : i32, failures = ["scale-overflow", "precision-exhausted"], kind = "add", preferred_scale = "max-operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason) loc(unknown)
  return %a : !sec.decimal
}
// CHECK: decimal operation has no source provenance

// -----

func.func @lost_conversion(%v: si32) -> !sec.decimal {
  %n = "sec.decimal.convert"(%v) <{failures = []}> : (si32) -> !sec.decimal loc(unknown)
  return %n : !sec.decimal
}
// CHECK: decimal operation has no source provenance
