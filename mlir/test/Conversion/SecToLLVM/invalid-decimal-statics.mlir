// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics --sec-lower-decimals
// static.md §§15-16 and MD-116 §7(6): no type-punning, immutable writes,
// missing symbols or erasure of reference-dependent static storage.
module {
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "d", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "1", scale = 2 : i32}}} : () -> ()
  func.func @write(%v: !sec.decimal) {
    // expected-error@+1 {{decimal static access requires an existing same-type global and stores require mutable storage}}
    "sec.static.store"(%v) <{global = @d}> : (!sec.decimal) -> ()
    return
  }
}
// -----
module {
  func.func @missing() -> !sec.decimal {
    // expected-error@+1 {{decimal static access requires an existing same-type global and stores require mutable storage}}
    %v = "sec.static.load"() <{global = @missing_global}> : () -> !sec.decimal
    return %v : !sec.decimal
  }
}
// -----
module {
  "sec.static.global"() <{initial = "decimal", is_mutable = true, sym_name = "d", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "1", scale = 2 : i32}}} : () -> ()
  func.func @wrong() -> !sec.decimal128 {
    // expected-error@+1 {{decimal static access requires an existing same-type global and stores require mutable storage}}
    %v = "sec.static.load"() <{global = @d}> : () -> !sec.decimal128
    return %v : !sec.decimal128
  }
}
// -----
module {
  // expected-error@+1 {{does not lower reference-dependent decimal static storage yet}}
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "d", type = !sec.decimal}> {sec.address_taken = true, sec.static_id = 1 : i32, sec.static_initializer = {decimal = {coefficient = "1", scale = 2 : i32}}} : () -> ()
  func.func @place() {
    %root = "sec.place.static"() <{global = @d, place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : () -> !sec.place<!sec.decimal, "ro">
    return
  }
}
