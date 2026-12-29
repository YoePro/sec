// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md §§ 1, 16: the
// address of a sequence points at its element type and needs schema 25.

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.slice<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{requires schema 25}}
    %0 = "sec.slice.data_ptr"(%p) : (!sec.slice<!sec.int>) -> !sec.raw_ptr<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.slice_mut<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{takes a slice and produces a !sec.raw_ptr to its element type}}
    %0 = "sec.slice.data_ptr"(%p) : (!sec.slice_mut<!sec.int>) -> !sec.raw_ptr<ui8>
    return
  }
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.ref<!sec.dynamic_array<!sec.int>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.place.deref"(%p) : (!sec.ref<!sec.dynamic_array<!sec.int>>) -> !sec.place<!sec.dynamic_array<!sec.int>, "ro">
    // expected-error @+1 {{requires schema 25}}
    %1 = "sec.dynamic_array.data_ptr"(%0) : (!sec.place<!sec.dynamic_array<!sec.int>, "ro">) -> !sec.raw_ptr<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.ref<!sec.dynamic_array<!sec.int>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.place.deref"(%p) : (!sec.ref<!sec.dynamic_array<!sec.int>>) -> !sec.place<!sec.dynamic_array<!sec.int>, "ro">
    // expected-error @+1 {{produces a !sec.raw_ptr to the element type of the array}}
    %1 = "sec.dynamic_array.data_ptr"(%0) : (!sec.place<!sec.dynamic_array<!sec.int>, "ro">) -> !sec.raw_ptr<ui8>
    return
  }
}

