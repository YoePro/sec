// RUN: sec-mlir-opt %s --sec-check-lowering-support --verify-diagnostics
// Rules: rules/memory/layout.md § 20(8): hosted, freestanding and rtos plans
// record the string descriptor; a module without a recorded profile (or with
// another one) stops at the entry gate.

module attributes {sec.target_profile = "unregistered", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @text() -> !sec.string {
    // expected-error @+1 {{the Sec MLIR -> LLVM track does not lower 'sec.const.string' yet}}
    %s = "sec.const.string"() <{value = "hi"}> : () -> !sec.string
    return %s : !sec.string
  }
}

// A named string reads the same descriptor, so it stops at the same gate.
module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @label(%l: !sec.named<"main::Label", !sec.string>) -> !sec.string {
    // expected-error @+1 {{the Sec MLIR -> LLVM track does not lower 'sec.named.convert' yet}}
    %s = "sec.named.convert"(%l) : (!sec.named<"main::Label", !sec.string>) -> !sec.string
    return %s : !sec.string
  }
}

// Runtime concatenation needs a lowered allocation context (P19/P27), so the
// LLVM track stops at the materialization even on a descriptor profile.
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @concat(%ctx: !sec.alloc_context, %s: !sec.string) -> !sec.string {
    // expected-error @+1 {{the Sec MLIR -> LLVM track does not lower 'sec.string.materialize' yet}}
    %m = "sec.string.materialize"(%ctx, %s, %s) <{segment_kinds = ["string", "string"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.string
    return %m : !sec.string
  }
}

// The payload reads feed owning dynamic arrays (P18), which the LLVM track
// does not lower yet; the gate stops at the read itself.
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @payload(%s: !sec.string, %at: !sec.uint) -> i1 {
    // expected-error @+1 {{the Sec MLIR -> LLVM track does not lower 'sec.string.byte_at' yet}}
    %h, %b, %n = "sec.string.byte_at"(%s, %at) : (!sec.string, !sec.uint) -> (i1, ui8, !sec.uint)
    return %h : i1
  }
}
