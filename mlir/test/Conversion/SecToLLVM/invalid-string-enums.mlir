// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics --sec-check-lowering-support
// Rules: rules/declarations/enums.md §§ 12.6, 19.

// A string never becomes the enum without its declared-value test.
func.func @untested(%text: !sec.string) {
  // expected-error@+1 {{does not lower 'sec.enum.from_string'}}
  %p = "sec.enum.from_string"(%text) : (!sec.string) -> !sec.enum<identity = "P", underlying = !sec.string, representation = "string", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "One", value = "one">]>
  return
}

// -----

// An undeclared constant is no value of the enum.
module attributes {sec.target_profile = "hosted"} {
func.func @undeclared() {
  %text = "sec.const.string"() <{value = "two"}> : () -> !sec.string
  // expected-error@+1 {{does not lower 'sec.enum.from_string'}}
  %p = "sec.enum.from_string"(%text) : (!sec.string) -> !sec.enum<identity = "P", underlying = !sec.string, representation = "string", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "One", value = "one">]>
  return
}
}

// -----

// expected-error@+1 {{string sec.enum requires underlying !sec.string and bitWidth = 0}}
func.func private @carrier(!sec.enum<identity = "P", underlying = !sec.int, representation = "string", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "One", value = "one">]>)
