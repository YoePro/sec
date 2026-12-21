// RUN: sec-mlir-opt %s --sec-lower-strings | FileCheck %s
// Rules: rules/memory/arena.md §§ 13, 16-17, 20, 24-25, 29, 32; rules/memory/layout.md
// § 22(6); rules/memory/reference_model.md §§ 33-34, 45.
// Arena.New[T] of a scalar T on a fixed or growable owned Arena local, a
// growable default (its first backing) or an Arena reached through
// `ref mut Arena` or received from another function (the policy its creator
// froze, read at run time) bump-allocates one zeroed T through __sec_arena_owned_new (a growable one
// may move on to a retained or fresh chunk), which returns the dynamic-epoch
// reference {address, domain record, epoch} and a status; a null address is
// the failure edge with AllocationError.OutOfMemory (0) or InvalidSize (2). A holder read is the held value,
// ref.is_valid compares the record's current epoch with the expected one,
// and the dereferenced Place is the address field (P26-08/P26-16 slice).

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.destruction_plans = [{id = "destroy::struct:Arena", type = !sec.arena, kind = "compiler-known-resource", resource = "Arena"}], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @fresh(
  // CHECK: %[[SIZE:.*]] = llvm.mlir.constant(8 : i64) : i64
  // CHECK-NEXT: %[[ALIGN:.*]] = llvm.mlir.constant(8 : i64) : i64
  // CHECK-NEXT: %[[FIXED:.*]] = llvm.mlir.constant(0 : i8) : i8
  // CHECK-NEXT: %[[GROWS:.*]] = llvm.mlir.constant(true) : i1
  // CHECK-NEXT: %[[CALLED:.*]] = llvm.call @__sec_arena_owned_new(%[[SLOT:.*]], %[[SIZE]], %[[ALIGN]], %[[FIXED]], %[[GROWS]]) : (!llvm.ptr, i64, i64, i8, i1) -> !llvm.struct<(ptr, ptr, i64, i8)>
  // CHECK: %[[REF:.*]] = llvm.insertvalue %{{.*}}, %{{.*}}[2] : !llvm.struct<(ptr, ptr, i64)>
  // CHECK: %[[ADDRESS:.*]] = llvm.extractvalue %[[CALLED]][0]
  // CHECK: %[[STATUS:.*]] = llvm.extractvalue %[[CALLED]][3]
  // CHECK: %[[NULL:.*]] = llvm.mlir.zero : !llvm.ptr
  // CHECK: llvm.icmp "eq" %[[ADDRESS]], %[[NULL]] : !llvm.ptr
  // CHECK: llvm.icmp "eq" %[[STATUS]]
  // CHECK: llvm.select
  // CHECK: %[[DOMAIN:.*]] = llvm.extractvalue %[[REF]][1]
  // CHECK: %[[EXPECTED:.*]] = llvm.extractvalue %[[REF]][2]
  // CHECK: %[[CURRENT:.*]] = llvm.load %[[DOMAIN]] : !llvm.ptr -> i64
  // CHECK: llvm.icmp "eq" %[[CURRENT]], %[[EXPECTED]] : i64
  // CHECK: %[[AT:.*]] = llvm.extractvalue %[[REF]][0]
  // CHECK: llvm.store %{{.*}}, %[[AT]] : i64, !llvm.ptr
  // CHECK: llvm.load %[[AT]] : !llvm.ptr -> i64
  // CHECK-NOT: sec.arena.new
  // CHECK-NOT: sec.ref.is_valid
  // CHECK-NOT: sec.place
  // CHECK-LABEL: func.func @growable(
  // CHECK: llvm.store %{{.*}} : !llvm.struct<(ptr, i64, i64, ptr)>, !llvm.ptr
  // CHECK-NEXT: llvm.mlir.constant(1 : i64) : i64
  // CHECK-NEXT: llvm.mlir.constant(1 : i64) : i64
  // CHECK-NEXT: %[[GROW:.*]] = llvm.mlir.constant(1 : i8) : i8
  // CHECK-NEXT: llvm.mlir.constant(true) : i1
  // CHECK-NEXT: llvm.call @__sec_arena_owned_new(%{{.*}}, %{{.*}}, %{{.*}}, %[[GROW]], %{{.*}})
  // A growable default (backing "none") may acquire its first backing
  // (mode 1), so Reset and the headroom consult the value through the
  // helpers and Release returns what it acquired.
  // CHECK-LABEL: func.func @first(
  // CHECK: llvm.store %{{.*}} : !llvm.struct<(ptr, i64, i64, ptr)>, !llvm.ptr
  // CHECK-NEXT: llvm.mlir.constant(8 : i64) : i64
  // CHECK-NEXT: llvm.mlir.constant(8 : i64) : i64
  // CHECK-NEXT: %[[FIRST:.*]] = llvm.mlir.constant(1 : i8) : i8
  // CHECK-NEXT: llvm.mlir.constant(true) : i1
  // CHECK-NEXT: llvm.call @__sec_arena_owned_new(%{{.*}}, %{{.*}}, %{{.*}}, %[[FIRST]], %{{.*}})
  // CHECK: llvm.call @__sec_arena_has_reset_headroom(
  // CHECK: llvm.call @__sec_arena_owned_reset(
  // CHECK: llvm.call @__sec_arena_owned_release(
  // An Arena reached through `ref mut Arena` allocates under the policy its
  // creator froze, read from the value at run time (mode 2).
  // CHECK-LABEL: func.func @through(
  // CHECK: llvm.mlir.constant(8 : i64) : i64
  // CHECK-NEXT: llvm.mlir.constant(8 : i64) : i64
  // CHECK-NEXT: %[[RUNTIME:.*]] = llvm.mlir.constant(2 : i8) : i8
  // CHECK-NEXT: llvm.mlir.constant(true) : i1
  // CHECK-NEXT: llvm.call @__sec_arena_owned_new(%arg0, %{{.*}}, %{{.*}}, %[[RUNTIME]], %{{.*}})
  // A struct referent's fields are GEPs over its placed physical layout; a
  // bool field is one byte, read with a trunc; the whole referent loads and
  // stores that layout.
  // CHECK-LABEL: func.func @record(
  // CHECK: llvm.call @__sec_arena_owned_new(
  // CHECK: %[[AT:.*]] = llvm.extractvalue %{{.*}}[0] : !llvm.struct<(ptr, ptr, i64)>
  // CHECK: %[[A:.*]] = llvm.getelementptr %[[AT]][0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i64, {{i1|i8}})>
  // CHECK: llvm.store %{{.*}}, %[[A]] : i64, !llvm.ptr
  // CHECK: %[[F:.*]] = llvm.getelementptr %[[AT]][0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i64, {{i1|i8}})>
  // CHECK: %[[B:.*]] = llvm.load %[[F]] : !llvm.ptr -> i8
  // CHECK: llvm.trunc %[[B]] : i8 to i1
  // CHECK: llvm.load %[[AT]] : !llvm.ptr -> !llvm.struct<(i64, {{i1|i8}})>
  // CHECK: llvm.store %{{.*}}, %[[AT]] : !llvm.struct<(i64, {{i1|i8}})>, !llvm.ptr
  // CHECK-NOT: sec.place
  // A fixed-array referent tests 0 <= index < length and addresses the
  // element over its placed array type.
  // CHECK-LABEL: func.func @cells(
  // CHECK: %[[AT:.*]] = llvm.extractvalue %{{.*}}[0] : !llvm.struct<(ptr, ptr, i64)>
  // CHECK: %[[LIMIT:.*]] = llvm.mlir.constant(4 : i64) : i64
  // CHECK: llvm.icmp "ult" %[[INDEX:.*]], %[[LIMIT]] : i64
  // CHECK: llvm.icmp "sge" %[[INDEX]]
  // CHECK: llvm.and
  // CHECK: %[[E:.*]] = llvm.getelementptr %[[AT]][0, %{{.*}}] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<4 x i64>
  // CHECK: llvm.store %{{.*}}, %[[E]] : i64, !llvm.ptr
  // CHECK-NOT: sec.place
  // The runtime: an empty value acquires a first chunk with its record and
  // names the system heap; a full one reads the flags word (base - 40), then
  // walks retained chunks and links a fresh one after the last; a fitting
  // allocation alone commits the value.
  // CHECK: llvm.mlir.global private constant @__sec_arena_system_heap
  // CHECK: llvm.func private @__sec_arena_owned_new(
  // CHECK: llvm.call @malloc
  // CHECK: llvm.mlir.addressof @__sec_arena_system_heap
  // CHECK: llvm.getelementptr %{{.*}}[-40]
  // CHECK: llvm.getelementptr %{{.*}}[-32]
  // CHECK: llvm.call @malloc
  // CHECK: llvm.store %{{.*}}, %{{.*}} : !llvm.ptr, !llvm.ptr
  // CHECK: "llvm.intr.memset"
  // CHECK: llvm.getelementptr %{{.*}}[-8]
  func.func @fresh(%ctx: !sec.alloc_context, %cap: ui64, %five: si64) -> si64 {
    %a, %cf, %ce = "sec.arena.create_owned_fixed"(%cap, %ctx) <{state_after = 1 : i32, epoch_after = 1 : i32, backing_kind = "owned", growth_kind = "fixed", provider_plan = "interim-hosted-profile (pending MD-151)", capacity_plan = "owned-fixed-bytes", failure_atomic, domain = 1 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (ui64, !sec.alloc_context) -> (!sec.arena, i1, ui64)
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "arena", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.arena>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.own.initialize_place"(%p, %a) : (!sec.place<!sec.arena, "rw">, !sec.arena) -> ()
    %r, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "owned", growth_kind = "fixed", provider_plan = "interim-hosted-profile (pending MD-151)", capacity_plan = "owned-fixed-bytes", layout_plan = "resolved::int:int:size=8:align=8:plan=p", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<si64>, i1, ui64)
    cf.cond_br %f, ^failed, ^allocated
  ^failed:
    "sec.own.destroy_place"(%p) <{destruction_plan = "destroy::struct:Arena", cause = "function-exit"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return %five : si64
  ^allocated:
    %holder = "sec.place.value"(%r) <{place_root_id = 2 : i32, storage_identity = 2 : i32, address_space = "ordinary"}> : (!sec.ref_mut<si64>) -> !sec.place<!sec.ref_mut<si64>, "ro">
    %held = "sec.place.read"(%holder) <{action = "holder"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena", origin_storages = [2 : i32]}} : (!sec.place<!sec.ref_mut<si64>, "ro">) -> !sec.ref_mut<si64>
    %valid = "sec.ref.is_valid"(%held) : (!sec.ref_mut<si64>) -> i1
    cf.cond_br %valid, ^use, ^stale
  ^use:
    %target = "sec.place.deref"(%held) : (!sec.ref_mut<si64>) -> !sec.place<si64, "rw">
    "sec.place.write"(%target, %five) : (!sec.place<si64, "rw">, si64) -> ()
    %value = "sec.place.read"(%target) <{action = "copy-trivial"}> : (!sec.place<si64, "rw">) -> si64
    "sec.own.destroy_place"(%p) <{destruction_plan = "destroy::struct:Arena", cause = "function-exit"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return %value : si64
  ^stale:
    "llvm.intr.trap"() : () -> ()
    llvm.unreachable
  }

  func.func @growable(%ctx: !sec.alloc_context, %cap: ui64) -> i1 {
    %a, %cf, %ce = "sec.arena.create_growable"(%cap, %ctx) <{state_after = 1 : i32, epoch_after = 1 : i32, backing_kind = "owned", growth_kind = "growable-nonrelocating", provider_plan = "interim-hosted-profile (pending MD-151)", capacity_plan = "owned-growable-chunks", failure_atomic, domain = 1 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (ui64, !sec.alloc_context) -> (!sec.arena, i1, ui64)
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "arena", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.arena>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.own.initialize_place"(%p, %a) : (!sec.place<!sec.arena, "rw">, !sec.arena) -> ()
    %r, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "owned", growth_kind = "growable-nonrelocating", provider_plan = "interim-hosted-profile (pending MD-151)", capacity_plan = "owned-growable-chunks", layout_plan = "resolved::bool:bool:size=1:align=1:plan=p", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<i1>, i1, ui64)
    "sec.own.destroy_place"(%p) <{destruction_plan = "destroy::struct:Arena", cause = "function-exit"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return %f : i1
  }

  func.func @first() -> i1 {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 1 : i32, backing_kind = "none", growth_kind = "growable-nonrelocating", provider_plan = "interim-hosted-profile (pending MD-151)", capacity_plan = "empty-default", domain = 1 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "arena", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.arena>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.own.initialize_place"(%p, %a) : (!sec.place<!sec.arena, "rw">, !sec.arena) -> ()
    %r, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "none", growth_kind = "growable-nonrelocating", provider_plan = "interim-hosted-profile (pending MD-151)", capacity_plan = "default-growable-chunks", layout_plan = "resolved::int:int:size=8:align=8:plan=p", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<si64>, i1, ui64)
    %room = "sec.arena.has_reset_headroom"(%p) <{state_before = 2 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "none", growth_kind = "growable-nonrelocating", provider_plan = "interim-hosted-profile (pending MD-151)", headroom_query = "runtime-predicate", epoch_width = 64 : i32, headroom_proof = "has-reset-headroom@a.sec:9:14", domain = 1 : i32, transition = "none", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> i1
    "sec.arena.reset"(%p) <{state_before = 2 : i32, state_after = 3 : i32, epoch_before = 1 : i32, epoch_after = 2 : i32, backing_kind = "none", growth_kind = "growable-nonrelocating", provider_plan = "interim-hosted-profile (pending MD-151)", dependency_proof = "sema-dependency-check", epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", domain = 1 : i32, transition = "advance-epoch", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    %v = "sec.own.move_from_place"(%p) : (!sec.place<!sec.arena, "rw">) -> !sec.arena
    "sec.arena.release"(%v) <{state_before = 3 : i32, state_after = 4 : i32, epoch_before = 2 : i32, backing_kind = "none", growth_kind = "growable-nonrelocating", provider_plan = "interim-hosted-profile (pending MD-151)", dependency_proof = "sema-dependency-check", domain = 1 : i32, transition = "end-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    return %f : i1
  }

  func.func @through(%a: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> i1 {
    %p = "sec.place.deref"(%a) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %r, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved::int:int:size=8:align=8:plan=p", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<si64>, i1, ui64)
    return %f : i1
  }

  func.func @record(%ctx: !sec.alloc_context, %cap: ui64, %two: si64) -> si64 {
    %a, %cf, %ce = "sec.arena.create_owned_fixed"(%cap, %ctx) <{state_after = 1 : i32, epoch_after = 1 : i32, backing_kind = "owned", growth_kind = "fixed", provider_plan = "interim-hosted-profile (pending MD-151)", capacity_plan = "owned-fixed-bytes", failure_atomic, domain = 1 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (ui64, !sec.alloc_context) -> (!sec.arena, i1, ui64)
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "arena", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.arena>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.own.initialize_place"(%p, %a) : (!sec.place<!sec.arena, "rw">, !sec.arena) -> ()
    %r, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "owned", growth_kind = "fixed", provider_plan = "interim-hosted-profile (pending MD-151)", capacity_plan = "owned-fixed-bytes", layout_plan = "resolved::main::Pair:main::Pair:size=16:align=8:plan=p", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si64, tags = []>, #sec.struct_field<ordinal = 1, name = "flag", type = i1, tags = []>]>>, i1, ui64)
    %valid = "sec.ref.is_valid"(%r) : (!sec.ref_mut<!sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si64, tags = []>, #sec.struct_field<ordinal = 1, name = "flag", type = i1, tags = []>]>>) -> i1
    cf.cond_br %valid, ^use, ^stale
  ^use:
    %target = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si64, tags = []>, #sec.struct_field<ordinal = 1, name = "flag", type = i1, tags = []>]>>) -> !sec.place<!sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si64, tags = []>, #sec.struct_field<ordinal = 1, name = "flag", type = i1, tags = []>]>, "rw">
    %fa = "sec.place.field"(%target) <{field = 0 : i32}> : (!sec.place<!sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si64, tags = []>, #sec.struct_field<ordinal = 1, name = "flag", type = i1, tags = []>]>, "rw">) -> !sec.place<si64, "rw">
    "sec.place.write"(%fa, %two) : (!sec.place<si64, "rw">, si64) -> ()
    %ff = "sec.place.field"(%target) <{field = 1 : i32}> : (!sec.place<!sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si64, tags = []>, #sec.struct_field<ordinal = 1, name = "flag", type = i1, tags = []>]>, "rw">) -> !sec.place<i1, "rw">
    %flag = "sec.place.read"(%ff) <{action = "copy-trivial"}> : (!sec.place<i1, "rw">) -> i1
    %whole = "sec.place.read"(%target) <{action = "copy-trivial"}> : (!sec.place<!sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si64, tags = []>, #sec.struct_field<ordinal = 1, name = "flag", type = i1, tags = []>]>, "rw">) -> !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si64, tags = []>, #sec.struct_field<ordinal = 1, name = "flag", type = i1, tags = []>]>
    "sec.place.write"(%target, %whole) : (!sec.place<!sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si64, tags = []>, #sec.struct_field<ordinal = 1, name = "flag", type = i1, tags = []>]>, "rw">, !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = si64, tags = []>, #sec.struct_field<ordinal = 1, name = "flag", type = i1, tags = []>]>) -> ()
    %v = "sec.place.read"(%fa) <{action = "copy-trivial"}> : (!sec.place<si64, "rw">) -> si64
    "sec.own.destroy_place"(%p) <{destruction_plan = "destroy::struct:Arena", cause = "function-exit"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return %v : si64
  ^stale:
    "llvm.intr.trap"() : () -> ()
    llvm.unreachable
  }

  func.func @cells(%ctx: !sec.alloc_context, %cap: ui64, %at: si64, %two: si64) -> si64 {
    %a, %cf, %ce = "sec.arena.create_owned_fixed"(%cap, %ctx) <{state_after = 1 : i32, epoch_after = 1 : i32, backing_kind = "owned", growth_kind = "fixed", provider_plan = "interim-hosted-profile (pending MD-151)", capacity_plan = "owned-fixed-bytes", failure_atomic, domain = 1 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (ui64, !sec.alloc_context) -> (!sec.arena, i1, ui64)
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "arena", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.arena>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    "sec.own.initialize_place"(%p, %a) : (!sec.place<!sec.arena, "rw">, !sec.arena) -> ()
    %r, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "owned", growth_kind = "fixed", provider_plan = "interim-hosted-profile (pending MD-151)", capacity_plan = "owned-fixed-bytes", layout_plan = "resolved::int[4]:int[4]:size=32:align=8:plan=p", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Owned", authority = "OwningValue", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!sec.array<si64, "4">>, i1, ui64)
    %valid = "sec.ref.is_valid"(%r) : (!sec.ref_mut<!sec.array<si64, "4">>) -> i1
    cf.cond_br %valid, ^use, ^stale
  ^use:
    %target = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.array<si64, "4">>) -> !sec.place<!sec.array<si64, "4">, "rw">
    %inside = "sec.place.array_index_in_bounds"(%target, %at) <{index_signed = true}> : (!sec.place<!sec.array<si64, "4">, "rw">, si64) -> i1
    cf.cond_br %inside, ^element, ^outside
  ^element:
    %slot = "sec.place.array_element"(%target, %at) <{bounds_kind = "runtime-check", bounds_proof = "guarded"}> : (!sec.place<!sec.array<si64, "4">, "rw">, si64) -> !sec.place<si64, "rw">
    "sec.place.write"(%slot, %two) : (!sec.place<si64, "rw">, si64) -> ()
    %v = "sec.place.read"(%slot) <{action = "copy-trivial"}> : (!sec.place<si64, "rw">) -> si64
    "sec.own.destroy_place"(%p) <{destruction_plan = "destroy::struct:Arena", cause = "function-exit"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return %v : si64
  ^outside:
    "llvm.intr.trap"() : () -> ()
    llvm.unreachable
  ^stale:
    "llvm.intr.trap"() : () -> ()
    llvm.unreachable
  }
}
