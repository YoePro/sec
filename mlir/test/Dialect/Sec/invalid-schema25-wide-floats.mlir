// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md §§ 1, 17: wide
// floats need schema 25 and their whole bit pattern.

// expected-error @+1 {{f80 and f128 require schema 25, module declares schema 21}}
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @f(f80) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = true, sec.unsafe = true, sec.parameter_names = ["p"]}
}

// -----

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f() attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = []} {
    // expected-error @+1 {{a constant of 'f80' requires its hexadecimal wide_bits pattern within its format}}
    %0 = "sec.const.float"() <{bits = 1 : i64, lexeme = "0.1"}> : () -> f80
    return
  }
}

// -----

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f() attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = []} {
    // expected-error @+1 {{a constant of 'f80' requires its hexadecimal wide_bits pattern within its format}}
    %0 = "sec.const.float"() <{lexeme = "0.1", wide_bits = "0x13ffbcccccccccccccccd"}> : () -> f80
    return
  }
}

// -----

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f() attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = []} {
    // expected-error @+1 {{a constant of 'f128' requires its hexadecimal wide_bits pattern within its format}}
    %0 = "sec.const.float"() <{lexeme = "0.1", wide_bits = "123"}> : () -> f128
    return
  }
}

// -----

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f() attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = []} {
    // expected-error @+1 {{wide_bits belongs to f80 and f128}}
    %0 = "sec.const.float"() <{bits = 1 : i64, lexeme = "0.1", wide_bits = "0x1"}> : () -> f64
    return
  }
}
