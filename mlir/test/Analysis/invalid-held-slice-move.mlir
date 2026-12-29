// RUN: sec-mlir-opt %s --split-input-file --sec-verify-borrow-semantics --verify-diagnostics

// The aggregate is behind a reference, so the slice stays in it.
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
func.func @release(%m: !sec.ref_mut<!sec.struct<identity = "main::Cells", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "cells", type = !sec.slice_mut<!sec.int>, tags = []>]>> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> !sec.slice_mut<!sec.int> attributes {sec.extern = false, sec.return_origins = ["param#0.field#0.deref"]} {
  %root = "sec.place.deref"(%m) : (!sec.ref_mut<!sec.struct<identity = "main::Cells", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "cells", type = !sec.slice_mut<!sec.int>, tags = []>]>>) -> !sec.place<!sec.struct<identity = "main::Cells", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "cells", type = !sec.slice_mut<!sec.int>, tags = []>]>, "rw">
  %field = "sec.place.field"(%root) <{field = 0 : i32}> : (!sec.place<!sec.struct<identity = "main::Cells", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "cells", type = !sec.slice_mut<!sec.int>, tags = []>]>, "rw">) -> !sec.place<!sec.slice_mut<!sec.int>, "rw">
  // expected-error @+1 {{a holder read may only be validated, dereferenced, reborrowed, copied when shared or compared}}
  %held = "sec.place.read"(%field) <{action = "holder"}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "reborrow-of-valid-reference", address_stability = "Stable", provenance = "derived"}} : (!sec.place<!sec.slice_mut<!sec.int>, "rw">) -> !sec.slice_mut<!sec.int>
  %moved = "sec.slice.move_mut"(%held) <{address_stability = "Stable", borrow_id = 1 : i32, lifetime_id = 1 : i32, provenance = "derived", source_borrow = 1 : i32, validity_policy = "proven", validity_proof = "reborrow-of-valid-reference"}> : (!sec.slice_mut<!sec.int>) -> !sec.slice_mut<!sec.int>
  return %moved : !sec.slice_mut<!sec.int>
}
}

// -----

// Moving a held slice out belongs to schema 25.
module attributes {sec.dialect_version = 24 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
func.func @release(%m: !sec.struct<identity = "main::Cells", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "cells", type = !sec.slice_mut<!sec.int>, tags = []>]>) attributes {sec.extern = false} {
  %root = "sec.place.value"(%m) <{place_root_id = 1 : i32, storage_identity = 1 : i32, address_space = "ordinary"}> : (!sec.struct<identity = "main::Cells", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "cells", type = !sec.slice_mut<!sec.int>, tags = []>]>) -> !sec.place<!sec.struct<identity = "main::Cells", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "cells", type = !sec.slice_mut<!sec.int>, tags = []>]>, "ro">
  %field = "sec.place.field"(%root) <{field = 0 : i32}> : (!sec.place<!sec.struct<identity = "main::Cells", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "cells", type = !sec.slice_mut<!sec.int>, tags = []>]>, "ro">) -> !sec.place<!sec.slice_mut<!sec.int>, "ro">
  // expected-error @+1 {{a holder read may only be validated, dereferenced, reborrowed, copied when shared or compared}}
  %held = "sec.place.read"(%field) <{action = "holder"}> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "reborrow-of-valid-reference", address_stability = "Stable", provenance = "derived"}} : (!sec.place<!sec.slice_mut<!sec.int>, "ro">) -> !sec.slice_mut<!sec.int>
  %moved = "sec.slice.move_mut"(%held) <{address_stability = "Stable", borrow_id = 1 : i32, lifetime_id = 1 : i32, provenance = "derived", source_borrow = 1 : i32, validity_policy = "proven", validity_proof = "reborrow-of-valid-reference"}> : (!sec.slice_mut<!sec.int>) -> !sec.slice_mut<!sec.int>
  return
}
}
