// RUN: sec-mlir-opt %s -split-input-file -verify-diagnostics -o /dev/null
// Rules: rules/mlir/packages/sec-mlir-dialect_package16.md §§39,114;
// rules/mlir/dialect-versions/sec_mlir_dialect_v13.md section 28.
// From schema 13 a mutable slice moves into a struct; it is still never copied.
!field = !sec.slice_mut<si32>
!holder = !sec.struct<identity = "main::Views", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "Data", type = !field, tags = []>]>
module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "slice-aggregate", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @direct_construct(%holder: !holder, %field: !field) {
    // expected-error@+1 {{cannot copy a mutable slice into a struct field}}
    %new = "sec.struct.construct"(%field) <{field_actions = ["copy-trivial"], field_origins = ["explicit"]}> : (!field) -> !holder
    return
  }
  func.func @moved(%field: !field) {
    %new = "sec.struct.construct"(%field) <{field_actions = ["construct-direct"], field_origins = ["explicit"]}> : (!field) -> !holder
    return
  }
}
