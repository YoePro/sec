// RUN: not sec-mlir-opt --split-input-file --sec-verify-arenas %s 2>&1 | FileCheck %s

// P19 § 130: sec.arena_demand_summary is compile-time metadata with one
// entry per Arena domain the function creates; constant demand carries
// decimal bytes, unknown and unbounded demand none (§ 81).

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @wrong_kind() attributes {sec.arena_demand_summary = [{domain = 1 : i32, expression = "constant(8)", kind = "bounded"}]} {
    return
  }
}
// CHECK: an Arena demand summary needs a nonzero i32 domain, kind constant|unknown|unbounded and an expression

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @unknown_bytes() attributes {sec.arena_demand_summary = [{bytes = "8", domain = 1 : i32, expression = "unknown(loop)", kind = "unknown"}]} {
    return
  }
}
// CHECK: constant Arena demand carries decimal bytes; unknown or unbounded demand carries none

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @unbounded_bytes() attributes {sec.arena_demand_summary = [{bytes = "8", domain = 1 : i32, expression = "unbounded(recursion through F)", kind = "unbounded"}]} {
    return
  }
}
// CHECK: constant Arena demand carries decimal bytes; unknown or unbounded demand carries none

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @not_created() attributes {sec.arena_demand_summary = [{bytes = "8", domain = 7 : i32, expression = "constant(8)", kind = "constant"}]} {
    return
  }
}
// CHECK: summarizes an Arena domain it does not create

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // 4294967301 is 5 after truncation. It must not impersonate the created domain.
  func.func @wide_domain(%backing: !sec.slice_mut<ui8>) attributes {sec.arena_demand_summary = [{bytes = "0", domain = 4294967301 : i64, expression = "constant(0)", kind = "constant"}]} {
    %a = "sec.arena.create_borrowed"(%backing) <{state_after = 1 : i32, epoch_after = 7 : i32, backing_kind = "borrowed", growth_kind = "fixed", retained_borrow = 42 : i32, domain = 5 : i32, transition = "establish-domain", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> : (!sec.slice_mut<ui8>) -> !sec.arena
    return
  }
}
// CHECK: an Arena demand summary needs a nonzero i32 domain
