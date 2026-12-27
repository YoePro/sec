// RUN: sec-mlir-opt %s -split-input-file -verify-diagnostics
// Rules: rules/types/types.md § 22.1: only the name may change.

!point = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "X", type = !sec.int, tags = []>]>
!other = !sec.struct<identity = "main::Other", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "Y", type = !sec.int, tags = []>]>
func.func @fields(%v: !point) -> !other {
  // expected-error @+1 {{must change only the nominal identity of its aggregate operand}}
  %0 = "sec.named.convert"(%v) : (!point) -> !other
  return %0 : !other
}

// -----

!light = !sec.union<identity = "main::Light", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Red", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "At", kind = "single", payload = !sec.int, fields = []>]>
!short = !sec.union<identity = "main::Short", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Red", kind = "empty", fields = []>]>
func.func @variants(%v: !light) -> !short {
  // expected-error @+1 {{must change only the nominal identity of its aggregate operand}}
  %0 = "sec.named.convert"(%v) : (!light) -> !short
  return %0 : !short
}

// -----

!point = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "X", type = !sec.int, tags = []>]>
func.func @same(%v: !point) -> !point {
  // expected-error @+1 {{must change only the nominal identity of its aggregate operand}}
  %0 = "sec.named.convert"(%v) : (!point) -> !point
  return %0 : !point
}

// -----

!name = !sec.named<"main::Name", !sec.int>
func.func @scalar(%p: !sec.place<!name, "rw">, %i: !sec.int) {
  // expected-error @+1 {{base Place must denote a fixed !sec.array}}
  %e = "sec.place.array_element"(%p, %i) <{bounds_kind = "proven-safe", bounds_proof = "constant"}> : (!sec.place<!name, "rw">, !sec.int) -> !sec.place<!sec.int, "rw">
  return
}
