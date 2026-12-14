// RUN: not sec-mlir-opt %s -split-input-file --sec-verify-arenas -o /dev/null 2>&1 | FileCheck %s

// P19 sections 21-22, 158: both New and Alloc reject owning Arena subobjects,
// even without a destruction-plan table. References and zero arrays are
// checked separately as non-owning/empty counterexamples.

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %c, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!sec.arena>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %n = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %c, %f, %e = "sec.arena.alloc"(%p, %n) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">, !sec.uint) -> (!sec.slice_mut<!sec.arena>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %c, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!named>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %n = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %c, %f, %e = "sec.arena.alloc"(%p, %n) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">, !sec.uint) -> (!sec.slice_mut<!named>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %c, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!distinct>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %n = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %c, %f, %e = "sec.arena.alloc"(%p, %n) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">, !sec.uint) -> (!sec.slice_mut<!distinct>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %c, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!one>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %n = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %c, %f, %e = "sec.arena.alloc"(%p, %n) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">, !sec.uint) -> (!sec.slice_mut<!one>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %c, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!holder>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %n = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %c, %f, %e = "sec.arena.alloc"(%p, %n) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">, !sec.uint) -> (!sec.slice_mut<!holder>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %c, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!result>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %n = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %c, %f, %e = "sec.arena.alloc"(%p, %n) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">, !sec.uint) -> (!sec.slice_mut<!result>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %c, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!union>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %n = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %c, %f, %e = "sec.arena.alloc"(%p, %n) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">, !sec.uint) -> (!sec.slice_mut<!union>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %c, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!nested>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----

!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %n = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %c, %f, %e = "sec.arena.alloc"(%p, %n) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">, !sec.uint) -> (!sec.slice_mut<!nested>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

// -----
!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %c, %f, %e = "sec.arena.new"(%p) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">) -> (!sec.ref_mut<!sec.arena>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}


// -----
!named = !sec.named<"main::Pool", !sec.arena>
!distinct = !sec.distinct<"main::Separate", !sec.arena>
!one = !sec.array<!sec.arena, "1">
!zero = !sec.array<!sec.arena, "0">
!holder = !sec.struct<identity = "main::Holder", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "pool", type = !sec.arena, tags = []>]>
!result = !sec.result<!sec.int, !holder>
!union = !sec.union<identity = "main::Choice", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Pool", kind = "single", payload = !named, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
!nested = !sec.array<!result, "2">

// CHECK: allocates an element that needs destruction; an Arena never runs element destructors
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["source.sec"]} {
  func.func @allocate(%r: !sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) {
    %p = "sec.place.deref"(%r) : (!sec.ref_mut<!sec.arena>) -> !sec.place<!sec.arena, "rw">
    %n = "sec.const.int"() <{value = "1"}> : () -> !sec.uint
    %c, %f, %e = "sec.arena.alloc"(%p, %n) <{state_before = 1 : i32, state_after = 2 : i32, epoch_before = 1 : i32, epoch_after = 1 : i32, backing_kind = "caller-supplied", growth_kind = "caller-supplied", capacity_plan = "caller-supplied", layout_plan = "resolved-layout", default_plan = "canonical-default", failure_atomic, domain = 1 : i32, transition = "none", origin = "Arena", relation = "Borrowed", authority = "ExternalOwner", stability = "Stable", space = "ordinary"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "dynamic-epoch", invalidation_domain = 1 : i32, epoch_dependency = 1 : i32, address_stability = "Stable", provenance = "arena"}} : (!sec.place<!sec.arena, "rw">, !sec.uint) -> (!sec.slice_mut<!sec.arena>, i1, !sec.enum<identity = "core::AllocationError", underlying = !sec.uint, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "OutOfMemory", value = "0">, #sec.enum_case<ordinal = 1, name = "Unsupported", value = "1">, #sec.enum_case<ordinal = 2, name = "InvalidSize", value = "2">, #sec.enum_case<ordinal = 3, name = "InvalidAlignment", value = "3">]>)
    cf.cond_br %f, ^bb1, ^bb2
  ^bb1:
    return
  ^bb2:
    return
  }
}

