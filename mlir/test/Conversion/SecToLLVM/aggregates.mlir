// RUN: sec-mlir-opt %s --split-input-file --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/memory/layout.md §§ 11-13, 20(6); sec-lower-tagged-values.

!P = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "label", type = ui8, tags = []>]>

module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// A struct is a literal struct of its stored fields in declaration order.
// CHECK-LABEL: llvm.func hidden @make(%{{.*}}: i64, %{{.*}}: i8) -> !llvm.struct<(i64, i8)>
// CHECK: %[[UNDEF:.*]] = llvm.mlir.undef : !llvm.struct<(i64, i8)>
// CHECK: %[[X:.*]] = llvm.insertvalue %{{.*}}, %[[UNDEF]][0]
// CHECK: llvm.insertvalue %{{.*}}, %[[X]][1]
func.func @make(%x: !sec.int, %label: ui8) -> !P {
  %p = "sec.struct.construct"(%x, %label) <{field_actions = ["construct-direct", "construct-direct"], field_origins = ["explicit", "explicit"]}> : (!sec.int, ui8) -> !P
  return %p : !P
}

// CHECK-LABEL: llvm.func hidden @label
// CHECK: llvm.extractvalue %{{.*}}[1] : !llvm.struct<(i64, i8)>
func.func @label(%p: !P) -> ui8 {
  %l = "sec.struct.extract"(%p) <{action = "copy-trivial", field = 1 : i32}> : (!P) -> ui8
  return %l : ui8
}

// CHECK-LABEL: llvm.func hidden @relabel
// CHECK: llvm.insertvalue %{{.*}}, %{{.*}}[1] : !llvm.struct<(i64, i8)>
func.func @relabel(%p: !P, %l: ui8) -> !P {
  %q = "sec.struct.replace_field"(%p, %l) <{field = 1 : i32}> : (!P, ui8) -> !P
  return %q : !P
}
}

// -----

!A = !sec.array<!sec.int, "3">

module attributes {dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// A fixed array is exactly N element slots; a runtime index reads through an
// entry-block slot after the upstream bounds guard.
// CHECK-LABEL: llvm.func hidden @at(%{{.*}}: !llvm.array<3 x i64>, %{{.*}}: i64) -> i64
// CHECK: llvm.alloca %{{.*}} x !llvm.array<3 x i64>
// CHECK: llvm.store
// CHECK: %[[ADDR:.*]] = llvm.getelementptr %{{.*}}[0, %{{.*}}] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.array<3 x i64>
// CHECK: llvm.load %[[ADDR]] : !llvm.ptr -> i64
func.func @at(%a: !A, %i: !sec.int) -> !sec.int {
  %v = "sec.array.extract"(%a, %i) <{action = "copy-trivial", bounds_kind = "runtime-check", bounds_proof = "guarded"}> : (!A, !sec.int) -> !sec.int
  return %v : !sec.int
}

// The signed bound check rejects negatives and indices at or past N.
// CHECK-LABEL: llvm.func hidden @inside
// CHECK: %[[N:.*]] = llvm.mlir.constant(3 : i64) : i64
// CHECK: llvm.icmp "ult" %{{.*}}, %[[N]] : i64
// CHECK: llvm.icmp "sge"
// CHECK: llvm.and
func.func @inside(%a: !A, %i: !sec.int) -> i1 {
  %ok = "sec.array.index_in_bounds"(%a, %i) <{index_signed = true}> : (!A, !sec.int) -> i1
  return %ok : i1
}

// CHECK-LABEL: llvm.func hidden @count
// CHECK: llvm.mlir.constant(3 : i64) : i64
func.func @count(%a: !A) -> !sec.uint {
  %n = "sec.array.len"(%a) : (!A) -> !sec.uint
  return %n : !sec.uint
}
}

// -----

module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// A mutable string is one descriptor slot in the entry block.
// CHECK-LABEL: llvm.func hidden @keep
// CHECK: llvm.alloca %{{.*}} x !llvm.struct<(ptr, i64)>
// CHECK: llvm.store %{{.*}}, %{{.*}} : !llvm.struct<(ptr, i64)>, !llvm.ptr
// CHECK: llvm.load %{{.*}} : !llvm.ptr -> !llvm.struct<(ptr, i64)>
func.func @keep(%text: !sec.string) -> !sec.string {
  %slot = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "text", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32} : () -> !sec.storage<!sec.string>
  "sec.storage.init"(%slot, %text) : (!sec.storage<!sec.string>, !sec.string) -> ()
  %read = "sec.storage.load"(%slot) : (!sec.storage<!sec.string>) -> !sec.string
  return %read : !sec.string
}
}
