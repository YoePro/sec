// RUN: sec-mlir-opt %s --sec-lower-to-llvm="test-harness=true test-runner=sec_test_run_2" | FileCheck %s --check-prefix=RUNNER
// RUN: sec-mlir-opt %s --sec-lower-to-llvm="test-harness=true test-runners=sec_test_run_2,sec_test_run_3 test-count=4" | FileCheck %s --check-prefix=MAIN
// Rules: rules/tooling/testing.md §§ 26.3, 27.4, 32, 36.
// One harness for a multi-module test plan: a test module lowered as a
// runner runs its entries under the gate and returns whether all of them
// were scheduled, without bracketing the run; main reports the plan-wide
// test count, runs its own entries and then the runners in plan order.

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "m", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["m_test.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @t3() -> (ui8 {sec.scalar_kind = "uint8"}) attributes {sec.test_entry = {id = 3 : i32, module = "m", name = "third"}} {
    "sec.test.event"() <{assertion = 1 : i32, kind = "skip"}> : () -> ()
    %o = "sec.const.int"() <{value = "2"}> : () -> ui8
    return %o : ui8
  }
}

// RUNNER-NOT: llvm.func @main
// RUNNER-LABEL: llvm.func hidden @sec_test_run_2() -> i1
// RUNNER-NOT: llvm.mlir.constant(1 : i32)
// RUNNER: %[[OPEN:.*]] = llvm.call @sec.test.gate()
// RUNNER: llvm.cond_br %[[OPEN]], ^[[BODY:[a-z0-9]*]], ^[[STOP:[a-z0-9]*]]
// RUNNER: ^[[BODY]]:
// RUNNER: llvm.mlir.constant(2 : i32)
// RUNNER: llvm.call @t3()
// RUNNER: llvm.mlir.constant(3 : i32)
// RUNNER: %[[ALL:.*]] = llvm.mlir.constant(true)
// RUNNER: llvm.return %[[ALL]] : i1
// RUNNER: ^[[STOP]]:
// RUNNER: %[[NONE:.*]] = llvm.mlir.constant(false)
// RUNNER: llvm.return %[[NONE]] : i1

// MAIN-LABEL: llvm.func @main() -> i32
// MAIN-DAG: %[[RS:.*]] = llvm.mlir.constant(1 : i32)
// MAIN-DAG: %[[COUNT:.*]] = llvm.mlir.constant(4 : i32)
// MAIN: llvm.call @sec.test.emit(%[[RS]], %{{.*}}, %{{.*}}, %[[COUNT]])
// MAIN: llvm.call @t3()
// MAIN: %[[R2:.*]] = llvm.call @sec_test_run_2() : () -> i1
// MAIN: llvm.cond_br %[[R2]], ^[[NEXT:[a-z0-9]*]], ^[[STOP:[a-z0-9]*]]
// MAIN: ^[[NEXT]]:
// MAIN: %[[R3:.*]] = llvm.call @sec_test_run_3() : () -> i1
// MAIN: llvm.cond_br %[[R3]], ^{{.*}}, ^[[STOP]]
// MAIN: llvm.mlir.constant(4 : i32)
// MAIN: llvm.call @sec.test.emit
// MAIN: ^[[STOP]]:
// MAIN: llvm.return
// MAIN-LABEL: llvm.func @sec_test_run_2() -> i1
// MAIN-LABEL: llvm.func @sec_test_run_3() -> i1
