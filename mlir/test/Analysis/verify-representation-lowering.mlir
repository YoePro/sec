// RUN: sec-mlir-opt %s --sec-verify-representation-lowering --sec-verify-layout-obligations | FileCheck %s
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md §§ 37-38, 42-43:
// guarded projections lie on their test's edge and every erased obligation
// has its discharge record.

!arr = !sec.array<!sec.int, "4">
!res = !sec.result<!sec.int, i1>
// CHECK-LABEL: func.func @guarded
// CHECK: "sec.repr.project_element"
// CHECK: "sec.repr.project_variant"
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}}} {
  func.func @guarded(%a: !sec.place<!arr, "ro">, %i: !sec.uint, %r: !sec.place<!res, "ro">) -> !sec.int {
    %in = "sec.place.array_index_in_bounds"(%a, %i) <{index_signed = false}> : (!sec.place<!arr, "ro">, !sec.uint) -> i1
    cf.cond_br %in, ^inside, ^outside
  ^inside:
    %e = "sec.repr.project_element"(%a, %i) <{bounds_kind = "runtime-check", bounds_proof = "guarded", layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">, stride = 8 : i64}> : (!sec.place<!arr, "ro">, !sec.uint) -> !sec.place<!sec.int, "ro">
    "sec.repr.discharge"(%in) <{obligation = "bounds", outcome = "runtime-materialized"}> : (i1) -> ()
    %whole = "sec.place.read"(%r) <{action = "copy-trivial"}> : (!sec.place<!res, "ro">) -> !res
    %err = "sec.result.is_err"(%whole) : (!res) -> i1
    cf.cond_br %err, ^outside, ^ok
  ^ok:
    %p = "sec.repr.project_variant"(%r) <{active_proof = "guarded", layout = #sec.layout<id = 3, plan = "Pe45b022999ae1252">, offset = 8 : i64, tag = 0 : i64, variant = 0 : i32}> : (!sec.place<!res, "ro">) -> !sec.place<!sec.int, "ro">
    "sec.repr.discharge"(%err) <{obligation = "active-variant", outcome = "runtime-materialized"}> : (i1) -> ()
    %x = "sec.place.read"(%p) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    return %x : !sec.int
  ^outside:
    %z = "sec.const.int"() <{value = "0"}> : () -> !sec.int
    return %z : !sec.int
  }
}
