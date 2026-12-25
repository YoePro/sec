// RUN: sec-mlir-opt %s --sec-lower-to-llvm=test-harness=true | FileCheck %s
// Rules: rules/tooling/testing.md §§ 18.6, 19.1-19.3, 36.
// An equality failure carries its expected and actual values: before the
// expect-failed record (16) the harness reports each value as the low (22/24)
// and high (23/25) halves of its zero-extended 64-bit pattern; a float is
// reported by its bits.

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "m", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["m_test.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @ints() -> (ui8 {sec.scalar_kind = "uint8"}) attributes {sec.extern = false, sec.unsafe = false, sec.test_entry = {id = 1 : i32, module = "m", name = "ints"}} {
    %e = "sec.const.int"() <{value = "4"}> : () -> si32
    %a = "sec.const.int"() <{value = "-3"}> : () -> si32
    "sec.test.event"(%e, %a) <{assertion = 1 : i32, kind = "expect-failed"}> : (si32, si32) -> ()
    %o = "sec.const.int"() <{value = "1"}> : () -> ui8
    return %o : ui8
  }
  func.func @floats() -> (ui8 {sec.scalar_kind = "uint8"}) attributes {sec.extern = false, sec.unsafe = false, sec.test_entry = {id = 2 : i32, module = "m", name = "floats"}} {
    %e = "sec.const.float"() <{bits = 4609434218613702656 : i64, lexeme = "1.5"}> : () -> f64
    "sec.test.event"(%e, %e) <{assertion = 1 : i32, kind = "require-failed"}> : (f64, f64) -> ()
    %o = "sec.const.int"() <{value = "1"}> : () -> ui8
    return %o : ui8
  }
}

// CHECK-NOT: sec.test.event
// CHECK-LABEL: llvm.func hidden @ints
// CHECK-DAG: %[[EXPECT:.*]] = llvm.mlir.constant(16 : i32)
// CHECK-DAG: %[[EXPECTED:.*]] = llvm.mlir.constant(4 : i32)
// CHECK-DAG: %[[ACTUAL:.*]] = llvm.mlir.constant(-3 : i32)
// CHECK: %[[E1:.*]] = llvm.mlir.constant(22 : i32)
// CHECK: llvm.call @sec.test.emit(%[[E1]], %{{.*}}, %{{.*}}, %[[EXPECTED]])
// CHECK: %[[E2:.*]] = llvm.mlir.constant(23 : i32)
// CHECK: llvm.call @sec.test.emit(%[[E2]],
// CHECK: llvm.mlir.constant(4294967293 : i64)
// CHECK: %[[A1:.*]] = llvm.mlir.constant(24 : i32)
// CHECK: llvm.call @sec.test.emit(%[[A1]], %{{.*}}, %{{.*}}, %[[ACTUAL]])
// CHECK: %[[A2:.*]] = llvm.mlir.constant(25 : i32)
// CHECK: llvm.call @sec.test.emit(%[[A2]],
// CHECK: llvm.call @sec.test.emit(%[[EXPECT]],
// CHECK-LABEL: llvm.func hidden @floats
// CHECK: %[[BITS:.*]] = llvm.mlir.constant(4609434218613702656 : i64)
// CHECK: %[[LOW:.*]] = llvm.trunc %[[BITS]] : i64 to i32
// CHECK: llvm.call @sec.test.emit(%{{.*}}, %{{.*}}, %{{.*}}, %[[LOW]])
// CHECK-LABEL: llvm.func @main() -> i32
