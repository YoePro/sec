// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// P22 sections 16,30; layout.md sections 18,20: string leaf conversion must
// transport a named array wrapper before aggregate representation is selected.
// CHECK-LABEL: llvm.func hidden @string_array
// CHECK-SAME: !llvm.array<1 x struct<(ptr, i64)>>
// CHECK-SAME: -> !llvm.array<1 x struct<(ptr, i64)>>
// CHECK: llvm.return %arg0
!array = !sec.array<!sec.string, "1">
!named = !sec.named<"main::Single", !array>
module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.source_files = ["main.sec"], dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @string_array(%value: !array) -> !named attributes {sec.function_id = "main::Wrap(string[1])", sec.source_name = "Wrap", sec.extern = false, sec.unsafe = false, sec.parameter_names = ["value"]} {
    %converted = "sec.named.convert"(%value) : (!array) -> !named
    return %converted : !named
  }
}
