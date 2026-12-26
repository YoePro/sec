// RUN: sec-mlir-opt %s --sec-lower-strings | FileCheck %s
// Rules: rules/library/core-library.md § 5.2; rules/compiler/compiler_known_members.md
// §§ 71-72; rules/mlir/packages/sec-mlir-dialect_package23.md §§ 19, 21-22.
// Strict UTF-8 decoding validates the borrowed bytes before it allocates.
// Status 0 is Ok(text), 3 is Err(InvalidUtf8(offset)) with the offset in the
// count field, and every other status is Err(Allocation(...)).

!serr = !sec.union<identity = "core::StringError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Allocation", kind = "single", payload = ui8, fields = []>, #sec.union_variant<index = 1, name = "InvalidUtf8", kind = "single", payload = ui64, fields = []>]>

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @decode
  // CHECK: %[[CALL:.*]] = llvm.call @__sec_string_from_utf8_try(%{{.*}}, %{{.*}}, %{{.*}}) : (!llvm.ptr, !llvm.ptr, i64) -> !llvm.struct<(ptr, i64, i8)>
  // CHECK: "sec.union.construct"(%{{.*}}) <{{{.*}}variant = 1 : i32
  // CHECK: cf.cond_br
  // CHECK: cf.cond_br
  func.func @decode(%ctx: !sec.alloc_context, %b: !sec.array<ui8, "3">) -> !sec.result<!sec.string, !serr> {
    %m = "sec.string.materialize"(%ctx, %b) <{segment_kinds = ["builtin-formatted"], formatters = ["CKM-STRING-FROMBYTEARRAY"], failure = "try"}> : (!sec.alloc_context, !sec.array<ui8, "3">) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
  // CHECK-DAG: llvm.func private @__sec_utf8_valid_prefix
  // CHECK-DAG: llvm.func private @__sec_string_from_utf8_try
}
