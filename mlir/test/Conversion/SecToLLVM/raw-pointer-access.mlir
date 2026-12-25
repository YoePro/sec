// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/memory/raw_pointers.md §§ 9, 11-12, 14, 17(7)-(9), 32-33:
// Read/Write are plain loads/stores of the pointee with no non-null,
// dereferenceable or alias facts; Offset is a non-inbounds GEP over the
// pointee (element scaling from the target layout); AddBytes is a byte GEP;
// Difference divides the address distance by the pointee size; a uint
// address becomes a pointer through inttoptr; .Ptr of a scalar local is the
// address of its stack slot; null is the zero pointer and `is null` a
// pointer icmp against it (§§ 7(9a), 16).
// CHECK-NOT: "sec.
// CHECK-LABEL: llvm.func hidden @read_next
// CHECK: %[[NEXT:.*]] = llvm.getelementptr %{{.*}}[%{{.*}}] : (!llvm.ptr, i64) -> !llvm.ptr, i64
// CHECK-NOT: inbounds
// CHECK: llvm.load %[[NEXT]] : !llvm.ptr -> i64
// CHECK-LABEL: llvm.func hidden @store
// CHECK: llvm.store %{{.*}}, %{{.*}} : f64, !llvm.ptr
// CHECK-LABEL: llvm.func hidden @bytes
// CHECK: llvm.getelementptr %{{.*}}[%{{.*}}] : (!llvm.ptr, i64) -> !llvm.ptr, i8
// CHECK-LABEL: llvm.func hidden @distance
// CHECK: llvm.ptrtoint
// CHECK: llvm.ptrtoint
// CHECK: %[[SPAN:.*]] = llvm.sub
// CHECK: %[[SIZE:.*]] = llvm.mlir.constant(4 : i64) : i64
// CHECK: llvm.sdiv %[[SPAN]], %[[SIZE]] : i64
// CHECK-LABEL: llvm.func hidden @from_address
// CHECK: llvm.inttoptr %{{.*}} : i64 to !llvm.ptr
// CHECK-LABEL: llvm.func hidden @local
// CHECK: %[[SLOT:.*]] = llvm.alloca %{{.*}} x i64
// CHECK: llvm.ptrtoint
// CHECK: %[[ADDRESS:.*]] = llvm.inttoptr %{{.*}} : i64 to !llvm.ptr
// CHECK: llvm.store %{{.*}}, %[[ADDRESS]] : i64, !llvm.ptr
// CHECK: llvm.load %{{.*}} : !llvm.ptr -> i64
// CHECK-LABEL: llvm.func hidden @is_null
// CHECK: %[[NULL:.*]] = llvm.mlir.zero : !llvm.ptr
// CHECK: llvm.icmp "eq" %{{.*}}, %[[NULL]] : !llvm.ptr
module attributes {sec.dialect_version = 20 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @read_next(%p: !sec.raw_ptr<!sec.int>, %n: !sec.int) -> !sec.int attributes {sec.function_id = "main::read_next(RawPtr[int],int)", sec.source_name = "read_next", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p", "n"]} {
    %0 = "sec.raw_ptr.offset"(%p, %n) : (!sec.raw_ptr<!sec.int>, !sec.int) -> !sec.raw_ptr<!sec.int>
    %1 = "sec.raw_ptr.read"(%0) : (!sec.raw_ptr<!sec.int>) -> !sec.int
    return %1 : !sec.int
  }
  func.func @store(%p: !sec.raw_ptr<!sec.float>, %v: !sec.float) attributes {sec.function_id = "main::store(RawPtr[float],float)", sec.source_name = "store", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p", "v"]} {
    "sec.raw_ptr.write"(%p, %v) : (!sec.raw_ptr<!sec.float>, !sec.float) -> ()
    return
  }
  func.func @bytes(%p: !sec.raw_ptr<ui8>, %n: !sec.int) -> !sec.raw_ptr<ui8> attributes {sec.function_id = "main::bytes(RawPtr[byte],int)", sec.source_name = "bytes", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p", "n"]} {
    %0 = "sec.raw_ptr.add_bytes"(%p, %n) : (!sec.raw_ptr<ui8>, !sec.int) -> !sec.raw_ptr<ui8>
    return %0 : !sec.raw_ptr<ui8>
  }
  func.func @distance(%a: !sec.raw_ptr<si32>, %b: !sec.raw_ptr<si32>) -> !sec.int attributes {sec.function_id = "main::distance(RawPtr[int32],RawPtr[int32])", sec.source_name = "distance", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["a", "b"]} {
    %0 = "sec.raw_ptr.difference"(%a, %b) : (!sec.raw_ptr<si32>, !sec.raw_ptr<si32>) -> !sec.int
    return %0 : !sec.int
  }
  func.func @from_address(%u: !sec.uint) -> !sec.raw_ptr<ui8> attributes {sec.function_id = "main::from_address(uint)", sec.source_name = "from_address", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["u"]} {
    %0 = "sec.raw_ptr.from_uint"(%u) : (!sec.uint) -> !sec.raw_ptr<ui8>
    return %0 : !sec.raw_ptr<ui8>
  }
  func.func @local(%v: !sec.int) -> !sec.int attributes {sec.function_id = "main::local(int)", sec.source_name = "local", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["v"]} {
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "n", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.scalar_kind = "int"} : () -> !sec.storage<!sec.int>
    "sec.storage.init"(%s, %v) : (!sec.storage<!sec.int>, !sec.int) -> ()
    %p = "sec.storage.address"(%s) : (!sec.storage<!sec.int>) -> !sec.raw_ptr<!sec.int>
    "sec.raw_ptr.write"(%p, %v) : (!sec.raw_ptr<!sec.int>, !sec.int) -> ()
    %0 = "sec.storage.load"(%s) : (!sec.storage<!sec.int>) -> !sec.int
    return %0 : !sec.int
  }
  func.func @is_null(%p: !sec.raw_ptr<ui8>) -> i1 attributes {sec.function_id = "main::is_null(RawPtr[byte])", sec.source_name = "is_null", sec.extern = false, sec.unsafe = true, sec.parameter_names = ["p"]} {
    %0 = "sec.raw_ptr.null"() : () -> !sec.raw_ptr<ui8>
    %1 = "sec.raw_ptr.cmp"(%p, %0) {predicate = "eq"} : (!sec.raw_ptr<ui8>, !sec.raw_ptr<ui8>) -> i1
    return %1 : i1
  }
}
