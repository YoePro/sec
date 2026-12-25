// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// P22 sections 14,16,30; layout.md section 14: nominal arrays of ordinary
// integer enums use their resolved numeric carrier, including aliased cases.
// CHECK-LABEL: llvm.func hidden @enum_array
// CHECK-SAME: !llvm.array<2 x i8>
// CHECK-SAME: -> !llvm.array<2 x i8>
// CHECK: llvm.return %arg0
!code = !sec.enum<identity = "main::Code", underlying = si8, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Low", value = "-1">, #sec.enum_case<ordinal = 1, name = "Alias", value = "-1">]>
!array = !sec.array<!code, "2">
!named = !sec.named<"main::Codes", !array>
module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @enum_array(%value: !array) -> !named attributes {sec.function_id = "main::Wrap(Code[2])", sec.source_name = "Wrap", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["value"]} {
    %converted = "sec.named.convert"(%value) : (!array) -> !named
    return %converted : !named
  }
}
