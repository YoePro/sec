// RUN: not sec-mlir-opt %s -split-input-file -o /dev/null 2>&1 | FileCheck %s
// P19 section 166: forged default factories cannot smuggle calls/context,
// recursive construction, allocating effects or invalid array shapes.

// marker
// CHECK: acyclic, internal allocation-free default factory
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @factory() -> !sec.arena attributes {sec.default_factory = false, sec.may_allocate = "allocation-free"} {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 3 : i32, backing_kind = "none", growth_kind = "fixed", capacity_plan = "empty-default", provider_plan = "absent", domain = 4 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    return %a : !sec.arena
  }
  func.func @caller() {
    %a = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    %b = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    return
  }
}

// -----

// context
// CHECK: acyclic, internal allocation-free default factory
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @factory() -> !sec.arena attributes {sec.requires_allocation_context = true, sec.default_factory = true, sec.may_allocate = "allocation-free"} {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 3 : i32, backing_kind = "none", growth_kind = "fixed", capacity_plan = "empty-default", provider_plan = "absent", domain = 4 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    return %a : !sec.arena
  }
  func.func @caller() {
    %a = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    %b = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    return
  }
}

// -----

// unsafe
// CHECK: acyclic, internal allocation-free default factory
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @factory() -> !sec.arena attributes {sec.unsafe = true, sec.default_factory = true, sec.may_allocate = "allocation-free"} {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 3 : i32, backing_kind = "none", growth_kind = "fixed", capacity_plan = "empty-default", provider_plan = "absent", domain = 4 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    return %a : !sec.arena
  }
  func.func @caller() {
    %a = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    %b = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    return
  }
}

// -----

// public
// CHECK: acyclic, internal allocation-free default factory
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @factory() -> !sec.arena attributes {sec.default_factory = true, sec.may_allocate = "allocation-free"} {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 3 : i32, backing_kind = "none", growth_kind = "fixed", capacity_plan = "empty-default", provider_plan = "absent", domain = 4 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    return %a : !sec.arena
  }
  func.func @caller() {
    %a = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    %b = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    return
  }
}

// -----

// unknown
// CHECK: element-typed canonical default factory
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @factory() -> !sec.arena attributes {sec.default_factory = true, sec.may_allocate = "allocation-free"} {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 3 : i32, backing_kind = "none", growth_kind = "fixed", capacity_plan = "empty-default", provider_plan = "absent", domain = 4 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    return %a : !sec.arena
  }
  func.func @caller() {
    %a = "sec.array.default_each"() <{callee = @missing}> : () -> !sec.array<!sec.arena, "5000">
    %b = "sec.array.default_each"() <{callee = @missing}> : () -> !sec.array<!sec.arena, "5000">
    return
  }
}

// -----

// allocating
// CHECK: acyclic, internal allocation-free default factory
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @factory() -> !sec.arena attributes {sec.default_factory = true, sec.may_allocate = "may-allocate"} {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 3 : i32, backing_kind = "none", growth_kind = "fixed", capacity_plan = "empty-default", provider_plan = "absent", domain = 4 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    return %a : !sec.arena
  }
  func.func @caller() {
    %a = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    %b = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    return
  }
}

// -----

// empty
// CHECK: nonempty Arena-bearing fixed array
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @factory() -> !sec.arena attributes {sec.default_factory = true, sec.may_allocate = "allocation-free"} {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 3 : i32, backing_kind = "none", growth_kind = "fixed", capacity_plan = "empty-default", provider_plan = "absent", domain = 4 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    return %a : !sec.arena
  }
  func.func @caller() {
    %a = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "0">
    %b = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "0">
    return
  }
}

// -----

// wrong element
// CHECK: nonempty Arena-bearing fixed array
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @factory() -> !sec.arena attributes {sec.default_factory = true, sec.may_allocate = "allocation-free"} {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 3 : i32, backing_kind = "none", growth_kind = "fixed", capacity_plan = "empty-default", provider_plan = "absent", domain = 4 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    return %a : !sec.arena
  }
  func.func @caller() {
    %a = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.int, "5000">
    %b = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.int, "5000">
    return
  }
}

// -----

// callback
// CHECK: not a canonical default construction operation
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @factory() -> !sec.arena attributes {sec.default_factory = true, sec.may_allocate = "allocation-free"} {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 3 : i32, backing_kind = "none", growth_kind = "fixed", capacity_plan = "empty-default", provider_plan = "absent", domain = 4 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    "func.call"() <{callee = @callback}> : () -> ()
    return %a : !sec.arena
  }
  func.func private @callback()
  func.func @caller() {
    %a = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    %b = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    return
  }
}

// -----

// recursive
// CHECK: acyclic, internal allocation-free default factory
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @factory() -> !sec.arena attributes {sec.default_factory = true, sec.may_allocate = "allocation-free"} {
    %a = "sec.arena.create_default"() <{state_after = 1 : i32, epoch_after = 3 : i32, backing_kind = "none", growth_kind = "fixed", capacity_plan = "empty-default", provider_plan = "absent", domain = 4 : i32, transition = "establish-domain", origin = "Arena", relation = "Owned", authority = "None", stability = "Stable", space = "ordinary"}> : () -> !sec.arena
    %recurse = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    return %a : !sec.arena
  }
  func.func @caller() {
    %a = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    %b = "sec.array.default_each"() <{callee = @factory}> : () -> !sec.array<!sec.arena, "5000">
    return
  }
}
