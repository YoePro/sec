// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/platform/ffi.md § 18; sec_mlir_dialect_v25.md § 11: a C union
// is one padding-free storage area. It is built from zero bytes with one
// member written over them, and a member is read through a stack copy.
// CHECK-NOT: "sec.
// CHECK-LABEL: llvm.func hidden @reread
// CHECK: %[[SLOT:.*]] = llvm.alloca %{{.*}} x !llvm.struct<(array<1 x i64>)> {alignment = 8 : i64}
// CHECK: %[[ZERO:.*]] = llvm.mlir.zero : !llvm.struct<(array<1 x i64>)>
// CHECK: llvm.store %[[ZERO]], %[[SLOT:.*]] :
// CHECK: llvm.store %arg0, %[[SLOT]] : f64
// CHECK: %[[VALUE:.*]] = llvm.load %[[SLOT]] : !llvm.ptr -> !llvm.struct<(array<1 x i64>)>
// CHECK: llvm.load %{{.*}} : !llvm.ptr -> i32
!u = !sec.struct<identity = "main::V", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "b", type = f64, tags = []>]>
module attributes {sec.dialect_version = 25 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 0 : i64], field_sizes = [4 : i64, 8 : i64], kind = "struct", placement = "overlap", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !u}}} {
  func.func @reread(%real: f64) -> si32 {
    %value = "sec.foreign_union.construct"(%real) <{field = 1 : i32}> : (f64) -> !u
    %whole = "sec.struct.extract"(%value) <{action = "copy-trivial", field = 0 : i32}> : (!u) -> si32
    return %whole : si32
  }
}
