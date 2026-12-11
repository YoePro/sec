// RUN: sec-mlir-opt %s --sec-check-lowering-support --verify-diagnostics
// Rules: rules/memory/layout.md § 20(8): only the hosted plan records a
// string descriptor; other profiles stop at the entry gate.

module attributes {sec.target_profile = "freestanding", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @text() -> !sec.string {
    // expected-error @+1 {{the Sec MLIR -> LLVM track does not lower 'sec.const.string' yet}}
    %s = "sec.const.string"() <{value = "hi"}> : () -> !sec.string
    return %s : !sec.string
  }
}
