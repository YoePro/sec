// RUN: sec-mlir-opt %s | sec-mlir-opt | FileCheck %s
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v20.md §§ 4-9;
// rules/mlir/packages/sec-mlir-dialect_package24.md §§ 34-39, 42: the
// schema-20 layout queries and representation operations name a complete
// record of sec.layouts and repeat exactly its recorded facts.

!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
!arr = !sec.array<!sec.int, "4">
!empty = !sec.array<!sec.int, "0">
!res = !sec.result<!sec.int, i1>

// CHECK-LABEL: func.func @queries
// CHECK: "sec.layout.size_of"() <{layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">, value = 16 : i64}>
// CHECK: "sec.layout.field_offset"
// CHECK-LABEL: func.func @repr
// CHECK: "sec.repr.materialize"
// CHECK: "sec.repr.check_validity"
// CHECK: "sec.repr.store_validated"
// CHECK: "sec.repr.project_field"
// CHECK: "sec.repr.project_element"
// CHECK: "sec.repr.project_variant"
// CHECK: "sec.repr.load_validated"
// CHECK-COUNT-3: "sec.repr.discharge"
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "validate", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", obligations = ["bool field 0"], proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}, L4 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 0 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 0 : i64, stride = 0 : i64, type = !empty}, L5 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @queries() -> !sec.uint {
    %s = "sec.layout.size_of"() <{layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">, value = 16 : i64}> : () -> !sec.uint
    %a = "sec.layout.align_of"() <{layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">, value = 8 : i64}> : () -> !sec.uint
    %t = "sec.layout.stride_of"() <{layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">, value = 32 : i64}> : () -> !sec.uint
    %f = "sec.layout.field_offset"() <{field = 1 : i32, layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">, value = 8 : i64}> : () -> !sec.uint
    return %f : !sec.uint
  }
  func.func @repr(%p: !sec.place<!pair, "rw">, %arr: !sec.place<!arr, "ro">, %i: !sec.uint, %r: !sec.place<!res, "ro">, %v: !pair, %ok: i1) -> !sec.int {
    %m = "sec.repr.materialize"(%v) <{layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">}> : (!pair) -> !pair
    %valid = "sec.repr.check_validity"(%m) <{layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">}> : (!pair) -> i1
    "sec.repr.store_validated"(%p, %m) <{layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">}> : (!sec.place<!pair, "rw">, !pair) -> ()
    %n = "sec.repr.project_field"(%p) <{field = 1 : i32, layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">, offset = 8 : i64}> : (!sec.place<!pair, "rw">) -> !sec.place<!sec.int, "rw">
    %e = "sec.repr.project_element"(%arr, %i) <{bounds_kind = "runtime-check", bounds_proof = "guarded", layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">, stride = 8 : i64}> : (!sec.place<!arr, "ro">, !sec.uint) -> !sec.place<!sec.int, "ro">
    %payload = "sec.repr.project_variant"(%r) <{active_proof = "guarded", layout = #sec.layout<id = 3, plan = "Pe45b022999ae1252">, offset = 8 : i64, tag = 0 : i64, variant = 0 : i32}> : (!sec.place<!res, "ro">) -> !sec.place<!sec.int, "ro">
    %whole = "sec.repr.load_validated"(%p) <{admission = "validate", layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">}> : (!sec.place<!pair, "rw">) -> !pair
    "sec.repr.discharge"() <{obligation = "bounds", outcome = "statically-discharged", proof = "constant"}> : () -> ()
    "sec.repr.discharge"(%valid) <{obligation = "representation-validity", outcome = "runtime-materialized"}> : (i1) -> ()
    "sec.repr.discharge"() <{contract = "P17 cleanup plan", lower_op = "sec.own.destroy", obligation = "cleanup", outcome = "transferred-to-lower-level"}> : () -> ()
    %x = "sec.place.read"(%payload) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    return %x : !sec.int
  }
}
