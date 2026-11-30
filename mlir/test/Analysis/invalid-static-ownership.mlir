// RUN: sec-mlir-opt %s -split-input-file --sec-verify-ownership -verify-diagnostics
// Rules: rules/compiler/semantic_ir.md § 28(7); MD-130 §§ 2, 6(4), MD130-43.
// Static copyability, projections and conditional cleanup never authorize extraction.

module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "int", type = si32, kind = "trivial"}]} {
  "sec.static.global"() <{initial = "7", is_mutable = true, sym_name = "global", type = si32}> {sec.static_id = 1 : i32, sec.address_taken = true} : () -> ()
  func.func @bad() {
    %root = "sec.place.static"() <{global = @global, place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : () -> !sec.place<si32, "rw">
    // expected-error@+1 {{cannot extract or discard an owned value from static storage}}
    %v = "sec.own.move_from_place"(%root) : (!sec.place<si32, "rw">) -> si32
    return
  }
}

// -----

module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "int", type = si32, kind = "trivial"}]} {
  "sec.static.global"() <{initial = "7", is_mutable = true, sym_name = "global", type = si32}> {sec.static_id = 1 : i32, sec.address_taken = true} : () -> ()
  func.func @bad() {
    %root = "sec.place.static"() <{global = @global, place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : () -> !sec.place<si32, "rw">
    // expected-error@+1 {{cannot extract or discard an owned value from static storage}}
    "sec.own.destroy_place"(%root) <{destruction_plan = "int", cause = "cleanup", if_owned}> : (!sec.place<si32, "rw">) -> ()
    return
  }
}

// -----

!aggregate = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = si32, tags = []>]>
module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "int", type = si32, kind = "trivial"}]} {
  "sec.static.global"() <{initial = "aggregate", is_mutable = true, sym_name = "global", type = !aggregate}> {sec.static_id = 1 : i32, sec.address_taken = true, sec.static_initializer = ["7"]} : () -> ()
  func.func @bad() {
    %root = "sec.place.static"() <{global = @global, place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : () -> !sec.place<!aggregate, "rw">
    %p = "sec.place.field"(%root) <{field = 0 : i32}> : (!sec.place<!aggregate, "rw">) -> !sec.place<si32, "rw">
    // expected-error@+1 {{cannot extract or discard an owned value from static storage}}
    %v = "sec.own.move_from_place"(%p) : (!sec.place<si32, "rw">) -> si32
    return
  }
}

// -----

!aggregate = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = si32, tags = []>]>
module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "int", type = si32, kind = "trivial"}]} {
  "sec.static.global"() <{initial = "aggregate", is_mutable = true, sym_name = "global", type = !aggregate}> {sec.static_id = 1 : i32, sec.address_taken = true, sec.static_initializer = ["7"]} : () -> ()
  func.func @bad() {
    %root = "sec.place.static"() <{global = @global, place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : () -> !sec.place<!aggregate, "rw">
    %p = "sec.place.field"(%root) <{field = 0 : i32}> : (!sec.place<!aggregate, "rw">) -> !sec.place<si32, "rw">
    // expected-error@+1 {{cannot extract or discard an owned value from static storage}}
    "sec.own.destroy_place"(%p) <{destruction_plan = "int", cause = "cleanup", if_owned}> : (!sec.place<si32, "rw">) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "int", type = si32, kind = "trivial"}]} {
  "sec.static.global"() <{initial = "aggregate", is_mutable = true, sym_name = "global", type = !sec.array<si32, "2">}> {sec.static_id = 1 : i32, sec.address_taken = true, sec.static_initializer = ["7", "8"]} : () -> ()
  func.func @bad() {
    %root = "sec.place.static"() <{global = @global, place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : () -> !sec.place<!sec.array<si32, "2">, "rw">
    %i = "sec.const.int"() <{value = "0"}> : () -> !sec.int
    %p = "sec.place.array_element"(%root, %i) <{bounds_kind = "proven-safe", bounds_proof = "constant"}> : (!sec.place<!sec.array<si32, "2">, "rw">, !sec.int) -> !sec.place<si32, "rw">
    // expected-error@+1 {{cannot extract or discard an owned value from static storage}}
    %v = "sec.own.move_from_place"(%p) : (!sec.place<si32, "rw">) -> si32
    return
  }
}

// -----

module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "int", type = si32, kind = "trivial"}]} {
  "sec.static.global"() <{initial = "aggregate", is_mutable = true, sym_name = "global", type = !sec.array<si32, "2">}> {sec.static_id = 1 : i32, sec.address_taken = true, sec.static_initializer = ["7", "8"]} : () -> ()
  func.func @bad() {
    %root = "sec.place.static"() <{global = @global, place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : () -> !sec.place<!sec.array<si32, "2">, "rw">
    %i = "sec.const.int"() <{value = "0"}> : () -> !sec.int
    %p = "sec.place.array_element"(%root, %i) <{bounds_kind = "proven-safe", bounds_proof = "constant"}> : (!sec.place<!sec.array<si32, "2">, "rw">, !sec.int) -> !sec.place<si32, "rw">
    // expected-error@+1 {{cannot extract or discard an owned value from static storage}}
    "sec.own.destroy_place"(%p) <{destruction_plan = "int", cause = "cleanup", if_owned}> : (!sec.place<si32, "rw">) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "int", type = si32, kind = "trivial"}]} {
  "sec.static.global"() <{initial = "variant", is_mutable = true, sym_name = "global", type = !sec.result<si32, si32>}> {sec.static_id = 1 : i32, sec.address_taken = true, sec.static_initializer = {variant = "Ok", payload = "7"}} : () -> ()
  func.func @bad() {
    %root = "sec.place.static"() <{global = @global, place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : () -> !sec.place<!sec.result<si32, si32>, "rw">
    %p = "sec.place.union_payload"(%root) <{variant = 0 : i32}> : (!sec.place<!sec.result<si32, si32>, "rw">) -> !sec.place<si32, "rw">
    // expected-error@+1 {{cannot extract or discard an owned value from static storage}}
    %v = "sec.own.move_from_place"(%p) : (!sec.place<si32, "rw">) -> si32
    return
  }
}

// -----

module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "int", type = si32, kind = "trivial"}]} {
  "sec.static.global"() <{initial = "variant", is_mutable = true, sym_name = "global", type = !sec.result<si32, si32>}> {sec.static_id = 1 : i32, sec.address_taken = true, sec.static_initializer = {variant = "Ok", payload = "7"}} : () -> ()
  func.func @bad() {
    %root = "sec.place.static"() <{global = @global, place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : () -> !sec.place<!sec.result<si32, si32>, "rw">
    %p = "sec.place.union_payload"(%root) <{variant = 0 : i32}> : (!sec.place<!sec.result<si32, si32>, "rw">) -> !sec.place<si32, "rw">
    // expected-error@+1 {{cannot extract or discard an owned value from static storage}}
    "sec.own.destroy_place"(%p) <{destruction_plan = "int", cause = "cleanup", if_owned}> : (!sec.place<si32, "rw">) -> ()
    return
  }
}

// -----

// Even an unreachable destructive fact is invalid; do not rely on folding.
module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "int", type = si32, kind = "trivial"}]} {
  "sec.static.global"() <{initial = "7", is_mutable = true, sym_name = "global", type = si32}> {sec.static_id = 1 : i32, sec.address_taken = true} : () -> ()
  func.func @unreachable() {
    cf.br ^done
  ^dead:
    %root = "sec.place.static"() <{global = @global, place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : () -> !sec.place<si32, "rw">
    // expected-error@+1 {{cannot extract or discard an owned value from static storage}}
    %v = "sec.own.move_from_place"(%root) : (!sec.place<si32, "rw">) -> si32
    return
  ^done:
    return
  }
}
