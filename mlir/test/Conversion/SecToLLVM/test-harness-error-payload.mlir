// RUN: sec-mlir-opt %s --sec-lower-to-llvm=test-harness=true | FileCheck %s
// Rules: rules/tooling/testing.md §§ 10.3, 19.1-19.3, 36.
// An unexpected union error reports its variant index as the payload of the
// unexpected-error record (21); a scalar variant payload precedes that record
// as the low (26) and high (27) halves of its zero-extended 64-bit pattern.

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "m", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["m_test.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @header() -> (ui8 {sec.scalar_kind = "uint8"}) attributes {sec.extern = false, sec.unsafe = false, sec.test_entry = {id = 1 : i32, module = "m", name = "header"}} {
    %id = "sec.const.int"() <{value = "2"}> : () -> ui32
    %p = "sec.const.int"() <{value = "-7"}> : () -> si64
    "sec.test.event"(%id, %p) <{assertion = 1 : i32, kind = "unexpected-error"}> : (ui32, si64) -> ()
    %o = "sec.const.int"() <{value = "1"}> : () -> ui8
    return %o : ui8
  }
}

// CHECK-NOT: sec.test.event
// CHECK-LABEL: llvm.func hidden @header
// CHECK-DAG: %[[UE:.*]] = llvm.mlir.constant(21 : i32)
// CHECK-DAG: %[[ID:.*]] = llvm.mlir.constant(2 : i32)
// CHECK-DAG: %[[LOW:.*]] = llvm.mlir.constant(-7 : i32)
// CHECK: %[[P1:.*]] = llvm.mlir.constant(26 : i32)
// CHECK: llvm.call @sec.test.emit(%[[P1]], %{{.*}}, %{{.*}}, %[[LOW]])
// CHECK: %[[P2:.*]] = llvm.mlir.constant(27 : i32)
// CHECK: llvm.call @sec.test.emit(%[[P2]],
// CHECK: llvm.call @sec.test.emit(%[[UE]], %{{.*}}, %{{.*}}, %[[ID]])
// CHECK-NOT: llvm.mlir.constant(22 : i32)
