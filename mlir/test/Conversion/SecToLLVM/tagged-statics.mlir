// RUN: sec-mlir-opt %s --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/memory/layout.md §§ 15(9), 16(5); rules/declarations/static.md §§ 15-16.

// A static Result or union spells the bytes of its active variant: the tag,
// the payload at the payload offset and zero padding, at the value's alignment.
module attributes {sec.target_profile = "hosted", sec.target_data_layout = "e-m:e-i64:64-n8:16:32:64-S128", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// CHECK-DAG: llvm.mlir.global internal constant @failed() {{.*}}alignment = 8{{.*}} : !llvm.struct<packed (i8, array<7 x i8>, i16, array<6 x i8>)>
"sec.static.global"() <{initial = "variant", is_mutable = false, sym_name = "failed", type = !sec.result<si64, ui16>}> {sec.static_initializer = {payload = "7", variant = "Err"}} : () -> ()
// CHECK-DAG: llvm.mlir.global internal @maybe() {{.*}}alignment = 8{{.*}} : !llvm.struct<packed (i8, array<15 x i8>)>
"sec.static.global"() <{initial = "variant", is_mutable = true, sym_name = "maybe", type = !sec.union<identity = "O", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "None", kind = "empty", fields = []>, #sec.union_variant<index = 1, name = "Some", kind = "single", payload = si64, fields = []>]>}> {sec.static_initializer = {variant = "None"}} : () -> ()
}
