// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/memory/raw_pointers.md §§ 17(7), 18A: a reference formed from a
// raw pointer, and the raw address of a safe reference's referent, are the
// same bare address; no null, alignment or liveness check is added.
// CHECK-NOT: "sec.
// CHECK-LABEL: llvm.func hidden @through
// CHECK-NOT: icmp
// CHECK: llvm.store %{{.*}}, %arg0 : i64, !llvm.ptr
// CHECK-LABEL: llvm.func hidden @address
// CHECK-NEXT: llvm.return %arg0 : !llvm.ptr
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @through(%p: !sec.raw_ptr<!sec.int>) -> !sec.int attributes {sec.function_id = "main::through", sec.source_name = "through", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.ref.from_raw"(%p) <{borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "unsafe-caller-contract", address_stability = "Stable", provenance = "raw-pointer"}> : (!sec.raw_ptr<!sec.int>) -> !sec.ref_mut<!sec.int>
    %1 = "sec.place.deref"(%0) : (!sec.ref_mut<!sec.int>) -> !sec.place<!sec.int, "rw">
    %2 = "sec.const.int"() <{value = "9"}> : () -> !sec.int
    "sec.place.write"(%1, %2) : (!sec.place<!sec.int, "rw">, !sec.int) -> ()
    return %2 : !sec.int
  }
  func.func @address(%p: !sec.ref<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> !sec.raw_ptr<!sec.int> attributes {sec.function_id = "main::address", sec.source_name = "address", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.place.deref"(%p) : (!sec.ref<!sec.int>) -> !sec.place<!sec.int, "ro">
    %1 = "sec.raw_ptr.from_place"(%0) : (!sec.place<!sec.int, "ro">) -> !sec.raw_ptr<!sec.int>
    return %1 : !sec.raw_ptr<!sec.int>
  }
}
