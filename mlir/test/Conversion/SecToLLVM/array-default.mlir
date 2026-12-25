// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/types/default_values.md §§ 5.1-5.5; P14 § 25: array.default
// of plain numeric elements lowers to the zero representation default, and
// its template form copies the one element default into every element.

module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: llvm.func hidden @sec_fn_0
  // CHECK: llvm.mlir.zero : !llvm.array<24 x i8>
  // CHECK-NOT: sec.array.default
  func.func @sec_fn_0() -> !sec.array<ui8, "24"> attributes {sec.function_id = "main::Bytes()", sec.source_name = "Bytes", sec.extern = false, sec.unsafe = false, sec.parameter_names = []} {
    %0 = "sec.array.default"() : () -> !sec.array<ui8, "24">
    return %0 : !sec.array<ui8, "24">
  }
  // CHECK-LABEL: llvm.func hidden @sec_fn_1
  // CHECK: llvm.mlir.zero : !llvm.array<3 x i1>
  func.func @sec_fn_1() -> !sec.array<i1, "3"> attributes {sec.function_id = "main::Flags()", sec.source_name = "Flags", sec.extern = false, sec.unsafe = false, sec.parameter_names = []} {
    %0 = "sec.array.default"() : () -> !sec.array<i1, "3">
    return %0 : !sec.array<i1, "3">
  }
  // CHECK-LABEL: llvm.func hidden @sec_fn_2
  // CHECK: llvm.mlir.zero : !llvm.array<2 x array<2 x f64>>
  func.func @sec_fn_2() -> !sec.array<!sec.array<f64, "2">, "2"> attributes {sec.function_id = "main::Grid()", sec.source_name = "Grid", sec.extern = false, sec.unsafe = false, sec.parameter_names = []} {
    %0 = "sec.array.default"() : () -> !sec.array<!sec.array<f64, "2">, "2">
    return %0 : !sec.array<!sec.array<f64, "2">, "2">
  }
  // CHECK-LABEL: llvm.func hidden @sec_fn_3
  // CHECK: llvm.mlir.undef : !llvm.array<3 x i64>
  // CHECK-COUNT-3: llvm.insertvalue %arg0
  func.func @sec_fn_3(%seed: si64) -> !sec.array<si64, "3"> attributes {sec.function_id = "main::Seeded(int64)", sec.source_name = "Seeded", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["seed"]} {
    %0 = "sec.array.default"(%seed) : (si64) -> !sec.array<si64, "3">
    return %0 : !sec.array<si64, "3">
  }
}
