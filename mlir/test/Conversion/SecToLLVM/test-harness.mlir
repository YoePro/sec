// RUN: sec-mlir-opt %s --sec-lower-to-llvm=test-harness=true | FileCheck %s
// Rules: rules/tooling/testing.md §§ 27.3-27.4, 32, 33.1-33.4, 35.4, 36.
// The static harness runs every test entry once in TestId order and writes
// fixed 16-byte {kind, TestId, AssertionId, payload} records to fd 3.

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "m", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["m_test.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @second() -> (ui8 {sec.scalar_kind = "uint8"}) attributes {sec.test_entry = {id = 2 : i32, module = "m", name = "second"}} {
    %e = "sec.const.int"() <{value = "7"}> : () -> si64
    "sec.test.event"(%e) <{assertion = 3 : i32, kind = "unexpected-error"}> : (si64) -> ()
    %o = "sec.const.int"() <{value = "1"}> : () -> ui8
    return %o : ui8
  }
  func.func @first() -> (ui8 {sec.scalar_kind = "uint8"}) attributes {sec.test_entry = {id = 1 : i32, module = "m", name = "first"}} {
    "sec.test.event"() <{assertion = 1 : i32, kind = "skip"}> : () -> ()
    %o = "sec.const.int"() <{value = "2"}> : () -> ui8
    return %o : ui8
  }
}

// CHECK-NOT: sec.test.event
// CHECK-NOT: sec.test_event_sink
// CHECK-LABEL: llvm.func hidden @second
// CHECK-DAG: %[[UE:.*]] = llvm.mlir.constant(21 : i32)
// CHECK-DAG: %[[T2:.*]] = llvm.mlir.constant(2 : i32)
// CHECK-DAG: %[[A3:.*]] = llvm.mlir.constant(3 : i32)
// CHECK-DAG: %[[ID:.*]] = llvm.mlir.constant(7 : i32)
// CHECK: llvm.call @sec.test.emit(%[[UE]], %[[T2]], %[[A3]], %[[ID]])
// CHECK-LABEL: llvm.func hidden @first
// CHECK: llvm.mlir.constant(19 : i32)
// CHECK: llvm.call @sec.test.emit
// CHECK-LABEL: llvm.func internal @sec.test.emit
// CHECK: llvm.alloca
// CHECK: %[[FD:.*]] = llvm.mlir.constant(3 : i32)
// CHECK: %[[SIZE:.*]] = llvm.mlir.constant(16 : i64)
// CHECK: llvm.call @write(%[[FD]], %{{.*}}, %[[SIZE]])
// CHECK-LABEL: llvm.func @main() -> i32
// CHECK: llvm.call @sec.test.emit
// CHECK: %[[OPEN:.*]] = llvm.call @sec.test.gate()
// CHECK: llvm.cond_br %[[OPEN]], ^{{.*}}, ^[[STOP:[a-z0-9]*]]
// CHECK: llvm.call @sec.test.emit
// CHECK: %[[O1:.*]] = llvm.call @first() : () -> i8
// CHECK: llvm.zext %[[O1]] : i8 to i32
// CHECK: llvm.call @sec.test.emit
// CHECK: llvm.call @sec.test.gate()
// CHECK: llvm.call @sec.test.emit
// CHECK: llvm.call @second() : () -> i8
// CHECK: llvm.call @sec.test.emit
// CHECK: llvm.call @sec.test.emit
// CHECK: llvm.br ^[[STOP]]
// CHECK: ^[[STOP]]:
// CHECK: llvm.return
// CHECK-LABEL: llvm.func internal @sec.test.gate() -> i1
// CHECK: %[[GATE:.*]] = llvm.mlir.constant(4 : i32)
// CHECK: %[[N:.*]] = llvm.call @read(%[[GATE]]
// CHECK: llvm.icmp "ne" %[[N]]
