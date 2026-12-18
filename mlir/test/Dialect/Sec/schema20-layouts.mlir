// RUN: sec-mlir-opt %s --sec-verify-resolved-layouts | sec-mlir-opt --sec-verify-resolved-layouts | FileCheck %s
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v20.md §§ 1-2, 10-12;
// rules/mlir/packages/sec-mlir-dialect_package24.md §§ 31-32, 37-41: schema 20
// carries the plan key, its fingerprint and the layout table; a
// layout-sensitive result names a complete record of its own type.

!pair = !sec.struct<identity = "main::Pair", typeArguments = [], fields = [#sec.struct_field<ordinal = 0, name = "flag", type = i1, tags = []>, #sec.struct_field<ordinal = 1, name = "n", type = !sec.int, tags = []>]>
// CHECK: sec.layout_plan_id = "Pe45b022999ae1252"
// CHECK-SAME: sec.layouts = {L1 = {align = 8 : i64
// CHECK-SAME: L3 = {completeness = "unsupported"
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {align = 8 : i64, completeness = "complete", field_offsets = [0 : i64, 8 : i64], kind = "struct", proof = "resolved", size = 16 : i64, stride = 16 : i64, type = !pair}, L2 = {align = 8 : i64, completeness = "complete", element_count = 4 : i64, element_stride = 8 : i64, kind = "array", proof = "resolved", size = 32 : i64, stride = 32 : i64, type = !sec.array<!sec.int, "4">}, L3 = {completeness = "unsupported", kind = "descriptor", missing = ["arena descriptor (MD-168)"], proof = "unresolved", type = !sec.int}}} {
  func.func @pair(%f: i1, %n: !sec.int) -> !pair {
    %p = "sec.struct.construct"(%f, %n) <{field_actions = ["copy-trivial", "copy-trivial"], field_origins = ["explicit", "explicit"]}> {sec.layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">} : (i1, !sec.int) -> !pair
    return %p : !pair
  }
  // CHECK: sec.layout = #sec.layout<id = 1, plan = "Pe45b022999ae1252">
}
