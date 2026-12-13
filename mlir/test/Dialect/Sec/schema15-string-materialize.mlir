// RUN: sec-mlir-opt %s --sec-verify-strings | sec-mlir-opt --sec-verify-strings | FileCheck %s
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md §§ 19, 21-22, 34:
// one runtime concatenation is one sec.string.materialize through the selected
// allocation context; panic yields a string, try a Result over StringError.

!serr = !sec.union<identity = "core::StringError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfBounds", kind = "empty", fields = []>]>
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @ordinary(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}, %s: !sec.string, %c: !sec.char, %r: !sec.rune) -> !sec.string {
    %p = "sec.const.string"() <{value = "start:"}> : () -> !sec.string
    %m = "sec.string.materialize"(%ctx, %p, %s, %c, %r) <{segment_kinds = ["constant-string", "string", "char", "rune"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string, !sec.string, !sec.char, !sec.rune) -> !sec.string
    return %m : !sec.string
  }
  func.func @interpolated(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}, %n: !sec.int, %b: i1, %f: f64, %l: !sec.named<"main::Label", !sec.string>) -> !sec.result<!sec.string, !serr> {
    %p = "sec.const.string"() <{value = "n="}> : () -> !sec.string
    %m = "sec.string.materialize"(%ctx, %p, %n, %b, %f, %l) <{segment_kinds = ["constant-string", "builtin-formatted", "builtin-formatted", "builtin-formatted", "builtin-formatted"], failure = "try", formatters = ["", "CKM-TOSTRING-SIGNED-INTEGER", "CKM-TOSTRING-BOOL", "CKM-TOSTRING-FLOAT", "CKM-TOSTRING-STRING"]}> : (!sec.alloc_context, !sec.string, !sec.int, i1, f64, !sec.named<"main::Label", !sec.string>) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
  func.func @beyond_scalars(%ctx: !sec.alloc_context, %user: !sec.string, %chars: !sec.dynamic_array<!sec.char>, %runes: !sec.slice<!sec.rune>) -> !sec.result<!sec.string, !serr> {
    %m = "sec.string.materialize"(%ctx, %user, %chars, %runes) <{segment_kinds = ["materialized-string", "builtin-formatted", "builtin-formatted"], failure = "try", formatters = ["", "CKM-TOSTRING-CHAR-SEQUENCE", "CKM-TOSTRING-RUNE-SEQUENCE"]}> : (!sec.alloc_context, !sec.string, !sec.dynamic_array<!sec.char>, !sec.slice<!sec.rune>) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
  func.func @fallible(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}, %s: !sec.string) -> !sec.result<!sec.string, !serr> {
    %m = "sec.string.materialize"(%ctx, %s, %s) <{segment_kinds = ["string", "fallible-text"], failure = "try"}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
}
// CHECK-LABEL: func.func @ordinary
// CHECK: "sec.string.materialize"(%{{.*}}) <{failure = "panic", panic_reason = 11 : i32, segment_kinds = ["constant-string", "string", "char", "rune"]}>
// CHECK-LABEL: func.func @interpolated
// CHECK: formatters = ["", "CKM-TOSTRING-SIGNED-INTEGER", "CKM-TOSTRING-BOOL", "CKM-TOSTRING-FLOAT", "CKM-TOSTRING-STRING"]
// CHECK-LABEL: func.func @beyond_scalars
// CHECK: segment_kinds = ["materialized-string", "builtin-formatted", "builtin-formatted"]
// CHECK-LABEL: func.func @fallible
// CHECK: "sec.string.materialize"(%{{.*}}) <{failure = "try", segment_kinds = ["string", "fallible-text"]}>
