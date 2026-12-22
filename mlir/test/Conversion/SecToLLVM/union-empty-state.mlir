// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/types/default_values.md § 37; rules/memory/destruction.md § 20.
!S = !sec.union<identity = "main::S", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Off", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "On", kind = "single", payload = i8, fields = []>]>

module attributes {sec.dialect_version = 21 : i32, sec.layout_plan = "linux/amd64/x86_64-pc-linux-gnu/gnu/hosted/p64/little/e64/c{{Name:sysv-x86_64 CharSigned:true ShortBits:16 IntBits:32 LongBits:64 LongLongBits:64 BoolBits:8 LongDouble:x87-extended80 LongDoubleStorage:128 PointerWidthBits:64 DataModelSpelling:LP64}}/d{[{Identity:cpu-physical AddressBits:64 UnitBits:8 Linear:true}]}/[float32:4,float64:8,int8:1,int16:2,int32:4,int64:8,int128:16,int256:16,ptr64:8]/a[unresolved]/p24-resolver-6-arena-value", sec.layout_plan_id = "Pe5372e959ecc8ce6", sec.layouts = {}, sec.abi.model = {compiler = "1", physical = "sysv-x86_64", schema = "sec-abi-1"}, sec.semantic_ir_version = 1 : i32, sec.module_id = "main", sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.source_files = ["lit.sec"]} {
// Storage without a value holds the tag one past the last variant.
// CHECK-LABEL: @probe
// CHECK: %[[SLOT:.*]] = llvm.alloca
// CHECK: %[[EMPTY:.*]] = llvm.mlir.constant(2 : i8)
// CHECK: llvm.store %[[EMPTY]], %[[SLOT]]
// CHECK: %[[TAG:.*]] = llvm.load %[[SLOT]] : !llvm.ptr -> i8
// CHECK: %[[STATE:.*]] = llvm.mlir.constant(2 : i8)
// CHECK: llvm.icmp "eq" %[[TAG]], %[[STATE]] : i8
func.func @probe() -> i1 {
  %slot = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "slot", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32, sec.address_taken = true} : () -> !sec.storage<!S>
  "sec.storage.init_empty"(%slot) : (!sec.storage<!S>) -> ()
  %empty = "sec.storage.is_empty"(%slot) : (!sec.storage<!S>) -> i1
  return %empty : i1
}
}
