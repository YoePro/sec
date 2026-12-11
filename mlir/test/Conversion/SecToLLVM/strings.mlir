// RUN: sec-mlir-opt %s --split-input-file --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/memory/layout.md § 20(6)-(8);
// rules/mlir/packages/sec-mlir-dialect_package23.md §§ 5, 10-12, 35.

// Hosted 64-bit plan: {ptr, i64}, literal bytes without NUL, the empty
// string as a null data pointer, counts and equality over explicit bounds.
module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// CHECK-DAG: llvm.mlir.global private unnamed_addr constant @{{.*}}("h\C3\A9llo") {addr_space = 0 : i32, alignment = 1 : i64}
// CHECK-LABEL: llvm.func @literal() -> !llvm.struct<(ptr, i64)>
// CHECK: %[[DATA:.*]] = llvm.mlir.addressof
// CHECK: llvm.insertvalue %[[DATA]], %{{.*}}[0] : !llvm.struct<(ptr, i64)>
// CHECK: %[[SIX:.*]] = llvm.mlir.constant(6 : i64) : i64
// CHECK: llvm.insertvalue %[[SIX]], %{{.*}}[1] : !llvm.struct<(ptr, i64)>
func.func @literal() -> !sec.string {
  %s = "sec.const.string"() <{value = "h\C3\A9llo"}> : () -> !sec.string
  return %s : !sec.string
}

// CHECK-LABEL: llvm.func @empty() -> !llvm.struct<(ptr, i64)>
// CHECK: llvm.mlir.zero : !llvm.ptr
func.func @empty() -> !sec.string {
  %s = "sec.const.string"() <{value = ""}> : () -> !sec.string
  return %s : !sec.string
}

// value.SizeOf reads the byte field; Len calls the private scalar counter.
// CHECK-LABEL: llvm.func @counts(%{{.*}}: !llvm.struct<(ptr, i64)>)
// CHECK: llvm.extractvalue %{{.*}}[1] : !llvm.struct<(ptr, i64)>
// CHECK: llvm.call @__sec_string_rune_count(%{{.*}}, %{{.*}}) : (!llvm.ptr, i64) -> i64
func.func @counts(%text: !sec.string) -> (!sec.uint, !sec.uint) {
  %bytes = "sec.string.byte_len"(%text) : (!sec.string) -> !sec.uint
  %runes = "sec.string.rune_len"(%text) : (!sec.string) -> !sec.uint
  return %bytes, %runes : !sec.uint, !sec.uint
}

// CHECK-LABEL: llvm.func @same(%{{.*}}: !llvm.struct<(ptr, i64)>, %{{.*}}: !llvm.struct<(ptr, i64)>) -> i1
// CHECK: llvm.call @__sec_string_equals(%{{.*}}, %{{.*}}, %{{.*}}, %{{.*}}) : (!llvm.ptr, i64, !llvm.ptr, i64) -> i1
func.func @same(%a: !sec.string, %b: !sec.string) -> i1 {
  %eq = "sec.string.equals"(%a, %b) : (!sec.string, !sec.string) -> i1
  return %eq : i1
}

// The counter counts non-continuation bytes below the byte bound.
// CHECK-LABEL: llvm.func private @__sec_string_rune_count(%{{.*}}: !llvm.ptr, %{{.*}}: i64) -> i64
// CHECK: llvm.icmp "ult"
// CHECK: llvm.mlir.constant(-64 : i8) : i8
// CHECK: llvm.mlir.constant(-128 : i8) : i8
// CHECK: llvm.icmp "ne"
// CHECK-LABEL: llvm.func private @__sec_string_equals
// CHECK: llvm.icmp "eq" %{{.*}}, %{{.*}} : i64
}

// -----

// Hosted 32-bit plan: the byte count follows the plan's index width.
module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
// CHECK-LABEL: llvm.func @narrow(%{{.*}}: !llvm.struct<(ptr, i32)>) -> !llvm.struct<(ptr, i32)>
// CHECK: llvm.mlir.constant(2 : i32) : i32
func.func @narrow(%unused: !sec.string) -> !sec.string {
  %s = "sec.const.string"() <{value = "ok"}> : () -> !sec.string
  return %s : !sec.string
}
}

// -----

// A string payload in a Result is its descriptor in the payload slot
// (identity ToString as Ok(self), package23.md § 26).
!R = !sec.result<!sec.string, i8>

module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// CHECK-LABEL: llvm.func @identity(%{{.*}}: !llvm.struct<(ptr, i64)>) -> !llvm.struct<(i1, struct<(ptr, i64)>, i8)>
// CHECK: llvm.insertvalue %{{.*}}, %{{.*}}[1] : !llvm.struct<(i1, struct<(ptr, i64)>, i8)>
func.func @identity(%text: !sec.string) -> !R {
  %ok = "sec.result.ok"(%text) : (!sec.string) -> !R
  return %ok : !R
}

// CHECK-LABEL: llvm.func @payload_len
// CHECK: %[[TEXT:.*]] = llvm.extractvalue %{{.*}}[1] : !llvm.struct<(i1, struct<(ptr, i64)>, i8)>
// CHECK: llvm.extractvalue %[[TEXT]][1] : !llvm.struct<(ptr, i64)>
func.func @payload_len(%value: !R) -> !sec.uint {
  %text = "sec.result.unwrap_ok"(%value) : (!R) -> !sec.string
  %bytes = "sec.string.byte_len"(%text) : (!sec.string) -> !sec.uint
  return %bytes : !sec.uint
}
}
