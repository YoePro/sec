// RUN: not sec-mlir-opt %s -split-input-file -o /dev/null 2>&1 | FileCheck %s

// A received Arena (another function's by-value Arena) owns its domain and
// the backing its creator gave it: it names its growth as received, is
// Owned, retains no loan and names the provider its backing may return
// through; it is never created here and allocates only under its run-time
// policy (capacity plan "received").
// Rules: rules/memory/arena.md §§ 43-46; rules/mlir/packages/sec-mlir-dialect_package19.md §§ 110-117.

// CHECK: received backing only allocates under its run-time policy, observes, resets or ends an owned domain
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @growth(%a: !sec.arena) {
    "sec.arena.release"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, backing_kind = "received", growth_kind = "fixed", provider_plan = "absent", relation = "Owned", dependency_proof = "sema-dependency-check", domain = 1 : i32, transition = "end-domain", origin = "Arena", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    return
  }
}

// -----

// CHECK: received backing only allocates under its run-time policy, observes, resets or ends an owned domain
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @borrowed(%a: !sec.arena) {
    "sec.arena.release"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, backing_kind = "received", growth_kind = "received", provider_plan = "absent", relation = "Borrowed", dependency_proof = "sema-dependency-check", domain = 1 : i32, transition = "end-domain", origin = "Arena", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    return
  }
}

// -----

// CHECK: received backing only allocates under its run-time policy, observes, resets or ends an owned domain
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @loan(%a: !sec.arena) {
    "sec.arena.release"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, backing_kind = "received", growth_kind = "received", provider_plan = "absent", retained_borrow = 3 : i32, relation = "Owned", dependency_proof = "sema-dependency-check", domain = 1 : i32, transition = "end-domain", origin = "Arena", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    return
  }
}

// -----

// CHECK: received backing only allocates under its run-time policy, observes, resets or ends an owned domain
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @provider(%a: !sec.arena) {
    "sec.arena.release"(%a) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, backing_kind = "received", growth_kind = "received", relation = "Owned", dependency_proof = "sema-dependency-check", domain = 1 : i32, transition = "end-domain", origin = "Arena", authority = "OwningValue", stability = "Stable", space = "ordinary"}> : (!sec.arena) -> ()
    return
  }
}
