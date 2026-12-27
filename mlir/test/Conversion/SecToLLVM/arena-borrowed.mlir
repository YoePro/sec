// RUN: sec-mlir-opt %s --sec-lower-strings | FileCheck %s
// RUN: sed -e 's/"hosted"/"freestanding"/' %s | sec-mlir-opt --sec-lower-strings --sec-drop-unused-helpers | FileCheck %s --check-prefix=FREE
// Rules: rules/memory/arena.md §§ 10, 35, 38-40; rules/memory/layout.md § 21(8).
// An Arena over a caller's buffer (Arena.FromBuffer) is the same value {base,
// cursor, capacity, allocator}. Its epoch record lies in the buffer, aligned
// and directly below base; the null allocator says that the backing is lent.
// A buffer without room gives no capacity, and a marker allocator keeps it
// from growing. Allocation never calls the provider, and the end of the
// Arena releases nothing. The slice arrives as its descriptor, lowered earlier.

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.destruction_plans = [{id = "destroy::struct:Arena", type = !sec.arena, kind = "compiler-known-resource", resource = "Arena"}], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @lent(
  // CHECK: %[[MADE:.*]] = llvm.call @__sec_arena_lent_create(
  // CHECK: llvm.store %[[MADE]], %[[SLOT:.*]] : !llvm.struct<(ptr, i64, i64, ptr)>, !llvm.ptr
  // CHECK: llvm.call @__sec_arena_lent_new(%[[SLOT]],
  // CHECK: llvm.call @__sec_arena_owned_reset(%[[SLOT]],
  // CHECK-NOT: sec.arena
  // CHECK: return
  func.func @lent(%b: !llvm.struct<(ptr, i64)>) -> i1 {
    %a = "sec.arena.create_borrowed"(%b) <{state_after = 1 : i32, epoch_after = 1 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, domain = 1 : i32, transition = "establish-domain", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!llvm.struct<(ptr, i64)>) -> !sec.arena
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "arena", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.arena>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.own.initialize_place"(%p, %a) : (!sec.place<!sec.arena, "rw">, !sec.arena) -> ()
    %r, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, capacity_plan = "borrowed-byte-length", layout_plan = "resolved::int:int:size=8:align=8:plan=p", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<si64>, i1, ui64)
    "sec.arena.reset"(%p) <{state_before = 2 : i32, state_after = 3 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    "sec.own.destroy_place"(%p) <{destruction_plan = "destroy::struct:Arena", cause = "function-exit"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return %f : i1
  }

  // CHECK-LABEL: llvm.func private @__sec_arena_lent_create(
  // CHECK: llvm.store %{{.*}}, %[[RECORD:.*]] : i64, !llvm.ptr
  // CHECK: llvm.getelementptr %[[RECORD]][8]
  // CHECK: llvm.mlir.addressof @__sec_arena_lent_backing

  // CHECK-LABEL: llvm.func private @__sec_arena_lent_new(
  // CHECK-NOT: @malloc
  // CHECK: llvm.return
}

// Without a hosted provider a caller's Arena can only be lent too, and once
// the unused helpers are dropped the module names no heap symbol.
// FREE-LABEL: func.func @lent(
// FREE: llvm.call @__sec_arena_lent_create(
// FREE: llvm.call @__sec_arena_lent_new(
// FREE-NOT: @__sec_arena_owned_release
// FREE-NOT: @__sec_arena_owned_new
// FREE-NOT: @malloc
// FREE-NOT: @free
// FREE-NOT: @snprintf
