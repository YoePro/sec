// RUN: sec-mlir-opt %s --sec-verify-borrow-semantics | FileCheck %s

// Dialect v25 § 13: a returned slice that a struct holds has the origin of what
// the slice refers to, behind a reference, in a value and in a local struct.

module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// CHECK: func.func @items
func.func @items(%p: !sec.ref<!sec.struct<identity = "main::View", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "items", type = !sec.slice<!sec.int>, tags = []>]>> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> !sec.slice<!sec.int> attributes {sec.extern = false, sec.return_origins = ["param#0.field#0.deref"]} {
  %place = "sec.place.deref"(%p) : (!sec.ref<!sec.struct<identity = "main::View", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "items", type = !sec.slice<!sec.int>, tags = []>]>>) -> !sec.place<!sec.struct<identity = "main::View", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "items", type = !sec.slice<!sec.int>, tags = []>]>, "ro">
  %field = "sec.place.field"(%place) <{field = 0 : i32}> : (!sec.place<!sec.struct<identity = "main::View", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "items", type = !sec.slice<!sec.int>, tags = []>]>, "ro">) -> !sec.place<!sec.slice<!sec.int>, "ro">
  %held = "sec.place.read"(%field) <{action = "holder"}> {sec.reference = {borrow_id = 2 : i32, lifetime_id = 2 : i32, validity_policy = "proven", validity_proof = "reborrow-of-valid-reference", address_stability = "Stable", provenance = "derived"}} : (!sec.place<!sec.slice<!sec.int>, "ro">) -> !sec.slice<!sec.int>
  %copy = "sec.slice.copy_shared"(%held) <{address_stability = "Stable", borrow_id = 2 : i32, lifetime_id = 2 : i32, provenance = "derived", source_borrow = 2 : i32, validity_policy = "proven", validity_proof = "reborrow-of-valid-reference"}> : (!sec.slice<!sec.int>) -> !sec.slice<!sec.int>
  return %copy : !sec.slice<!sec.int>
}
// CHECK: func.func @taken
func.func @taken(%v: !sec.struct<identity = "main::View", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "items", type = !sec.slice<!sec.int>, tags = []>]>) -> !sec.slice<!sec.int> attributes {sec.extern = false, sec.return_origins = ["param#0.field#0.deref"]} {
  %held = "sec.struct.extract"(%v) <{action = "copy-trivial", field = 0 : i32}> : (!sec.struct<identity = "main::View", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "items", type = !sec.slice<!sec.int>, tags = []>]>) -> !sec.slice<!sec.int>
  return %held : !sec.slice<!sec.int>
}
// CHECK: func.func @built
func.func @built(%s: !sec.slice<!sec.int> {sec.reference = {borrow_id = 1 : i32, lifetime_id = 1 : i32, validity_policy = "proven", validity_proof = "caller-owned-borrow", address_stability = "Stable", provenance = "parameter"}}) -> !sec.slice<!sec.int> attributes {sec.extern = false, sec.return_origins = ["param#0"]} {
  %v = "sec.struct.construct"(%s) <{field_actions = ["copy-trivial"], field_origins = ["explicit"]}> : (!sec.slice<!sec.int>) -> !sec.struct<identity = "main::View", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "items", type = !sec.slice<!sec.int>, tags = []>]>
  %held = "sec.struct.extract"(%v) <{action = "copy-trivial", field = 0 : i32}> : (!sec.struct<identity = "main::View", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "items", type = !sec.slice<!sec.int>, tags = []>]>) -> !sec.slice<!sec.int>
  return %held : !sec.slice<!sec.int>
}
}
