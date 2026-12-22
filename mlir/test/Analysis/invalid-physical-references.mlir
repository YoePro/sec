// RUN: sec-mlir-opt %s --sec-verify-physical-references -split-input-file -verify-diagnostics -o /dev/null
// Rules: rules/mlir/packages/sec-mlir-dialect_package26.md §§ 42-43: a safe
// reference comes from a borrow or sec.ref.from_raw, promises no more than its
// proof and has a recorded representation of the policy it was proven under.

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.int>) {
    // expected-error @+1 {{fabricates a safe reference by conversion}}
    %r = builtin.unrealized_conversion_cast %p : !sec.raw_ptr<!sec.int> to !sec.ref<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.place<!sec.int, "rw">) {
    // expected-error @+1 {{attaches 'llvm.noalias' to a reference}}
    %r = "sec.ref.borrow_mut"(%p) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, address_stability = "Stable", provenance = "local", validity_policy = "proven", validity_proof = "lexical-borrow"}> {llvm.noalias} : (!sec.place<!sec.int, "rw">) -> !sec.ref_mut<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.place<!sec.int, "rw">) {
    // expected-error @+1 {{claims the raw-pointer proof of sec.ref.from_raw}}
    %r = "sec.ref.borrow_shared"(%p) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, address_stability = "Stable", provenance = "local", validity_policy = "proven", validity_proof = "unsafe-caller-contract"}> : (!sec.place<!sec.int, "rw">) -> !sec.ref<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "proven", size = 8 : i64, stride = 8 : i64, type = !sec.ref<!sec.int>}}} {
  func.func @f(%p: !sec.place<!sec.int, "rw">) {
    // expected-error @+1 {{is dynamic-epoch, but the module records no dynamic-epoch representation}}
    %r = "sec.ref.borrow_shared"(%p) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, address_stability = "Stable", provenance = "arena", validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32}> : (!sec.place<!sec.int, "rw">) -> !sec.ref<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "dynamic-epoch", size = 24 : i64, stride = 24 : i64, type = !sec.ref<!sec.int>}}} {
  // expected-error @+1 {{is proven, but the module records no proven representation}}
  func.func @f(%r: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    return
  }
}

// -----

// The operation names the representation its own facts select (§§ 7, 43).
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "proven", size = 8 : i64, stride = 8 : i64, type = !sec.ref<!sec.int>}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "dynamic-epoch", size = 24 : i64, stride = 24 : i64, type = !sec.ref<!sec.int>}, L3 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "proven", size = 16 : i64, stride = 16 : i64, type = !sec.slice<!sec.int>}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !sec.string}, L5 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !sec.dynamic_array<!sec.int>}}} {
  func.func @f(%p: !sec.place<!sec.int, "rw">) {
    // expected-error @+1 {{names layout L2, the dynamic-epoch representation, but its facts select proven}}
    %r = "sec.ref.borrow_shared"(%p) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, address_stability = "Stable", provenance = "local", validity_policy = "proven", validity_proof = "lexical-borrow"}> {sec.layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">} : (!sec.place<!sec.int, "rw">) -> !sec.ref<!sec.int>
    return
  }
}
