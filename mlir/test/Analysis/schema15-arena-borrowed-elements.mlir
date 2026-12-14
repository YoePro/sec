// RUN: sec-mlir-opt %s --sec-verify-ownership --sec-verify-arenas -o /dev/null

// P19 sections 21-22 and copy_move.md section 4.1: borrowing an Arena does
// not own it; zero-length arrays require no element destruction. These are
// counterexamples to blanket recursive rejection of all Arena type mentions.

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @borrow0(%v: !sec.ref<!sec.arena>) {
    %c = "sec.own.copy"(%v) : (!sec.ref<!sec.arena>) -> !sec.ref<!sec.arena>
    return
  }
  func.func @borrow1(%v: !sec.slice<!sec.arena>) {
    %c = "sec.own.copy"(%v) : (!sec.slice<!sec.arena>) -> !sec.slice<!sec.arena>
    return
  }
  func.func @borrow2(%v: !sec.struct<identity = "main::Borrow", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.ref<!sec.arena>, tags = []>]>) {
    %c = "sec.own.copy"(%v) : (!sec.struct<identity = "main::Borrow", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.ref<!sec.arena>, tags = []>]>) -> !sec.struct<identity = "main::Borrow", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.ref<!sec.arena>, tags = []>]>
    return
  }
  func.func @empty_elements(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %c, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!sec.array<!sec.arena, "0">>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}
