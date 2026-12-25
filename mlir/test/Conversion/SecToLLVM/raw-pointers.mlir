// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/memory/raw_pointers.md §§ 9, 17(7), 32-33;
// rules/memory/layout.md § 20(6): string.Ptr is the descriptor's data field,
// uint(ptr) is ptrtoint at the target pointer width, and a !sec.raw_ptr
// parameter is an opaque pointer with no non-null or noalias facts. A
// mutable RawPtr binding is one pointer stack slot and equality is pointer
// icmp (§ 16).
// CHECK-NOT: "sec.
// CHECK-LABEL: llvm.func hidden @address
// CHECK-SAME: (%{{.*}}: !llvm.ptr) -> i64
// CHECK: llvm.ptrtoint %{{.*}} : !llvm.ptr to i64
// CHECK-LABEL: llvm.func hidden @data
// CHECK: %[[DATA:.*]] = llvm.extractvalue %{{.*}}[0] : !llvm.struct<(ptr, i64)>
// CHECK: llvm.call @address(%[[DATA]])
// CHECK-LABEL: llvm.func hidden @same
// CHECK: %[[SLOT:.*]] = llvm.alloca %{{.*}} x !llvm.ptr
// CHECK: llvm.store %{{.*}}, %[[SLOT]] : !llvm.ptr, !llvm.ptr
// CHECK: %[[LOADED:.*]] = llvm.load %[[SLOT]] : !llvm.ptr -> !llvm.ptr
// CHECK: llvm.icmp "ne" %[[LOADED]], %{{.*}} : !llvm.ptr
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @address(%ptr: !sec.raw_ptr<ui8>) -> !sec.uint attributes {sec.function_id = "main::address(RawPtr[byte])", sec.source_name = "address", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["ptr"]} {
    %0 = "sec.raw_ptr.to_uint"(%ptr) : (!sec.raw_ptr<ui8>) -> !sec.uint
    return %0 : !sec.uint
  }
  func.func @data(%text: !sec.string) -> !sec.uint attributes {sec.function_id = "main::data(string)", sec.source_name = "data", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["text"]} {
    %0 = "sec.string.data_ptr"(%text) : (!sec.string) -> !sec.raw_ptr<ui8>
    %1 = "sec.call.direct"(%0) <{callee = @address}> {sec.argument_actions = ["copy-trivial"]} : (!sec.raw_ptr<ui8>) -> !sec.uint
    return %1 : !sec.uint
  }
  func.func @same(%a: !sec.raw_ptr<ui8>, %b: !sec.raw_ptr<ui8>) -> i1 attributes {sec.function_id = "main::same(RawPtr[byte],RawPtr[byte])", sec.source_name = "same", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["a", "b"]} {
    %slot = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "p", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32} : () -> !sec.storage<!sec.raw_ptr<ui8>>
    "sec.storage.init"(%slot, %a) : (!sec.storage<!sec.raw_ptr<ui8>>, !sec.raw_ptr<ui8>) -> ()
    %p = "sec.storage.load"(%slot) : (!sec.storage<!sec.raw_ptr<ui8>>) -> !sec.raw_ptr<ui8>
    %0 = "sec.raw_ptr.cmp"(%p, %b) {predicate = "ne"} : (!sec.raw_ptr<ui8>, !sec.raw_ptr<ui8>) -> i1
    return %0 : i1
  }
}
