// RUN: sec-mlir-opt %s --sec-verify-physical-references --sec-verify-physical-descriptors --sec-verify-reference-discharges -split-input-file -o /dev/null
// Rules: rules/memory/layout.md §§ 20(6), 21(6)-(7), 22(6): the epoch keeps its
// 64 bits on a 32-bit target.

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "proven", size = 8 : i64, stride = 8 : i64, type = !sec.ref<!sec.int>}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "dynamic-epoch", size = 24 : i64, stride = 24 : i64, type = !sec.ref<!sec.int>}, L3 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "proven", size = 16 : i64, stride = 16 : i64, type = !sec.slice<!sec.int>}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !sec.string}, L5 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !sec.dynamic_array<!sec.int>}}} {
  func.func @f(%r: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {admission = "trivial", align = 4 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "proven", size = 4 : i64, stride = 4 : i64, type = !sec.ref<!sec.int>}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "dynamic-epoch", size = 16 : i64, stride = 16 : i64, type = !sec.ref<!sec.int>}, L3 = {admission = "trivial", align = 4 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "proven", size = 8 : i64, stride = 8 : i64, type = !sec.slice<!sec.int>}}} {
  func.func @f(%r: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}}) {
    return
  }
}
