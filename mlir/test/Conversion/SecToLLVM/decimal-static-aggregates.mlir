// RUN: sec-mlir-opt %s --sec-lower-decimals | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s --check-prefix=NATIVE
// layout.md § 19; static.md §§ 15-16; sec_mlir_dialect.md § 44(3).
// The decimal elements of a static array take the carrier and keep their exact
// {coefficient, scale} pairs until the global is built.
module attributes {sec.dialect_version = 16 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = [], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  "sec.static.global"() <{initial = "aggregate", is_mutable = true, sym_name = "rows", type = !sec.array<!sec.decimal, "2">}> {sec.static_initializer = [{decimal = {coefficient = "120", scale = 2 : i32}}, {decimal = {coefficient = "-9223372036854775808", scale = 0 : i32}}], sec.static_id = 1 : i32} : () -> ()
  func.func @replace(%v: !sec.array<!sec.decimal, "2">) -> !sec.array<!sec.decimal, "2"> {
    %old = "sec.static.load"() <{global = @rows}> : () -> !sec.array<!sec.decimal, "2">
    "sec.static.store"(%v) <{global = @rows}> : (!sec.array<!sec.decimal, "2">) -> ()
    return %old : !sec.array<!sec.decimal, "2">
  }
}
// CHECK: sec.static.global
// CHECK-SAME: {decimal = {coefficient = "120", scale = 2 : i32}}
// CHECK: sec.static.load
// CHECK-SAME: !sec.array<!llvm.struct<(i64, i32)>, "2">
// CHECK: sec.static.store
// CHECK-SAME: !sec.array<!llvm.struct<(i64, i32)>, "2">
// CHECK-NOT: !sec.decimal
// NATIVE: llvm.mlir.global internal @rows() {{.*}}!llvm.array<2 x struct<(i64, i32)>>
// NATIVE-DAG: llvm.mlir.constant(120 : i64)
// NATIVE-DAG: llvm.mlir.constant(-9223372036854775808 : i64)
// NATIVE: llvm.return
