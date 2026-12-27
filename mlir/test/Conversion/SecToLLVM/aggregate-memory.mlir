// RUN: sec-mlir-opt %s --sec-lower-aggregate-memory | FileCheck %s
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md § 24.
// An aggregate above 256 bytes is cleared, copied and read as memory; a
// smaller one, and a volatile access, keep their form.

module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  llvm.func @use(!llvm.ptr)

  // CHECK-LABEL: llvm.func @clear(
  // CHECK: "llvm.intr.memset"(%arg0, %{{.*}}, %{{.*}}) <{isVolatile = false}>
  // CHECK-NOT: llvm.store
  llvm.func @clear(%p: !llvm.ptr) {
    %z = llvm.mlir.zero : !llvm.array<70000 x i8>
    llvm.store %z, %p : !llvm.array<70000 x i8>, !llvm.ptr
    llvm.return
  }

  // Two unknown addresses may be the same object.
  // CHECK-LABEL: llvm.func @copy(
  // CHECK: "llvm.intr.memmove"(%arg1, %arg0
  // CHECK-NOT: llvm.load
  llvm.func @copy(%p: !llvm.ptr, %q: !llvm.ptr) {
    %v = llvm.load %p : !llvm.ptr -> !llvm.array<70000 x i8>
    llvm.store %v, %q : !llvm.array<70000 x i8>, !llvm.ptr
    llvm.return
  }

  // Reading one element copies nothing.
  // CHECK-LABEL: llvm.func @element(
  // CHECK-NOT: llvm.intr.mem
  // CHECK: %[[AT:.*]] = llvm.getelementptr %arg0[0, 5]
  // CHECK: llvm.load %[[AT]] : !llvm.ptr -> i8
  llvm.func @element(%p: !llvm.ptr) -> i8 {
    %v = llvm.load %p : !llvm.ptr -> !llvm.array<70000 x i8>
    %e = llvm.extractvalue %v[5] : !llvm.array<70000 x i8>
    llvm.return %e : i8
  }

  // The value read before the write is the one stored after it.
  // CHECK-LABEL: llvm.func @snapshot(
  // CHECK: %[[SLOT:.*]] = llvm.alloca
  // CHECK: "llvm.intr.memcpy"(%[[SLOT]], %arg0
  // CHECK: llvm.call @use(%arg0)
  // CHECK: "llvm.intr.memcpy"(%arg1, %[[SLOT]]
  llvm.func @snapshot(%p: !llvm.ptr, %q: !llvm.ptr) {
    %v = llvm.load %p : !llvm.ptr -> !llvm.array<70000 x i8>
    llvm.call @use(%p) : (!llvm.ptr) -> ()
    llvm.store %v, %q : !llvm.array<70000 x i8>, !llvm.ptr
    llvm.return
  }

  // A packed place gives its parts no alignment.
  // CHECK-LABEL: llvm.func @build(
  // CHECK: "llvm.intr.memset"(%arg0
  // CHECK: %[[PART:.*]] = llvm.getelementptr %arg0[0, 1]
  // CHECK: llvm.store %arg1, %[[PART]] {alignment = 1 : i64}
  llvm.func @build(%p: !llvm.ptr, %n: i64) {
    %z = llvm.mlir.zero : !llvm.struct<(array<4096 x i8>, i64)>
    %v = llvm.insertvalue %n, %z[1] : !llvm.struct<(array<4096 x i8>, i64)>
    llvm.store %v, %p {alignment = 1 : i64} : !llvm.struct<(array<4096 x i8>, i64)>, !llvm.ptr
    llvm.return
  }

  // CHECK-LABEL: llvm.func @kept(
  // CHECK: llvm.load volatile %arg0
  // CHECK: llvm.store volatile
  // CHECK: llvm.load %arg0 : !llvm.ptr -> !llvm.array<16 x i8>
  llvm.func @kept(%p: !llvm.ptr, %q: !llvm.ptr) {
    %v = llvm.load volatile %p : !llvm.ptr -> !llvm.array<4096 x i8>
    llvm.store volatile %v, %q : !llvm.array<4096 x i8>, !llvm.ptr
    %s = llvm.load %p : !llvm.ptr -> !llvm.array<16 x i8>
    llvm.store %s, %q : !llvm.array<16 x i8>, !llvm.ptr
    llvm.return
  }

  // A large field read out of a larger value is copied as memory too.
  // CHECK-LABEL: llvm.func @field(
  // CHECK-NOT: llvm.load
  // CHECK: "llvm.intr.mem{{cpy|move}}"(%arg1
  // CHECK-NOT: llvm.load
  // CHECK: llvm.return
  llvm.func @field(%p: !llvm.ptr, %q: !llvm.ptr) {
    %v = llvm.load %p : !llvm.ptr -> !llvm.struct<(i64, array<4096 x i8>)>
    %f = llvm.extractvalue %v[1] : !llvm.struct<(i64, array<4096 x i8>)>
    llvm.store %f, %q : !llvm.array<4096 x i8>, !llvm.ptr
    llvm.return
  }
}
