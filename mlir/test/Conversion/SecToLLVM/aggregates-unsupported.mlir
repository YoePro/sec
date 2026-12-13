// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics --sec-check-lowering-support
// Aggregates without a selected representation stop at the track entry.

!A = !sec.array<!sec.int, "2">

// The element default of array.default is not lowered by this track.
func.func @defaulted() -> !A {
  // expected-error @+1 {{does not lower 'sec.array.default' yet}}
  %a = "sec.array.default"() : () -> !A
  return %a : !A
}

// -----

!N = !sec.struct<identity = "main::Named", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "name", type = !sec.string, tags = []>]>

// A string field needs a plan that records the string descriptor.
func.func @string_field(%name: !sec.string) -> !N {
  // expected-error @+1 {{does not lower 'sec.struct.construct' yet}}
  %n = "sec.struct.construct"(%name) <{field_actions = ["construct-direct"], field_origins = ["explicit"]}> : (!sec.string) -> !N
  return %n : !N
}
