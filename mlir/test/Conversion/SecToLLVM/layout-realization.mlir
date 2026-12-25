// RUN: sec-mlir-opt %s --split-input-file --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md §§ 35(4), 36-38, 47-48;
// rules/mlir/lowering-versions/sec_mlir_lowering_v20.md §§ 4-7, 14: on each
// target the native aggregate realizes the resolved sec.layouts records
// exactly (offsets, stride, element stride, variant payload offset) after
// scalar resolution has rewritten their types.

!P = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "label", type = ui8, tags = []>]>
!A = !sec.array<!P, "2">
!R = !sec.result<!sec.int, i1>

// 64-bit: int is i64, Point = {i64 @0, i8 @8}, size 16 / align 8.
// CHECK-LABEL: llvm.func hidden @make64
// CHECK-SAME: -> !llvm.array<2 x struct<(i64, i8)>>
// CHECK-LABEL: llvm.func hidden @wrap64
// CHECK: !llvm.struct<(i8, array<1 x i64>)>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !P}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 2 : i64, element_stride = 16 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !A}, L3 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.int}, L4 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !R, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}}} {
  func.func @make64(%p: !P, %q: !P) -> !A {
    %a = "sec.array.construct"(%p, %q) <{segment_actions = ["construct-direct", "construct-direct"], segment_kinds = ["element", "element"], segment_lengths = ["1", "1"]}> : (!P, !P) -> !A
    return %a : !A
  }
  func.func @wrap64(%x: !sec.int) -> !R {
    %r = "sec.result.ok"(%x) : (!sec.int) -> !R
    return %r : !R
  }
}

// -----

// 32-bit: int is i32, Point = {i32 @0, i8 @4}, size 8 / align 4.
// CHECK-LABEL: llvm.func hidden @make32
// CHECK-SAME: -> !llvm.array<2 x struct<(i32, i8)>>
!P = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "label", type = ui8, tags = []>]>
!A = !sec.array<!P, "2">
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "armv7", sec.target_triple = "armv7-unknown-linux-gnueabihf", sec.target_abi = "gnueabihf", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p:32:32-Fi8-i64:64-v128:64:128-a:0:32-n32-S64", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>, sec.layouts = {L1 = {admission = "trivial", align = 4 : i64, completeness = "complete", field_offsets = [0 : i64, 4 : i64], kind = "struct", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !P}, L2 = {admission = "trivial", align = 4 : i64, completeness = "complete", element_count = 2 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !A}}} {
  func.func @make32(%p: !P, %q: !P) -> !A {
    %a = "sec.array.construct"(%p, %q) <{segment_actions = ["construct-direct", "construct-direct"], segment_kinds = ["element", "element"], segment_lengths = ["1", "1"]}> : (!P, !P) -> !A
    return %a : !A
  }
}
