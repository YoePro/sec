// RUN: sec-mlir-opt %s --sec-lower-strings | FileCheck %s
// Rules: rules/memory/arena.md §§ 46, 131(3), 131(7), 132(5); rules/memory/layout.md
// § 21(8) (MD-168); rules/platform/target_profiles.md § 41A(10).
// Without the interim hosted provider no Arena can own system-heap backing:
// a default Arena's Reset, headroom and implicit destruction, and the
// Release of a received Arena whose provider is absent, lower without any
// helper, so a freestanding module references neither malloc nor free.

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "unhosted", sec.source_files = [], sec.target_os = "none", sec.target_arch = "amd64", sec.target_triple = "x86_64-unknown-none", sec.target_abi = "none", sec.target_profile = "freestanding", sec.target_endianness = "little", sec.destruction_plans = [{id = "destroy::struct:Arena", type = !sec.arena, kind = "compiler-known-resource", resource = "Arena"}], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @scratch(
  // CHECK: llvm.mlir.zero : !llvm.struct<(ptr, i64, i64, ptr)>
  // CHECK-NOT: llvm.call
  // CHECK: return
  func.func @scratch() -> i1 {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 1 : i32, backing_kind = "none", growth_kind = "fixed", provider_plan = "absent", capacity_plan = "empty-default", domain = 1 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "scratch", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.arena>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.own.initialize_place"(%p, %a) : (!sec.place<!sec.arena, "rw">, !sec.arena) -> ()
    %room = "sec.arena.has_reset_headroom"(%p) <{state_before = 1 : i32, state_after = 1 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "none", growth_kind = "fixed", provider_plan = "absent", headroom_query = "runtime-predicate", epoch_width = 64 : i32, headroom_proof = "has-reset-headroom@a.sec:4:14", domain = 1 : i32, transition = "none", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> i1
    "sec.arena.reset"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "none", growth_kind = "fixed", provider_plan = "absent", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    "sec.own.destroy_place"(%p) <{destruction_plan = "destroy::struct:Arena", cause = "function-exit"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return %room : i1
  }

  // CHECK-LABEL: func.func @received(
  // CHECK-NOT: llvm.call
  // CHECK: return
  func.func @received(%a: !sec.arena) {
    "sec.arena.release"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, backing_kind = "received", growth_kind = "received", provider_plan = "absent", dependency_proof = "sema-dependency-check", domain = 2 : i32, transition = "end-domain", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    return
  }
}

// CHECK-NOT: @malloc
// CHECK-NOT: @free
