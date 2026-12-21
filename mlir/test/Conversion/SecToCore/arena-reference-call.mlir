// RUN: sec-mlir-opt %s --sec-lower-trivial-core | FileCheck %s
// Rules: rules/memory/reference_model.md § 13; rules/memory/arena.md §§ 51, 68;
// rules/mlir/packages/sec-mlir-dialect_package15.md § 87.
// P26-07 slice: a call whose only references are address-only Arena
// references needs no reference ABI, so it becomes func.call now; a call
// passing any other reference keeps sec.call.direct for the reference ABI.

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "calls", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @caller(
  // CHECK: call @clear(%arg0) : (!sec.ref_mut<!sec.arena>) -> ()
  // CHECK: "sec.call.direct"(%arg1) <{callee = @bump}> {sec.argument_actions = ["mutable-reference"]}
  func.func @caller(%arena: !sec.ref_mut<!sec.arena>, %value: !sec.ref_mut<i32>) {
    "sec.call.direct"(%arena) <{callee = @clear}> {sec.argument_actions = ["mutable-reference"]} : (!sec.ref_mut<!sec.arena>) -> ()
    "sec.call.direct"(%value) <{callee = @bump}> {sec.argument_actions = ["mutable-reference"]} : (!sec.ref_mut<i32>) -> ()
    return
  }
  func.func private @clear(!sec.ref_mut<!sec.arena> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.extern = false}
  func.func private @bump(!sec.ref_mut<i32> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) attributes {sec.extern = false}
}
