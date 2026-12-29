// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics

// A C union is a struct whose layout record overlaps its members
// (sec_mlir_dialect_v25.md § 11).
!u = !sec.struct<identity = "main::V", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "b", type = f64, tags = []>]>
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @wrong(%value: si32) -> !u {
    // expected-error @+1 {{member type must exactly match the selected member of the union}}
    %0 = "sec.foreign_union.construct"(%value) <{field = 1 : i32}> : (si32) -> !u
    return %0 : !u
  }
}

// -----

!u = !sec.struct<identity = "main::V", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "b", type = f64, tags = []>]>
// expected-error @+1 {{record L1 places an overlapping member at a nonzero offset}}
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], field_sizes = [4 : i64, 8 : i64], kind = "struct", placement = "overlap", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !u}}} {
}

// -----

!u = !sec.struct<identity = "main::V", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si32, tags = []>, #sec.struct_field<ordinal = 1, name = "b", type = f64, tags = []>]>
// expected-error @+1 {{C unions require schema 25, module declares schema 24}}
module attributes {sec.dialect_version = 24 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 0 : i64], field_sizes = [4 : i64, 8 : i64], kind = "struct", placement = "overlap", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !u}}} {
}
