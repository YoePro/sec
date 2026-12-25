// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/errors/panic.md §§2(4),24(4),29(7).
// Known arithmetic bits prune only unreachable edges. Dynamic guards retain
// their trap, and evaluating an effectful condition is never silently removed.

module attributes {sec.dialect_version = 11 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @safe() -> i8 {
    %a = arith.constant 3 : i8
    %b = arith.constant 4 : i8
    %sum = arith.addi %a, %b : i8
    %overflow = arith.cmpi ult, %sum, %a : i8
    cf.cond_br %overflow, ^bad, ^ok(%sum : i8)
  ^bad:
    "sec.fail.panic"() <{reason = "ExplicitPanic"}> : () -> ()
  ^ok(%value: i8):
    return %value : i8
  }
  func.func @dynamic(%condition: i1) -> i8 {
    cf.cond_br %condition, ^bad, ^ok
  ^bad:
    "sec.fail.panic"() <{reason = "ExplicitPanic"}> : () -> ()
  ^ok:
    %seven = arith.constant 7 : i8
    return %seven : i8
  }
  func.func @live() {
    %yes = arith.constant true
    cf.cond_br %yes, ^bad, ^ok
  ^bad:
    "sec.fail.panic"() <{reason = "ExplicitPanic"}> : () -> ()
  ^ok:
    return
  }
  func.func private @condition() -> i1
  func.func @effectful() {
    %bit = func.call @condition() : () -> i1
    cf.cond_br %bit, ^bad, ^ok
  ^bad:
    "sec.fail.panic"() <{reason = "ExplicitPanic"}> : () -> ()
  ^ok:
    return
  }
}

// CHECK-LABEL: llvm.func hidden @safe
// CHECK-NOT: llvm.cond_br
// CHECK-NOT: llvm.intr.trap
// CHECK: llvm.return
// CHECK-LABEL: llvm.func hidden @dynamic
// CHECK: llvm.cond_br
// CHECK: llvm.intr.trap
// CHECK-LABEL: llvm.func hidden @live
// CHECK-NOT: llvm.cond_br
// CHECK: llvm.intr.trap
// CHECK-LABEL: llvm.func hidden @effectful
// CHECK: llvm.call @condition
// CHECK: llvm.cond_br
// CHECK: llvm.intr.trap
