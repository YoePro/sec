// RUN: not sec-mlir-opt %s --sec-lower-to-llvm=entry= 2>&1 | FileCheck %s
// A payload union needs the verified target data layout; nothing is guessed.
// Rules: rules/memory/layout.md §§ 15(9), 47.5.

!R = !sec.result<!sec.int, i8>

// CHECK: Result/union payload placement requires sec.target_data_layout
module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
func.func @fail(%code: i8) -> !R {
  %failed = "sec.result.err"(%code) : (i8) -> !R
  return %failed : !R
}
}
