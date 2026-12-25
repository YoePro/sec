// RUN: sec-mlir-opt %s | sec-mlir-opt | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s --check-prefix=LLVM

// P22 (package22 § 29; contracts.md § 5): a constrained enum is a sec.named
// wrapper over its enum. named.convert keeps the case value, enum.cmp compares
// two wrapped operands on the integer carrier, and the wrapper is erased.
!Color = !sec.enum<identity = "main::Color", underlying = !sec.int, representation = "integer", bitWidth = 0, cases = [#sec.enum_case<ordinal = 0, name = "Red", value = "1">, #sec.enum_case<ordinal = 1, name = "Blue", value = "4">]>
!Warm = !sec.named<"main::Warm", !Color>
module attributes {sec.dialect_version = 14 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.source_files = ["main.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
  func.func @is_blue(%value: !Warm) -> i1 {
    %blue = "sec.enum.constant"() <{caseOrdinal = 1 : i32}> : () -> !Color
    %warm = "sec.named.convert"(%blue) : (!Color) -> !Warm
    %equal = "sec.enum.cmp"(%value, %warm) <{predicate = "eq"}> : (!Warm, !Warm) -> i1
    return %equal : i1
  }
}
// CHECK-LABEL: func.func @is_blue
// CHECK: "sec.named.convert"
// CHECK-SAME: -> !sec.named<"main::Warm"
// CHECK: "sec.enum.cmp"
// LLVM: llvm.func hidden @is_blue(%[[V:.*]]: i32) -> i1
// LLVM: %[[BLUE:.*]] = llvm.mlir.constant(4 : i32)
// LLVM: llvm.icmp "eq" %[[V]], %[[BLUE]]
// LLVM-NOT: sec.
