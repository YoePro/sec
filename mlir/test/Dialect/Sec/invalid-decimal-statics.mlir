// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// sec_mlir_dialect.md §44(3): reject malformed or overflowing exact pairs.

module {
  // expected-error@+1 {{decimal static coefficient exceeds its signed carrier width}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "9223372036854775808", scale = 0 : i32}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static coefficient exceeds its signed carrier width}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "-9223372036854775809", scale = 0 : i32}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static coefficient exceeds its signed carrier width}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal128}> {sec.static_initializer = {decimal = {coefficient = "170141183460469231731687303715884105728", scale = 0 : i32}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static coefficient exceeds its signed carrier width}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal128}> {sec.static_initializer = {decimal = {coefficient = "-170141183460469231731687303715884105729", scale = 0 : i32}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static coefficient must be a canonical signed decimal integer}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "+1", scale = 0 : i32}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static coefficient must be a canonical signed decimal integer}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "01", scale = 0 : i32}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static coefficient must be a canonical signed decimal integer}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "-0", scale = 0 : i32}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static coefficient must be a canonical signed decimal integer}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "1.2", scale = 0 : i32}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static coefficient must be a canonical signed decimal integer}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "--1", scale = 0 : i32}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static coefficient must be a canonical signed decimal integer}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "", scale = 0 : i32}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static requires exactly}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "1", scale = 0 : i64}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static requires exactly}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "1"}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static requires exactly}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "1", scale = 0 : i32, lexeme = "1m"}}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static requires exactly}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "1", scale = 0 : i32}, string = "1"}} : () -> ()
}

// -----

module {
  // expected-error@+1 {{decimal static requires exactly}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "value", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = 1 : i64, scale = 0 : i32}}} : () -> ()
}
