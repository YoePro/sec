// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v20.md §§ 4-9;
// rules/mlir/packages/sec-mlir-dialect_package24.md §§ 34-38, 42, 50:
// recorded facts are not recomputed or guessed; N=0 projection, missing
// proofs, skipped validation, read-only stores and erased obligations fail.

// A size query with another value than recorded.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t() {
    // expected-error @+1 {{value 24 is not the recorded size 16}}
    %s = "sec.layout.size_of"() <{layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">, value = 24 : i64}> : () -> !sec.uint
    return
  }
}

// -----

// A query of an unresolved layout.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t() {
    // expected-error @+1 {{needs a complete layout, L5 is not}}
    %s = "sec.layout.size_of"() <{layout = #sec.layout<id = 5, plan = "Pe45b022999ae1252">, value = 8 : i64}> : () -> !sec.uint
    return
  }
}

// -----

// A wrong field offset (not derived from the ordinal).
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t(%p: !sec.place<!pair, "rw">) {
    // expected-error @+1 {{offset 4 is not the recorded offset 8 of field 1}}
    %n = "sec.repr.project_field"(%p) <{field = 1 : i32, layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">, offset = 4 : i64}> : (!sec.place<!pair, "rw">) -> !sec.place<!sec.int, "rw">
    return
  }
}

// -----

// A projection under the layout of another type.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t(%p: !sec.place<!pair, "rw">) {
    // expected-error @+1 {{names a layout of}}
    %n = "sec.repr.project_field"(%p) <{field = 1 : i32, layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">, offset = 8 : i64}> : (!sec.place<!pair, "rw">) -> !sec.place<!sec.int, "rw">
    return
  }
}

// -----

// An element of a zero-length array.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t(%a: !sec.place<!empty, "ro">, %i: !sec.uint) {
    // expected-error @+1 {{a zero-length array has no element to project}}
    %e = "sec.repr.project_element"(%a, %i) <{bounds_kind = "runtime-check", bounds_proof = "guarded", layout = #sec.layout<id = 4, plan = "Pe45b022999ae1252">, stride = 8 : i64}> : (!sec.place<!empty, "ro">, !sec.uint) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

// A wrong element stride.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t(%a: !sec.place<!arr, "ro">, %i: !sec.uint) {
    // expected-error @+1 {{stride 4 is not the recorded element stride 8}}
    %e = "sec.repr.project_element"(%a, %i) <{bounds_kind = "runtime-check", bounds_proof = "guarded", layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">, stride = 4 : i64}> : (!sec.place<!arr, "ro">, !sec.uint) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

// A variant payload at another tag.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t(%r: !sec.place<!res, "ro">) {
    // expected-error @+1 {{tag and offset of variant 0 are not the recorded ones}}
    %x = "sec.repr.project_variant"(%r) <{active_proof = "guarded", layout = #sec.layout<id = 3, plan = "Pe45b022999ae1252">, offset = 8 : i64, tag = 1 : i64, variant = 0 : i32}> : (!sec.place<!res, "ro">) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

// A variant payload without an active-variant proof.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t(%r: !sec.place<!res, "ro">) {
    // expected-error @+1 {{active_proof must be guarded or proven}}
    %x = "sec.repr.project_variant"(%r) <{active_proof = "assumed", layout = #sec.layout<id = 3, plan = "Pe45b022999ae1252">, offset = 8 : i64, tag = 0 : i64, variant = 0 : i32}> : (!sec.place<!res, "ro">) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

// A load that skips the recorded validation.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t(%p: !sec.place<!pair, "rw">) {
    // expected-error @+1 {{is not the recorded load admission}}
    %w = "sec.repr.load_validated"(%p) <{admission = "trivial", layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">}> : (!sec.place<!pair, "rw">) -> !pair
    return
  }
}

// -----

// A store through a read-only Place.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t(%p: !sec.place<!pair, "ro">, %v: !pair) {
    // expected-error @+1 {{stores only through a read/write Place}}
    "sec.repr.store_validated"(%p, %v) <{layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">}> : (!sec.place<!pair, "ro">, !pair) -> ()
    return
  }
}

// -----

// A validity test of a trivially valid layout.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t(%v: !arr) {
    // expected-error @+1 {{has no validity test}}
    %ok = "sec.repr.check_validity"(%v) <{layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">}> : (!arr) -> i1
    return
  }
}

// -----

// An erased obligation without proof.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t() {
    // expected-error @+1 {{a static discharge names its proof}}
    "sec.repr.discharge"() <{obligation = "bounds", outcome = "statically-discharged"}> : () -> ()
    return
  }
}

// -----

// A transfer without its lower contract.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @t() {
    // expected-error @+1 {{names its lower operation and contract}}
    "sec.repr.discharge"() <{lower_op = "sec.own.destroy", obligation = "cleanup", outcome = "transferred-to-lower-level"}> : () -> ()
    return
  }
}

// -----

// Representation operations exist only from schema 20.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 19 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @t() {
    // expected-error @+1 {{requires a schema-20 module}}
    "sec.repr.discharge"() <{obligation = "bounds", outcome = "statically-discharged", proof = "constant"}> : () -> ()
    return
  }
}
