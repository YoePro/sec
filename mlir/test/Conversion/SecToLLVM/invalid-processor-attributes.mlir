// RUN: sec-mlir-opt %s --split-input-file --sec-lower-to-llvm=entry= --verify-diagnostics
// Malformed selected processor facts fail rather than disappearing at the
// boundary that strips Sec metadata. Rules: sec_mlir_dialect_v20.md § 1.
// expected-error @+1 {{sec.processor_cpu must be a nonempty selected processor string}}
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.processor_cpu = 42 : i64} {
}

// -----

// expected-error @+1 {{sec.processor_features must be a nonempty selected processor string}}
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.processor_features = ""} {
}

// -----

// expected-error @+1 {{sec.processor_tune must be a nonempty selected processor string}}
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.processor_tune = false} {
}
