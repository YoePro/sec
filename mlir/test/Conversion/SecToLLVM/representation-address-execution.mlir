// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md §§ 35(5), 36-38;
// rules/mlir/lowering-versions/sec_mlir_lowering_v20.md §§ 6-7, 9-10:
// schema-20 Places rooted in local aggregate storage become byte addresses
// at the recorded offsets and strides, with the alignment the chain proves.
// Also executed as a linked program by
// internal/mlir/representation_address_native_test.go: each case writes
// through a Place and reads the same storage back through the value path,
// so the two representations must agree on every byte position; main
// returns the failing case ID or 0.
// CHECK-NOT: "sec.
// CHECK-LABEL: llvm.func @field
// CHECK: %[[EIGHT:.*]] = llvm.mlir.constant(8 : i64) : i64
// CHECK: %[[LABEL:.*]] = llvm.getelementptr %{{.*}}[%[[EIGHT]]] : (!llvm.ptr, i64) -> !llvm.ptr, i8
// CHECK: llvm.store %{{.*}}, %[[LABEL]] {alignment = 1 : i64} : i8, !llvm.ptr
// CHECK: llvm.load %{{.*}} {alignment = 8 : i64} : !llvm.ptr -> i64
// CHECK-LABEL: llvm.func @element
// CHECK: %[[STRIDE:.*]] = llvm.mlir.constant(8 : i64) : i64
// CHECK: %[[OFFSET:.*]] = llvm.mul %{{.*}}, %[[STRIDE]] : i64
// CHECK: llvm.getelementptr %{{.*}}[%[[OFFSET]]] : (!llvm.ptr, i64) -> !llvm.ptr, i8
// CHECK-LABEL: llvm.func @payload
// CHECK: llvm.getelementptr %{{.*}}[%{{.*}}] : (!llvm.ptr, i64) -> !llvm.ptr, i8
// CHECK: llvm.load %{{.*}} {alignment = 8 : i64} : !llvm.ptr -> i64

!P = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "label", type = ui8, tags = []>]>
!A = !sec.array<!sec.int, "3">
!R = !sec.result<!sec.int, i1>
!C = !sec.enum<identity = "main::Color", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Red", value = "0">, #sec.enum_case<ordinal = 1, name = "Green", value = "1">]>
!T = !sec.struct<identity = "main::Tagged", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = ui8, tags = []>, #sec.struct_field<ordinal = 1, name = "color", type = !C, tags = []>]>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !P}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 3 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 24 : i64, stride = 24 : i64, type = !A}, L3 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.int}, L4 = {admission = "trivial", align = 1 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 1 : i64, stride = 1 : i64, type = ui8}, L5 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !R, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L6 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "enum", obligations = ["enum-discriminant"], proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !C}, L7 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["enum-discriminant"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !T}}} {
  // Writes label through its Place; returns x read through its Place and
  // label read back from the loaded struct value.
  func.func @field(%x: !sec.int, %label: ui8) -> (!sec.int, ui8) {
    %zero = "sec.const.int"() <{value = "0"}> : () -> ui8
    %p = "sec.struct.construct"(%x, %zero) <{field_actions = ["copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit"]}> : (!sec.int, ui8) -> !P
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "p", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!P>
    "sec.storage.init"(%s, %p) : (!sec.storage<!P>, !P) -> ()
    %root = "sec.place.storage"(%s) <{address_space = "ordinary", place_root_id = 1 : i32, storage_identity = 1 : i32}> : (!sec.storage<!P>) -> !sec.place<!P, "rw">
    %labelPlace = "sec.place.field"(%root) <{field = 1 : i32}> : (!sec.place<!P, "rw">) -> !sec.place<ui8, "rw">
    "sec.place.write"(%labelPlace, %label) : (!sec.place<ui8, "rw">, ui8) -> ()
    %xPlace = "sec.place.field"(%root) <{field = 0 : i32}> : (!sec.place<!P, "rw">) -> !sec.place<!sec.int, "rw">
    %readX = "sec.place.read"(%xPlace) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "rw">) -> !sec.int
    %whole = "sec.storage.load"(%s) : (!sec.storage<!P>) -> !P
    %readLabel = "sec.struct.extract"(%whole) <{action = "copy-trivial", field = 1 : i32}> : (!P) -> ui8
    return %readX, %readLabel : !sec.int, ui8
  }

  // Writes element `at` through its guarded Place and reads it back from
  // the loaded array value.
  func.func @element(%at: !sec.uint, %value: !sec.int) -> !sec.int {
    %a0 = "sec.const.int"() <{value = "10"}> : () -> !sec.int
    %a1 = "sec.const.int"() <{value = "11"}> : () -> !sec.int
    %a2 = "sec.const.int"() <{value = "12"}> : () -> !sec.int
    %array = "sec.array.construct"(%a0, %a1, %a2) <{segment_actions = ["construct-direct", "construct-direct", "construct-direct"], segment_kinds = ["element", "element", "element"], segment_lengths = ["1", "1", "1"]}> : (!sec.int, !sec.int, !sec.int) -> !A
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "a", sec.storage_class = "local-automatic", sec.storage_id = 2 : i32, sec.address_taken = true} : () -> !sec.storage<!A>
    "sec.storage.init"(%s, %array) : (!sec.storage<!A>, !A) -> ()
    %root = "sec.place.storage"(%s) <{address_space = "ordinary", place_root_id = 2 : i32, storage_identity = 2 : i32}> : (!sec.storage<!A>) -> !sec.place<!A, "rw">
    %in = "sec.place.array_index_in_bounds"(%root, %at) <{index_signed = false}> : (!sec.place<!A, "rw">, !sec.uint) -> i1
    cf.cond_br %in, ^inside, ^outside
  ^inside:
    %e = "sec.place.array_element"(%root, %at) <{bounds_kind = "runtime-check", bounds_proof = "guarded"}> : (!sec.place<!A, "rw">, !sec.uint) -> !sec.place<!sec.int, "rw">
    "sec.place.write"(%e, %value) : (!sec.place<!sec.int, "rw">, !sec.int) -> ()
    %whole = "sec.storage.load"(%s) : (!sec.storage<!A>) -> !A
    %back = "sec.array.extract"(%whole, %at) <{action = "copy-trivial", bounds_kind = "runtime-check", bounds_proof = "guarded"}> : (!A, !sec.uint) -> !sec.int
    return %back : !sec.int
  ^outside:
    %none = "sec.const.int"() <{value = "-1"}> : () -> !sec.int
    return %none : !sec.int
  }

  // Reads the Ok payload of a stored Result through its Place on the
  // non-error edge.
  func.func @payload(%value: !sec.int) -> !sec.int {
    %ok = "sec.result.ok"(%value) : (!sec.int) -> !R
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "r", sec.storage_class = "local-automatic", sec.storage_id = 3 : i32, sec.address_taken = true} : () -> !sec.storage<!R>
    "sec.storage.init"(%s, %ok) : (!sec.storage<!R>, !R) -> ()
    %loaded = "sec.storage.load"(%s) : (!sec.storage<!R>) -> !R
    %err = "sec.result.is_err"(%loaded) : (!R) -> i1
    cf.cond_br %err, ^bad, ^good
  ^good:
    %value_ok = "sec.result.unwrap_ok"(%loaded) : (!R) -> !sec.int
    %root = "sec.place.storage"(%s) <{address_space = "ordinary", place_root_id = 3 : i32, storage_identity = 3 : i32}> : (!sec.storage<!R>) -> !sec.place<!R, "ro">
    %p = "sec.place.union_payload"(%root) <{variant = 0 : i32}> : (!sec.place<!R, "ro">) -> !sec.place<!sec.int, "ro">
    %x = "sec.place.read"(%p) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    return %x : !sec.int
  ^bad:
    %reason = "sec.result.unwrap_err"(%loaded) : (!R) -> i1
    %none = "sec.const.int"() <{value = "-1"}> : () -> !sec.int
    return %none : !sec.int
  }

  // Writes an enum field through its Place: the enum carrier travels through
  // the enum lowering on the representation operations.
  func.func @enumField(%flag: ui8) -> i1 {
    %red = "sec.enum.constant"() <{caseOrdinal = 0 : i32}> : () -> !C
    %green = "sec.enum.constant"() <{caseOrdinal = 1 : i32}> : () -> !C
    %t = "sec.struct.construct"(%flag, %red) <{field_actions = ["copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit"]}> : (ui8, !C) -> !T
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "t", sec.storage_class = "local-automatic", sec.storage_id = 4 : i32, sec.address_taken = true} : () -> !sec.storage<!T>
    "sec.storage.init"(%s, %t) : (!sec.storage<!T>, !T) -> ()
    %root = "sec.place.storage"(%s) <{address_space = "ordinary", place_root_id = 4 : i32, storage_identity = 4 : i32}> : (!sec.storage<!T>) -> !sec.place<!T, "rw">
    %colorPlace = "sec.place.field"(%root) <{field = 1 : i32}> : (!sec.place<!T, "rw">) -> !sec.place<!C, "rw">
    "sec.place.write"(%colorPlace, %green) : (!sec.place<!C, "rw">, !C) -> ()
    %whole = "sec.storage.load"(%s) : (!sec.storage<!T>) -> !T
    %color = "sec.struct.extract"(%whole) <{action = "copy-trivial", field = 1 : i32}> : (!T) -> !C
    %same = "sec.enum.cmp"(%color, %green) <{predicate = "eq"}> : (!C, !C) -> i1
    return %same : i1
  }

  func.func @main() -> i32 attributes {sec.function_id = "main::main()", sec.source_name = "main", sec.extern = false, sec.unsafe = false, sec.parameter_names = []} {
    %x = "sec.const.int"() <{value = "40"}> : () -> !sec.int
    %label = "sec.const.int"() <{value = "7"}> : () -> ui8
    %readX, %readLabel = func.call @field(%x, %label) : (!sec.int, ui8) -> (!sec.int, ui8)
    %c1 = "sec.int.cmp"(%readX, %x) <{predicate = "eq"}> : (!sec.int, !sec.int) -> i1
    %c2 = "sec.int.cmp"(%readLabel, %label) <{predicate = "eq"}> : (ui8, ui8) -> i1
    %at = "sec.const.int"() <{value = "2"}> : () -> !sec.uint
    %v = "sec.const.int"() <{value = "99"}> : () -> !sec.int
    %back = func.call @element(%at, %v) : (!sec.uint, !sec.int) -> !sec.int
    %c3 = "sec.int.cmp"(%back, %v) <{predicate = "eq"}> : (!sec.int, !sec.int) -> i1
    %five = "sec.const.int"() <{value = "5"}> : () -> !sec.int
    %payload = func.call @payload(%five) : (!sec.int) -> !sec.int
    %c4 = "sec.int.cmp"(%payload, %five) <{predicate = "eq"}> : (!sec.int, !sec.int) -> i1
    %seven = "sec.const.int"() <{value = "7"}> : () -> ui8
    %c5 = func.call @enumField(%seven) : (ui8) -> i1
    %ok = arith.constant 0 : i32
    %f5 = arith.constant 5 : i32
    %s5 = arith.select %c5, %ok, %f5 : i32
    %f1 = arith.constant 1 : i32
    %f2 = arith.constant 2 : i32
    %f3 = arith.constant 3 : i32
    %f4 = arith.constant 4 : i32
    %s4 = arith.select %c4, %s5, %f4 : i32
    %s3 = arith.select %c3, %s4, %f3 : i32
    %s2 = arith.select %c2, %s3, %f2 : i32
    %s1 = arith.select %c1, %s2, %f1 : i32
    return %s1 : i32
  }
}
