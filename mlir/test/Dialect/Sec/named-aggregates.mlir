// RUN: sec-mlir-opt %s | sec-mlir-opt | FileCheck %s
// Rules: rules/types/types.md § 22.1: a named struct or union is an aggregate of
// its own identity with the shape of the type it names, and a Place of a named
// fixed array has the elements of that array.

!point = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "X", type = !sec.int, tags = []>]>
!home = !sec.struct<identity = "main::Home", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "X", type = !sec.int, tags = []>]>
!light = !sec.union<identity = "main::Light", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Red", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "At", kind = "single", payload = !sec.int, fields = []>]>
!safe = !sec.union<identity = "main::Safe", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Red", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "At", kind = "single", payload = !sec.int, fields = []>]>
!pair = !sec.named<"main::Pair", !sec.array<!sec.int, "2">>

module {
  // CHECK-LABEL: func.func @structs
  // CHECK: "sec.named.convert"
  // CHECK-SAME: identity = "main::Point"
  // CHECK-SAME: identity = "main::Home"
  func.func @structs(%v: !point) -> !home {
    %0 = "sec.named.convert"(%v) : (!point) -> !home
    return %0 : !home
  }
  // CHECK-LABEL: func.func @unions
  // CHECK: "sec.named.convert"
  func.func @unions(%v: !light) -> !safe {
    %0 = "sec.named.convert"(%v) : (!light) -> !safe
    return %0 : !safe
  }
  // CHECK-LABEL: func.func @element
  // CHECK: "sec.place.array_element"
  func.func @element(%p: !sec.place<!pair, "rw">, %i: !sec.int) {
    %e = "sec.place.array_element"(%p, %i) <{bounds_kind = "proven-safe", bounds_proof = "constant"}> : (!sec.place<!pair, "rw">, !sec.int) -> !sec.place<!sec.int, "rw">
    return
  }
}
