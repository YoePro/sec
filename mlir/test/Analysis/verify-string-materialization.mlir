// RUN: sec-mlir-opt %s --split-input-file --sec-verify-strings --sec-verify-string-materialization | FileCheck %s
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md §§ 19, 22, 34, 36;
// rules/mlir/dialect-versions/sec_mlir_dialect_v19.md §§ 1, 14: schema 19 is
// the explicit string schema; a materialization uses an explicit context and
// its try Result is unwrapped only on the matching sec.result.is_err edge.

!serr = !sec.union<identity = "core::StringError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfBounds", kind = "empty", fields = []>]>
module attributes {sec.dialect_version = 19 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @guarded
  func.func @guarded(%ctx: !sec.alloc_context, %a: !sec.string, %b: !sec.string) -> !sec.uint {
    %m = "sec.string.materialize"(%ctx, %a, %b) <{segment_kinds = ["string", "string"], failure = "try"}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.result<!sec.string, !serr>
    %failed = "sec.result.is_err"(%m) : (!sec.result<!sec.string, !serr>) -> i1
    cf.cond_br %failed, ^error, ^ok
  ^ok:
    // CHECK: "sec.result.unwrap_ok"
    %s = "sec.result.unwrap_ok"(%m) : (!sec.result<!sec.string, !serr>) -> !sec.string
    %n = "sec.string.byte_len"(%s) : (!sec.string) -> !sec.uint
    return %n : !sec.uint
  ^error:
    // CHECK: "sec.result.unwrap_err"
    %e = "sec.result.unwrap_err"(%m) : (!sec.result<!sec.string, !serr>) -> !serr
    %z = "sec.const.int"() <{value = "0"}> : () -> !sec.uint
    return %z : !sec.uint
  }
  // CHECK-LABEL: func.func @target_context
  func.func @target_context(%a: !sec.string) -> !sec.string {
    %ctx = "sec.alloc_context.target"() <{origin_plan = "target-entry"}> : () -> !sec.alloc_context
    %m = "sec.string.materialize"(%ctx, %a, %a) <{segment_kinds = ["string", "string"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.string
    return %m : !sec.string
  }
}
