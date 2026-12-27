// RUN: sec-mlir-opt %s --cse --canonicalize --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/platform/volatile.md §§ 14-15, 20-25, 48: every volatile access
// is one volatile load or store of the exact width; equal writes, repeated
// reads and an unused read all stay, in source order.
// CHECK-NOT: "sec.
// CHECK-LABEL: llvm.func hidden @poll
// CHECK: llvm.load volatile %{{.*}} : !llvm.ptr -> i32
// CHECK: llvm.load volatile %{{.*}} : !llvm.ptr -> i32
// CHECK: llvm.load volatile %{{.*}} : !llvm.ptr -> i32
// CHECK-LABEL: llvm.func hidden @reset
// CHECK: llvm.store volatile %{{.*}}, %{{.*}} : i8, !llvm.ptr
// CHECK: llvm.store volatile %{{.*}}, %{{.*}} : i8, !llvm.ptr
// CHECK-LABEL: llvm.func hidden @native
// CHECK: llvm.load volatile %{{.*}} : !llvm.ptr -> i64
// CHECK: llvm.store volatile %{{.*}}, %{{.*}} : i64, !llvm.ptr
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @poll(%p: !sec.raw_ptr<ui32>) -> ui32 attributes {sec.function_id = "main::poll(RawPtr[uint32])", sec.source_name = "poll", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.volatile.read"(%p) {access_bytes = 4 : i32} : (!sec.raw_ptr<ui32>) -> ui32
    %1 = "sec.volatile.read"(%p) {access_bytes = 4 : i32} : (!sec.raw_ptr<ui32>) -> ui32
    %2 = "sec.volatile.read"(%p) {access_bytes = 4 : i32} : (!sec.raw_ptr<ui32>) -> ui32
    return %1 : ui32
  }
  func.func @reset(%p: !sec.raw_ptr<ui8>, %v: ui8) attributes {sec.function_id = "main::reset(RawPtr[byte],byte)", sec.source_name = "reset", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p", "v"]} {
    "sec.volatile.write"(%p, %v) {access_bytes = 1 : i32} : (!sec.raw_ptr<ui8>, ui8) -> ()
    "sec.volatile.write"(%p, %v) {access_bytes = 1 : i32} : (!sec.raw_ptr<ui8>, ui8) -> ()
    return
  }
  func.func @native(%p: !sec.raw_ptr<!sec.int>) attributes {sec.function_id = "main::native(RawPtr[int])", sec.source_name = "native", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.volatile.read"(%p) {access_bytes = 8 : i32} : (!sec.raw_ptr<!sec.int>) -> !sec.int
    "sec.volatile.write"(%p, %0) {access_bytes = 8 : i32} : (!sec.raw_ptr<!sec.int>, !sec.int) -> ()
    return
  }
}
