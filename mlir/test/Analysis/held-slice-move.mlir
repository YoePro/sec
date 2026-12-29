// RUN: sec-mlir-opt %s --sec-verify-borrow-semantics | FileCheck %s

// Dialect v25 § 14: a mutable slice moves out of a field of an aggregate value.

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// CHECK: func.func @release
// CHECK: sec.slice.move_mut
func.func @release(%m: !sec.struct<identity = "main::Cells", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "cells", type = !sec.slice_mut<!sec.int>, tags = []>]>) -> !sec.slice_mut<!sec.int> attributes {sec.extern = false, sec.return_origins = ["param#0.field#0.deref"]} {
  %root = "sec.place.value"(%m) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.struct<identity = "main::Cells", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "cells", type = !sec.slice_mut<!sec.int>, tags = []>]>) -> !sec.place<!sec.struct<identity = "main::Cells", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "cells", type = !sec.slice_mut<!sec.int>, tags = []>]>, "ro">
  %field = "sec.place.field"(%root) <{field = 0 : i32}> : (!sec.place<!sec.struct<identity = "main::Cells", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "cells", type = !sec.slice_mut<!sec.int>, tags = []>]>, "ro">) -> !sec.place<!sec.slice_mut<!sec.int>, "ro">
  %held = "sec.place.read"(%field) <{action = "holder"}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "reborrow-of-valid-reference", address_stability = "Stable", provenance = "derived"}} : (!sec.place<!sec.slice_mut<!sec.int>, "ro">) -> !sec.slice_mut<!sec.int>
  %moved = "sec.slice.move_mut"(%held) <{address_stability = "Stable", borrow_id = 1 : i32, lifetime_id = 1 : i32, provenance = "derived", source_borrow = 1 : i32, validity_policy = "proven", validity_proof = "reborrow-of-valid-reference"}> : (!sec.slice_mut<!sec.int>) -> !sec.slice_mut<!sec.int>
  return %moved : !sec.slice_mut<!sec.int>
}
}
