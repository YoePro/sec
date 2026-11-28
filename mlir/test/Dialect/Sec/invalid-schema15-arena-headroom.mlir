// RUN: not sec-mlir-opt %s -split-input-file --sec-verify-arenas -o /dev/null 2>&1 | FileCheck %s

// MD-153 (rules/memory/arena.md section 132(11); MD-153 section 8(7)): an
// observation changes nothing and uses the runtime predicate at a resolved
// width; a Reset may cite only a dominating observation of its domain and
// epoch.

// CHECK: a headroom observation changes no state version, epoch or storage
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @transition(%p: !sec.place<!sec.arena, "rw">) {
    %h = "sec.arena.has_reset_headroom"(%p) <{headroom_query = "runtime-predicate", epoch_width = 64 : i32, headroom_proof = "has-reset-headroom@main.sec:6:14", state_before = 2 : i32, state_after = 3 : i32, epoch_before = 7 : i32, epoch_after = 7 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, domain = 5 : i32, origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary", transition = "none"}> : (!sec.place<!sec.arena, "rw">) -> i1
    return
  }
}

// -----

// CHECK: headroom_query must be runtime-predicate
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @query(%p: !sec.place<!sec.arena, "rw">) {
    %h = "sec.arena.has_reset_headroom"(%p) <{headroom_query = "assumed-true", epoch_width = 64 : i32, headroom_proof = "has-reset-headroom@main.sec:6:14", state_before = 2 : i32, state_after = 2 : i32, epoch_before = 7 : i32, epoch_after = 7 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, domain = 5 : i32, origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary", transition = "none"}> : (!sec.place<!sec.arena, "rw">) -> i1
    return
  }
}

// -----

// CHECK: epoch_width must be a resolved logical width
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @width(%p: !sec.place<!sec.arena, "rw">) {
    %h = "sec.arena.has_reset_headroom"(%p) <{headroom_query = "runtime-predicate", epoch_width = 12 : i32, headroom_proof = "has-reset-headroom@main.sec:6:14", state_before = 2 : i32, state_after = 2 : i32, epoch_before = 7 : i32, epoch_after = 7 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, domain = 5 : i32, origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary", transition = "none"}> : (!sec.place<!sec.arena, "rw">) -> i1
    return
  }
}

// -----

// CHECK: headroom_proof must name its has-reset-headroom@ provenance
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @proof(%p: !sec.place<!sec.arena, "rw">) {
    %h = "sec.arena.has_reset_headroom"(%p) <{headroom_query = "runtime-predicate", epoch_width = 64 : i32, headroom_proof = "assumed", state_before = 2 : i32, state_after = 2 : i32, epoch_before = 7 : i32, epoch_after = 7 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, domain = 5 : i32, origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary", transition = "none"}> : (!sec.place<!sec.arena, "rw">) -> i1
    return
  }
}

// -----

// CHECK: cites a headroom proof that no dominating sec.arena.has_reset_headroom of its domain and epoch establishes
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @forged(%q: !sec.place<!sec.arena, "rw">) {
    "sec.arena.reset"(%q) <{epoch_advance = "proven-bounded", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", epoch_proof = "has-reset-headroom@main.sec:6:14", state_before = 2 : i32, state_after = 3 : i32, epoch_before = 7 : i32, epoch_after = 8 : i32, dependency_proof = "no-live-dependency", backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, domain = 5 : i32, origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary", transition = "advance-epoch"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return
  }
}

// -----

// CHECK: cites a headroom proof that no dominating sec.arena.has_reset_headroom of its domain and epoch establishes
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @stale(%p: !sec.place<!sec.arena, "ro">, %q: !sec.place<!sec.arena, "rw">) {
    %h = "sec.arena.has_reset_headroom"(%p) <{headroom_query = "runtime-predicate", epoch_width = 64 : i32, headroom_proof = "has-reset-headroom@main.sec:6:14", state_before = 2 : i32, state_after = 2 : i32, epoch_before = 7 : i32, epoch_after = 7 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, domain = 5 : i32, origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary", transition = "none"}> : (!sec.place<!sec.arena, "ro">) -> i1
    "sec.arena.reset"(%q) <{epoch_advance = "proven-bounded", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", epoch_proof = "has-reset-headroom@main.sec:6:14", state_before = 2 : i32, state_after = 3 : i32, epoch_before = 9 : i32, epoch_after = 8 : i32, dependency_proof = "no-live-dependency", backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, domain = 5 : i32, origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary", transition = "advance-epoch"}> : (!sec.place<!sec.arena, "rw">) -> ()
    return
  }
}
