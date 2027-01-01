// RUN: sec-mlir-opt %s | sec-mlir-opt --cse --canonicalize | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s --check-prefix=LLVM
// Rules: rules/concurrency/atomics.md §§ 17, 20, 24(1), 40, 47;
// rules/mlir/dialect-versions/sec_mlir_dialect_v20.md § 16.
// Every operation keeps its source order, and none is removed or merged by a
// generic pass, also when its result is unused.

module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @accesses
  // LLVM-LABEL: llvm.func {{.*}}@accesses
  func.func @accesses(%p: !sec.ref<!sec.atomic<ui64>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %v: ui64) -> ui64 attributes {sec.function_id = "main::accesses", sec.source_name = "accesses", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "v"]} {
    // CHECK: "sec.atomic.load"(%{{.*}}) <{order = "Relaxed"}>
    // LLVM: llvm.load %{{.*}} atomic monotonic {alignment = 8 : i64} : !llvm.ptr -> i64
    %l0 = "sec.atomic.load"(%p) {order = "Relaxed"} : (!sec.ref<!sec.atomic<ui64>>) -> ui64
    // CHECK: "sec.atomic.load"(%{{.*}}) <{order = "Acquire"}>
    // LLVM: llvm.load %{{.*}} atomic acquire {alignment = 8 : i64} : !llvm.ptr -> i64
    %l1 = "sec.atomic.load"(%p) {order = "Acquire"} : (!sec.ref<!sec.atomic<ui64>>) -> ui64
    // CHECK: "sec.atomic.load"(%{{.*}}) <{order = "SeqCst"}>
    // LLVM: llvm.load %{{.*}} atomic seq_cst {alignment = 8 : i64} : !llvm.ptr -> i64
    %l2 = "sec.atomic.load"(%p) {order = "SeqCst"} : (!sec.ref<!sec.atomic<ui64>>) -> ui64
    // CHECK: "sec.atomic.store"(%{{.*}}, %{{.*}}) <{order = "Relaxed"}>
    // LLVM: llvm.store %{{.*}}, %{{.*}} atomic monotonic {alignment = 8 : i64} : i64, !llvm.ptr
    "sec.atomic.store"(%p, %v) {order = "Relaxed"} : (!sec.ref<!sec.atomic<ui64>>, ui64) -> ()
    // CHECK: "sec.atomic.store"(%{{.*}}, %{{.*}}) <{order = "Release"}>
    // LLVM: llvm.store %{{.*}}, %{{.*}} atomic release {alignment = 8 : i64} : i64, !llvm.ptr
    "sec.atomic.store"(%p, %v) {order = "Release"} : (!sec.ref<!sec.atomic<ui64>>, ui64) -> ()
    // CHECK: "sec.atomic.store"(%{{.*}}, %{{.*}}) <{order = "SeqCst"}>
    // LLVM: llvm.store %{{.*}}, %{{.*}} atomic seq_cst {alignment = 8 : i64} : i64, !llvm.ptr
    "sec.atomic.store"(%p, %v) {order = "SeqCst"} : (!sec.ref<!sec.atomic<ui64>>, ui64) -> ()
    // CHECK: "sec.atomic.rmw"(%{{.*}}, %{{.*}}) <{access = "Swap", order = "Relaxed"}>
    // LLVM: llvm.atomicrmw xchg %{{.*}}, %{{.*}} monotonic {alignment = 8 : i64} : !llvm.ptr, i64
    %r0 = "sec.atomic.rmw"(%p, %v) {access = "Swap", order = "Relaxed"} : (!sec.ref<!sec.atomic<ui64>>, ui64) -> ui64
    // CHECK: "sec.atomic.rmw"(%{{.*}}, %{{.*}}) <{access = "FetchAdd", order = "Acquire"}>
    // LLVM: llvm.atomicrmw add %{{.*}}, %{{.*}} acquire {alignment = 8 : i64} : !llvm.ptr, i64
    %r1 = "sec.atomic.rmw"(%p, %v) {access = "FetchAdd", order = "Acquire"} : (!sec.ref<!sec.atomic<ui64>>, ui64) -> ui64
    // CHECK: "sec.atomic.rmw"(%{{.*}}, %{{.*}}) <{access = "FetchSub", order = "Release"}>
    // LLVM: llvm.atomicrmw sub %{{.*}}, %{{.*}} release {alignment = 8 : i64} : !llvm.ptr, i64
    %r2 = "sec.atomic.rmw"(%p, %v) {access = "FetchSub", order = "Release"} : (!sec.ref<!sec.atomic<ui64>>, ui64) -> ui64
    // CHECK: "sec.atomic.rmw"(%{{.*}}, %{{.*}}) <{access = "FetchAnd", order = "AcqRel"}>
    // LLVM: llvm.atomicrmw _and %{{.*}}, %{{.*}} acq_rel {alignment = 8 : i64} : !llvm.ptr, i64
    %r3 = "sec.atomic.rmw"(%p, %v) {access = "FetchAnd", order = "AcqRel"} : (!sec.ref<!sec.atomic<ui64>>, ui64) -> ui64
    // CHECK: "sec.atomic.rmw"(%{{.*}}, %{{.*}}) <{access = "FetchOr", order = "SeqCst"}>
    // LLVM: llvm.atomicrmw _or %{{.*}}, %{{.*}} seq_cst {alignment = 8 : i64} : !llvm.ptr, i64
    %r4 = "sec.atomic.rmw"(%p, %v) {access = "FetchOr", order = "SeqCst"} : (!sec.ref<!sec.atomic<ui64>>, ui64) -> ui64
    // CHECK: "sec.atomic.rmw"(%{{.*}}, %{{.*}}) <{access = "FetchXor", order = "Relaxed"}>
    // LLVM: llvm.atomicrmw _xor %{{.*}}, %{{.*}} monotonic {alignment = 8 : i64} : !llvm.ptr, i64
    %r5 = "sec.atomic.rmw"(%p, %v) {access = "FetchXor", order = "Relaxed"} : (!sec.ref<!sec.atomic<ui64>>, ui64) -> ui64
    // CHECK: "sec.atomic.fence"() <{order = "Acquire"}>
    // LLVM: llvm.fence acquire
    "sec.atomic.fence"() {order = "Acquire"} : () -> ()
    // CHECK: "sec.atomic.fence"() <{order = "Release"}>
    // LLVM: llvm.fence release
    "sec.atomic.fence"() {order = "Release"} : () -> ()
    // CHECK: "sec.atomic.fence"() <{order = "AcqRel"}>
    // LLVM: llvm.fence acq_rel
    "sec.atomic.fence"() {order = "AcqRel"} : () -> ()
    // CHECK: "sec.atomic.fence"() <{order = "SeqCst"}>
    // LLVM: llvm.fence seq_cst
    "sec.atomic.fence"() {order = "SeqCst"} : () -> ()
    return %r0 : ui64
  }

  // The result is the observed value of the one exchange: nothing loads again.
  // CHECK-LABEL: func.func @exchange
  // LLVM-LABEL: llvm.func {{.*}}@exchange
  func.func @exchange(%p: !sec.ref<!sec.atomic<ui64>> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %e: ui64, %d: ui64) -> i1 attributes {sec.function_id = "main::exchange", sec.source_name = "exchange", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "e", "d"]} {
    // CHECK: "sec.atomic.compare_exchange"(%{{.*}}, %{{.*}}, %{{.*}}) <{failure_order = "Acquire", success_order = "Release"}>
    // LLVM: %[[PAIR:.*]] = llvm.cmpxchg %{{.*}}, %{{.*}}, %{{.*}} release acquire {alignment = 8 : i64} : !llvm.ptr, i64
    // LLVM-DAG: llvm.extractvalue %[[PAIR]][0]
    // LLVM-DAG: llvm.extractvalue %[[PAIR]][1]
    // LLVM-NOT: atomic
    // LLVM: llvm.return
    %r = "sec.atomic.compare_exchange"(%p, %e, %d) {success_order = "Release", failure_order = "Acquire"} : (!sec.ref<!sec.atomic<ui64>>, ui64, ui64) -> !sec.union<identity = "core::CompareExchangeResult<ui64>", typeArguments = [ui64], variants = [#sec.union_variant<index = 0, name = "Exchanged", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "NotExchanged", kind = "single", payload = ui64, fields = []>]>
    %x = "sec.union.is_variant"(%r) <{variant = 0 : i32}> : (!sec.union<identity = "core::CompareExchangeResult<ui64>", typeArguments = [ui64], variants = [#sec.union_variant<index = 0, name = "Exchanged", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "NotExchanged", kind = "single", payload = ui64, fields = []>]>) -> i1
    return %x : i1
  }

  // A bool is one byte in storage and i1 as a value.
  // CHECK-LABEL: func.func @flag
  // LLVM-LABEL: llvm.func {{.*}}@flag
  func.func @flag(%p: !sec.ref<!sec.atomic<i1>> {sec.reference = {borrow_id = 3 : i32, lifetime_id = 3 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}, %v: i1) -> i1 attributes {sec.function_id = "main::flag", sec.source_name = "flag", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["p", "v"]} {
    // LLVM: llvm.zext %{{.*}} : i1 to i8
    // LLVM: llvm.atomicrmw xchg %{{.*}}, %{{.*}} seq_cst {alignment = 1 : i64} : !llvm.ptr, i8
    // CHECK: "sec.atomic.rmw"(%{{.*}}, %{{.*}}) <{access = "Swap", order = "SeqCst"}>
    %r = "sec.atomic.rmw"(%p, %v) {access = "Swap", order = "SeqCst"} : (!sec.ref<!sec.atomic<i1>>, i1) -> i1
    return %r : i1
  }
}
