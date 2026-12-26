// RUN: sec-mlir-opt %s --split-input-file --sec-verify-decimal-values --sec-verify-decimal-conversions --sec-verify-decimal-guards --verify-diagnostics

// package21 § 30: a decimal never becomes a binary float (the numeric
// conversion op verifiers already reject decimal operands; any other
// operation is caught here).
func.func @float_intermediate(%a: !sec.decimal) -> f64 {
  // expected-error@+1 {{decimal values never pass through a binary float}}
  %f = builtin.unrealized_conversion_cast %a : !sec.decimal to f64
  return %f : f64
}

// -----

// § 33: decimal128 identity is lost only through decimal.widen/convert.
func.func @kind_change(%a: !sec.decimal128) -> !sec.decimal {
  // expected-error@+1 {{changes the decimal kind; only decimal.widen, decimal.convert or unit.round may}}
  %n = builtin.unrealized_conversion_cast %a : !sec.decimal128 to !sec.decimal
  return %n : !sec.decimal
}

// -----

// § 33: narrowing decimal128 to decimal is never proven exact by its types.
func.func @unproved_narrowing(%a: !sec.decimal128) -> !sec.decimal {
  // expected-error@+1 {{narrowing decimal128 to decimal needs its PrecisionLoss check}}
  %n = "sec.decimal.convert"(%a) <{failures = []}> : (!sec.decimal128) -> !sec.decimal
  return %n : !sec.decimal
}

// -----

func.func @unproved_integer(%v: ui64) -> !sec.decimal {
  // expected-error@+1 {{an integer wider than the decimal coefficient needs its PrecisionLoss check}}
  %n = "sec.decimal.convert"(%v) <{failures = []}> : (ui64) -> !sec.decimal
  return %n : !sec.decimal
}

// -----

// § 39: swapped polarity consumes the candidate on the failure edge.
func.func @swapped(%a: !sec.decimal, %s: si32) -> !sec.decimal {
  // expected-error@+1 {{decimal candidate must be confined to the success edge}}
  %r, %failed = "sec.decimal.round_to"(%a, %s) <{mode = "floor"}> : (!sec.decimal, si32) -> (!sec.decimal, i1)
  cf.cond_br %failed, ^failure, ^success
^failure:
  return %r : !sec.decimal
^success:
  return %a : !sec.decimal
}

// -----

// A join must carry the failed flag with the candidate.
func.func @joined_without_flag(%a: !sec.decimal) -> !sec.decimal {
  // expected-error@+1 {{decimal candidate must be confined to the success edge}}
  %r, %failed = "sec.decimal.abs"(%a) : (!sec.decimal) -> (!sec.decimal, i1)
  cf.br ^join(%r : !sec.decimal)
^join(%v: !sec.decimal):
  return %v : !sec.decimal
}

// -----

// A rescale's exhausted flag is a failure-edge reason.
func.func @reason_on_success(%a: !sec.decimal, %s: si32) -> i1 {
  // expected-error@+1 {{decimal failure reasons may only be used on the failure edge}}
  %r, %failed, %exhausted = "sec.decimal.rescale"(%a, %s) : (!sec.decimal, si32) -> (!sec.decimal, i1, i1)
  cf.cond_br %failed, ^failure, ^success
^failure:
  return %failed : i1
^success:
  return %exhausted : i1
}

// -----

// The failure edge tests OutOfRange before PrecisionLoss.
func.func @order(%a: !sec.decimal) -> si32 {
  // expected-error@+1 {{the failure edge must test the reasons in priority order}}
  %c, %failed, %range, %loss = "sec.decimal.to_integer"(%a) <{failures = ["OutOfRange", "PrecisionLoss"], mode = "truncate"}> : (!sec.decimal) -> (si32, i1, i1, i1)
  cf.cond_br %failed, ^failure, ^success
^failure:
  cf.cond_br %loss, ^x, ^y
^x:
  return %c : si32
^y:
  return %c : si32
^success:
  return %c : si32
}

// -----

// Each reason constructs its own ConversionError variant.
func.func @wrong_variant(%a: !sec.decimal128) -> !sec.decimal {
  // expected-error@+1 {{reason PrecisionLoss maps to ConversionError.OutOfRange}}
  %r, %failed, %loss = "sec.decimal.convert"(%a) <{failures = ["PrecisionLoss"]}> : (!sec.decimal128) -> (!sec.decimal, i1, i1)
  cf.cond_br %failed, ^failure, ^success
^failure:
  %e = "sec.union.construct"() <{fieldNames = [], payloadActions = [], variant = 0 : i32}> : () -> !sec.union<identity = "core::ConversionError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfRange", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "PrecisionLoss", kind = "empty", fields = []>]>
  return %r : !sec.decimal
^success:
  return %r : !sec.decimal
}

// -----

// The exact error family, never another union.
func.func @wrong_family(%a: !sec.decimal128) -> !sec.decimal {
  // expected-error@+1 {{the failure edge must construct ConversionError, not core::ArithmeticError}}
  %r, %failed, %loss = "sec.decimal.convert"(%a) <{failures = ["PrecisionLoss"]}> : (!sec.decimal128) -> (!sec.decimal, i1, i1)
  cf.cond_br %failed, ^failure, ^success
^failure:
  %e = "sec.union.construct"() <{fieldNames = [], payloadActions = [], variant = 0 : i32}> : () -> !sec.union<identity = "core::ArithmeticError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "PrecisionLoss", kind = "empty", fields = []>]>
  %z = "sec.const.decimal"() <{coefficient = "0", lexeme = "0m", scale = 0 : i32}> : () -> !sec.decimal
  return %z : !sec.decimal
^success:
  return %r : !sec.decimal
}

// -----

// types.md § 25: a runtime float converts into a decimal only with its
// NonFinite and PrecisionLoss checks; Sema proves only known constants.
func.func @unproved_float(%v: f64) -> !sec.decimal {
  // expected-error@+1 {{a binary-float source needs its NonFinite and PrecisionLoss checks}}
  %n = "sec.decimal.convert"(%v) <{failures = []}> : (f64) -> !sec.decimal
  return %n : !sec.decimal
}

// -----

// core-library.md § 10.6(2): a runtime decimal may be beyond the float range.
func.func @unproved_to_float(%a: !sec.decimal) -> f64 {
  // expected-error@+1 {{a runtime decimal needs its OutOfRange check}}
  %f = "sec.decimal.to_float"(%a) <{failures = [], mode = "nearest-even"}> : (!sec.decimal) -> f64
  return %f : f64
}
