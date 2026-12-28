// RUN: sec-mlir-opt %s -split-input-file -verify-diagnostics

// sec_mlir_dialect_v14.md sections 13E-13F: a growth step has exactly one
// element count, and the placement of an inserted element is guarded.

module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arrays", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "destroy::int:int", type = !sec.int, kind = "trivial"}, {id = "destroy:array:dynamic::int:int", type = !sec.dynamic_array<!sec.int>, kind = "dynamic-array", element = "destroy::int:int", backing = ["end-domain", "reclaim-per-allocation-plan"]}]} {
  func.func @both(%n: !sec.uint) {
    %e = "sec.dynamic_array.empty"() : () -> !sec.dynamic_array<!sec.int>
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "values", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.dynamic_array<!sec.int>>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.int>>) -> !sec.place<!sec.dynamic_array<!sec.int>, "rw">
    "sec.own.initialize_place"(%p, %e) : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">, !sec.dynamic_array<!sec.int>) -> ()
    // expected-error@+1 {{requires either a constant element count or a runtime one}}
    %spare = "sec.dynamic_array.has_capacity"(%p, %n) <{count = "1"}> : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">, !sec.uint) -> i1
    return
  }
}

// -----

module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arrays", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "destroy::int:int", type = !sec.int, kind = "trivial"}, {id = "destroy:array:dynamic::int:int", type = !sec.dynamic_array<!sec.int>, kind = "dynamic-array", element = "destroy::int:int", backing = ["end-domain", "reclaim-per-allocation-plan"]}]} {
  func.func @neither(%n: !sec.uint) {
    %e = "sec.dynamic_array.empty"() : () -> !sec.dynamic_array<!sec.int>
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "values", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.dynamic_array<!sec.int>>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.int>>) -> !sec.place<!sec.dynamic_array<!sec.int>, "rw">
    "sec.own.initialize_place"(%p, %e) : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">, !sec.dynamic_array<!sec.int>) -> ()
    // expected-error@+1 {{requires either a constant element count or a runtime one}}
    %spare = "sec.dynamic_array.has_capacity"(%p) : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">) -> i1
    return
  }
}

// -----

module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arrays", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "destroy::int:int", type = !sec.int, kind = "trivial"}, {id = "destroy:array:dynamic::int:int", type = !sec.dynamic_array<!sec.int>, kind = "dynamic-array", element = "destroy::int:int", backing = ["end-domain", "reclaim-per-allocation-plan"]}]} {
  func.func @signed(%n: !sec.int) {
    %e = "sec.dynamic_array.empty"() : () -> !sec.dynamic_array<!sec.int>
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "values", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.dynamic_array<!sec.int>>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.int>>) -> !sec.place<!sec.dynamic_array<!sec.int>, "rw">
    "sec.own.initialize_place"(%p, %e) : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">, !sec.dynamic_array<!sec.int>) -> ()
    // expected-error@+1 {{takes a runtime element count of type uint}}
    %spare = "sec.dynamic_array.has_capacity"(%p, %n) : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">, !sec.int) -> i1
    return
  }
}

// -----

module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arrays", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "destroy::int:int", type = !sec.int, kind = "trivial"}, {id = "destroy:array:dynamic::int:int", type = !sec.dynamic_array<!sec.int>, kind = "dynamic-array", element = "destroy::int:int", backing = ["end-domain", "reclaim-per-allocation-plan"]}]} {
  func.func @grow_neither(%n: !sec.uint) {
    %e = "sec.dynamic_array.empty"() : () -> !sec.dynamic_array<!sec.int>
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "values", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.dynamic_array<!sec.int>>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.int>>) -> !sec.place<!sec.dynamic_array<!sec.int>, "rw">
    "sec.own.initialize_place"(%p, %e) : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">, !sec.dynamic_array<!sec.int>) -> ()
    // expected-error@+1 {{requires either a constant element count or a runtime one}}
    %failed, %reason = "sec.dynamic_array.grow_backing"(%p) <{transition = "establish-domain", domain = 1 : i32, allocation = 1 : i32, allocation_context = 1 : i32, origin = "Allocator", relation = "Owned", authority = "OwningValue", reclamation = 1 : i32, stability = "Movable", space = "ordinary"}> : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">) -> (i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    return
  }
}

// -----

module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arrays", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "destroy::int:int", type = !sec.int, kind = "trivial"}, {id = "destroy:array:dynamic::int:int", type = !sec.dynamic_array<!sec.int>, kind = "dynamic-array", element = "destroy::int:int", backing = ["end-domain", "reclaim-per-allocation-plan"]}]} {
  func.func @unguarded(%n: !sec.uint) {
    %e = "sec.dynamic_array.empty"() : () -> !sec.dynamic_array<!sec.int>
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "values", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.dynamic_array<!sec.int>>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.int>>) -> !sec.place<!sec.dynamic_array<!sec.int>, "rw">
    "sec.own.initialize_place"(%p, %e) : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">, !sec.dynamic_array<!sec.int>) -> ()
    // expected-error@+1 {{requires its runtime index_in_bounds guard}}
    "sec.dynamic_array.move_last"(%p, %n) <{index_signed = false, bounds_kind = "runtime-check", bounds_proof = "none"}> : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">, !sec.uint) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arrays", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "destroy::int:int", type = !sec.int, kind = "trivial"}, {id = "destroy:array:dynamic::int:int", type = !sec.dynamic_array<!sec.int>, kind = "dynamic-array", element = "destroy::int:int", backing = ["end-domain", "reclaim-per-allocation-plan"]}]} {
  func.func @not_an_index(%n: !sec.rune) {
    %e = "sec.dynamic_array.empty"() : () -> !sec.dynamic_array<!sec.int>
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "values", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!sec.dynamic_array<!sec.int>>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!sec.dynamic_array<!sec.int>>) -> !sec.place<!sec.dynamic_array<!sec.int>, "rw">
    "sec.own.initialize_place"(%p, %e) : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">, !sec.dynamic_array<!sec.int>) -> ()
    // expected-error@+1 {{requires a built-in integer index}}
    "sec.dynamic_array.move_last"(%p, %n) <{index_signed = false, bounds_kind = "runtime-check", bounds_proof = "guarded"}> : (!sec.place<!sec.dynamic_array<!sec.int>, "rw">, !sec.rune) -> ()
    return
  }
}
