// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md § 20.

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // expected-error @+1 {{sec.shared_static must be the marker true on a mutable sec.static.global}}
  "sec.static.global"() <{initial = "3", is_mutable = false, sym_name = "a", type = !sec.int}> {sec.shared_static = true, sec.source_name = "lib::Count", sec.static_id = 1 : i32} : () -> ()
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // expected-error @+1 {{sec.shared_static must be the marker true on a mutable sec.static.global}}
  "sec.static.global"() <{initial = "3", is_mutable = true, sym_name = "a", type = !sec.int}> {sec.shared_static = false, sec.source_name = "lib::Count", sec.static_id = 1 : i32} : () -> ()
}
