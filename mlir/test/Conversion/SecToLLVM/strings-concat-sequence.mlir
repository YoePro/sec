// RUN: sec-mlir-opt %s --sec-lower-strings | FileCheck %s
// Rules: rules/library/core-library.md § 5.2A; rules/mlir/packages/sec-mlir-dialect_package23.md
// §§ 21-22, 27. string.Concat hands the string sequence itself to the one
// concatenation call; nothing is allocated for each part.

!serr = !sec.union<identity = "core::StringError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Allocation", kind = "single", payload = ui8, fields = []>, #sec.union_variant<index = 1, name = "InvalidUtf8", kind = "single", payload = ui64, fields = []>]>

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @join
  // CHECK: llvm.store %{{.*}} : !llvm.array<3 x struct<(ptr, i64)>>, !llvm.ptr
  // CHECK: llvm.call @__sec_string_concat_try(%{{.*}}, %{{.*}}, %{{.*}}) : (!llvm.ptr, !llvm.ptr, i64) -> !llvm.struct<(ptr, i64, i8)>
  // CHECK-NOT: llvm.call
  // CHECK: cf.cond_br
  func.func @join(%ctx: !sec.alloc_context, %b: !sec.array<!sec.string, "3">) -> !sec.result<!sec.string, !serr> {
    %m = "sec.string.materialize"(%ctx, %b) <{segment_kinds = ["builtin-formatted"], formatters = ["CKM-STRING-CONCAT"], failure = "try"}> : (!sec.alloc_context, !sec.array<!sec.string, "3">) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
}
