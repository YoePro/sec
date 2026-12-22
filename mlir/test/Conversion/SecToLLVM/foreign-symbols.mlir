// RUN: sec-mlir-opt %s --split-input-file --sec-bind-foreign-symbols --verify-diagnostics | FileCheck %s
// Rules: rules/platform/ffi.md §§ 3, 9; rules/compiler/linking.md § 24.
// Each foreign declaration takes its link name, or its source name. A second
// declaration of one symbol, here the runtime's own malloc, is shared.
// CHECK: llvm.func @malloc(i64) -> !llvm.ptr
// CHECK-NOT: @sec_fn
// CHECK: func.func private @abs(i32) -> i32
// CHECK: func.func private @c_name(i32)
module {
  llvm.func @malloc(i64) -> !llvm.ptr
  func.func private @sec_fn_0(i32) -> i32 attributes {sec.extern = true, sec.source_name = "abs"}
  func.func private @sec_fn_1(i32) attributes {sec.extern = true, sec.source_name = "other", sec.link_name = "c_name"}
  func.func private @sec_fn_2(i64) -> !llvm.ptr attributes {sec.extern = true, sec.source_name = "malloc"}
  func.func private @sec_fn_3(i32) -> i32 attributes {sec.extern = true, sec.source_name = "again", sec.link_name = "abs"}
  // CHECK: call @abs
  // CHECK: call @c_name
  // CHECK: llvm.call @malloc
  // CHECK: call @abs
  func.func @use(%a: i32, %b: i64) {
    %0 = call @sec_fn_0(%a) : (i32) -> i32
    call @sec_fn_1(%0) : (i32) -> ()
    %1 = call @sec_fn_2(%b) : (i64) -> !llvm.ptr
    %2 = call @sec_fn_3(%a) : (i32) -> i32
    return
  }
}

// -----

module {
  // expected-note @+1 {{it is declared here}}
  llvm.func @malloc(i64) -> !llvm.ptr
  // expected-error @+1 {{the foreign symbol "malloc" has another definition or type in this module}}
  func.func private @sec_fn_0(i32) -> !llvm.ptr attributes {sec.extern = true, sec.source_name = "malloc"}
}

// -----

module {
  // expected-note @+1 {{it is declared here}}
  func.func @main() {
    return
  }
  // expected-error @+1 {{the foreign symbol "main" has another definition or type in this module}}
  func.func private @sec_fn_0() attributes {sec.extern = true, sec.source_name = "main"}
}
