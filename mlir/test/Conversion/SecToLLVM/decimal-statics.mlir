// RUN: sec-mlir-opt %s --sec-lower-decimals | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s --check-prefix=NATIVE
// layout.md §19; static.md §§15-16; sec_mlir_dialect.md §44(3).
// Exact signed limits and scale extrema survive without normalization, including
// a named decimal128 and mutable load/store. LLVM globals use unpacked carriers.
module attributes {sec.dialect_version = 16 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = [], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  "sec.static.global"() <{initial = "decimal", is_mutable = false, sym_name = "small", type = !sec.decimal}> {sec.static_initializer = {decimal = {coefficient = "-9223372036854775808", scale = -2147483648 : i32}}, sec.static_id = 1 : i32} : () -> ()
  "sec.static.global"() <{initial = "decimal", is_mutable = true, sym_name = "wide", type = !sec.named<"main::Wide", !sec.decimal128>}> {sec.static_initializer = {decimal = {coefficient = "-170141183460469231731687303715884105728", scale = 2147483647 : i32}}, sec.static_id = 2 : i32} : () -> ()
  func.func @read() -> !sec.decimal {
    %v = "sec.static.load"() <{global = @small}> : () -> !sec.decimal
    return %v : !sec.decimal
  }
  func.func @write(%v: !sec.named<"main::Wide", !sec.decimal128>) {
    "sec.static.store"(%v) <{global = @wide}> : (!sec.named<"main::Wide", !sec.decimal128>) -> ()
    return
  }
}
// CHECK: llvm.mlir.global internal constant @small() {{.*}}!llvm.struct<(i64, i32)>
// CHECK: llvm.mlir.constant(-9223372036854775808 : i64)
// CHECK: llvm.mlir.constant(-2147483648 : i32)
// CHECK: llvm.return %{{.*}} : !llvm.struct<(i64, i32)>
// CHECK: llvm.mlir.global internal @wide() {{.*}}!llvm.struct<(i128, i32)>
// CHECK: llvm.mlir.constant(-170141183460469231731687303715884105728 : i128)
// CHECK: llvm.mlir.constant(2147483647 : i32)
// CHECK: llvm.load %{{.*}} : !llvm.ptr -> !llvm.struct<(i64, i32)>
// CHECK: llvm.store %{{.*}}, %{{.*}} : !llvm.struct<(i128, i32)>, !llvm.ptr
// CHECK-NOT: sec.static.
// NATIVE: llvm.mlir.global internal constant @small
// NATIVE: llvm.mlir.global internal @wide
// NATIVE: llvm.func hidden @read() -> !llvm.struct<(i64, i32)>
// NATIVE: llvm.func hidden @write(%{{.*}}: !llvm.struct<(i128, i32)>)
