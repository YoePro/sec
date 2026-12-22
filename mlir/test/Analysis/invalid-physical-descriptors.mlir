// RUN: sec-mlir-opt %s --sec-verify-physical-descriptors -split-input-file -verify-diagnostics -o /dev/null
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md § 44;
// rules/memory/layout.md §§ 20(6), 21(6)-(8), 22(6): a descriptor has exactly
// its selected words at the pointer width, and an empty view has no element.

// expected-error @+1 {{has size 16, but its descriptor is exactly 1 words of 8 bytes}}
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "proven", size = 16 : i64, stride = 16 : i64, type = !sec.ref<!sec.int>}}} {
}

// -----

// expected-error @+1 {{has size 24, but its descriptor is exactly 2 words of 8 bytes}}
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "proven", size = 24 : i64, stride = 24 : i64, type = !sec.slice<!sec.int>}}} {
}

// -----

// expected-error @+1 {{has size 8, but its descriptor is exactly 2 words of 8 bytes}}
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.string}}} {
}

// -----

// expected-error @+1 {{has size 16, but its descriptor is exactly 4 words of 8 bytes}}
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !sec.dynamic_array<!sec.int>}}} {
}

// -----

// expected-error @+1 {{does not hold exactly an address, a domain and an epoch}}
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "dynamic-epoch", size = 16 : i64, stride = 16 : i64, type = !sec.ref<!sec.int>}}} {
}

// -----

// expected-error @+1 {{has size 16, but its descriptor is exactly 2 words of 4 bytes}}
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {admission = "trivial", align = 4 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "proven", size = 16 : i64, stride = 16 : i64, type = !sec.slice<!sec.int>}}} {
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%v: !sec.slice<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %z: !sec.uint) {
    %e = "sec.slice.copy_shared"(%v) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, address_stability = "Stable", provenance = "parameter", validity_policy = "proven", validity_proof = "caller-owned-borrow"}> {sec.slice_static_start = "1", sec.slice_static_end_exclusive = "1"} : (!sec.slice<!sec.int>) -> !sec.slice<!sec.int>
    // expected-error @+1 {{proves an element inside a view whose recorded range is empty}}
    %p = "sec.slice.element_place"(%e, %z) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, address_stability = "Stable", provenance = "parameter", validity_policy = "proven", validity_proof = "caller-owned-borrow", index_signed = false, bounds_kind = "proven-safe", bounds_proof = "analysis"}> : (!sec.slice<!sec.int>, !sec.uint) -> !sec.place<!sec.int, "ro">
    return
  }
}
