// RUN: sec-mlir-opt %s --split-input-file --sec-verify-representation-lowering --verify-diagnostics
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md §§ 37-38, 43, 50:
// a guarded projection without, or outside, its dominating test.

// An element projection without its bounds test.
!arr = !sec.array<!sec.int, "4">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}}} {
  func.func @t(%a: !sec.place<!arr, "ro">, %i: !sec.uint) {
    // expected-error @+1 {{requires a dominating true edge of sec.place.array_index_in_bounds}}
    %e = "sec.repr.project_element"(%a, %i) <{bounds_kind = "runtime-check", bounds_proof = "guarded", layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">, stride = 8 : i64}> : (!sec.place<!arr, "ro">, !sec.uint) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

// An element projection on the false edge of its bounds test.
!arr = !sec.array<!sec.int, "4">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}}} {
  func.func @t(%a: !sec.place<!arr, "ro">, %i: !sec.uint) {
    %in = "sec.place.array_index_in_bounds"(%a, %i) <{index_signed = false}> : (!sec.place<!arr, "ro">, !sec.uint) -> i1
    cf.cond_br %in, ^inside, ^outside
  ^inside:
    return
  ^outside:
    // expected-error @+1 {{requires a dominating true edge}}
    %e = "sec.repr.project_element"(%a, %i) <{bounds_kind = "runtime-check", bounds_proof = "guarded", layout = #sec.layout<id = 2, plan = "Pe45b022999ae1252">, stride = 8 : i64}> : (!sec.place<!arr, "ro">, !sec.uint) -> !sec.place<!sec.int, "ro">
    return
  }
}

// -----

// An Ok payload projected on the Err edge.
!arr = !sec.array<!sec.int, "4">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}}} {
  func.func @t(%r: !sec.place<!res, "ro">) {
    %whole = "sec.place.read"(%r) <{action = "copy-trivial"}> : (!sec.place<!res, "ro">) -> !res
    %err = "sec.result.is_err"(%whole) : (!res) -> i1
    cf.cond_br %err, ^error, ^ok
  ^error:
    // expected-error @+1 {{requires a dominating edge that proves variant 0}}
    %p = "sec.repr.project_variant"(%r) <{active_proof = "guarded", layout = #sec.layout<id = 3, plan = "Pe45b022999ae1252">, offset = 8 : i64, tag = 0 : i64, variant = 0 : i32}> : (!sec.place<!res, "ro">) -> !sec.place<!sec.int, "ro">
    return
  ^ok:
    return
  }
}

// -----

// A storage root whose whole value a store replaces after the test does not
// prove the variant of the loaded value.
!arr = !sec.array<!sec.int, "4">
!res = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !arr}, L3 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !res, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}}} {
  func.func @t(%v: !res, %w: !res) {
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "s", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!res>
    "sec.storage.init"(%s, %v) : (!sec.storage<!res>, !res) -> ()
    %loaded = "sec.storage.load"(%s) : (!sec.storage<!res>) -> !res
    %err = "sec.result.is_err"(%loaded) : (!res) -> i1
    cf.cond_br %err, ^bad, ^ok
  ^ok:
    "sec.storage.store"(%s, %w) : (!sec.storage<!res>, !res) -> ()
    %root = "sec.place.storage"(%s) <{address_space = "ordinary", place_root_id = 1 : i32, storage_identity = 1 : i32}> : (!sec.storage<!res>) -> !sec.place<!res, "rw">
    // expected-error @+1 {{guarded variant projection requires a dominating edge that proves variant 0}}
    %p = "sec.repr.project_variant"(%root) <{active_proof = "guarded", layout = #sec.layout<id = 3, plan = "Pe45b022999ae1252">, offset = 8 : i64, tag = 0 : i64, variant = 0 : i32}> : (!sec.place<!res, "rw">) -> !sec.place<!sec.int, "rw">
    return
  ^bad:
    return
  }
}
