// RUN: sec-mlir-opt %s -verify-diagnostics
// Rules: rules/types/contracts.md § 9: a named fixed array keeps the exact
// array of its operand; another extent is not the same carrier.

module {
  func.func @extent(%v: !sec.array<si64, "3">) -> !sec.named<"main::Distinct", !sec.array<si64, "4">> {
    // expected-error @+1 {{operand and result must share one builtin Sec integer or float carrier}}
    %0 = "sec.named.convert"(%v) : (!sec.array<si64, "3">) -> !sec.named<"main::Distinct", !sec.array<si64, "4">>
    return %0 : !sec.named<"main::Distinct", !sec.array<si64, "4">>
  }
}
