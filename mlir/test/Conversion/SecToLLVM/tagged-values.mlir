// RUN: sec-mlir-opt %s --split-input-file --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/mlir/sec_mlir_lowering.md — v11.33; rules/memory/layout.md §§ 15(9), 16(5), 47.5.

!U = !sec.union<identity = "main::Figure", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Box", kind = "fields", fields = [#sec.union_field<name = "Width", type = !sec.int>, #sec.union_field<name = "Height", type = !sec.int>]>, #sec.union_variant<index = 1, name = "Dot", kind = "empty", fields = []>, #sec.union_variant<index = 2, name = "Count", kind = "single", payload = i8, fields = []>]>

module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128"} {
// The smallest tag (i8, value = declaration index) comes first; every variant
// shares one payload area anchored by the most aligned payload ({i64, i64})
// and as large as the largest. A payload is written through the area address.
// CHECK-LABEL: llvm.func hidden @make_count
// CHECK: llvm.alloca %{{.*}} x !llvm.struct<(i8, array<2 x i64>)>
// CHECK: %[[TAG:.*]] = llvm.mlir.constant(2 : i8) : i8
// CHECK: llvm.insertvalue %[[TAG]], %{{.*}}[0] : !llvm.struct<(i8, array<2 x i64>)>
// CHECK: %[[AREA:.*]] = llvm.getelementptr %{{.*}}[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, array<2 x i64>)>
// CHECK: llvm.store %{{.*}}, %[[AREA]] : i8, !llvm.ptr
// CHECK: llvm.load %{{.*}} : !llvm.ptr -> !llvm.struct<(i8, array<2 x i64>)>
func.func @make_count(%value: i8) -> !U {
  %made = "sec.union.construct"(%value) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 2 : i32}> : (i8) -> !U
  return %made : !U
}

// A variant test compares the tag; a field projection loads its variant's
// fields from the shared area on the guarded edge.
// CHECK-LABEL: llvm.func hidden @box_height
// CHECK: %[[KIND:.*]] = llvm.extractvalue %{{.*}}[0] : !llvm.struct<(i8, array<2 x i64>)>
// CHECK: %[[WANT:.*]] = llvm.mlir.constant(0 : i8) : i8
// CHECK: llvm.icmp "eq" %[[KIND]], %[[WANT]] : i8
// CHECK: %[[FIELDS:.*]] = llvm.load %{{.*}} : !llvm.ptr -> !llvm.struct<(i64, i64)>
// CHECK: llvm.extractvalue %[[FIELDS]][1] : !llvm.struct<(i64, i64)>
func.func @box_height(%shape: !U, %other: !sec.int) -> !sec.int {
  %is = "sec.union.is_variant"(%shape) <{variant = 0 : i32}> : (!U) -> i1
  cf.cond_br %is, ^box, ^rest
^box:
  %height = "sec.union.unwrap_field"(%shape) <{field = "Height", payloadAction = "copy-trivial", variant = 0 : i32}> : (!U) -> !sec.int
  return %height : !sec.int
^rest:
  return %other : !sec.int
}
}

// -----

!R = !sec.result<!sec.int, i8>

module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128"} {
// Result is a 1-byte tag (Ok = 0, Err = 1) and the area of max(T, E): the
// i64 anchors it, so i8 Err shares its bytes.
// CHECK-LABEL: llvm.func hidden @fail
// CHECK: llvm.mlir.constant(1 : i8) : i8
// CHECK: llvm.store %{{.*}}, %{{.*}} : i8, !llvm.ptr
// CHECK: llvm.load %{{.*}} : !llvm.ptr -> !llvm.struct<(i8, array<1 x i64>)>
func.func @fail(%code: i8) -> !R {
  %failed = "sec.result.err"(%code) : (i8) -> !R
  return %failed : !R
}

// CHECK-LABEL: llvm.func hidden @either
// CHECK: %[[TAG:.*]] = llvm.extractvalue %{{.*}}[0] : !llvm.struct<(i8, array<1 x i64>)>
// CHECK: %[[OK:.*]] = llvm.mlir.constant(0 : i8) : i8
// CHECK: llvm.icmp "ne" %[[TAG]], %[[OK]] : i8
// CHECK: llvm.load %{{.*}} : !llvm.ptr -> i64
func.func @either(%value: !R, %fallback: !sec.int) -> !sec.int {
  %is_err = "sec.result.is_err"(%value) : (!R) -> i1
  cf.cond_br %is_err, ^err, ^ok
^err:
  %code = "sec.result.unwrap_err"(%value) : (!R) -> i8
  return %fallback : !sec.int
^ok:
  %found = "sec.result.unwrap_ok"(%value) : (!R) -> !sec.int
  return %found : !sec.int
}
}

// -----

!U = !sec.union<identity = "main::Mixed", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Small", kind = "single", payload = i8, fields = []>, #sec.union_variant<index = 1, name = "Pair", kind = "fields", fields = [#sec.union_field<name = "a", type = i16>, #sec.union_field<name = "b", type = i8>, #sec.union_field<name = "c", type = i8>, #sec.union_field<name = "d", type = i8>]>, #sec.union_variant<index = 2, name = "Wide", kind = "single", payload = i32, fields = []>]>

module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>, sec.target_data_layout = "e-m:e-p:32:32-Fi8-i64:64-v128:64:128-a:0:32-n32-S64"} {
// The area is padding-free: one i32 unit (the largest payload alignment)
// and trailing bytes up to the largest payload ({i16, i8, i8, i8} = 6
// bytes): 4 + 4 + 2, size 12. Padding inside a payload type would drop
// another payload's bytes when the whole value is loaded or returned.
// CHECK-LABEL: llvm.func hidden @wide
// CHECK: llvm.alloca %{{.*}} x !llvm.struct<(i8, array<1 x i32>, array<2 x i8>)>
func.func @wide(%value: i32) -> !U {
  %made = "sec.union.construct"(%value) <{fieldNames = [], payloadActions = ["copy-trivial"], variant = 2 : i32}> : (i32) -> !U
  return %made : !U
}
}

// -----

!U = !sec.union<identity = "main::Flag", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "On", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "Off", kind = "empty", fields = []>]>

module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// A union without payloads is its tag alone and needs no data layout.
// Mutable storage is one stack slot, allocated in the entry block.
// CHECK-LABEL: llvm.func hidden @keep
// CHECK-NEXT: llvm.mlir.constant(1 : i64)
// CHECK-NEXT: llvm.alloca %{{.*}} x !llvm.struct<(i8)>
// CHECK: llvm.store %{{.*}}, %{{.*}} : !llvm.struct<(i8)>, !llvm.ptr
// CHECK: llvm.load %{{.*}} : !llvm.ptr -> !llvm.struct<(i8)>
func.func @keep(%flag: !U, %go: i1) -> !U {
  cf.cond_br %go, ^store, ^done(%flag : !U)
^store:
  %slot = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "slot", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32} : () -> !sec.storage<!U>
  "sec.storage.init"(%slot, %flag) : (!sec.storage<!U>, !U) -> ()
  %loaded = "sec.storage.load"(%slot) : (!sec.storage<!U>) -> !U
  cf.br ^done(%loaded : !U)
^done(%result: !U):
  return %result : !U
}
}
