// RUN: sec-mlir-opt %s --split-input-file --sec-verify-layout-obligations --verify-diagnostics
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md §§ 42-43, 50: an
// erased obligation without its discharge record, and a raw-read guard.

// A guarded projection without a discharge record.
!arr = !sec.array<!sec.int, "4">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}}} {
  func.func @t(%a: !sec.place<!arr, "ro">, %i: !sec.uint) {
    %in = "sec.place.array_index_in_bounds"(%a, %i) <{index_signed = false}> : (!sec.place<!arr, "ro">, !sec.uint) -> i1
    cf.cond_br %in, ^inside, ^outside
  ^inside:
    // expected-error @+1 {{erases the bounds obligation without a sec.repr.discharge record}}
    %e = "sec.repr.project_element"(%a, %i) <{bounds_kind = "runtime-check", bounds_proof = "guarded", layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">, stride = 8 : i64}> : (!sec.place<!arr, "ro">, !sec.uint) -> !sec.place<!sec.int, "ro">
    return
  ^outside:
    return
  }
}

// -----

// A runtime discharge whose guard is a raw read.
!arr = !sec.array<!sec.int, "4">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}}} {
  func.func @t(%b: !sec.place<i1, "ro">) {
    %raw = "sec.place.read"(%b) <{action = "copy-trivial"}> : (!sec.place<i1, "ro">) -> i1
    // expected-error @+1 {{guard must be a test, not a value read from a Place}}
    "sec.repr.discharge"(%raw) <{obligation = "representation-validity", outcome = "runtime-materialized"}> : (i1) -> ()
    return
  }
}
