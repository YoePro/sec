// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/platform/volatile.md §§ 14-15, 37: one access of the exact width.

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<ui32>) attributes {sec.function_id = "main::f(RawPtr)", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{requires the exact width of its pointee}}
    %0 = "sec.volatile.read"(%p) {access_bytes = 2 : i32} : (!sec.raw_ptr<ui32>) -> ui32
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<ui32>) attributes {sec.function_id = "main::f(RawPtr)", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{requires one access of 1, 2, 4 or 8 bytes}}
    %0 = "sec.volatile.read"(%p) {access_bytes = 3 : i32} : (!sec.raw_ptr<ui32>) -> ui32
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<ui32>) attributes {sec.function_id = "main::f(RawPtr)", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{must move the pointee type}}
    %0 = "sec.volatile.read"(%p) {access_bytes = 4 : i32} : (!sec.raw_ptr<ui32>) -> ui16
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.string>) attributes {sec.function_id = "main::f(RawPtr)", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{requires a pointee with one physical access}}
    %0 = "sec.volatile.read"(%p) {access_bytes = 8 : i32} : (!sec.raw_ptr<!sec.string>) -> !sec.string
    return
  }
}
