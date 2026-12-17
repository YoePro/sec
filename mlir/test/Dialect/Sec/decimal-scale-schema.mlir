// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics | FileCheck %s
// RUN: sec-mlir-opt %s --split-input-file --canonicalize --verify-diagnostics | FileCheck %s

// sec_mlir_dialect.md § 44(1): the non-negative scale of schema v2
// (dialect v2 § 21) is local to modules declaring schema 2; the current
// schemas accept the whole signed int32 scale (MD-066).

module attributes {sec.dialect_version = 2 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = [], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @legacy() -> !sec.decimal {
    // expected-error @+1 {{schema 2 requires a non-negative decimal scale}}
    %d = "sec.const.decimal"() <{coefficient = "5", lexeme = "5e2", scale = -2 : i32}> : () -> !sec.decimal
    return %d : !sec.decimal
  }
}

// -----

module attributes {sec.dialect_version = 2 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = [], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: @legacy_positive
  func.func @legacy_positive() -> !sec.decimal {
    // CHECK: scale = 2 : i32
    %d = "sec.const.decimal"() <{coefficient = "125", lexeme = "1.25", scale = 2 : i32}> : () -> !sec.decimal
    return %d : !sec.decimal
  }
}

// -----

module attributes {sec.dialect_version = 17 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = [], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: @current
  func.func @current() -> !sec.decimal {
    // CHECK: scale = -2 : i32
    %d = "sec.const.decimal"() <{coefficient = "5", lexeme = "5e2", scale = -2 : i32}> : () -> !sec.decimal
    return %d : !sec.decimal
  }
}

// -----

// Canonicalization keeps the observed scale: 1.50 is not normalized to 1.5.
module attributes {sec.dialect_version = 17 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = [], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.decimal_fixed_scales = {"main::Cents" = 2 : i32}} {
  // CHECK-LABEL: @folded
  func.func @folded() -> !sec.decimal {
    // CHECK: coefficient = "150", lexeme = "1.50m", scale = 2 : i32
    %d = "sec.const.decimal"() <{coefficient = "150", lexeme = "1.50m", scale = 2 : i32}> : () -> !sec.decimal
    return %d : !sec.decimal
  }
}

// -----

// expected-error @+1 {{sec.decimal_fixed_scales maps a nominal identity to its signed i32 scale}}
module attributes {sec.decimal_fixed_scales = {"main::Cents" = 2 : i64}} {
}
