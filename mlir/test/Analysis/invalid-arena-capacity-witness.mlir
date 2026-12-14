// RUN: not sec-mlir-opt --split-input-file --sec-verify-arenas %s 2>&1 | FileCheck %s
// Rules: arena.md 114A(3),(8),(11); dialect v15 section 10.

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @nondecimal() attributes {sec.arena_demand_summary = [{domain = 1 : i32, kind = "constant", expression = "constant(30)", bytes = "30", capacity_bytes = "16", proven_payload_bytes = "bad", allocation_sites = [{file = "source.sec", line = 4 : i64, column = 9 : i64}]}]} {
    return
  }
}
// CHECK: needs decimal capacity and nonempty allocation sites

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @not_exceeded() attributes {sec.arena_demand_summary = [{domain = 1 : i32, kind = "constant", expression = "constant(30)", bytes = "30", capacity_bytes = "16", proven_payload_bytes = "16", allocation_sites = [{file = "source.sec", line = 4 : i64, column = 9 : i64}]}]} {
    return
  }
}
// CHECK: must exceed capacity and fit any demand upper bound

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @above_bound() attributes {sec.arena_demand_summary = [{domain = 1 : i32, kind = "constant", expression = "constant(30)", bytes = "30", capacity_bytes = "16", proven_payload_bytes = "31", allocation_sites = [{file = "source.sec", line = 4 : i64, column = 9 : i64}]}]} {
    return
  }
}
// CHECK: must exceed capacity and fit any demand upper bound

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @missing_sites() attributes {sec.arena_demand_summary = [{domain = 1 : i32, kind = "constant", expression = "constant(30)", bytes = "30", capacity_bytes = "16", proven_payload_bytes = "24"}]} {
    return
  }
}
// CHECK: needs decimal capacity and nonempty allocation sites

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @sites_without_payload() attributes {sec.arena_demand_summary = [{domain = 1 : i32, kind = "constant", expression = "constant(30)", bytes = "30", capacity_bytes = "16", allocation_sites = [{file = "source.sec", line = 4 : i64, column = 9 : i64}]}]} {
    return
  }
}
// CHECK: needs decimal capacity and nonempty allocation sites

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @bad_position() attributes {sec.arena_demand_summary = [{domain = 1 : i32, kind = "constant", expression = "constant(30)", bytes = "30", capacity_bytes = "16", proven_payload_bytes = "24", allocation_sites = [{file = "source.sec", line = 0 : i64, column = 9 : i64}]}]} {
    return
  }
}
// CHECK: need file and positive i64 line/column

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @duplicates() attributes {sec.arena_demand_summary = [{domain = 1 : i32, kind = "constant", expression = "constant(30)", bytes = "30", capacity_bytes = "16", proven_payload_bytes = "24", allocation_sites = [{file = "source.sec", line = 4 : i64, column = 9 : i64}, {file = "source.sec", line = 4 : i64, column = 9 : i64}]}]} {
    return
  }
}
// CHECK: must have distinct source positions

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @unknown_bad_bytes() attributes {sec.arena_demand_summary = [{domain = 1 : i32, kind = "unknown", expression = "unknown(call)", bytes = "bad"}]} {
    return
  }
}
// CHECK: constant Arena demand carries decimal bytes; unknown or unbounded demand carries none
