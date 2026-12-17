// RUN: sec-mlir-opt %s --split-input-file --sec-check-lowering-support --verify-diagnostics
// Rules: rules/mlir/packages/sec-mlir-dialect_package21.md — §§30–33: the
// bounded exact decimal lowering may need wide-integer division helpers
// (compiler builtins); only the hosted profile provides them, so freestanding,
// rtos and unrecorded profiles stop at an explicit capability boundary.

module attributes {sec.target_profile = "freestanding", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @divide(%a: !sec.decimal, %b: !sec.decimal) -> !sec.decimal {
    // expected-error @+1 {{exact decimal and unit lowering on target profile 'freestanding' needs wide-integer division helpers}}
    %q, %failed, %reason = "sec.decimal.binary_checked"(%a, %b) <{coefficient_bits = 64 : i32, failures = ["division-by-zero", "scale-overflow", "precision-exhausted", "overflow"], kind = "div", preferred_scale = "max-operand-scale", quotient = "nearest-even", scale_policy = "nearest-exact"}> : (!sec.decimal, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
    return %q : !sec.decimal
  }
}

// -----

module attributes {sec.target_profile = "rtos", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @constant() -> !sec.decimal {
    // expected-error @+1 {{on target profile 'rtos' needs wide-integer division helpers (compiler builtins)}}
    %d = "sec.const.decimal"() <{coefficient = "125", lexeme = "1.25m", scale = 2 : i32}> : () -> !sec.decimal
    return %d : !sec.decimal
  }
}

// -----

module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @unrecorded() -> !sec.decimal {
    // expected-error @+1 {{on target profile '<none>'}}
    %d = "sec.const.decimal"() <{coefficient = "1", lexeme = "1m", scale = 0 : i32}> : () -> !sec.decimal
    return %d : !sec.decimal
  }
}

// -----

// The hosted profile passes the gate.
module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @hosted() -> !sec.decimal {
    %d = "sec.const.decimal"() <{coefficient = "1", lexeme = "1m", scale = 0 : i32}> : () -> !sec.decimal
    return %d : !sec.decimal
  }
}

// -----

// The lowering-internal parts never enter the native track as input.
module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @parts(%d: !sec.decimal) -> i32 {
    // expected-error @+1 {{'sec.decimal.parts' is internal to sec-lower-decimal-core and is not accepted as lowering input}}
    %c, %s = "sec.decimal.parts"(%d) : (!sec.decimal) -> (i64, i32)
    return %s : i32
  }
}
