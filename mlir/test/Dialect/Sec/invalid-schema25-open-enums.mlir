// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md §§ 1, 10.

// expected-error @+1 {{open C enums require schema 25, module declares schema 21}}
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @f(!sec.enum<identity = "main::Color", underlying = ui32, representation = "open-integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Red", value = "1">]>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = true, sec.unsafe = false}
}

// -----

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // expected-error @+1 {{integer sec.enum requires bit_width = 0}}
  func.func private @f(!sec.enum<identity = "main::Color", underlying = ui32, representation = "open-integer", bitWidth = 8, cases = [#sec.enum_case<ordinal = 0, name = "Red", value = "1">]>) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = true, sec.unsafe = false}
}

// -----

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%c: ui32) -> ui32 attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["c"]} {
    // expected-error @+1 {{enum_type must be a closed !sec.enum}}
    %0 = "sec.enum.is_declared"(%c) <{enum_type = !sec.enum<identity = "main::Color", underlying = ui32, representation = "open-integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Red", value = "1">]>}> : (ui32) -> i1
    return %c : ui32
  }
}
