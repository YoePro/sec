// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/declarations/struct.md § 15A; rules/memory/layout.md § 47.5;
// rules/mlir/packages/sec-mlir-dialect_package24.md §§ 35(4)-(5), 36-37, 39:
// a record with placement = "explicit" (MD-019 pack/byteOffset/minAlign) is
// realized by a packed literal struct with explicit padding, its storage slot
// keeps the record's alignment, and a Place into a field below its natural
// alignment is accessed with the alignment the chain proves (unaligned). A
// natural struct holding an explicit one is padded at its natural offsets.
// Also executed as a linked program by
// internal/mlir/representation_address_native_test.go; main returns the
// failing case ID or 0.
// CHECK-NOT: "sec.
// CHECK-LABEL: llvm.func hidden @header
// CHECK: %[[H:.*]] = llvm.alloca %{{.*}} x i8 {alignment = 1 : i64}
// CHECK: llvm.store %{{.*}}, %[[H]] : !llvm.struct<packed (i8, i32, i16)>, !llvm.ptr
// CHECK: %[[SIZE:.*]] = llvm.getelementptr %[[H]][1] : (!llvm.ptr) -> !llvm.ptr, i8
// CHECK: llvm.store %{{.*}}, %[[SIZE]] {alignment = 1 : i64} : i32, !llvm.ptr
// CHECK: %[[FLAGS:.*]] = llvm.getelementptr %[[H]][5] : (!llvm.ptr) -> !llvm.ptr, i8
// CHECK: llvm.load %[[FLAGS]] {alignment = 1 : i64} : !llvm.ptr -> i16
// CHECK-LABEL: llvm.func hidden @wide
// CHECK: %[[W:.*]] = llvm.alloca %{{.*}} x i8 {alignment = 16 : i64}
// CHECK: llvm.store %{{.*}}, %[[W]] : !llvm.struct<packed (i8, array<7 x i8>, i64)>, !llvm.ptr
// CHECK: %[[B:.*]] = llvm.getelementptr %[[W]][8] : (!llvm.ptr) -> !llvm.ptr, i8
// CHECK: llvm.store %{{.*}}, %[[B]] : i64, !llvm.ptr
// CHECK-LABEL: llvm.func hidden @outer
// CHECK: llvm.alloca %{{.*}} x !llvm.struct<packed (i8, array<15 x i8>, struct<packed (i8, array<7 x i8>, i64)>)> {alignment = 16 : i64}

!H = !sec.struct<identity = "main::Header", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "tag", type = ui8, tags = []>, #sec.struct_field<ordinal = 1, name = "size", type = ui32, tags = []>, #sec.struct_field<ordinal = 2, name = "flags", type = ui16, tags = []>]>
!W = !sec.struct<identity = "main::Wide", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "a", type = ui8, tags = []>, #sec.struct_field<ordinal = 1, name = "b", type = ui64, tags = []>]>
!O = !sec.struct<identity = "main::Outer", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "lead", type = ui8, tags = []>, #sec.struct_field<ordinal = 1, name = "wide", type = !W, tags = []>]>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 1 : i64, completeness = "complete", field_offsets = [0 : i64, 1 : i64, 5 : i64], kind = "struct", placement = "explicit", proof = "resolved", size = 7 : i64, stride = 7 : i64, type = !H}, L2 = {admission = "trivial", align = 16 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", placement = "explicit", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !W}, L3 = {admission = "trivial", align = 16 : i64, completeness = "complete", field_offsets = [0 : i64, 16 : i64], kind = "struct", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !O}, L5 = {admission = "trivial", align = 1 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 1 : i64, stride = 1 : i64, type = ui8}, L6 = {admission = "trivial", align = 2 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 2 : i64, stride = 2 : i64, type = ui16}, L7 = {admission = "trivial", align = 4 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 4 : i64, stride = 4 : i64, type = ui32}, L8 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = ui64}}} {
  // Writes size through its Place at offset 1, reads flags through its Place
  // at offset 5, and reads size and tag back from the loaded value.
  func.func @header(%size: ui32) -> (ui32, ui16, ui8) {
    %tag = "sec.const.int"() <{value = "9"}> : () -> ui8
    %zero = "sec.const.int"() <{value = "0"}> : () -> ui32
    %flags = "sec.const.int"() <{value = "513"}> : () -> ui16
    %h = "sec.struct.construct"(%tag, %zero, %flags) <{field_actions = ["copy-trivial", "copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit", "explicit"]}> : (ui8, ui32, ui16) -> !H
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "h", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!H>
    "sec.storage.init"(%s, %h) : (!sec.storage<!H>, !H) -> ()
    %root = "sec.place.storage"(%s) <{address_space = "ordinary", place_root_id = 1 : i32, storage_identity = 1 : i32}> : (!sec.storage<!H>) -> !sec.place<!H, "rw">
    %sizePlace = "sec.place.field"(%root) <{field = 1 : i32}> : (!sec.place<!H, "rw">) -> !sec.place<ui32, "rw">
    "sec.place.write"(%sizePlace, %size) : (!sec.place<ui32, "rw">, ui32) -> ()
    %flagsPlace = "sec.place.field"(%root) <{field = 2 : i32}> : (!sec.place<!H, "rw">) -> !sec.place<ui16, "rw">
    %readFlags = "sec.place.read"(%flagsPlace) <{action = "copy-trivial"}> : (!sec.place<ui16, "rw">) -> ui16
    %whole = "sec.storage.load"(%s) : (!sec.storage<!H>) -> !H
    %readSize = "sec.struct.extract"(%whole) <{action = "copy-trivial", field = 1 : i32}> : (!H) -> ui32
    %readTag = "sec.struct.extract"(%whole) <{action = "copy-trivial", field = 0 : i32}> : (!H) -> ui8
    return %readSize, %readFlags, %readTag : ui32, ui16, ui8
  }

  // A minAlign(16) struct: its slot is 16-aligned and b at offset 8 is
  // accessed 8-aligned.
  func.func @wide(%b: ui64) -> ui64 {
    %a = "sec.const.int"() <{value = "1"}> : () -> ui8
    %zero = "sec.const.int"() <{value = "0"}> : () -> ui64
    %w = "sec.struct.construct"(%a, %zero) <{field_actions = ["copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit"]}> : (ui8, ui64) -> !W
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "w", sec.storage_class = "local-automatic", sec.storage_id = 2 : i32, sec.address_taken = true} : () -> !sec.storage<!W>
    "sec.storage.init"(%s, %w) : (!sec.storage<!W>, !W) -> ()
    %root = "sec.place.storage"(%s) <{address_space = "ordinary", place_root_id = 2 : i32, storage_identity = 2 : i32}> : (!sec.storage<!W>) -> !sec.place<!W, "rw">
    %bPlace = "sec.place.field"(%root) <{field = 1 : i32}> : (!sec.place<!W, "rw">) -> !sec.place<ui64, "rw">
    "sec.place.write"(%bPlace, %b) : (!sec.place<ui64, "rw">, ui64) -> ()
    %whole = "sec.storage.load"(%s) : (!sec.storage<!W>) -> !W
    %back = "sec.struct.extract"(%whole) <{action = "copy-trivial", field = 1 : i32}> : (!W) -> ui64
    return %back : ui64
  }

  // A natural struct holding the 16-aligned Wide at its natural offset 16,
  // which the packed Wide alone would not give: b is read back through the
  // nested value.
  func.func @outer(%b: ui64) -> ui64 {
    %a = "sec.const.int"() <{value = "2"}> : () -> ui8
    %w = "sec.struct.construct"(%a, %b) <{field_actions = ["copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit"]}> : (ui8, ui64) -> !W
    %lead = "sec.const.int"() <{value = "4"}> : () -> ui8
    %o = "sec.struct.construct"(%lead, %w) <{field_actions = ["copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit"]}> : (ui8, !W) -> !O
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "o", sec.storage_class = "local-automatic", sec.storage_id = 3 : i32} : () -> !sec.storage<!O>
    "sec.storage.init"(%s, %o) : (!sec.storage<!O>, !O) -> ()
    %loaded = "sec.storage.load"(%s) : (!sec.storage<!O>) -> !O
    %inner = "sec.struct.extract"(%loaded) <{action = "copy-trivial", field = 1 : i32}> : (!O) -> !W
    %back = "sec.struct.extract"(%inner) <{action = "copy-trivial", field = 1 : i32}> : (!W) -> ui64
    return %back : ui64
  }

  func.func @main() -> i32 attributes {sec.function_id = "main::main()", sec.source_name = "main", sec.extern = false, sec.unsafe = false, sec.parameter_names = []} {
    %size = "sec.const.int"() <{value = "305419896"}> : () -> ui32
    %readSize, %readFlags, %readTag = func.call @header(%size) : (ui32) -> (ui32, ui16, ui8)
    %c1 = "sec.int.cmp"(%readSize, %size) <{predicate = "eq"}> : (ui32, ui32) -> i1
    %flags = "sec.const.int"() <{value = "513"}> : () -> ui16
    %c2 = "sec.int.cmp"(%readFlags, %flags) <{predicate = "eq"}> : (ui16, ui16) -> i1
    %tag = "sec.const.int"() <{value = "9"}> : () -> ui8
    %c3 = "sec.int.cmp"(%readTag, %tag) <{predicate = "eq"}> : (ui8, ui8) -> i1
    %b = "sec.const.int"() <{value = "1234605616436508552"}> : () -> ui64
    %wide = func.call @wide(%b) : (ui64) -> ui64
    %c4 = "sec.int.cmp"(%wide, %b) <{predicate = "eq"}> : (ui64, ui64) -> i1
    %outer = func.call @outer(%b) : (ui64) -> ui64
    %c5 = "sec.int.cmp"(%outer, %b) <{predicate = "eq"}> : (ui64, ui64) -> i1
    %ok = arith.constant 0 : i32
    %f1 = arith.constant 1 : i32
    %f2 = arith.constant 2 : i32
    %f3 = arith.constant 3 : i32
    %f4 = arith.constant 4 : i32
    %f5 = arith.constant 5 : i32
    %s5 = arith.select %c5, %ok, %f5 : i32
    %s4 = arith.select %c4, %s5, %f4 : i32
    %s3 = arith.select %c3, %s4, %f3 : i32
    %s2 = arith.select %c2, %s3, %f2 : i32
    %s1 = arith.select %c1, %s2, %f1 : i32
    return %s1 : i32
  }
}
