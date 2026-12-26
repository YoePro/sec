// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// units.md § 18(9); sec_mlir_dialect.md § 44(3): a static dimension is its
// canonical axis mapping, never another leaf or an unsorted one.
module {
  // expected-error@+1 {{UnitDimension static requires exactly {dimension = axes}}}
  "sec.static.global"() <{initial = "dimension", is_mutable = false, sym_name = "d", type = !sec.unit_dimension}> {sec.static_initializer = {string = "length"}} : () -> ()
}
// -----
module {
  // expected-error@+1 {{axes must be sorted and unique by axis identity}}
  "sec.static.global"() <{initial = "dimension", is_mutable = false, sym_name = "d", type = !sec.unit_dimension}> {sec.static_initializer = {dimension = [{axis = "time", exponent = 1 : i64}, {axis = "length", exponent = 1 : i64}]}} : () -> ()
}
