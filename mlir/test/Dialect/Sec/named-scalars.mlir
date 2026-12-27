// RUN: sec-mlir-opt %s | sec-mlir-opt | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-integer-core | FileCheck %s --check-prefix=LOW
// Rules: rules/types/types.md § 26: a named bool, char or rune keeps its nominal
// identity until lowering, where it is the builtin scalar it names.

!flag = !sec.named<"main::Flag", i1>
!code = !sec.named<"main::Code", !sec.char>
!letter = !sec.named<"main::Letter", !sec.rune>

module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @flag
  // CHECK: "sec.named.convert"
  // LOW-LABEL: func.func @flag
  // LOW-NOT: sec.named
  func.func @flag(%v: i1) -> i1 {
    %0 = "sec.named.convert"(%v) : (i1) -> !flag
    %1 = "sec.named.convert"(%0) : (!flag) -> i1
    return %1 : i1
  }
  // CHECK-LABEL: func.func @code
  // CHECK: "sec.named.convert"
  // LOW-LABEL: func.func @code
  // LOW-NOT: sec.named
  func.func @code(%v: !code) -> !sec.char {
    %0 = "sec.named.convert"(%v) : (!code) -> !sec.char
    return %0 : !sec.char
  }
  // CHECK-LABEL: func.func @letter
  // CHECK: "sec.named.convert"
  // LOW-LABEL: func.func @letter
  // LOW-NOT: sec.named
  func.func @letter(%v: !letter) -> !sec.rune {
    %0 = "sec.named.convert"(%v) : (!letter) -> !sec.rune
    return %0 : !sec.rune
  }
}
