// RUN: sec-mlir-opt %s --sec-verify-resolved-layouts | FileCheck %s
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md §§ 19, 37, 43, 49;
// rules/declarations/struct.md § 15A(7): non-overlapping fields with recorded
// sizes, selected reference policies, and safe references borrowed from
// ordinary Places whose proven alignment meets the referent's (a field at a
// naturally aligned offset, an element at an aligned stride, a byte in a
// packed struct) are accepted.
// CHECK-LABEL: func.func @aligned
// CHECK: sec.ref.borrow_shared
// CHECK: sec.ref.borrow_mut
// CHECK: sec.ref.borrow_shared

!P = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "tag", type = ui8, tags = []>, #sec.struct_field<ordinal = 1, name = "size", type = ui32, tags = []>]>
!H = !sec.struct<identity = "main::Header", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "tag", type = ui8, tags = []>, #sec.struct_field<ordinal = 1, name = "size", type = ui32, tags = []>]>
!A = !sec.array<ui32, "4">
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 4 : i64, completeness = "complete", field_offsets = [0 : i64, 4 : i64], field_sizes = [1 : i64, 4 : i64], kind = "struct", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !P}, L2 = {admission = "trivial", align = 1 : i64, completeness = "complete", field_offsets = [0 : i64, 1 : i64], field_sizes = [1 : i64, 4 : i64], kind = "struct", placement = "explicit", proof = "resolved", size = 5 : i64, stride = 5 : i64, type = !H}, L3 = {admission = "trivial", align = 4 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 4 : i64, kind = "array", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !A}, L4 = {admission = "trivial", align = 4 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = ui32}, L5 = {admission = "trivial", align = 1 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 1 : i64, stride = 1 : i64, type = ui8}, L6 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "proven", size = 8 : i64, stride = 8 : i64, type = !sec.ref<ui32>}}} {
  func.func @aligned(%p: !sec.storage<!P>, %h: !sec.storage<!H>, %a: !sec.storage<!A>, %i: !sec.uint) {
    %proot = "sec.place.storage"(%p) <{address_space = "ordinary", place_root_id = 1 : i32, storage_identity = 1 : i32}> : (!sec.storage<!P>) -> !sec.place<!P, "rw">
    %size = "sec.place.field"(%proot) <{field = 1 : i32}> : (!sec.place<!P, "rw">) -> !sec.place<ui32, "rw">
    %r1 = "sec.ref.borrow_shared"(%size) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, address_stability = "Stable", provenance = "local", validity_policy = "proven", validity_proof = "lexical-borrow"}> : (!sec.place<ui32, "rw">) -> !sec.ref<ui32>
    %aroot = "sec.place.storage"(%a) <{address_space = "ordinary", place_root_id = 2 : i32, storage_identity = 2 : i32}> : (!sec.storage<!A>) -> !sec.place<!A, "rw">
    %element = "sec.place.array_element"(%aroot, %i) <{bounds_kind = "runtime-check", bounds_proof = "guarded"}> : (!sec.place<!A, "rw">, !sec.uint) -> !sec.place<ui32, "rw">
    %r2 = "sec.ref.borrow_mut"(%element) <{borrow_id = 2 : i32, lifetime_id = 2 : i32, address_stability = "Stable", provenance = "local", validity_policy = "proven", validity_proof = "lexical-borrow"}> : (!sec.place<ui32, "rw">) -> !sec.ref_mut<ui32>
    %hroot = "sec.place.storage"(%h) <{address_space = "ordinary", place_root_id = 3 : i32, storage_identity = 3 : i32}> : (!sec.storage<!H>) -> !sec.place<!H, "rw">
    %tag = "sec.place.field"(%hroot) <{field = 0 : i32}> : (!sec.place<!H, "rw">) -> !sec.place<ui8, "rw">
    %r3 = "sec.ref.borrow_shared"(%tag) <{borrow_id = 3 : i32, lifetime_id = 3 : i32, address_stability = "Stable", provenance = "local", validity_policy = "proven", validity_proof = "lexical-borrow"}> : (!sec.place<ui8, "rw">) -> !sec.ref<ui8>
    return
  }
}
