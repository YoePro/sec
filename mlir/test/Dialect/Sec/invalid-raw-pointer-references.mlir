// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/memory/raw_pointers.md §§ 17(7), 18(4), 18A, 32(7): a raw-to-safe
// conversion keeps its pointee and names the unsafe caller's contract as its
// proof; sec.raw_ptr.from_place addresses only a dereferenced reference.

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.int>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{forms a direct reference to the pointee type of a !sec.raw_ptr}}
    %0 = "sec.ref.from_raw"(%p) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "unsafe-caller-contract", address_stability = "Stable", provenance = "raw-pointer"}> : (!sec.raw_ptr<!sec.int>) -> !sec.ref<i1>
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.int>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{validity_proof must be "unsafe-caller-contract"}}
    %0 = "sec.ref.from_raw"(%p) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "lexical-borrow", address_stability = "Stable", provenance = "raw-pointer"}> : (!sec.raw_ptr<!sec.int>) -> !sec.ref<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.int>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{borrow_id and lifetime_id must be non-zero}}
    %0 = "sec.ref.from_raw"(%p) <{borrow_id = 0 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "unsafe-caller-contract", address_stability = "Stable", provenance = "raw-pointer"}> : (!sec.raw_ptr<!sec.int>) -> !sec.ref<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.int>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{takes a !sec.place and yields a !sec.raw_ptr}}
    %0 = "sec.raw_ptr.from_place"(%p) : (!sec.raw_ptr<!sec.int>) -> !sec.raw_ptr<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.place.deref"(%p) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    // expected-error @+1 {{points at the Place element type, or at the first element of a fixed array}}
    %1 = "sec.raw_ptr.from_place"(%0) : (!sec.place<!sec.int, "ro">) -> !sec.raw_ptr<i1>
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.int) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.place.value"(%p) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.int) -> !sec.place<!sec.int, "ro">
    // expected-error @+1 {{addresses the referent of a safe reference}}
    %1 = "sec.raw_ptr.from_place"(%0) : (!sec.place<!sec.int, "ro">) -> !sec.raw_ptr<!sec.int>
    return
  }
}
