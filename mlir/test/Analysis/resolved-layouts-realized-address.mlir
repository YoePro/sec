// RUN: sec-mlir-opt %s --sec-verify-resolved-layouts | FileCheck %s
// Rules: rules/memory/reference_model.md § 13; rules/mlir/packages/sec-mlir-dialect_package24.md §§ 19, 33, 35(4).
// P26-07 slice: after sec-lower-strings realizes a proven Arena reference as
// its referent slot's address, the layout record names !llvm.ptr and keeps
// the proven policy it was selected under.
// CHECK: reference_policy = "proven"
// CHECK-SAME: type = !llvm.ptr
module attributes {sec.dialect_version = 20 : i32, sec.layout_plan = "test-plan", sec.layout_plan_id = "Pe45b022999ae1252", sec.semantic_ir_version = 1 : i32, sec.module_id = "layouts", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.layouts = {L1 = {admission = "proof", align = 8 : i64, completeness = "complete", kind = "descriptor", proof = "resolved", reference_policy = "proven", size = 8 : i64, stride = 8 : i64, type = !llvm.ptr}}} {
}
