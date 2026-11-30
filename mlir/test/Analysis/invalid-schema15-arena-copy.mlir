// RUN: sec-mlir-opt %s -split-input-file --sec-verify-ownership -verify-diagnostics
// SEC-MLIR-P19 sections 6, 84, 158 ("copy Arena"): an Arena owner is move-only
// for every backing; neither a value copy nor a copy read out of a Place may
// duplicate it.

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @sink(!sec.arena) attributes {sec.function_id = "sink", sec.source_name = "sink", sec.extern = false, sec.unsafe = false}
  func.func @copy(%v: !sec.arena) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.own.copy"(%v) : (!sec.arena) -> !sec.arena
    "sec.call.direct"(%c) <{callee = @sink}> {sec.argument_actions = ["move"]} : (!sec.arena) -> ()
    "sec.call.direct"(%v) <{callee = @sink}> {sec.argument_actions = ["move"]} : (!sec.arena) -> ()
    return
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "arenas", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func private @sink(!sec.arena) attributes {sec.function_id = "sink", sec.source_name = "sink", sec.extern = false, sec.unsafe = false}
  func.func @read(%p: !sec.place<!sec.arena, "ro">) {
    // expected-error@+1 {{copies an Arena owner, which is move-only}}
    %c = "sec.place.read"(%p) <{action = "copy-trivial"}> : (!sec.place<!sec.arena, "ro">) -> !sec.arena
    "sec.call.direct"(%c) <{callee = @sink}> {sec.argument_actions = ["move"]} : (!sec.arena) -> ()
    return
  }
}
