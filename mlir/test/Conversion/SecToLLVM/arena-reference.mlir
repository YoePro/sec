// RUN: sec-mlir-opt %s --sec-lower-strings | FileCheck %s
// Rules: rules/memory/reference_model.md § 13; rules/memory/arena.md §§ 4.2,
// 51, 68, 132; rules/mlir/packages/sec-mlir-dialect_package19.md § 106.
// P26-07 slice: a proven `ref mut Arena` / `ref Arena` is the address of the
// referent Arena slot. A borrow of a local slot and the dereference of the
// parameter pass that address on unchanged; Reset and HasResetHeadroom of
// the caller-supplied domain call the helpers on it, and the discharged
// sec.reference facts leave the converted parameter.

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "refs", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.destruction_plans = [{id = "destroy::struct:Arena", type = !sec.arena, kind = "compiler-known-resource", resource = "Arena"}], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @clear(
  // CHECK-SAME: %[[REF:[^:]*]]: !llvm.ptr)
  // CHECK-NOT: sec.reference
  // CHECK: llvm.call @__sec_arena_has_reset_headroom(%[[REF]])
  // CHECK: llvm.call @__sec_arena_owned_reset(%[[REF]], %{{.*}})
  // CHECK-NOT: sec.
  // CHECK: return
  func.func @clear(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> i1 {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %room = "sec.arena.has_reset_headroom"(%p) <{state_before = 1 : i32, state_after = 1 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", headroom_query = "runtime-predicate", epoch_width = 64 : i32, headroom_proof = "has-reset-headroom@a.sec:4:14", domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> i1
    %q = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.arena.reset"(%q) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return %room : i1
  }

  // CHECK-LABEL: func.func @caller(
  // CHECK: %[[SLOT:.*]] = llvm.alloca %{{.*}} x !llvm.struct<(ptr, i64, i64, ptr)>
  // CHECK: call @clear(%[[SLOT]]) : (!llvm.ptr) -> i1
  // CHECK-NOT: sec.ref
  func.func @caller() -> i1 {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 1 : i32, backing_kind = "none", growth_kind = "fixed", provider_plan = "absent", capacity_plan = "empty-default", domain = 2 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "arena", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.arena>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.own.initialize_place"(%p, %a) : (!sec.place<!sec.arena, "rw">, !sec.arena) -> ()
    %b = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %r = "sec.ref.borrow_mut"(%b) <{borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "proven", validity_proof = "lexical-borrow", address_stability = "Stable", provenance = "local"}> {sec.origin_storages = [1 : i32]} : (!sec.place<!sec.arena, "rw">) -> !sec.ref_mut<!sec.arena>
    %room = func.call @clear(%r) : (!sec.ref_mut<!sec.arena>) -> i1
    "sec.own.destroy_place"(%p) <{destruction_plan = "destroy::struct:Arena", cause = "function-exit"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return %room : i1
  }

  // A declaration has no entry block; its converted parameter loses the
  // discharged facts too.
  // CHECK-LABEL: func.func private @declared(!llvm.ptr)
  // CHECK-NOT: sec.reference
  func.func private @declared(!sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 3 : i32, lifetime_id = 3 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> i1 attributes {sec.extern = false}
}
