// RUN: sec-mlir-opt %s --split-input-file --sec-verify-resolved-layouts --verify-diagnostics
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v20.md §§ 1-2, 10-12;
// rules/mlir/packages/sec-mlir-dialect_package24.md §§ 40-42: wrong
// arithmetic, unresolved or foreign layouts, dangling or foreign-plan
// references, forged plan fingerprints, guessed facts and pre-20 tables.

// Stride is not AlignUp(size, align).
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
// expected-error @+1 {{has stride 24, not AlignUp(size 16, align 8)}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 24 : i64, type = !pair}}} {
  func.func @pair(%f: i1, %n: !sec.int) -> !pair {
    %p = "sec.struct.construct"(%f, %n) <{field_actions = ["copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit"]}> {sec.layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">} : (i1, !sec.int) -> !pair
    return %p : !pair
  }
}

// -----

// Field offsets leave declaration order.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
// expected-error @+1 {{field offset 0 out of declaration order}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {align = 8 : i64, completeness = "complete", field_offsets = [8 : i64, 0 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}}} {
  func.func @pair(%f: i1, %n: !sec.int) -> !pair {
    %p = "sec.struct.construct"(%f, %n) <{field_actions = ["copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit"]}> {sec.layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">} : (i1, !sec.int) -> !pair
    return %p : !pair
  }
}

// -----

// An array size that is not count x stride.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
// expected-error @+1 {{not element_count x element_stride}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L2 = {align = 8 : i64, completeness = "complete", element_count = 3 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !sec.array<!sec.int, "4">}}} {
}

// -----

// A reference to an unresolved layout.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L3 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @pair(%f: i1, %n: !sec.int) -> !pair {
    // expected-error @+1 {{materializes layout L3, which is not complete}}
    %p = "sec.struct.construct"(%f, %n) <{field_actions = ["copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit"]}> {sec.layout = #sec.layout<id = 3, plan = "Pe45b022999ae1252">} : (i1, !sec.int) -> !pair
    return %p : !pair
  }
}

// -----

// A layout of another type.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !sec.array<!sec.int, "4">}}} {
  func.func @pair(%f: i1, %n: !sec.int) -> !pair {
    // expected-error @+1 {{not of its result type}}
    %p = "sec.struct.construct"(%f, %n) <{field_actions = ["copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit"]}> {sec.layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">} : (i1, !sec.int) -> !pair
    return %p : !pair
  }
}

// -----

// A dangling reference.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}}} {
  func.func @pair(%f: i1, %n: !sec.int) -> !pair {
    // expected-error @+1 {{names L9, which is not in sec.layouts}}
    %p = "sec.struct.construct"(%f, %n) <{field_actions = ["copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit"]}> {sec.layout = #sec.layout<id = 9, plan = "Pe45b022999ae1252">} : (i1, !sec.int) -> !pair
    return %p : !pair
  }
}

// -----

// A reference to another plan.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}}} {
  func.func @pair(%f: i1, %n: !sec.int) -> !pair {
    // expected-error @+1 {{names another plan}}
    %p = "sec.struct.construct"(%f, %n) <{field_actions = ["copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit"]}> {sec.layout = #sec.layout<id = 1, plan = "P0000000000000000">} : (i1, !sec.int) -> !pair
    return %p : !pair
  }
}

// -----

// A forged plan fingerprint.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
// expected-error @+1 {{not the fingerprint of sec.layout_plan}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "P0000000000000000", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}}} {
}

// -----

// An unresolved record with a guessed size.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
// expected-error @+1 {{must not carry guessed layout facts}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L3 = {completeness = "unsupported", kind = "descriptor", size = 16 : i64, missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
}

// -----

// Layout tables exist only from schema 20.
!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
// expected-error @+1 {{requires a schema-20 module}}
module attributes {sec.dialect_version = 19 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}}} {
}

// -----

// MD-019 explicit placement belongs to complete struct records only.
// expected-error @+1 {{placement must be "explicit" or "overlap" on a complete struct record with field_offsets}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "scalar", placement = "explicit", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.int}}} {
}

// -----

// P24-41: fields with recorded sizes never overlap.
!H = !sec.struct<identity = "main::Header", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "tag", type = ui8, tags = []>, #sec.struct_field<ordinal = 1, name = "size", type = ui32, tags = []>]>
// expected-error @+1 {{has field 0 overlapping the next field or its extent (ends at 4, limit 1)}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 4 : i64, completeness = "complete", field_offsets = [0 : i64, 1 : i64], field_sizes = [4 : i64, 1 : i64], kind = "struct", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !H}}} {
}

// -----

// field_sizes matches field_offsets.
!H = !sec.struct<identity = "main::Header", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "tag", type = ui8, tags = []>, #sec.struct_field<ordinal = 1, name = "size", type = ui32, tags = []>]>
// expected-error @+1 {{field_sizes must be an i64 array matching field_offsets}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 4 : i64, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [1 : i64], kind = "struct", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !H}}} {
}

// -----

// P24-42 malformed descriptor policy: a policy on a non-descriptor.
// expected-error @+1 {{has a reference policy or address domain but is not a descriptor}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "scalar", proof = "resolved", reference_policy = "proven", size = 8 : i64, stride = 8 : i64, type = !sec.int}}} {
}

// -----

// An unknown reference policy.
// expected-error @+1 {{has unknown reference_policy "fat-pointer"}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "fat-pointer", size = 8 : i64, stride = 8 : i64, type = !sec.ref<!sec.int>}}} {
}

// -----

// A complete reference descriptor names its selected policy.
// expected-error @+1 {{is a complete reference descriptor without its selected reference_policy}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.ref<!sec.int>}}} {
}

// -----

// A dynamic-epoch slice has no selected placement (MD-167).
// expected-error @+1 {{is a complete dynamic-epoch slice, whose placement is undecided (MD-167)}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "dynamic-epoch", size = 24 : i64, stride = 24 : i64, type = !sec.slice<!sec.int>}}} {
}

// -----

// An address domain belongs to a RawPtr descriptor without a policy.
// expected-error @+1 {{address_domain must be a non-empty domain of a RawPtr descriptor}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {address_domain = "", admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.int}}} {
}

// -----

// P24-42/57 unaligned safe reference: uint32 at offset 1 of a packed
// struct cannot back a ref (struct.md § 15A(7)).
!H = !sec.struct<identity = "main::Header", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "tag", type = ui8, tags = []>, #sec.struct_field<ordinal = 1, name = "size", type = ui32, tags = []>]>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 1 : i64, completeness = "complete", field_offsets = [0 : i64, 1 : i64], field_sizes = [1 : i64, 4 : i64], kind = "struct", placement = "explicit", proof = "resolved", size = 5 : i64, stride = 5 : i64, type = !H}, L2 = {admission = "trivial", align = 4 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = ui32}}} {
  func.func @unaligned(%s: !sec.storage<!H>) {
    %root = "sec.place.storage"(%s) <{address_space = "ordinary", place_root_id = 1 : i32, storage_identity = 1 : i32}> : (!sec.storage<!H>) -> !sec.place<!H, "rw">
    %size = "sec.place.field"(%root) <{field = 1 : i32}> : (!sec.place<!H, "rw">) -> !sec.place<ui32, "rw">
    // expected-error @+1 {{borrows a safe reference to a Place aligned only to 1, below the resolved alignment 4 of 'ui32'}}
    %r = "sec.ref.borrow_shared"(%size) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, address_stability = "Stable", provenance = "local", validity_policy = "proven", validity_proof = "lexical-borrow"}> : (!sec.place<ui32, "rw">) -> !sec.ref<ui32>
    return
  }
}

// -----

// P24-41/57 address space: a safe reference into mmio has no selected
// representation (layout.md § 23(5)).
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L2 = {admission = "trivial", align = 4 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = ui32}}} {
  func.func @mmio(%s: !sec.storage<ui32>) {
    %root = "sec.place.storage"(%s) <{address_space = "mmio", place_root_id = 1 : i32, storage_identity = 1 : i32}> : (!sec.storage<ui32>) -> !sec.place<ui32, "rw">
    // expected-error @+1 {{borrows a safe reference to a Place in address space "mmio"}}
    %r = "sec.ref.borrow_mut"(%root) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, address_stability = "Stable", provenance = "local", validity_policy = "proven", validity_proof = "lexical-borrow"}> : (!sec.place<ui32, "rw">) -> !sec.ref_mut<ui32>
    return
  }
}

// -----

// The same holds for a slice: it addresses its elements from the source Place
// (package26 §§ 15-16, 30).
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 4 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 4 : i64, kind = "array", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !sec.array<ui32, "4">}, L2 = {admission = "trivial", align = 4 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = ui32}}} {
  func.func @mmio_slice(%s: !sec.storage<!sec.array<ui32, "4">>, %from: !sec.uint, %count: !sec.uint) {
    %root = "sec.place.storage"(%s) <{address_space = "mmio", place_root_id = 1 : i32, storage_identity = 1 : i32}> : (!sec.storage<!sec.array<ui32, "4">>) -> !sec.place<!sec.array<ui32, "4">, "rw">
    // expected-error @+1 {{borrows a safe reference to a Place in address space "mmio"}}
    %r = "sec.slice.borrow_shared"(%root, %from, %count) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, address_stability = "Stable", provenance = "local", validity_policy = "proven", validity_proof = "lexical-borrow"}> {sec.origin_storages = [1 : i32], sec.slice_static_start = "0", sec.slice_static_end_exclusive = "4"} : (!sec.place<!sec.array<ui32, "4">, "rw">, !sec.uint, !sec.uint) -> !sec.slice<ui32>
    return
  }
}

// -----

// P24-42/57 premature ABI: no call-ABI metadata before final lowering.
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L2 = {admission = "trivial", align = 4 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = ui32}}} {
  // expected-error @+1 {{argument 0 carries call-ABI metadata 'llvm.byval' before final lowering}}
  func.func @abi(%x: ui32 {llvm.byval = ui32}) {
    return
  }
}

// -----

// P26-07 slice: only a proven reference is realized as its bare address; a
// dynamic-epoch policy on an LLVM-dialect type is still refused.
// expected-error @+1 {{names a reference policy for a type that is not a reference or slice}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "proof", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "dynamic-epoch", size = 8 : i64, stride = 8 : i64, type = !llvm.ptr}}} {
}
