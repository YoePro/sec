// RUN: not sec-mlir-opt %s -split-input-file --sec-verify-arenas -o /dev/null 2>&1 | FileCheck %s

// P19 section 158: use after terminal Release and reusing a domain after
// terminal Release, separately from Reset invalidation or duplicate live domains.

// CHECK: uses an Arena reference after Reset or Release invalidated its epoch
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @stale(%backing: !sec.slice_mut<ui8>, %p: !sec.place<!sec.arena, "rw">) {
    %a = "sec.arena.create_borrowed"(%backing) <{state_after = 1 : i32, epoch_after = 7 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, domain = 5 : i32, transition = "establish-domain", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.slice_mut<ui8>) -> !sec.arena
    %r, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 7 : i32, epoch_after = 7 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, layout_plan = "layout", default_plan = "default", capacity_plan = "capacity", failure_atomic, domain = 5 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 6 : i32, lifetime_id = 6 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 5 : i32, epoch_dependency = 7 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!sec.int>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^failed, ^success
  ^failed:
    return
  ^success:
    "sec.arena.release"(%a) <{state_before = 2 : i32, state_after = 3 : i32, epoch_before = 7 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, dependency_proof = "no-live-dependency", domain = 5 : i32, transition = "end-domain", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    "sec.ref.end_borrow"(%r) <{borrow_id = 6 : i32, lifetime_id = 6 : i32}> : (!sec.ref_mut<!sec.int>) -> ()
    return
  }
}


// -----
// CHECK: must establish a fresh Arena domain
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @case6(%b: !sec.slice_mut<ui8>, %c: !sec.slice_mut<ui8>) {
    %a = "sec.arena.create_borrowed"(%b) <{state_after = 1 : i32, epoch_after = 7 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, domain = 5 : i32, transition = "establish-domain", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.slice_mut<ui8>) -> !sec.arena
    "sec.arena.release"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 7 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, dependency_proof = "no-live-dependency", domain = 5 : i32, transition = "end-domain", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    %a2 = "sec.arena.create_borrowed"(%c) <{state_after = 1 : i32, epoch_after = 7 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, domain = 5 : i32, transition = "establish-domain", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.slice_mut<ui8>) -> !sec.arena
    return
  }
}

