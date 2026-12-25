// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/declarations/static.md §§ 15-16; rules/memory/layout.md §§ 11-14, 20(6);
// rules/compiler/compile_time_evaluation.md § 32.

// Aggregate, string and enum statics become one internal global of their
// physical type. The data layout reaches LLVM, whose constant addresses
// follow it.
// CHECK: module attributes {{.*}}llvm.data_layout = "e-m:e-i64:64-n8:16:32:64-S128"
module attributes {sec.target_profile = "hosted", sec.target_data_layout = "e-m:e-i64:64-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// CHECK-DAG: llvm.mlir.global internal constant @runes(dense<[97, 252]> : tensor<2xi32>) {{.*}} : !llvm.array<2 x i32>
"sec.static.global"() <{initial = "aggregate", is_mutable = false, sym_name = "runes", type = !sec.array<!sec.rune, "2">}> {sec.static_initializer = ["97", "252"]} : () -> ()
// CHECK-DAG: llvm.mlir.global internal constant @grid(dense<{{\[\[}}1, 2], [3, -4]]> : tensor<2x2xi64>) {{.*}} : !llvm.array<2 x array<2 x i64>>
"sec.static.global"() <{initial = "aggregate", is_mutable = false, sym_name = "grid", type = !sec.array<!sec.array<!sec.int, "2">, "2">}> {sec.static_initializer = [["1", "2"], ["3", "-4"]]} : () -> ()
// CHECK-DAG: llvm.mlir.global internal constant @color(5 : i64) {{.*}} : i64
"sec.static.global"() <{initial = "enum", is_mutable = false, sym_name = "color", type = !sec.enum<identity = "E", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Green", value = "5">]>}> {sec.static_initializer = {enum = "Green"}} : () -> ()
// CHECK-DAG: llvm.mlir.global internal constant @names()
// CHECK-DAG: llvm.mlir.addressof @__sec_str.{{.*}} : !llvm.ptr
"sec.static.global"() <{initial = "aggregate", is_mutable = false, sym_name = "names", type = !sec.array<!sec.string, "2">}> {sec.static_initializer = [{string = "ab"}, {string = ""}]} : () -> ()
// CHECK-DAG: llvm.mlir.global internal @counts(dense<[1, 2]> : tensor<2xi64>)
"sec.static.global"() <{initial = "aggregate", is_mutable = true, sym_name = "counts", type = !sec.array<!sec.uint, "2">}> {sec.static_initializer = ["1", "2"]} : () -> ()

// An element of an immutable static is read at its address: neither the
// table nor an inner row is copied.
// CHECK-LABEL: llvm.func hidden @element
// CHECK-NOT: llvm.alloca
// CHECK-NOT: llvm.load {{.*}}array
// CHECK: %[[ROW:.*]] = llvm.getelementptr %{{.*}}[0, %{{.*}}] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<2 x array<2 x i64>>
// CHECK: %[[CELL:.*]] = llvm.getelementptr %[[ROW]][0, %{{.*}}] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<2 x i64>
// CHECK: llvm.load %[[CELL]] : !llvm.ptr -> i64
func.func @element(%i: !sec.uint, %j: !sec.uint) -> !sec.int {
  %table = "sec.static.load"() <{global = @grid}> : () -> !sec.array<!sec.array<!sec.int, "2">, "2">
  %row = "sec.array.extract"(%table, %i) <{action = "copy-trivial", bounds_kind = "proven-safe", bounds_proof = "constant"}> : (!sec.array<!sec.array<!sec.int, "2">, "2">, !sec.uint) -> !sec.array<!sec.int, "2">
  %cell = "sec.array.extract"(%row, %j) <{action = "copy-trivial", bounds_kind = "proven-safe", bounds_proof = "constant"}> : (!sec.array<!sec.int, "2">, !sec.uint) -> !sec.int
  return %cell : !sec.int
}

// A mutable static is read whole, so a later store never changes the value.
// CHECK-LABEL: llvm.func hidden @snapshot
// CHECK: llvm.load %{{.*}} : !llvm.ptr -> !llvm.array<2 x i64>
// CHECK: llvm.store %{{.*}}, %{{.*}} : !llvm.array<2 x i64>, !llvm.ptr
func.func @snapshot(%next: !sec.array<!sec.uint, "2">, %i: !sec.uint) -> !sec.uint {
  %old = "sec.static.load"() <{global = @counts}> : () -> !sec.array<!sec.uint, "2">
  "sec.static.store"(%next) <{global = @counts}> : (!sec.array<!sec.uint, "2">) -> ()
  %cell = "sec.array.extract"(%old, %i) <{action = "copy-trivial", bounds_kind = "proven-safe", bounds_proof = "constant"}> : (!sec.array<!sec.uint, "2">, !sec.uint) -> !sec.uint
  return %cell : !sec.uint
}
}
