// RUN: sec-mlir-opt %s --sec-resolve-call-abi --sec-lower-call-abi --sec-verify-abi-lowering | FileCheck %s
// RUN: sec-mlir-opt %s --sec-lower-call-abi --sec-lower-abi-transport | FileCheck %s --check-prefix=STACK
// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s --check-prefix=LLVM
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v21.md §§ 5-9, 15;
// rules/mlir/packages/sec-mlir-dialect_package25.md §§ 39-41, 44.
// x86-64 SysV: a 24-byte value goes on the stack and returns through hidden
// storage; an integer and a double travel in one register of each kind.
module attributes {sec.dialect_version = 21 : i32, sec.semantic_ir_version = 1 : i32, sec.layout_plan = "linux/amd64/x86_64-pc-linux-gnu/gnu/hosted/p64/little/e64/c{{Name:sysv-x86_64 CharSigned:true ShortBits:16 IntBits:32 LongBits:64 LongLongBits:64 BoolBits:8 LongDouble:x87-extended80 LongDoubleStorage:128 PointerWidthBits:64 DataModelSpelling:LP64}}/d{[{Identity:cpu-physical AddressBits:64 UnitBits:8 Linear:true}]}/[float32:4,float64:8,int8:1,int16:2,int32:4,int64:8,int128:16,int256:16,ptr64:8]/a[unresolved]/p24-resolver-6-arena-value", sec.layout_plan_id = "Pe5372e959ecc8ce6", sec.abi.call_plans = {A1 = {callable = "main::grow(main::Big,int8)", convention = "Sec", fingerprint = "abi1:590f5d3410adf857e48b43e08b9eaaa6a1d0109447589fcb7804cb29c8134c47", model = "sec/sysv-x86_64", hidden = [{role = "return-storage", registers = [{class = "integer", count = 1 : i64, first = 0 : i64}]}], result = {align = 8 : i64, kind = "indirect", representation = "s24/a8/17c2b1809553fd2d6dfa11ad", source_type = "main:struct:Big", storage = "return-storage"}, parameters = [{operand = 0 : i64, source_name = "big", align = 8 : i64, kind = "direct", representation = "s24/a8/17c2b1809553fd2d6dfa11ad", source_type = "main:struct:Big", parts = [{class = "memory", extension = "none", offset = 0 : i64, path = [0 : i64], width = 192 : i64}], stack = {align = 8 : i64, offset = 0 : i64, size = 24 : i64}}, {operand = 1 : i64, source_name = "small", align = 1 : i64, kind = "direct", representation = "s1/a1/4c1dc1f491eb4e4e3e5e34a3", source_type = ":int:int8", parts = [{class = "integer", extension = "sign", offset = 0 : i64, path = [], width = 8 : i64}], registers = [{class = "integer", count = 1 : i64, first = 1 : i64}]}], stack = {align = 16 : i64, bytes = 32 : i64, home = 0 : i64}}, A2 = {callable = "main::swap(main::Pair)", convention = "Sec", fingerprint = "abi1:a2c86270ca8182af966f808bbd090d944e293c7e1be207abc2ebee93069743a5", model = "sec/sysv-x86_64", result = {align = 8 : i64, kind = "direct", representation = "s16/a8/c945bd55a7d2582b26877763", source_type = "main:struct:Pair", parts = [{class = "integer", extension = "none", offset = 0 : i64, path = [0 : i64], width = 64 : i64}, {class = "floating", extension = "none", offset = 64 : i64, path = [1 : i64], width = 64 : i64}], registers = [{class = "integer", count = 1 : i64, first = 0 : i64}, {class = "floating", count = 1 : i64, first = 0 : i64}]}, parameters = [{operand = 0 : i64, source_name = "pair", align = 8 : i64, kind = "direct", representation = "s16/a8/c945bd55a7d2582b26877763", source_type = "main:struct:Pair", parts = [{class = "integer", extension = "none", offset = 0 : i64, path = [0 : i64], width = 64 : i64}, {class = "floating", extension = "none", offset = 64 : i64, path = [1 : i64], width = 64 : i64}], registers = [{class = "integer", count = 1 : i64, first = 0 : i64}, {class = "floating", count = 1 : i64, first = 0 : i64}]}], stack = {align = 16 : i64, bytes = 0 : i64, home = 0 : i64}}}, sec.abi.model = {compiler = "1", physical = "sysv-x86_64", schema = "sec-abi-1"}, sec.module_id = "main", sec.source_files = ["a.sec"], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// CHECK-LABEL: func.func @grow(
// CHECK-SAME: %[[OUT:.*]]: !llvm.ptr {llvm.align = 8 : i64, llvm.noalias, llvm.sret = !llvm.struct<(i64, i64, i64)>}
// CHECK-SAME: %[[BIG:.*]]: !llvm.ptr {llvm.align = 8 : i64, llvm.byval = !llvm.struct<(i64, i64, i64)>}
// CHECK-SAME: %{{.*}}: i8 {llvm.signext})
// CHECK-SAME: sec.abi.lowered_inputs = ["return-storage", "parameter 0.0", "parameter 1.0"]
// CHECK: %[[VALUE:.*]] = "sec.abi.unpack_arg"(%[[BIG]]) <{{.*}}ordinal = 0
// CHECK: "sec.abi.pack_return"(%[[VALUE]], %[[OUT]])
// CHECK: return
// STACK-LABEL: func.func @grow(
// STACK: %[[LOADED:.*]] = llvm.load %arg1 {alignment = 8 : i64} : !llvm.ptr -> !llvm.struct<(i64, i64, i64)>
// STACK: llvm.store %[[LOADED]], %arg0 {alignment = 8 : i64}
func.func @grow(%big: !llvm.struct<(i64, i64, i64)>, %small: i8) -> !llvm.struct<(i64, i64, i64)> attributes {sec.function_id = "main::grow(main::Big,int8)", sec.source_name = "grow", sec.extern = false, sec.unsafe = false, sec.abi.call_plan = #sec.abi.call_plan<id = 1, fingerprint = "abi1:590f5d3410adf857e48b43e08b9eaaa6a1d0109447589fcb7804cb29c8134c47">} {
  return %big : !llvm.struct<(i64, i64, i64)>
}
// CHECK-LABEL: func.func @swap(%{{.*}}: i64, %{{.*}}: f64) -> !llvm.struct<(i64, f64)>
// CHECK: "sec.abi.unpack_arg"(%arg0, %arg1)
// CHECK: %[[PARTS:.*]]:2 = "sec.abi.pack_return"
// CHECK: llvm.insertvalue %[[PARTS]]#1, %{{.*}}[1]
// STACK-LABEL: func.func @swap(
// STACK: llvm.alloca %{{.*}} x !llvm.array<16 x i8> {alignment = 8 : i64}
// STACK: llvm.store %arg0, %[[S:.*]] {alignment = 8 : i64} : i64, !llvm.ptr
// STACK: %[[HIGH:.*]] = llvm.getelementptr inbounds %[[S]][8]
// STACK: llvm.store %arg1, %[[HIGH]] {alignment = 8 : i64} : f64, !llvm.ptr
// STACK: llvm.load %[[S]] {alignment = 8 : i64} : !llvm.ptr -> !llvm.struct<(i64, f64)>
func.func @swap(%p: !llvm.struct<(i64, f64)>) -> !llvm.struct<(i64, f64)> attributes {sec.function_id = "main::swap(main::Pair)", sec.source_name = "swap", sec.extern = false, sec.unsafe = false, sec.abi.call_plan = #sec.abi.call_plan<id = 2, fingerprint = "abi1:a2c86270ca8182af966f808bbd090d944e293c7e1be207abc2ebee93069743a5">} {
  return %p : !llvm.struct<(i64, f64)>
}
// Each call supplies storage and parts of its own; the source operands are
// used once.
// CHECK-LABEL: func.func @calls(
// CHECK: %[[RET:.*]] = "sec.abi.prepare_return"() <{{.*}}type = !llvm.struct<(i64, i64, i64)>
// CHECK: %[[ARG:.*]] = "sec.abi.prepare_indirect"(%arg0)
// CHECK: call @grow(%[[RET]], %[[ARG]], %arg2)
// CHECK: "sec.abi.unpack_return"(%[[RET]])
// CHECK: %[[P:.*]]:2 = "sec.abi.pack_arg"(%arg1)
// CHECK: %[[R:.*]] = call @swap(%[[P]]#0, %[[P]]#1)
// CHECK: llvm.extractvalue %[[R]][0]
// CHECK: "sec.abi.unpack_return"
// STACK-LABEL: func.func @calls(
// STACK-NOT: sec.abi.p
// LLVM-LABEL: llvm.func hidden @calls
// LLVM: llvm.call @grow(%{{.*}}, %{{.*}}, %{{.*}}) : (!llvm.ptr {llvm.align = 8 : i64, llvm.sret = !llvm.struct<(i64, i64, i64)>}, !llvm.ptr {llvm.align = 8 : i64, llvm.byval = !llvm.struct<(i64, i64, i64)>}, i8 {llvm.signext}) -> ()
func.func @calls(%big: !llvm.struct<(i64, i64, i64)>, %p: !llvm.struct<(i64, f64)>, %small: i8) -> (!llvm.struct<(i64, i64, i64)>, !llvm.struct<(i64, f64)>) {
  %0 = call @grow(%big, %small) : (!llvm.struct<(i64, i64, i64)>, i8) -> !llvm.struct<(i64, i64, i64)>
  %1 = call @swap(%p) : (!llvm.struct<(i64, f64)>) -> !llvm.struct<(i64, f64)>
  return %0, %1 : !llvm.struct<(i64, i64, i64)>, !llvm.struct<(i64, f64)>
}
}
