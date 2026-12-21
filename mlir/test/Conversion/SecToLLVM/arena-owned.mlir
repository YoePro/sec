// RUN: sec-mlir-opt %s --sec-lower-strings | FileCheck %s
// Rules: rules/memory/arena.md §§ 12-13, 35-46, 131-132 (received: §§ 43-46); rules/memory/layout.md
// § 21(8) (MD-168); rules/platform/target_profiles.md § 41A.
// An owned Arena over the hosted provider is the MD-168 value {base, cursor,
// capacity, allocator}: creation acquires one backing whose first 8 bytes
// are the ArenaDomain record {epoch}, HasResetHeadroom reads that epoch,
// Reset advances it (checked or proven-bounded) and zeroes the cursor, and
// Release or the implicit destruction returns the backing once. The MD-136
// default Arena{} is the all-zero value: no backing and no record, so a
// non-growing default's headroom is the constant true and Reset only clears
// the cursor, inline (a growable default may acquire a first backing, so it
// uses the helpers: arena-new.mlir);
// its implicit destruction in this hosted module still passes the value to
// the release helper, which frees nothing for a null base. A received Arena
// (another function's value) uses the helpers, which read its record.

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.destruction_plans = [{id = "destroy::struct:Arena", type = !sec.arena, kind = "compiler-known-resource", resource = "Arena"}], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @fixed(
  // CHECK-DAG: %[[SLOT:.*]] = llvm.alloca %{{.*}} x !llvm.struct<(ptr, i64, i64, ptr)>
  // CHECK: %[[MADE:.*]] = llvm.call @__sec_arena_owned_create(%{{.*}}, %{{.*}}) : (i64, i1) -> !llvm.struct<(ptr, i8)>
  // CHECK: %[[BASE:.*]] = llvm.extractvalue %[[MADE]][0]
  // CHECK: llvm.insertvalue %[[BASE]], %{{.*}}[0] : !llvm.struct<(ptr, i64, i64, ptr)>
  // CHECK: llvm.insertvalue %arg0, %{{.*}}[3] : !llvm.struct<(ptr, i64, i64, ptr)>
  // CHECK: llvm.store %{{.*}}, %[[SLOT]] : !llvm.struct<(ptr, i64, i64, ptr)>, !llvm.ptr
  // CHECK: llvm.call @__sec_arena_has_reset_headroom(%[[SLOT]]) : (!llvm.ptr) -> i1
  // CHECK: %[[UNCHECKED:.*]] = llvm.mlir.constant(false) : i1
  // CHECK: llvm.call @__sec_arena_owned_reset(%[[SLOT]], %[[UNCHECKED]])
  // CHECK: %[[DV:.*]] = llvm.load %[[SLOT]] : !llvm.ptr -> !llvm.struct<(ptr, i64, i64, ptr)>
  // CHECK: %[[DB:.*]] = llvm.extractvalue %[[DV]][0]
  // CHECK: %[[DA:.*]] = llvm.extractvalue %[[DV]][3]
  // CHECK: llvm.call @__sec_arena_owned_release(%[[DB]], %[[DA]])
  // CHECK-NOT: sec.arena
  // CHECK: return
  func.func @fixed(%ctx: !sec.alloc_context, %cap: ui64) -> i1 {
    %a, %failed, %error = "sec.arena.create_owned_fixed"(%cap, %ctx) <{state_after = 1 : i32, epoch_after = 1 : i32, backing_kind = "owned", growth_kind = "fixed", provider_plan = "interim-hosted-profile (pending MD-151)", capacity_plan = "owned-fixed-bytes", failure_atomic, domain = 1 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (ui64, !sec.alloc_context) -> (!sec.arena, i1, ui64)
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "fixed", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.arena>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.own.initialize_place"(%p, %a) : (!sec.place<!sec.arena, "rw">, !sec.arena) -> ()
    %room = "sec.arena.has_reset_headroom"(%p) <{state_before = 1 : i32, state_after = 1 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "owned", growth_kind = "fixed", provider_plan = "interim-hosted-profile (pending MD-151)", headroom_query = "runtime-predicate", epoch_width = 64 : i32, headroom_proof = "has-reset-headroom@a.sec:6:14", domain = 1 : i32, transition = "none", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> i1
    "sec.arena.reset"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 3 : i32, backing_kind = "owned", growth_kind = "fixed", provider_plan = "interim-hosted-profile (pending MD-151)", dependency_proof = "sema-dependency-check", epoch_advance = "proven-bounded", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", epoch_proof = "has-reset-headroom@a.sec:6:14", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    "sec.own.destroy_place"(%p) <{destruction_plan = "destroy::struct:Arena", cause = "function-exit"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return %room : i1
  }

  // A checked Reset passes true; a moved-out value releases its base.
  // CHECK-LABEL: func.func @growable(
  // CHECK: llvm.call @__sec_arena_owned_create
  // CHECK: %[[CHECKED:.*]] = llvm.mlir.constant(true) : i1
  // CHECK: llvm.call @__sec_arena_owned_reset(%{{.*}}, %[[CHECKED]])
  // CHECK: %[[MOVED:.*]] = llvm.load %{{.*}} : !llvm.ptr -> !llvm.struct<(ptr, i64, i64, ptr)>
  // CHECK: %[[RB:.*]] = llvm.extractvalue %[[MOVED]][0]
  // CHECK: %[[RA:.*]] = llvm.extractvalue %[[MOVED]][3]
  // CHECK: llvm.call @__sec_arena_owned_release(%[[RB]], %[[RA]])
  func.func @growable(%ctx: !sec.alloc_context, %cap: ui64) {
    %a, %failed, %error = "sec.arena.create_growable"(%cap, %ctx) <{state_after = 1 : i32, epoch_after = 2 : i32, backing_kind = "owned", growth_kind = "growable-nonrelocating", provider_plan = "interim-hosted-profile (pending MD-151)", capacity_plan = "owned-growable-chunks", failure_atomic, domain = 2 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (ui64, !sec.alloc_context) -> (!sec.arena, i1, ui64)
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "growing", sec.storage_class = "local-automatic", sec.storage_id = 2 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.arena>
    %p = "sec.place.storage"(%s) <{place_root_id = 2 : i32, storage_identity = 2 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.own.initialize_place"(%p, %a) : (!sec.place<!sec.arena, "rw">, !sec.arena) -> ()
    "sec.arena.reset"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 2 : i32, epoch_after = 4 : i32, backing_kind = "owned", growth_kind = "growable-nonrelocating", provider_plan = "interim-hosted-profile (pending MD-151)", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 2 : i32, transition = "advance-epoch", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    %v = "sec.own.move_from_place"(%p) : (!sec.place<!sec.arena, "rw">) -> !sec.arena
    "sec.arena.release"(%v) <{state_before = 2 : i32, state_after = 3 : i32, epoch_before = 4 : i32, backing_kind = "owned", growth_kind = "growable-nonrelocating", provider_plan = "interim-hosted-profile (pending MD-151)", dependency_proof = "sema-dependency-check", domain = 2 : i32, transition = "end-domain", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    return
  }

  // CHECK-LABEL: func.func @default(
  // CHECK: %[[ZERO:.*]] = llvm.mlir.zero : !llvm.struct<(ptr, i64, i64, ptr)>
  // CHECK: llvm.store %[[ZERO]], %[[DSLOT:.*]] : !llvm.struct<(ptr, i64, i64, ptr)>, !llvm.ptr
  // CHECK-NOT: @__sec_arena_has_reset_headroom
  // CHECK: %[[ROOM:.*]] = llvm.mlir.constant(true) : i1
  // CHECK-NOT: @__sec_arena_owned_reset
  // CHECK: %[[CURSOR:.*]] = llvm.getelementptr %[[DSLOT]][0, 1]
  // CHECK: llvm.store %{{.*}}, %[[CURSOR]] : i64, !llvm.ptr
  // CHECK: llvm.call @__sec_arena_owned_release(
  // CHECK-NOT: sec.arena
  // CHECK: return %[[ROOM]]
  func.func @default() -> i1 {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 1 : i32, backing_kind = "none", growth_kind = "fixed", provider_plan = "absent", capacity_plan = "empty-default", domain = 3 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "empty", sec.storage_class = "local-automatic", sec.storage_id = 3 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.arena>
    %p = "sec.place.storage"(%s) <{place_root_id = 3 : i32, storage_identity = 3 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.own.initialize_place"(%p, %a) : (!sec.place<!sec.arena, "rw">, !sec.arena) -> ()
    %room = "sec.arena.has_reset_headroom"(%p) <{state_before = 1 : i32, state_after = 1 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "none", growth_kind = "fixed", provider_plan = "absent", headroom_query = "runtime-predicate", epoch_width = 64 : i32, headroom_proof = "has-reset-headroom@a.sec:9:14", domain = 3 : i32, transition = "none", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> i1
    "sec.arena.reset"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "none", growth_kind = "fixed", provider_plan = "absent", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 3 : i32, transition = "advance-epoch", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    "sec.own.destroy_place"(%p) <{destruction_plan = "destroy::struct:Arena", cause = "function-exit"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return %room : i1
  }

  // CHECK-LABEL: func.func @received(
  // CHECK: llvm.store %arg0, %[[RSLOT:.*]] : !llvm.struct<(ptr, i64, i64, ptr)>, !llvm.ptr
  // CHECK: llvm.call @__sec_arena_has_reset_headroom(%[[RSLOT]])
  // CHECK: llvm.call @__sec_arena_owned_reset(%[[RSLOT]], %{{.*}})
  // CHECK: %[[RV:.*]] = llvm.load %[[RSLOT]] : !llvm.ptr -> !llvm.struct<(ptr, i64, i64, ptr)>
  // CHECK: %[[RVB:.*]] = llvm.extractvalue %[[RV]][0]
  // CHECK: %[[RVA:.*]] = llvm.extractvalue %[[RV]][3]
  // CHECK: llvm.call @__sec_arena_owned_release(%[[RVB]], %[[RVA]])
  // CHECK-NOT: sec.arena
  // CHECK: return
  func.func @received(%a: !sec.arena) -> i1 {
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "given", sec.storage_class = "local-automatic", sec.storage_id = 4 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.arena>
    %p = "sec.place.storage"(%s) <{place_root_id = 4 : i32, storage_identity = 4 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.own.initialize_place"(%p, %a) : (!sec.place<!sec.arena, "rw">, !sec.arena) -> ()
    %room = "sec.arena.has_reset_headroom"(%p) <{state_before = 1 : i32, state_after = 1 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "received", growth_kind = "received", provider_plan = "interim-hosted-profile (pending MD-151)", headroom_query = "runtime-predicate", epoch_width = 64 : i32, headroom_proof = "has-reset-headroom@a.sec:20:14", domain = 4 : i32, transition = "none", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> i1
    "sec.arena.reset"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "received", growth_kind = "received", provider_plan = "interim-hosted-profile (pending MD-151)", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 4 : i32, transition = "advance-epoch", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    %v = "sec.own.move_from_place"(%p) : (!sec.place<!sec.arena, "rw">) -> !sec.arena
    "sec.arena.release"(%v) <{state_before = 2 : i32, state_after = 3 : i32, epoch_before = 2 : i32, backing_kind = "received", growth_kind = "received", provider_plan = "interim-hosted-profile (pending MD-151)", dependency_proof = "sema-dependency-check", domain = 4 : i32, transition = "end-domain", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    return %room : i1
  }
}

// The runtime: the record precedes base; an exhausted checked epoch traps
// before anything changes; release frees from the record. A null base (the
// default Arena) has headroom, resets without a record and frees nothing;
// a null allocator (backing the value does not own) frees nothing either.
// CHECK-LABEL: llvm.func private @__sec_arena_owned_create
// CHECK: llvm.call @malloc
// CHECK: llvm.store %{{.*}}, %{{.*}} : i64, !llvm.ptr
// CHECK-LABEL: llvm.func private @__sec_arena_owned_reset
// CHECK: llvm.intr.trap
// CHECK-LABEL: llvm.func private @__sec_arena_owned_release
// CHECK: llvm.icmp "eq"
// CHECK: llvm.icmp "eq"
// CHECK: llvm.or
// CHECK: llvm.getelementptr %{{.*}}[-8]
// CHECK: llvm.call @free
// CHECK-LABEL: llvm.func private @__sec_arena_has_reset_headroom
// CHECK: llvm.icmp "eq"
// CHECK: llvm.getelementptr %{{.*}}[-8]
