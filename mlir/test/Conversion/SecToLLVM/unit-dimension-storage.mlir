// RUN: sec-mlir-opt %s --sec-lower-unit-dimensions | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s --check-prefix=NATIVE
// units.md § 18(8)-(11); layout.md § 20(10): a stored dimension is its value
// struct over an immutable descriptor, in a local and in a static aggregate.
module attributes {sec.dialect_version = 16 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = [], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  "sec.static.global"() <{initial = "aggregate", is_mutable = false, sym_name = "axes", type = !sec.array<!sec.unit_dimension, "2">}> {sec.static_initializer = [{dimension = [{axis = "length", exponent = 1 : i64}]}, {dimension = []}], sec.static_id = 1 : i32} : () -> ()
  func.func @keep(%value: !sec.unit_dimension) -> i1 {
    %slot = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "kept", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32} : () -> !sec.storage<!sec.unit_dimension>
    "sec.storage.init"(%slot, %value) : (!sec.storage<!sec.unit_dimension>, !sec.unit_dimension) -> ()
    %kept = "sec.storage.load"(%slot) : (!sec.storage<!sec.unit_dimension>) -> !sec.unit_dimension
    %same = "sec.unit_dimension.compare"(%kept, %value) <{predicate = "eq"}> : (!sec.unit_dimension, !sec.unit_dimension) -> i1
    return %same : i1
  }
}
// CHECK: llvm.mlir.global internal constant @[[DESCRIPTOR:.*]]("6:length1;")
// CHECK: sec.static.global
// CHECK-SAME: {axis_count = 1 : i64, bytes = 10 : i64, literal = @[[DESCRIPTOR]]}
// CHECK-SAME: {axis_count = 0 : i64, bytes = 0 : i64}
// CHECK: func.func @keep(%{{.*}}: !llvm.struct<(ptr, i64, i64)>) -> i1
// CHECK: llvm.alloca
// CHECK: llvm.store
// CHECK: llvm.load
// CHECK-NOT: sec.unit_dimension
// NATIVE: llvm.mlir.global internal constant @axes()
