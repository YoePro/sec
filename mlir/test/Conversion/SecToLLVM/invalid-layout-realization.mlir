// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics --sec-lower-to-llvm=entry=
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md §§ 35(4), 36-38, 46-48;
// rules/mlir/lowering-versions/sec_mlir_lowering_v20.md §§ 4-7, 14: a native
// representation that does not realize the resolved record is refused.

// A 64-bit record on a 32-bit target (target matrix).
!P = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "label", type = ui8, tags = []>]>
// expected-error @+1 {{native representation '!llvm.struct<(i32, i8)>' of layout "L1"}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "armv7", sec.target_triple = "armv7-unknown-linux-gnueabihf", sec.target_abi = "gnueabihf", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p:32:32-Fi8-i64:64-v128:64:128-a:0:32-n32-S64", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !P}}} {
  func.func @id(%p: !P) -> !P {
    return %p : !P
  }
}

// -----

// A field placed elsewhere than the record says.
!P = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "label", type = ui8, tags = []>]>
// expected-error @+1 {{places field 1 at 8, the resolved layout at 12}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 12 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !P}}} {
  func.func @id(%p: !P) -> !P {
    return %p : !P
  }
}

// -----

// An element stride the native array does not have.
!A = !sec.array<i32, "4">
// expected-error @+1 {{does not hold 4 elements at the resolved stride 8}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 4 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !A}}} {
  func.func @id(%a: !A) -> !A {
    return %a : !A
  }
}

// -----

// A variant tag that is not the variant index, and a payload offset.
!R = !sec.result<!sec.int, i1>
// expected-error @+1 {{tags variant 1 with its index, the resolved layout with 5}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !R, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 5 : i64}]}}} {
  func.func @id(%r: !R) -> !R {
    return %r : !R
  }
}

// -----

!R = !sec.result<!sec.int, i1>
// expected-error @+1 {{places the payload of variant 0 at 8, the resolved layout at 1}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !R, variants = [{index = 0 : i64, offset = 1 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}}} {
  func.func @id(%r: !R) -> !R {
    return %r : !R
  }
}

// -----

// Without the target data layout the representation cannot be checked.
!P = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "label", type = ui8, tags = []>]>
// expected-error @+1 {{sec.layouts requires sec.target_data_layout to check the native representation}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !P}}} {
  func.func @id(%p: !P) -> !P {
    return %p : !P
  }
}

// -----

// MD-019 (struct.md § 15A): explicit offsets whose fields overlap have no
// padded representation.
!H = !sec.struct<identity = "main::Header", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "tag", type = ui8, tags = []>, #sec.struct_field<ordinal = 1, name = "size", type = ui32, tags = []>]>
// expected-error @+1 {{explicit placement of layout "L1"}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 1 : i64, completeness = "complete", field_offsets = [0 : i64, 0 : i64], kind = "struct", placement = "explicit", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !H}}} {
  func.func @id(%h: !H) -> !H {
    return %h : !H
  }
}

// -----

// The same packed offsets without placement = "explicit" are a natural
// record the target does not realize, never a silent repacking.
!H = !sec.struct<identity = "main::Header", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "tag", type = ui8, tags = []>, #sec.struct_field<ordinal = 1, name = "size", type = ui32, tags = []>]>
// expected-error @+1 {{native representation '!llvm.struct<(i8, i32)>' of layout "L1"}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 1 : i64, completeness = "complete", field_offsets = [0 : i64, 1 : i64], kind = "struct", proof = "resolved", size = 5 : i64, stride = 5 : i64, type = !H}}} {
  func.func @id(%h: !H) -> !H {
    return %h : !H
  }
}
