// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics | FileCheck %s
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md § 19: a generic
// specialization says what it is, where its template is and who demanded it.

// CHECK-LABEL: func.func private @same
// CHECK-SAME: sec.specialization = {constraints = ["T: Shown"], declared = "main.sec:3:4", name = "Same[int]", requests = [{at = "main.sec:9:5", by = ""}]}
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
func.func private @same() attributes {sec.specialization = {name = "Same[int]", declared = "main.sec:3:4", constraints = ["T: Shown"], requests = [{by = "", at = "main.sec:9:5"}]}}
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// expected-error @+1 {{sec.specialization must give a function its name, declaration, constraints and requests}}
func.func private @unnamed() attributes {sec.specialization = {name = "", declared = "main.sec:3:4", constraints = ["T: Shown"], requests = [{by = "", at = "main.sec:9:5"}]}}
}

// -----

module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// expected-error @+1 {{sec.specialization needs textual constraints and at least one request}}
func.func private @unrequested() attributes {sec.specialization = {name = "Same[int]", declared = "main.sec:3:4", constraints = ["T: Shown"], requests = []}}
}
