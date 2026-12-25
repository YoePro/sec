// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md § 20: the objects
// of several modules define a shared static, and the linker keeps one.

// CHECK-DAG: llvm.mlir.global linkonce_odr hidden @sec_shared_a(3 : i64)
// CHECK-DAG: llvm.mlir.global internal @sec_static_2(3 : i64)
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  "sec.static.global"() <{initial = "3", is_mutable = true, sym_name = "sec_shared_a", type = !sec.int}> {sec.shared_static = true, sec.source_name = "lib::Count", sec.static_id = 1 : i32} : () -> ()
  "sec.static.global"() <{initial = "3", is_mutable = true, sym_name = "sec_static_2", type = !sec.int}> {sec.source_name = "lib::Count", sec.static_id = 2 : i32} : () -> ()
func.func @use() -> !sec.int {
  %a = "sec.static.load"() <{global = @sec_shared_a}> : () -> !sec.int
  "sec.static.store"(%a) <{global = @sec_static_2}> : (!sec.int) -> ()
  return %a : !sec.int
}
}
