// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md §§ 1, 9: a view
// adds or removes the pointee of one raw pointer and never changes it.

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<none>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{requires schema 25}}
    %0 = "sec.raw_ptr.view"(%p) : (!sec.raw_ptr<none>) -> !sec.raw_ptr<!sec.int>
    return
  }
}

// -----

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<!sec.int>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{changes between !sec.raw_ptr<none> and a !sec.raw_ptr with a pointee}}
    %0 = "sec.raw_ptr.view"(%p) : (!sec.raw_ptr<!sec.int>) -> !sec.raw_ptr<ui8>
    return
  }
}

// -----

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<none>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{changes between !sec.raw_ptr<none> and a !sec.raw_ptr with a pointee}}
    %0 = "sec.raw_ptr.view"(%p) : (!sec.raw_ptr<none>) -> !sec.raw_ptr<none>
    return
  }
}

// -----

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.raw_ptr<none>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{changes between !sec.raw_ptr<none> and a !sec.raw_ptr with a pointee}}
    %0 = "sec.raw_ptr.view"(%p) : (!sec.raw_ptr<none>) -> !sec.uint
    return
  }
}
