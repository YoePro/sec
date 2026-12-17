// RUN: sec-mlir-opt %s --split-input-file --sec-verify-decimal-values --sec-verify-decimal-conversions --sec-verify-decimal-guards --verify-diagnostics

// P21 § 39 negatives beyond invalid-decimals.mlir: a missing guard on a
// checked conversion and coefficients outside the signed carrier width
// (MD-066 § 3(2)).

// A checked conversion's failed flag must guard its candidate.
func.func @unguarded(%a: !sec.decimal128) -> i1 {
  // expected-error@+1 {{checked decimal conversion requires a branch on its failed flag}}
  %r, %failed, %loss = "sec.decimal.convert"(%a) <{failures = ["PrecisionLoss"]}> : (!sec.decimal128) -> (!sec.decimal, i1, i1)
  return %failed : i1
}

// -----

// 2^63 is one beyond the signed 64-bit coefficient.
func.func @wide_coefficient() -> !sec.decimal {
  // expected-error@+1 {{coefficient does not fit the signed}}
  %d = "sec.const.decimal"() <{coefficient = "9223372036854775808", lexeme = "9223372036854775808m", scale = 0 : i32}> : () -> !sec.decimal
  return %d : !sec.decimal
}

// -----

// -2^127 - 1 is one beyond the signed 128-bit coefficient.
func.func @wide_coefficient128() -> !sec.decimal128 {
  // expected-error@+1 {{coefficient does not fit the signed}}
  %d = "sec.const.decimal"() <{coefficient = "-170141183460469231731687303715884105729", lexeme = "-170141183460469231731687303715884105729m", scale = 0 : i32}> : () -> !sec.decimal128
  return %d : !sec.decimal128
}

// -----

// The signed extremes themselves are valid coefficients.
func.func @extremes() -> !sec.decimal128 {
  %a = "sec.const.decimal"() <{coefficient = "-9223372036854775808", lexeme = "-9223372036854775808m", scale = 0 : i32}> : () -> !sec.decimal
  %b = "sec.const.decimal"() <{coefficient = "-170141183460469231731687303715884105728", lexeme = "-170141183460469231731687303715884105728m", scale = -2147483648 : i32}> : () -> !sec.decimal128
  return %b : !sec.decimal128
}
