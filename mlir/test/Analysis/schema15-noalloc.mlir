// RUN: sec-mlir-opt %s --sec-verify-allocation-contexts | sec-mlir-opt --sec-verify-allocation-contexts | FileCheck %s
// Rules: P19 sections 51-62,130; attributes.md sections 55-59.
// CHECK: sec.no_alloc = true
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @trusted() attributes {sec.extern = true, sec.may_allocate = "allocation-free", sec.no_alloc = true}
  func.func @inferred() attributes {sec.extern = false, sec.may_allocate = "allocation-free"} {
    "sec.call.foreign"() <{callee = @trusted}> {sec.argument_actions = []} : () -> ()
    return
  }
  func.func @recursive() attributes {sec.extern = false, sec.may_allocate = "allocation-free", sec.no_alloc = true} {
    "sec.call.direct"() <{callee = @recursive}> {sec.argument_actions = []} : () -> ()
    return
  }
  func.func @root() attributes {sec.extern = false, sec.may_allocate = "allocation-free", sec.no_alloc = true} {
    "sec.call.direct"() <{callee = @inferred}> {sec.argument_actions = []} : () -> ()
    return
  }
}
