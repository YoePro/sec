// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics --sec-lower-to-llvm=entry=
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md §§ 35(5)-(8), 39, 53;
// rules/mlir/lowering-versions/sec_mlir_lowering_v20.md §§ 8-10, 13: only
// Places rooted in local aggregate storage of a schema-20 module get native
// addresses; value roots, earlier schemas and Place operations kept
// high-level by representation lowering stop at a capability gate.

// A read-only Place over an SSA value has no storage slot to address.
!P = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "label", type = ui8, tags = []>]>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "trivial", align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !P}, L3 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.int}}} {
  func.func @value_root(%p: !P) -> !sec.int {
    // expected-error @+1 {{does not lower 'sec.place.value' yet}}
    %root = "sec.place.value"(%p) <{address_space = "ordinary", place_root_id = 1 : i32, storage_identity = 1 : i32}> : (!P) -> !sec.place<!P, "ro">
    // expected-error @+1 {{does not lower 'sec.place.field' yet}}
    %x = "sec.place.field"(%root) <{field = 0 : i32}> : (!sec.place<!P, "ro">) -> !sec.place<!sec.int, "ro">
    // expected-error @+1 {{does not lower 'sec.place.read' yet}}
    %v = "sec.place.read"(%x) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "ro">) -> !sec.int
    return %v : !sec.int
  }
}

// -----

// Before schema 20 there is no layout table to take offsets from.
!P = !sec.struct<identity = "main::Point", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "x", type = !sec.int, tags = []>, #sec.struct_field<ordinal = 1, name = "label", type = ui8, tags = []>]>
module attributes {sec.dialect_version = 19 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @schema19(%p: !P) -> !sec.int {
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "p", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!P>
    "sec.storage.init"(%s, %p) : (!sec.storage<!P>, !P) -> ()
    // expected-error @+1 {{does not lower 'sec.place.storage' yet}}
    %root = "sec.place.storage"(%s) <{address_space = "ordinary", place_root_id = 1 : i32, storage_identity = 1 : i32}> : (!sec.storage<!P>) -> !sec.place<!P, "rw">
    // expected-error @+1 {{does not lower 'sec.place.field' yet}}
    %x = "sec.place.field"(%root) <{field = 0 : i32}> : (!sec.place<!P, "rw">) -> !sec.place<!sec.int, "rw">
    // expected-error @+1 {{does not lower 'sec.place.read' yet}}
    %v = "sec.place.read"(%x) <{action = "copy-trivial"}> : (!sec.place<!sec.int, "rw">) -> !sec.int
    return %v : !sec.int
  }
}

// -----

// A whole Result read through its Place needs a validating load, which has
// no native form yet; the recorded reason is the capability gate.
!R = !sec.result<!sec.int, i1>
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L3 = {admission = "trivial", align = 8 : i64, completeness = "complete", kind = "scalar", proof = "resolved", size = 8 : i64, stride = 8 : i64, type = !sec.int}, L5 = {admission = "validate", align = 8 : i64, completeness = "complete", kind = "variant", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !R, variants = [{index = 0 : i64, offset = 8 : i64, tag = 0 : i64}, {index = 1 : i64, offset = 8 : i64, tag = 1 : i64}]}}} {
  func.func @validating(%r: !R) -> !R {
    %s = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "r", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!R>
    "sec.storage.init"(%s, %r) : (!sec.storage<!R>, !R) -> ()
    %root = "sec.place.storage"(%s) <{address_space = "ordinary", place_root_id = 1 : i32, storage_identity = 1 : i32}> : (!sec.storage<!R>) -> !sec.place<!R, "rw">
    // expected-error @+1 {{kept high-level by representation lowering (validating-load)}}
    %v = "sec.place.read"(%root) <{action = "copy-trivial"}> : (!sec.place<!R, "rw">) -> !R
    return %v : !R
  }
}
