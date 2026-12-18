// RUN: sec-mlir-opt %s -split-input-file -verify-diagnostics --sec-resolve-layouts --sec-lower-value-representations --sec-verify-resolved-layouts
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md §§ 31, 35, 41;
// rules/mlir/lowering-versions/sec_mlir_lowering_v20.md §§ 2, 13: one plan
// has one complete layout per type, a Place carries the layout of the type
// it denotes, and sec.repr_deferred is a typed reason on a Place operation.

// expected-error@+1 {{sec.layouts has two complete records, L1 and L2, for '!sec.int'}}
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.int}, L2 = {admission = "trivial", align = 4 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = !sec.int}}} {
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 1 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 1 : i64, stride = 1 : i64, type = i1}}} {
  func.func @wrong_place_layout(%p: !sec.place<!sec.int, "ro">) -> !sec.int {
    // expected-error@+1 {{carries layout L1 of 'i1', not of its result type}}
    %x = "sec.place.read"(%p) <{action = "copy-trivial"}> {sec.layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">} : (!sec.place<!sec.int, "ro">) -> !sec.int
    return %x : !sec.int
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @unknown_reason(%p: !sec.place<!sec.int, "ro">) -> !sec.int {
    // expected-error@+1 {{sec.repr_deferred is no-layout, zero-length-array, no-dominating-guard or validating-load}}
    %x = "sec.place.read"(%p) <{action = "copy-trivial"}> {sec.repr_deferred = "later"} : (!sec.place<!sec.int, "ro">) -> !sec.int
    return %x : !sec.int
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @not_a_place_operation() -> !sec.int {
    // expected-error@+1 {{sec.repr_deferred marks only a Place projection, read or write}}
    %x = "sec.const.int"() <{value = "0"}> {sec.repr_deferred = "no-layout"} : () -> !sec.int
    return %x : !sec.int
  }
}

// -----

module attributes {sec.dialect_version = 19 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @before_schema_20(%p: !sec.place<!sec.int, "ro">) -> !sec.int {
    // expected-error@+1 {{sec.repr_deferred requires a schema-20 module}}
    %x = "sec.place.read"(%p) <{action = "copy-trivial"}> {sec.repr_deferred = "no-layout"} : (!sec.place<!sec.int, "ro">) -> !sec.int
    return %x : !sec.int
  }
}
