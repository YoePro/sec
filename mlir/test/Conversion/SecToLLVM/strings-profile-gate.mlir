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

!serr = !sec.union<identity = "core::StringError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfBounds", kind = "empty", fields = []>]>

// Runtime concatenation over string, char and rune segments and bool or
// integer, float and decimal builtin-formatted segments lowers through the
// hosted implicit Arena under either policy (allocation.md § 28A(4)); a
// 128-bit integer or a slice sequence still stops at the gate.
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @concat(%ctx: !sec.alloc_context, %s: !sec.string) -> !sec.string {
    %m = "sec.string.materialize"(%ctx, %s, %s) <{segment_kinds = ["string", "string"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.string
    return %m : !sec.string
  }
  func.func @rune(%ctx: !sec.alloc_context, %s: !sec.string, %r: !sec.rune, %c: !sec.char) -> !sec.string {
    %m = "sec.string.materialize"(%ctx, %s, %r, %c) <{segment_kinds = ["string", "rune", "char"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string, !sec.rune, !sec.char) -> !sec.string
    return %m : !sec.string
  }
  func.func @formatted(%ctx: !sec.alloc_context, %s: !sec.string, %b: i1, %n: !sec.int) -> !sec.result<!sec.string, !serr> {
    %m = "sec.string.materialize"(%ctx, %s, %b, %n) <{segment_kinds = ["string", "builtin-formatted", "builtin-formatted"], formatters = ["", "CKM-TOSTRING-BOOL", "CKM-TOSTRING-SIGNED-INTEGER"], failure = "try"}> : (!sec.alloc_context, !sec.string, i1, !sec.int) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
  func.func @real(%ctx: !sec.alloc_context, %s: !sec.string, %f: f64, %d: !sec.decimal) -> !sec.result<!sec.string, !serr> {
    %m = "sec.string.materialize"(%ctx, %s, %f, %d) <{segment_kinds = ["string", "builtin-formatted", "builtin-formatted"], formatters = ["", "CKM-TOSTRING-FLOAT", "CKM-TOSTRING-DECIMAL"], failure = "try"}> : (!sec.alloc_context, !sec.string, f64, !sec.decimal) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
  func.func @wide(%ctx: !sec.alloc_context, %s: !sec.string, %d: !sec.decimal128) -> !sec.result<!sec.string, !serr> {
    %m = "sec.string.materialize"(%ctx, %s, %d) <{segment_kinds = ["string", "builtin-formatted"], formatters = ["", "CKM-TOSTRING-DECIMAL"], failure = "try"}> : (!sec.alloc_context, !sec.string, !sec.decimal128) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
  func.func @sequences(%ctx: !sec.alloc_context, %c: !sec.array<!sec.char, "3">, %r: !sec.array<!sec.rune, "2">) -> !sec.result<!sec.string, !serr> {
    %m = "sec.string.materialize"(%ctx, %c, %r) <{segment_kinds = ["builtin-formatted", "builtin-formatted"], formatters = ["CKM-TOSTRING-CHAR-SEQUENCE", "CKM-TOSTRING-RUNE-SEQUENCE"], failure = "try"}> : (!sec.alloc_context, !sec.array<!sec.char, "3">, !sec.array<!sec.rune, "2">) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
  func.func @slice(%ctx: !sec.alloc_context, %r: !sec.slice<!sec.rune>) -> !sec.result<!sec.string, !serr> {
    // expected-error @+1 {{the Sec MLIR -> LLVM track does not lower 'sec.string.materialize' yet}}
    %m = "sec.string.materialize"(%ctx, %r) <{segment_kinds = ["builtin-formatted"], formatters = ["CKM-TOSTRING-RUNE-SEQUENCE"], failure = "try"}> : (!sec.alloc_context, !sec.slice<!sec.rune>) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
  func.func @int128(%ctx: !sec.alloc_context, %s: !sec.string, %n: si128) -> !sec.result<!sec.string, !serr> {
    // expected-error @+1 {{the Sec MLIR -> LLVM track does not lower 'sec.string.materialize' yet}}
    %m = "sec.string.materialize"(%ctx, %s, %n) <{segment_kinds = ["string", "builtin-formatted"], formatters = ["", "CKM-TOSTRING-SIGNED-INTEGER"], failure = "try"}> : (!sec.alloc_context, !sec.string, si128) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
  func.func @wrongcarrier(%ctx: !sec.alloc_context, %s: !sec.string, %b: i1) -> !sec.result<!sec.string, !serr> {
    // expected-error @+1 {{the Sec MLIR -> LLVM track does not lower 'sec.string.materialize' yet}}
    %m = "sec.string.materialize"(%ctx, %s, %b) <{segment_kinds = ["string", "builtin-formatted"], formatters = ["", "CKM-TOSTRING-SIGNED-INTEGER"], failure = "try"}> : (!sec.alloc_context, !sec.string, i1) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
}

// An unregistered profile has no descriptor, so even the panic policy stops.
module attributes {sec.target_profile = "unregistered", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @unregistered(%ctx: !sec.alloc_context, %s: !sec.string) -> !sec.string {
    // expected-error @+1 {{the Sec MLIR -> LLVM track does not lower 'sec.string.materialize' yet}}
    %m = "sec.string.materialize"(%ctx, %s, %s) <{segment_kinds = ["string", "string"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.string
    return %m : !sec.string
  }
}

// The payload reads walk the recorded descriptor, so an unregistered
// profile stops at the read itself.
module attributes {sec.target_profile = "unregistered", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @payload(%s: !sec.string, %at: !sec.uint) -> i1 {
    // expected-error @+1 {{the Sec MLIR -> LLVM track does not lower 'sec.string.byte_at' yet}}
    %h, %b, %n = "sec.string.byte_at"(%s, %at) : (!sec.string, !sec.uint) -> (i1, ui8, !sec.uint)
    return %h : i1
  }
}
