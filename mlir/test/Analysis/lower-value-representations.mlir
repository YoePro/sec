// RUN: sec-mlir-opt %s -split-input-file --sec-resolve-layouts --sec-lower-value-representations --sec-verify-resolved-layouts --sec-verify-representation-lowering --sec-verify-layout-obligations | FileCheck %s
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md §§ 35-38, 42;
// rules/mlir/lowering-versions/sec_mlir_lowering_v20.md §§ 2-3, 5-7, 9-10, 13:
// Places get the canonical layout of the type they denote; field, element
// and payload projections, reads and writes become sec.repr operations with
// the recorded offset, stride, tag and admission; erased obligations get
// their discharge record; the rest stays high-level with its reason.

!pt = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!res = !sec.result<!sec.int, i1>
!opt = !sec.union<identity = "main::Option<int>", typeArguments = [!sec.int], variants = [#sec.union_variant<index = 0, name = "Some", kind = "single", payload = !sec.int, fields = []>, #sec.union_variant<index = 1, name = "None", kind = "empty", fields = []>]>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pt}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.int}, L4 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L5 = {completeness = "incomplete", kind = "variant", missing = ["payload-layout"], proof = "unresolved", type = !opt}}} {
  // CHECK-LABEL: func.func @field
  // CHECK: %[[F:.*]] = "sec.repr.project_field"(%arg0) <{field = 1 : i32, layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">, offset = 8 : i64}> {sec.layout = #sec.layout<id = 3, plan = "Pe45b022999ae1252">}
  // CHECK: "sec.repr.store_validated"(%[[F]], %arg1) <{layout = #sec.layout<id = 3, plan = "Pe45b022999ae1252">}>
  // CHECK: "sec.repr.load_validated"(%[[F]]) <{admission = "trivial", layout = #sec.layout<id = 3, plan = "Pe45b022999ae1252">}>
  // CHECK-NOT: sec.place.
  func.func @field(%p: !sec.place<!pt, "rw">, %v: !sec.int) -> !sec.int {
    %f = "sec.place.field"(%p) <{field = 1 : i32}> : (!sec.place<!pt, "rw">) -> !sec.place<!sec.int, "rw">
    "sec.place.write"(%f, %v) : (!sec.place<!sec.int, "rw">, !sec.int) -> ()
    %x = "sec.place.read"(%f) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "rw">) -> !sec.int
    return %x : !sec.int
  }

  // CHECK-LABEL: func.func @elements
  // CHECK: "sec.repr.project_element"(%arg0, %arg2) <{bounds_kind = "proven-safe", bounds_proof = "analysis", layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">, stride = 8 : i64}>
  // CHECK-NEXT: "sec.repr.discharge"() <{obligation = "bounds", outcome = "statically-discharged", proof = "analysis"}>
  // CHECK: %[[IN:.*]] = "sec.place.array_index_in_bounds"
  // CHECK: "sec.repr.project_element"(%arg0, %arg1) <{bounds_kind = "runtime-check", bounds_proof = "guarded", layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">, stride = 8 : i64}>
  // CHECK-NEXT: "sec.repr.discharge"(%[[IN]]) <{obligation = "bounds", outcome = "runtime-materialized"}>
  func.func @elements(%a: !sec.place<!arr, "ro">, %i: !sec.uint, %k: !sec.uint) -> !sec.int {
    %first = "sec.place.array_element"(%a, %k) <{bounds_kind = "proven-safe", bounds_proof = "analysis"}> : (!sec.place<!arr, "ro">, !sec.uint) -> !sec.place<!sec.int, "ro">
    %in = "sec.place.array_index_in_bounds"(%a, %i) <{index_signed = false}> : (!sec.place<!arr, "ro">, !sec.uint) -> i1
    cf.cond_br %in, ^inside, ^outside
  ^inside:
    %e = "sec.place.array_element"(%a, %i) <{bounds_kind = "runtime-check", bounds_proof = "guarded"}> : (!sec.place<!arr, "ro">, !sec.uint) -> !sec.place<!sec.int, "ro">
    %x = "sec.place.read"(%e) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    return %x : !sec.int
  ^outside:
    %y = "sec.place.read"(%first) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    return %y : !sec.int
  }

  // CHECK-LABEL: func.func @payload
  // CHECK: "sec.place.read"(%arg0) <{action = "copy-trivial"}> {sec.layout = #sec.layout<id = 4, plan = "Pe45b022999ae1252">, sec.repr_deferred = "validating-load"}
  // CHECK: %[[ERR:.*]] = "sec.result.is_err"
  // CHECK: "sec.repr.project_variant"(%arg0) <{active_proof = "guarded", layout = #sec.layout<id = 4, plan = "Pe45b022999ae1252">, offset = 8 : i64, tag = 0 : i64, variant = 0 : i32}>
  // CHECK-NEXT: "sec.repr.discharge"(%[[ERR]]) <{obligation = "active-variant", outcome = "runtime-materialized"}>
  // CHECK: "sec.repr.load_validated"
  func.func @payload(%r: !sec.place<!res, "ro">) -> !sec.int {
    %whole = "sec.place.read"(%r) <{action = "copy-trivial"}> : (!sec.place<!res, "ro">) -> !res
    %err = "sec.result.is_err"(%whole) : (!res) -> i1
    cf.cond_br %err, ^bad, ^ok
  ^ok:
    %p = "sec.place.union_payload"(%r) <{variant = 0 : i32}> : (!sec.place<!res, "ro">) -> !sec.place<!sec.int, "ro">
    %x = "sec.place.read"(%p) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    return %x : !sec.int
  ^bad:
    %z = "sec.const.int"() <{value = "0"}> : () -> !sec.int
    return %z : !sec.int
  }

  // The emitted roots of a match: a read-only Place over the tested SSA value,
  // and a storage Place whose whole value is never replaced after its load.
  // CHECK-LABEL: func.func @roots
  // CHECK: "sec.repr.project_variant"(%{{.*}}) <{active_proof = "guarded", layout = #sec.layout<id = 4, plan = "Pe45b022999ae1252">, offset = 8 : i64, tag = 1 : i64, variant = 1 : i32}>
  // CHECK: "sec.repr.project_variant"(%{{.*}}) <{active_proof = "guarded", layout = #sec.layout<id = 4, plan = "Pe45b022999ae1252">, offset = 8 : i64, tag = 0 : i64, variant = 0 : i32}>
  func.func @roots(%v: !res) -> i1 {
    %err = "sec.result.is_err"(%v) : (!res) -> i1
    cf.cond_br %err, ^bad, ^stored
  ^bad:
    %b = "sec.place.value"(%v) <{address_space = "ordinary", place_root_id = 1 : i32, storage_identity = 1 : i32}> : (!res) -> !sec.place<!res, "ro">
    %e = "sec.place.union_payload"(%b) <{variant = 1 : i32}> : (!sec.place<!res, "ro">) -> !sec.place<i1, "ro">
    %flag = "sec.place.read"(%e) <{action = "copy-trivial"}> : (!sec.place<i1, "ro">) -> i1
    return %flag : i1
  ^stored:
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "s", sec.storage_class = "local-automatic", sec.storage_id = 2 : i32, sec.address_taken = true} : () -> !sec.storage<!res>
    "sec.storage.init"(%s, %v) : (!sec.storage<!res>, !res) -> ()
    %loaded = "sec.storage.load"(%s) : (!sec.storage<!res>) -> !res
    %bad = "sec.result.is_err"(%loaded) : (!res) -> i1
    cf.cond_br %bad, ^none, ^ok
  ^ok:
    %root = "sec.place.storage"(%s) <{address_space = "ordinary", place_root_id = 2 : i32, storage_identity = 2 : i32}> : (!sec.storage<!res>) -> !sec.place<!res, "rw">
    %p = "sec.place.union_payload"(%root) <{variant = 0 : i32}> : (!sec.place<!res, "rw">) -> !sec.place<!sec.int, "rw">
    %t = "sec.const.bool"() <{value = true}> : () -> i1
    return %t : i1
  ^none:
    return %bad : i1
  }

  // A store may replace the whole stored value after its test.
  // CHECK-LABEL: func.func @replaced
  // CHECK: "sec.place.union_payload"(%{{.*}}) <{variant = 0 : i32}> {sec.layout = #sec.layout<id = 3, plan = "Pe45b022999ae1252">, sec.repr_deferred = "no-dominating-guard"}
  func.func @replaced(%v: !res, %w: !res) {
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "s", sec.storage_class = "local-automatic", sec.storage_id = 3 : i32, sec.address_taken = true} : () -> !sec.storage<!res>
    "sec.storage.init"(%s, %v) : (!sec.storage<!res>, !res) -> ()
    %loaded = "sec.storage.load"(%s) : (!sec.storage<!res>) -> !res
    %bad = "sec.result.is_err"(%loaded) : (!res) -> i1
    cf.cond_br %bad, ^none, ^ok
  ^ok:
    "sec.storage.store"(%s, %w) : (!sec.storage<!res>, !res) -> ()
    %root = "sec.place.storage"(%s) <{address_space = "ordinary", place_root_id = 3 : i32, storage_identity = 3 : i32}> : (!sec.storage<!res>) -> !sec.place<!res, "rw">
    %p = "sec.place.union_payload"(%root) <{variant = 0 : i32}> : (!sec.place<!res, "rw">) -> !sec.place<!sec.int, "rw">
    return
  ^none:
    return
  }

  // CHECK-LABEL: func.func @deferred
  // CHECK: "sec.place.union_payload"(%arg0) <{variant = 0 : i32}> {sec.layout = #sec.layout<id = 3, plan = "Pe45b022999ae1252">, sec.repr_deferred = "no-layout"}
  // CHECK: "sec.place.union_payload"(%arg1) <{variant = 1 : i32}> {sec.repr_deferred = "no-dominating-guard"}
  func.func @deferred(%o: !sec.place<!opt, "ro">, %r: !sec.place<!res, "ro">) {
    %some = "sec.place.union_payload"(%o) <{variant = 0 : i32}> : (!sec.place<!opt, "ro">) -> !sec.place<!sec.int, "ro">
    %e = "sec.place.union_payload"(%r) <{variant = 1 : i32}> : (!sec.place<!res, "ro">) -> !sec.place<i1, "ro">
    return
  }
}

// -----

// A schema-19 predecessor module has no layout plan and is left unchanged.
// CHECK-LABEL: func.func @predecessor
// CHECK: "sec.place.field"(%arg0) <{field = 0 : i32}> : (
// CHECK-NOT: sec.repr
!pt = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "y", type = !sec.int, tags = []>]>
module attributes {sec.dialect_version = 19 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @predecessor(%p: !sec.place<!pt, "ro">) -> !sec.int {
    %f = "sec.place.field"(%p) <{field = 0 : i32}> : (!sec.place<!pt, "ro">) -> !sec.place<!sec.int, "ro">
    %x = "sec.place.read"(%f) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    return %x : !sec.int
  }
}
