// RUN: sec-mlir-opt %s --split-input-file --sec-verify-decimal-values --verify-diagnostics

// MD-049 (sec_mlir_dialect.md § 44(2)): a value of a fixed-scale named
// decimal type carries exactly its frozen scale. The module table
// sec.decimal_fixed_scales records the scale per nominal identity.

// The accepted producers: a fixed-scale operation over proved operands, a
// rescale to the constant scale, a constant at the scale, a widening from
// an integer at scale 0, and a join whose incoming values all prove it.
module attributes {sec.decimal_fixed_scales = {"main::Cents" = 2 : i32, "main::Whole" = 0 : i32}} {
  func.func @accepted(%a: !sec.named<"main::Cents", !sec.decimal>, %d: !sec.decimal, %n: si32, %c: i1) -> (!sec.named<"main::Cents", !sec.decimal>, !sec.named<"main::Cents", !sec.decimal>, !sec.named<"main::Whole", !sec.decimal>) {
    %x = "sec.named.convert"(%a) : (!sec.named<"main::Cents", !sec.decimal>) -> !sec.decimal
    %sum, %failed, %reason = "sec.decimal.binary_checked"(%x, %x) <{coefficient_bits = 64 : i32, failures = ["precision-exhausted"], kind = "add", preferred_scale = "max-operand-scale", fixed_scale = 2 : i32, scale_policy = "fixed-scale"}> : (!sec.decimal, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
    %s = "sec.const.int"() <{value = "2"}> : () -> si32
    %r, %rfailed, %rexhausted = "sec.decimal.rescale"(%d, %s) : (!sec.decimal, si32) -> (!sec.decimal, i1, i1)
    %k = "sec.const.decimal"() <{coefficient = "150", lexeme = "1.50m", scale = 2 : i32}> : () -> !sec.decimal
    cf.cond_br %c, ^left(%r : !sec.decimal), ^left(%k : !sec.decimal)
  ^left(%joined: !sec.decimal):
    %y = "sec.named.convert"(%joined) : (!sec.decimal) -> !sec.named<"main::Cents", !sec.decimal>
    %z = "sec.named.convert"(%sum) : (!sec.decimal) -> !sec.named<"main::Cents", !sec.decimal>
    %w = "sec.decimal.convert"(%n) <{failures = []}> : (si32) -> !sec.decimal
    %whole = "sec.named.convert"(%w) : (!sec.decimal) -> !sec.named<"main::Whole", !sec.decimal>
    %t = "sec.const.decimal"() <{coefficient = "7", lexeme = "0.07m", scale = 2 : i32}> : () -> !sec.named<"main::Cents", !sec.decimal>
    return %y, %z, %whole : !sec.named<"main::Cents", !sec.decimal>, !sec.named<"main::Cents", !sec.decimal>, !sec.named<"main::Whole", !sec.decimal>
  }
}

// -----

// An unchecked nominal conversion of an arbitrary decimal is rejected.
module attributes {sec.decimal_fixed_scales = {"main::Cents" = 2 : i32}} {
  func.func @unchecked(%d: !sec.decimal) -> !sec.named<"main::Cents", !sec.decimal> {
    // expected-error @+1 {{converts into fixed-scale "main::Cents" without proving scale 2}}
    %c = "sec.named.convert"(%d) : (!sec.decimal) -> !sec.named<"main::Cents", !sec.decimal>
    return %c : !sec.named<"main::Cents", !sec.decimal>
  }
}

// -----

// A rescale to a different scale does not establish the grid.
module attributes {sec.decimal_fixed_scales = {"main::Cents" = 2 : i32}} {
  func.func @wrong_rescale(%d: !sec.decimal) -> !sec.named<"main::Cents", !sec.decimal> {
    %s = "sec.const.int"() <{value = "3"}> : () -> si32
    %r, %failed, %exhausted = "sec.decimal.rescale"(%d, %s) : (!sec.decimal, si32) -> (!sec.decimal, i1, i1)
    // expected-error @+1 {{without proving scale 2}}
    %c = "sec.named.convert"(%r) : (!sec.decimal) -> !sec.named<"main::Cents", !sec.decimal>
    return %c : !sec.named<"main::Cents", !sec.decimal>
  }
}

// -----

// A nearest-exact (non-fixed) result has no proved scale.
module attributes {sec.decimal_fixed_scales = {"main::Cents" = 2 : i32}} {
  func.func @nearest(%a: !sec.decimal, %b: !sec.decimal) -> !sec.named<"main::Cents", !sec.decimal> {
    %p, %f, %r = "sec.decimal.binary_checked"(%a, %b) <{coefficient_bits = 64 : i32, failures = ["scale-overflow", "precision-exhausted"], kind = "add", preferred_scale = "max-operand-scale", scale_policy = "nearest-exact"}> : (!sec.decimal, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
    // expected-error @+1 {{without proving scale 2}}
    %c = "sec.named.convert"(%p) : (!sec.decimal) -> !sec.named<"main::Cents", !sec.decimal>
    return %c : !sec.named<"main::Cents", !sec.decimal>
  }
}

// -----

// A join with one off-grid incoming value is rejected.
module attributes {sec.decimal_fixed_scales = {"main::Cents" = 2 : i32}} {
  func.func @join(%c: i1) -> !sec.named<"main::Cents", !sec.decimal> {
    %good = "sec.const.decimal"() <{coefficient = "150", lexeme = "1.50m", scale = 2 : i32}> : () -> !sec.decimal
    %bad = "sec.const.decimal"() <{coefficient = "15", lexeme = "1.5m", scale = 1 : i32}> : () -> !sec.decimal
    cf.cond_br %c, ^join(%good : !sec.decimal), ^join(%bad : !sec.decimal)
  ^join(%v: !sec.decimal):
    // expected-error @+1 {{without proving scale 2}}
    %n = "sec.named.convert"(%v) : (!sec.decimal) -> !sec.named<"main::Cents", !sec.decimal>
    return %n : !sec.named<"main::Cents", !sec.decimal>
  }
}

// -----

// A constant of the fixed-scale type off its grid.
module attributes {sec.decimal_fixed_scales = {"main::Cents" = 2 : i32}} {
  func.func @constant() -> !sec.named<"main::Cents", !sec.decimal> {
    // expected-error @+1 {{constant of a fixed-scale type has scale 1, want 2}}
    %c = "sec.const.decimal"() <{coefficient = "15", lexeme = "1.5m", scale = 1 : i32}> : () -> !sec.named<"main::Cents", !sec.decimal>
    return %c : !sec.named<"main::Cents", !sec.decimal>
  }
}

// -----

// A fixed-scale operation over an operand of another scale.
module attributes {sec.decimal_fixed_scales = {"main::Cents" = 2 : i32}} {
  func.func @operand(%a: !sec.named<"main::Cents", !sec.decimal>, %d: !sec.decimal) -> !sec.decimal {
    %x = "sec.named.convert"(%a) : (!sec.named<"main::Cents", !sec.decimal>) -> !sec.decimal
    // expected-error @+1 {{fixed-scale operand is not proved at scale 2}}
    %sum, %failed, %reason = "sec.decimal.binary_checked"(%x, %d) <{coefficient_bits = 64 : i32, failures = ["precision-exhausted"], kind = "add", preferred_scale = "max-operand-scale", fixed_scale = 2 : i32, scale_policy = "fixed-scale"}> : (!sec.decimal, !sec.decimal) -> (!sec.decimal, i1, !sec.arithmetic_failure_reason)
    return %x : !sec.decimal
  }
}

// -----

// A static of the fixed-scale type keeps its scale in the initializer pair.
module attributes {sec.decimal_fixed_scales = {"main::Cents" = 2 : i32}} {
  // expected-error @+1 {{static of a fixed-scale type has scale 3, want 2}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "price", type = !sec.named<"main::Cents", !sec.decimal>}> {sec.static_initializer = {decimal = {coefficient = "1500", scale = 3 : i32}}, sec.static_id = 1 : i32} : () -> ()
}

// -----

// A fixed-scale leaf inside an aggregate static is on its grid too.
module attributes {sec.decimal_fixed_scales = {"main::Cents" = 2 : i32}} {
  // expected-error @+1 {{static of a fixed-scale type has scale 1, want 2}}
  "sec.static.global"() <{initial = "aggregate", is_mutable = false, sym_name = "line", type = !sec.struct<identity = "main::Line", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "count", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "price", type = !sec.named<"main::Cents", !sec.decimal>, tags = []>]>}> {sec.static_initializer = ["3", {decimal = {coefficient = "15", scale = 1 : i32}}], sec.static_id = 1 : i32} : () -> ()
}

// -----

// A unit.round proves the fixed scale it rounds to, and no other.
module attributes {sec.decimal_fixed_scales = {"main::Cents" = 2 : i32}} {
  func.func @rounded(%d: !sec.decimal) -> (!sec.named<"main::Cents", !sec.decimal>, !sec.named<"main::Cents", !sec.decimal>) {
    %r, %failed, %range = "sec.unit.round"(%d) <{factor = "1", failures = ["OutOfRange"], fixed_scale = 2 : i32, mode = "floor", offset = "0"}> : (!sec.decimal) -> (!sec.decimal, i1, i1)
    %a = "sec.named.convert"(%r) : (!sec.decimal) -> !sec.named<"main::Cents", !sec.decimal>
    %w, %wfailed, %wrange = "sec.unit.round"(%d) <{factor = "1", failures = ["OutOfRange"], fixed_scale = 3 : i32, mode = "floor", offset = "0"}> : (!sec.decimal) -> (!sec.decimal, i1, i1)
    // expected-error @+1 {{without proving scale 2}}
    %b = "sec.named.convert"(%w) : (!sec.decimal) -> !sec.named<"main::Cents", !sec.decimal>
    return %a, %b : !sec.named<"main::Cents", !sec.decimal>, !sec.named<"main::Cents", !sec.decimal>
  }
}
