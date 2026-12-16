// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics --sec-verify-allocation-contexts -o /dev/null

// Arena v19 sections 11-18: explicit context authority ends at Release,
// survives Reset, and follows CFG joins and backedges even without arrays.
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @consumer(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}) attributes {sec.extern = false, sec.requires_allocation_context = true}
  func.func @release(%p: !sec.place<!sec.arena, "rw">, %owner: !sec.arena, %choice: i1) {
    %ctx = "sec.alloc_context.from_arena"(%p) <{origin_plan = "resolved-explicit", arena_domain = 5 : i32}> : (!sec.place<!sec.arena, "rw">) -> !sec.alloc_context
    "sec.arena.release"(%owner) <{state_before = 3 : i32, state_after = 4 : i32, epoch_before = 8 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, dependency_proof = "no-live-dependency", domain = 5 : i32, transition = "end-domain", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    // expected-error @+1 {{uses an allocation context from ended Arena domain #5}}
    "sec.call.direct"(%ctx) <{callee = @consumer}> {sec.argument_actions = ["allocation-context"]} : (!sec.alloc_context) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @consumer(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}) attributes {sec.extern = false, sec.requires_allocation_context = true}
  func.func @reset(%p: !sec.place<!sec.arena, "rw">, %owner: !sec.arena, %choice: i1) {
    %ctx = "sec.alloc_context.from_arena"(%p) <{origin_plan = "resolved-explicit", arena_domain = 5 : i32}> : (!sec.place<!sec.arena, "rw">) -> !sec.alloc_context
    "sec.arena.reset"(%p) <{epoch_advance = "checked", epoch_width = 64 : i32, exhaustion_reason = "panic.arena-epoch-exhaustion", state_before = 2 : i32, state_after = 3 : i32, epoch_before = 7 : i32, epoch_after = 8 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, dependency_proof = "no-live-dependency", domain = 5 : i32, transition = "advance-epoch", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.place<!sec.arena, "rw">) -> ()
    "sec.call.direct"(%ctx) <{callee = @consumer}> {sec.argument_actions = ["allocation-context"]} : (!sec.alloc_context) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @consumer(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}) attributes {sec.extern = false, sec.requires_allocation_context = true}
  func.func @reselect(%p: !sec.place<!sec.arena, "rw">, %owner: !sec.arena, %choice: i1) {
    %ctx = "sec.alloc_context.from_arena"(%p) <{origin_plan = "resolved-explicit", arena_domain = 5 : i32}> : (!sec.place<!sec.arena, "rw">) -> !sec.alloc_context
    "sec.arena.release"(%owner) <{state_before = 3 : i32, state_after = 4 : i32, epoch_before = 8 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, dependency_proof = "no-live-dependency", domain = 5 : i32, transition = "end-domain", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    // expected-error @+1 {{uses an allocation context from ended Arena domain #5}}
    %again = "sec.alloc_context.from_arena"(%p) <{origin_plan = "resolved-explicit", arena_domain = 5 : i32}> : (!sec.place<!sec.arena, "rw">) -> !sec.alloc_context
    return
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @consumer(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}) attributes {sec.extern = false, sec.requires_allocation_context = true}
  func.func @join(%p: !sec.place<!sec.arena, "rw">, %owner: !sec.arena, %choice: i1) {
    %ctx = "sec.alloc_context.from_arena"(%p) <{origin_plan = "resolved-explicit", arena_domain = 5 : i32}> : (!sec.place<!sec.arena, "rw">) -> !sec.alloc_context
    cf.cond_br %choice, ^released, ^live
    ^released:
    "sec.arena.release"(%owner) <{state_before = 3 : i32, state_after = 4 : i32, epoch_before = 8 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, dependency_proof = "no-live-dependency", domain = 5 : i32, transition = "end-domain", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    cf.br ^join
    ^live:
    cf.br ^join
    ^join:
    // expected-error @+1 {{uses an allocation context from ended Arena domain #5}}
    "sec.call.direct"(%ctx) <{callee = @consumer}> {sec.argument_actions = ["allocation-context"]} : (!sec.alloc_context) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @consumer(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}) attributes {sec.extern = false, sec.requires_allocation_context = true}
  func.func @terminated_branch(%p: !sec.place<!sec.arena, "rw">, %owner: !sec.arena, %choice: i1) {
    %ctx = "sec.alloc_context.from_arena"(%p) <{origin_plan = "resolved-explicit", arena_domain = 5 : i32}> : (!sec.place<!sec.arena, "rw">) -> !sec.alloc_context
    cf.cond_br %choice, ^released, ^live
    ^released:
    "sec.arena.release"(%owner) <{state_before = 3 : i32, state_after = 4 : i32, epoch_before = 8 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, dependency_proof = "no-live-dependency", domain = 5 : i32, transition = "end-domain", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    return
    ^live:
    "sec.call.direct"(%ctx) <{callee = @consumer}> {sec.argument_actions = ["allocation-context"]} : (!sec.alloc_context) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @consumer(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}) attributes {sec.extern = false, sec.requires_allocation_context = true}
  func.func @loop(%p: !sec.place<!sec.arena, "rw">, %owner: !sec.arena, %choice: i1) {
    %ctx = "sec.alloc_context.from_arena"(%p) <{origin_plan = "resolved-explicit", arena_domain = 5 : i32}> : (!sec.place<!sec.arena, "rw">) -> !sec.alloc_context
    cf.br ^body
    ^body:
    // expected-error @+1 {{uses an allocation context from ended Arena domain #5}}
    "sec.call.direct"(%ctx) <{callee = @consumer}> {sec.argument_actions = ["allocation-context"]} : (!sec.alloc_context) -> ()
    "sec.arena.release"(%owner) <{state_before = 3 : i32, state_after = 4 : i32, epoch_before = 8 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, dependency_proof = "no-live-dependency", domain = 5 : i32, transition = "end-domain", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    cf.br ^body
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @consumer(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}) attributes {sec.extern = false, sec.requires_allocation_context = true}
  func.func @destroy_place(%p: !sec.place<!sec.arena, "rw">) {
    %ctx = "sec.alloc_context.from_arena"(%p) <{origin_plan = "resolved-explicit", arena_domain = 5 : i32}> : (!sec.place<!sec.arena, "rw">) -> !sec.alloc_context
    "sec.own.destroy_place"(%p) <{destruction_plan = "arena-destruction", cause = "scope-exit"}> : (!sec.place<!sec.arena, "rw">) -> ()
    // expected-error @+1 {{uses an allocation context from ended Arena domain #5}}
    "sec.call.direct"(%ctx) <{callee = @consumer}> {sec.argument_actions = ["allocation-context"]} : (!sec.alloc_context) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @consumer(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}) attributes {sec.extern = false, sec.requires_allocation_context = true}
  func.func @destroy_moved(%p: !sec.place<!sec.arena, "rw">) {
    %ctx = "sec.alloc_context.from_arena"(%p) <{origin_plan = "resolved-explicit", arena_domain = 5 : i32}> : (!sec.place<!sec.arena, "rw">) -> !sec.alloc_context
    %moved = "sec.own.move_from_place"(%p) : (!sec.place<!sec.arena, "rw">) -> !sec.arena
    "sec.own.destroy_value"(%moved) <{destruction_plan = "arena-destruction", cause = "scope-exit"}> : (!sec.arena) -> ()
    // expected-error @+1 {{uses an allocation context from ended Arena domain #5}}
    "sec.call.direct"(%ctx) <{callee = @consumer}> {sec.argument_actions = ["allocation-context"]} : (!sec.alloc_context) -> ()
    return
  }
}
