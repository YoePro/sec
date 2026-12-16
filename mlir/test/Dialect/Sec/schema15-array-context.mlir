// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics --sec-verify-allocation-contexts --sec-verify-dynamic-arrays -o /dev/null

// P19 sections 59,104,160: schema-15 array allocation carries the same
// selected SSA capability as Arena allocation. Legacy schema 14 keeps its
// original zero-context shape. Lifetime/destruction integration is exercised
// by TestPackage19ArrayArenaDestruction with the complete ownership passes.

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arrays", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "destroy::int:int", type = !sec.int, kind = "trivial"}, {id = "destroy:array:dynamic::int:int", type = !sec.dynamic_array<!sec.int>, kind = "dynamic-array", element = "destroy::int:int", backing = ["end-domain", "reclaim-per-allocation-plan"]}]} {
  func.func @propagated(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}) attributes {sec.requires_allocation_context = true} {
    %a, %failed, %reason = "sec.dynamic_array.allocate"(%ctx) <{count = "4", transition = "establish-domain", domain = 1 : i32, allocation = 1 : i32, allocation_context = 1 : i32, origin = "Allocator", relation = "Owned", authority = "OwningValue", reclamation = 1 : i32, stability = "Movable", space = "ordinary"}> : (!sec.alloc_context) -> (!sec.dynamic_array<!sec.int>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %failed, ^failure, ^success
  ^failure:
    return
  ^success:
    return
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arrays", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "destroy::int:int", type = !sec.int, kind = "trivial"}, {id = "destroy:array:dynamic::int:int", type = !sec.dynamic_array<!sec.int>, kind = "dynamic-array", element = "destroy::int:int", backing = ["end-domain", "reclaim-per-allocation-plan"]}]} {
  func.func @missing(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}) attributes {sec.requires_allocation_context = true} {
    // expected-error @+1 {{requires a selected allocation context}}
    %a, %failed, %reason = "sec.dynamic_array.allocate"() <{count = "4", transition = "establish-domain", domain = 1 : i32, allocation = 1 : i32, allocation_context = 1 : i32, origin = "Allocator", relation = "Owned", authority = "OwningValue", reclamation = 1 : i32, stability = "Movable", space = "ordinary"}> : () -> (!sec.dynamic_array<!sec.int>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %failed, ^failure, ^success
  ^failure:
    return
  ^success:
    return
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arrays", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "destroy::int:int", type = !sec.int, kind = "trivial"}, {id = "destroy:array:dynamic::int:int", type = !sec.dynamic_array<!sec.int>, kind = "dynamic-array", element = "destroy::int:int", backing = ["end-domain", "reclaim-per-allocation-plan"]}]} {
  func.func @wrong_type(%ctx: i32) {
    // expected-error @+1 {{selected allocation context requires schema 15 and !sec.alloc_context}}
    %a, %failed, %reason = "sec.dynamic_array.allocate"(%ctx) <{count = "4", transition = "establish-domain", domain = 1 : i32, allocation = 1 : i32, allocation_context = 1 : i32, origin = "Allocator", relation = "Owned", authority = "OwningValue", reclamation = 1 : i32, stability = "Movable", space = "ordinary"}> : (i32) -> (!sec.dynamic_array<!sec.int>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %failed, ^failure, ^success
  ^failure:
    return
  ^success:
    return
  }
}

// -----

// expected-error @+1 {{Arena and allocation-context types require schema 15, module declares schema 14}}
module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arrays", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.destruction_plans = [{id = "destroy::int:int", type = !sec.int, kind = "trivial"}, {id = "destroy:array:dynamic::int:int", type = !sec.dynamic_array<!sec.int>, kind = "dynamic-array", element = "destroy::int:int", backing = ["end-domain", "reclaim-per-allocation-plan"]}]} {
  func.func @old_schema(%ctx: !sec.alloc_context {sec.hidden_allocation_context = true}) attributes {sec.requires_allocation_context = true} {
    %a, %failed, %reason = "sec.dynamic_array.allocate"(%ctx) <{count = "4", transition = "establish-domain", domain = 1 : i32, allocation = 1 : i32, allocation_context = 1 : i32, origin = "Allocator", relation = "Owned", authority = "OwningValue", reclamation = 1 : i32, stability = "Movable", space = "ordinary"}> : (!sec.alloc_context) -> (!sec.dynamic_array<!sec.int>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %failed, ^failure, ^success
  ^failure:
    return
  ^success:
    return
  }
}
