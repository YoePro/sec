// RUN: sec-mlir-opt %s --sec-lower-to-llvm=test-harness=true | FileCheck %s
// Rules: rules/tooling/testing.md §§ 12-19, 22.3, 36.3-36.4.
// A runtime text precedes its event: the helper reports the byte length and
// then at most 4096 bytes, four per record, from one stack slot. Expected
// (30) and actual (32) string values come before the message (28).

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "m", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["m_test.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @texts() -> (ui8 {sec.scalar_kind = "uint8"}) attributes {sec.extern = false, sec.unsafe = false, sec.test_entry = {id = 1 : i32, module = "m", name = "texts"}} {
    %t = "sec.const.string"() <{value = "abcde"}> : () -> !sec.string
    "sec.test.event"(%t, %t, %t) <{assertion = 1 : i32, kind = "expect-failed"}> : (!sec.string, !sec.string, !sec.string) -> ()
    "sec.test.event"(%t) <{assertion = 2 : i32, kind = "log"}> : (!sec.string) -> ()
    %o = "sec.const.int"() <{value = "1"}> : () -> ui8
    return %o : ui8
  }
}

// CHECK-NOT: sec.test.event
// CHECK-LABEL: llvm.func hidden @texts
// CHECK: %[[E:.*]] = llvm.mlir.constant(30 : i32)
// CHECK: llvm.call @sec.test.text(%[[E]],
// CHECK: %[[A:.*]] = llvm.mlir.constant(32 : i32)
// CHECK: llvm.call @sec.test.text(%[[A]],
// CHECK: %[[M:.*]] = llvm.mlir.constant(28 : i32)
// CHECK: llvm.call @sec.test.text(%[[M]],
// CHECK: llvm.call @sec.test.emit(
// CHECK: llvm.call @sec.test.text(
// CHECK: llvm.call @sec.test.emit(
// CHECK-LABEL: llvm.func internal @sec.test.text(
// CHECK: llvm.mlir.constant(4096 : i64)
// CHECK: llvm.icmp "ult"
// CHECK: "llvm.intr.memcpy"
