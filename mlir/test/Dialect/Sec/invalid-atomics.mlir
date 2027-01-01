// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/concurrency/atomics.md §§ 7-9, 13, 20, 24(1), 40;
// rules/mlir/dialect-versions/sec_mlir_dialect_v20.md § 16.

module attributes {sec.dialect_version = 19 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f() attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = []} {
    // expected-error @+1 {{atomic operations require schema 20}}
    "sec.atomic.fence"() {order = "SeqCst"} : () -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f() attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = []} {
    // expected-error @+1 {{does not allow the order "Relaxed"}}
    "sec.atomic.fence"() {order = "Relaxed"} : () -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.ref<!sec.atomic<ui64>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %v: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "v"]} {
    // expected-error @+1 {{does not allow the order "Release"}}
    %0 = "sec.atomic.load"(%p) {order = "Release"} : (!sec.ref<!sec.atomic<ui64>>) -> ui64
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.ref<!sec.atomic<ui64>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %v: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "v"]} {
    // expected-error @+1 {{does not allow the order "AcqRel"}}
    "sec.atomic.store"(%p, %v) {order = "AcqRel"} : (!sec.ref<!sec.atomic<ui64>>, ui64) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.ref<!sec.atomic<ui64>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %v: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "v"]} {
    // expected-error @+1 {{does not allow the order "Weak"}}
    "sec.atomic.store"(%p, %v) {order = "Weak"} : (!sec.ref<!sec.atomic<ui64>>, ui64) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.ref<!sec.atomic<ui64>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %v: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "v"]} {
    // expected-error @+1 {{does not allow the failure order "Release"}}
    %0 = "sec.atomic.compare_exchange"(%p, %v, %v) {success_order = "SeqCst", failure_order = "Release"} : (!sec.ref<!sec.atomic<ui64>>, ui64, ui64) -> !sec.union<identity = "core::CompareExchangeResult<ui64>", typeArguments = [ui64], variants = [#sec.union_variant<index = 0, name = "Exchanged", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "NotExchanged", kind = "single", payload = ui64, fields = []>]>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.ref<!sec.atomic<ui64>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %v: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "v"]} {
    // expected-error @+1 {{yields Exchanged without payload and NotExchanged with the element type}}
    %0 = "sec.atomic.compare_exchange"(%p, %v, %v) {success_order = "SeqCst", failure_order = "SeqCst"} : (!sec.ref<!sec.atomic<ui64>>, ui64, ui64) -> !sec.union<identity = "core::CompareExchangeResult<ui32>", typeArguments = [ui32], variants = [#sec.union_variant<index = 0, name = "Exchanged", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "NotExchanged", kind = "single", payload = ui32, fields = []>]>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.ref<!sec.atomic<ui64>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %v: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "v"]} {
    // expected-error @+1 {{has unknown operation "FetchMax"}}
    %0 = "sec.atomic.rmw"(%p, %v) {access = "FetchMax", order = "SeqCst"} : (!sec.ref<!sec.atomic<ui64>>, ui64) -> ui64
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.ref<!sec.atomic<i1>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %v: i1) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "v"]} {
    // expected-error @+1 {{fetch operations require an integer element}}
    %0 = "sec.atomic.rmw"(%p, %v) {access = "FetchOr", order = "SeqCst"} : (!sec.ref<!sec.atomic<i1>>, i1) -> i1
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.ref<!sec.atomic<ui64>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %v: ui64, %w: ui32) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "v", "w"]} {
    // expected-error @+1 {{requires values of the atomic element type}}
    "sec.atomic.store"(%p, %w) {order = "SeqCst"} : (!sec.ref<!sec.atomic<ui64>>, ui32) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%p: !sec.ref<ui64> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p"]} {
    // expected-error @+1 {{requires a Place or a reference of !sec.atomic}}
    %0 = "sec.atomic.load"(%p) {order = "SeqCst"} : (!sec.ref<ui64>) -> ui64
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%v: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["v"]} {
    // expected-error @+1 {{yields the !sec.atomic of its value type}}
    %0 = "sec.atomic.new"(%v) : (ui64) -> !sec.atomic<ui32>
    return
  }
}

// -----

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%v: ui64) attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["v"]} {
    // expected-error @+1 {{sec.atomic requires a bool, integer, integer-backed enum or raw-pointer element}}
    %0 = "sec.atomic.new"(%v) : (ui64) -> !sec.atomic<f64>
    return
  }
}
