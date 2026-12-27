// RUN: sec-mlir-opt --sec-lower-cleanups %s | FileCheck %s
// Native defer (defer.md §§ 5-15; P17 §§ 39-44, 101-102): each registration
// gets an i1 flag cleared at entry and set where it executes; run_function
// runs the bodies latest-first, a body registered on every path directly and one
// registered on some paths behind its flag (destruction.md § 11.1(3)); a
// function-scoped defer is not run by run_scope, which is erased. A
// registration on a CFG cycle (a loop) makes one record per execution, linked
// from the function's list head, and the exit drains the list newest first
// (defer.md § 13).

module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["defers.sec"]} {
  func.func @note(%v0: !sec.int {sec.scalar_kind = "int"}) attributes {sec.function_id = "main::Note(int)", sec.source_name = "Note", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["id"]} {
    return
  }

  // CHECK-LABEL: func.func @run(
  // CHECK: %[[F2:.*]] = llvm.alloca %{{.*}} x i1
  // CHECK: llvm.store %{{.*}}, %[[F2]]
  // CHECK-NOT: llvm.alloca
  // CHECK: cf.cond_br %arg0
  // CHECK: llvm.store %{{.*}}, %[[F2]]
  // CHECK-NOT: sec.cleanup
  // CHECK: %[[L2:.*]] = llvm.load %[[F2]] : !llvm.ptr -> i1
  // CHECK: cf.cond_br %[[L2]], ^[[B2:.*]], ^[[N2:bb[0-9]+]]
  // CHECK: ^[[B2]]:
  // CHECK: sec.const.int"() <{value = "2"}>
  // CHECK: cf.br ^[[N2]]
  // CHECK: ^[[N2]]:
  // CHECK-NOT: llvm.load
  // CHECK: sec.const.int"() <{value = "1"}>
  // CHECK: return
  func.func @run(%v0: i1 {sec.scalar_kind = "bool"}) attributes {sec.function_id = "main::Run(bool)", sec.source_name = "Run", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["flag"]} {
    "sec.cleanup.defer_register"() <{cleanup_action_id = 1 : i32, cleanup_scope_id = 2 : i32, cleanup_registration_ordinal = 1 : i32, defer_id = 1 : i32}> ({
    ^bb1:
      %v1 = "sec.const.int"() <{value = "1"}> : () -> !sec.int
      "sec.call.direct"(%v1) <{callee = @note}> {sec.argument_actions = ["copy-trivial"]} : (!sec.int) -> ()
      "sec.cleanup.defer_yield"() : () -> ()
    }) : () -> ()
    cf.cond_br %v0, ^bb2, ^bb3
  ^bb2:
    "sec.cleanup.defer_register"() <{cleanup_action_id = 2 : i32, cleanup_scope_id = 4 : i32, cleanup_registration_ordinal = 2 : i32, defer_id = 2 : i32}> ({
    ^bb4:
      %v2 = "sec.const.int"() <{value = "2"}> : () -> !sec.int
      "sec.call.direct"(%v2) <{callee = @note}> {sec.argument_actions = ["copy-trivial"]} : (!sec.int) -> ()
      "sec.cleanup.defer_yield"() : () -> ()
    }) : () -> ()
    "sec.cleanup.run_scope"() <{scope_ids = array<i32: 4>, exit_kind = "fallthrough"}> : () -> ()
    cf.br ^bb3
  ^bb3:
    %v3 = "sec.const.int"() <{value = "3"}> : () -> !sec.int
    "sec.call.direct"(%v3) <{callee = @note}> {sec.argument_actions = ["copy-trivial"]} : (!sec.int) -> ()
    "sec.cleanup.run_function"() <{exit_kind = "fallthrough"}> : () -> ()
    return
  }

  // CHECK-LABEL: func.func @looped(
  // CHECK: %[[HEAD:.*]] = llvm.alloca %{{.*}} x !llvm.ptr
  // CHECK: %[[EMPTY:.*]] = llvm.mlir.zero
  // CHECK: llvm.store %[[EMPTY]], %[[HEAD]]
  // CHECK: ^[[LOOP:bb[0-9]+]]:
  // CHECK: %[[RECORD:.*]] = llvm.alloca %{{.*}} x !llvm.struct<(ptr, i32, array<0 x ptr>)>
  // CHECK: %[[PREVIOUS:.*]] = llvm.load %[[HEAD]]
  // CHECK: %[[LINK:.*]] = llvm.getelementptr %[[RECORD]][0, 0]
  // CHECK: llvm.store %[[PREVIOUS]], %[[LINK]]
  // CHECK: llvm.store %[[RECORD]], %[[HEAD]]
  // CHECK: cf.cond_br %arg0, ^[[LOOP]]
  // CHECK-NOT: sec.cleanup
  // CHECK: %[[NEWEST:.*]] = llvm.load %[[HEAD]]
  // CHECK: llvm.icmp "eq" %[[NEWEST]]
  // CHECK: %[[NEXT:.*]] = llvm.load
  // CHECK: llvm.store %[[NEXT]], %[[HEAD]]
  // CHECK-NOT: sec.cleanup
  // CHECK: return
  func.func @looped(%v0: i1 {sec.scalar_kind = "bool"}) attributes {sec.function_id = "main::Looped(bool)", sec.source_name = "Looped", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["flag"]} {
    cf.br ^bb1
  ^bb1:
    "sec.cleanup.defer_register"() <{cleanup_action_id = 1 : i32, cleanup_scope_id = 3 : i32, cleanup_registration_ordinal = 1 : i32, defer_id = 1 : i32}> ({
    ^bb3:
      "sec.cleanup.defer_yield"() : () -> ()
    }) : () -> ()
    cf.cond_br %v0, ^bb1, ^bb2
  ^bb2:
    "sec.cleanup.run_function"() <{exit_kind = "fallthrough"}> : () -> ()
    return
  }
}
