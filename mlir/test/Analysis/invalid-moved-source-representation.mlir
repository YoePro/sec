// RUN: sec-mlir-opt %s --sec-resolve-layouts --sec-lower-value-representations --sec-verify-ownership -verify-diagnostics -o /dev/null
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md §§ 35, 42, 50
// (moved-source double destroy); package17 §§ 9-18: at schema 20,
// representation lowering keeps a moved-from field's P17 state. The field
// Place becomes sec.repr.project_field while the move and the destruction
// keep their ownership operations over it, so destroying the moved field
// again is still refused after lowering.

!h = !sec.struct<identity = "main::H", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "id", type = !sec.int, tags = []>]>
!p = !sec.struct<identity = "main::P", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "l", type = !h, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "own", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], field_sizes = [8 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !p}, L2 = {admission = "trivial", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64], field_sizes = [8 : i64], kind = "struct", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !h}, L3 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.int}}, sec.destruction_plans = [{id = "h", type = !h, kind = "struct", custom_free = true, free_type = "H", free_function = @free}, {id = "p", type = !p, kind = "struct", fields = [{field = 0 : i32, plan = "h"}]}]} {
  func.func @free(%self: !sec.ref_mut<!h> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "receiver"}}) {
    return
  }
  func.func private @sink(!h) attributes {sec.function_id = "sink", sec.source_name = "sink", sec.extern = false, sec.unsafe = false}
  func.func @moved_then_destroyed(%v: !p) {
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "p", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!p>
    %p = "sec.place.storage"(%s) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.storage<!p>) -> !sec.place<!p, "rw">
    "sec.own.initialize_place"(%p, %v) : (!sec.place<!p, "rw">, !p) -> ()
    %f = "sec.place.field"(%p) <{field = 0 : i32}> : (!sec.place<!p, "rw">) -> !sec.place<!h, "rw">
    %m = "sec.own.move_from_place"(%f) : (!sec.place<!h, "rw">) -> !h
    "sec.call.direct"(%m) <{callee = @sink}> {sec.argument_actions = ["move"]} : (!h) -> ()
    // expected-error@+1 {{destroys a value that is moved or uninitialized on some path}}
    "sec.own.destroy_place"(%f) <{destruction_plan = "h", cause = "scope-exit"}> : (!sec.place<!h, "rw">) -> ()
    "sec.own.destroy_place"(%p) <{destruction_plan = "p", cause = "scope-exit", skipped = ["field#0"]}> : (!sec.place<!p, "rw">) -> ()
    return
  }
}
