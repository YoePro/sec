// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v25.md § 10: every value
// of the integer is a value of an open C enum, so no test is made or needed.
// CHECK-NOT: "sec.
// CHECK-LABEL: llvm.func hidden @f
// CHECK-SAME: (%[[C:.*]]: i32) -> i32
// CHECK-NEXT: llvm.return %[[C]] : i32
module attributes {sec.dialect_version = 25 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @f(%c: ui32) -> ui32 attributes {sec.function_id = "main::f", sec.source_name = "f", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["c"]} {
    %0 = "sec.enum.from_integer"(%c) : (ui32) -> !sec.enum<identity = "main::Color", underlying = ui32, representation = "open-integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Red", value = "1">]>
    %1 = "sec.enum.to_integer"(%0) {sec.conversion_proof = {basis = "open-enum-domain", plan_pointer_width = 0 : i32}} : (!sec.enum<identity = "main::Color", underlying = ui32, representation = "open-integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Red", value = "1">]>) -> ui32
    return %1 : ui32
  }
}
