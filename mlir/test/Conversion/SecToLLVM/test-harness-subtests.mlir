// RUN: sec-mlir-opt %s --sec-lower-to-llvm=test-harness=true | FileCheck %s
// Rules: rules/tooling/testing.md §§ 22.4-22.7, 36.
// A subtest body is an internal function of its test: its events report under
// the root TestId, subtest records carry the compact site in the AssertionId
// slot (kinds 5/6) and SubtestFinished carries the child's outcome. Only test
// entries are scheduled by the harness.

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "m", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["m_test.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @child() -> (ui8 {sec.scalar_kind = "uint8"}) attributes {sec.extern = false, sec.unsafe = false, sec.subtest = {site = 2 : i32, test = 4 : i32}} {
    "sec.test.event"() <{assertion = 9 : i32, kind = "fail"}> : () -> ()
    %o = "sec.const.int"() <{value = "1"}> : () -> ui8
    return %o : ui8
  }
  func.func @parent() -> (ui8 {sec.scalar_kind = "uint8"}) attributes {sec.extern = false, sec.unsafe = false, sec.test_entry = {id = 4 : i32, module = "m", name = "parent"}} {
    "sec.test.event"() <{assertion = 2 : i32, kind = "subtest-started"}> : () -> ()
    %c = "sec.call.direct"() <{callee = @child}> {sec.argument_actions = []} : () -> ui8
    "sec.test.event"(%c) <{assertion = 2 : i32, kind = "subtest-finished"}> : (ui8) -> ()
    return %c : ui8
  }
}

// CHECK-NOT: sec.test.event
// CHECK-LABEL: llvm.func hidden @child
// CHECK-DAG: %[[FAIL:.*]] = llvm.mlir.constant(18 : i32)
// CHECK-DAG: %[[T4:.*]] = llvm.mlir.constant(4 : i32)
// CHECK-DAG: %[[A9:.*]] = llvm.mlir.constant(9 : i32)
// CHECK: llvm.call @sec.test.emit(%[[FAIL]], %[[T4]], %[[A9]],
// CHECK-LABEL: llvm.func hidden @parent
// CHECK-DAG: %[[START:.*]] = llvm.mlir.constant(5 : i32)
// CHECK-DAG: %[[SITE:.*]] = llvm.mlir.constant(2 : i32)
// CHECK: llvm.call @sec.test.emit(%[[START]], %{{.*}}, %[[SITE]],
// CHECK: %[[OUT:.*]] = llvm.call @child() : () -> i8
// CHECK: %[[PAYLOAD:.*]] = llvm.zext %[[OUT]] : i8 to i32
// CHECK: llvm.call @sec.test.emit(%{{.*}}, %{{.*}}, %{{.*}}, %[[PAYLOAD]])
// CHECK-LABEL: llvm.func @main() -> i32
// CHECK-NOT: @child()
// CHECK: llvm.call @parent() : () -> i8
// CHECK-NOT: @child()
// CHECK-LABEL: llvm.func internal @sec.test.gate
