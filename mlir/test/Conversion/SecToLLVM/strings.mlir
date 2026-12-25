// RUN: sec-mlir-opt %s --split-input-file --sec-lower-to-llvm=entry= | FileCheck %s
// Rules: rules/memory/layout.md § 20(6)-(8);
// rules/mlir/packages/sec-mlir-dialect_package23.md §§ 5, 10-12, 35.

// Hosted 64-bit plan: {ptr, i64}, literal bytes without NUL, the empty
// string as a null data pointer, counts and equality over explicit bounds.
module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// CHECK-DAG: llvm.mlir.global private unnamed_addr constant @{{.*}}("h\C3\A9llo") {addr_space = 0 : i32, alignment = 1 : i64}
// CHECK-LABEL: llvm.func hidden @literal() -> !llvm.struct<(ptr, i64)>
// CHECK: %[[DATA:.*]] = llvm.mlir.addressof
// CHECK: llvm.insertvalue %[[DATA]], %{{.*}}[0] : !llvm.struct<(ptr, i64)>
// CHECK: %[[SIX:.*]] = llvm.mlir.constant(6 : i64) : i64
// CHECK: llvm.insertvalue %[[SIX]], %{{.*}}[1] : !llvm.struct<(ptr, i64)>
func.func @literal() -> !sec.string {
  %s = "sec.const.string"() <{value = "h\C3\A9llo"}> : () -> !sec.string
  return %s : !sec.string
}

// CHECK-LABEL: llvm.func hidden @empty() -> !llvm.struct<(ptr, i64)>
// CHECK: llvm.mlir.zero : !llvm.ptr
func.func @empty() -> !sec.string {
  %s = "sec.const.string"() <{value = ""}> : () -> !sec.string
  return %s : !sec.string
}

// value.SizeOf reads the byte field; Len calls the private scalar counter.
// CHECK-LABEL: llvm.func hidden @counts(%{{.*}}: !llvm.struct<(ptr, i64)>)
// CHECK: llvm.extractvalue %{{.*}}[1] : !llvm.struct<(ptr, i64)>
// CHECK: llvm.call @__sec_string_rune_count(%{{.*}}, %{{.*}}) : (!llvm.ptr, i64) -> i64
func.func @counts(%text: !sec.string) -> (!sec.uint, !sec.uint) {
  %bytes = "sec.string.byte_len"(%text) : (!sec.string) -> !sec.uint
  %runes = "sec.string.rune_len"(%text) : (!sec.string) -> !sec.uint
  return %bytes, %runes : !sec.uint, !sec.uint
}

// Schema 19 § 8: a core-proven subrange shares the backing: {data + start,
// end - start}, with no call and no allocation.
// CHECK-LABEL: llvm.func hidden @subrange(
// CHECK: %[[DATA:.*]] = llvm.extractvalue %{{.*}}[0] : !llvm.struct<(ptr, i64)>
// CHECK: %[[AT:.*]] = llvm.getelementptr %[[DATA]][%[[START:.*]]] : (!llvm.ptr, i64) -> !llvm.ptr, i8
// CHECK: %[[BYTES:.*]] = llvm.sub %{{.*}}, %[[START]] : i64
// CHECK: llvm.insertvalue %[[AT]], %{{.*}}[0] : !llvm.struct<(ptr, i64)>
// CHECK: llvm.insertvalue %[[BYTES]], %{{.*}}[1] : !llvm.struct<(ptr, i64)>
func.func @subrange(%text: !sec.string, %start: !sec.uint, %end: !sec.uint) -> !sec.string {
  %part = "sec.string.subrange_unchecked"(%text, %start, %end) : (!sec.string, !sec.uint, !sec.uint) -> !sec.string
  return %part : !sec.string
}

// CHECK-LABEL: llvm.func hidden @same(%{{.*}}: !llvm.struct<(ptr, i64)>, %{{.*}}: !llvm.struct<(ptr, i64)>) -> i1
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
// CHECK-LABEL: llvm.func hidden @narrow(%{{.*}}: !llvm.struct<(ptr, i32)>) -> !llvm.struct<(ptr, i32)>
// CHECK: llvm.mlir.constant(2 : i32) : i32
func.func @narrow(%unused: !sec.string) -> !sec.string {
  %s = "sec.const.string"() <{value = "ok"}> : () -> !sec.string
  return %s : !sec.string
}
}

// -----

// A string payload in a Result is its descriptor in the shared payload area
// (identity ToString as Ok(self), package23.md § 26; layout.md § 15(9)).
!R = !sec.result<!sec.string, i8>

module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>, sec.target_data_layout = "e-m:e-p270:32:32-p271:32:32-p272:64:64-i64:64-i128:128-f80:128-n8:16:32:64-S128"} {
// CHECK-LABEL: llvm.func hidden @identity(%{{.*}}: !llvm.struct<(ptr, i64)>) -> !llvm.struct<(i8, array<2 x i64>)>
// CHECK: llvm.store %{{.*}}, %{{.*}} : !llvm.struct<(ptr, i64)>, !llvm.ptr
func.func @identity(%text: !sec.string) -> !R {
  %ok = "sec.result.ok"(%text) : (!sec.string) -> !R
  return %ok : !R
}

// CHECK-LABEL: llvm.func hidden @payload_len
// CHECK: %[[TEXT:.*]] = llvm.load %{{.*}} : !llvm.ptr -> !llvm.struct<(ptr, i64)>
// CHECK: llvm.extractvalue %[[TEXT]][1] : !llvm.struct<(ptr, i64)>
func.func @payload_len(%value: !R) -> !sec.uint {
  %text = "sec.result.unwrap_ok"(%value) : (!R) -> !sec.string
  %bytes = "sec.string.byte_len"(%text) : (!sec.string) -> !sec.uint
  return %bytes : !sec.uint
}
}

// -----

// Ordinal order and the core byte-content tests call private helpers over
// both descriptors (P23 §§ 12-13); compare yields a sign extended to int.
module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// CHECK-LABEL: llvm.func hidden @order
// CHECK: %[[SIGN:.*]] = llvm.call @__sec_string_compare(%{{.*}}, %{{.*}}, %{{.*}}, %{{.*}}) : (!llvm.ptr, i64, !llvm.ptr, i64) -> i32
// CHECK: llvm.sext %[[SIGN]] : i32 to i64
func.func @order(%a: !sec.string, %b: !sec.string) -> !sec.int {
  %sign = "sec.string.compare"(%a, %b) : (!sec.string, !sec.string) -> !sec.int
  return %sign : !sec.int
}

// CHECK-LABEL: llvm.func hidden @tests
// CHECK: llvm.call @__sec_string_starts_with
// CHECK: llvm.call @__sec_string_ends_with
// CHECK: llvm.call @__sec_string_contains
func.func @tests(%a: !sec.string, %b: !sec.string) -> (i1, i1, i1) {
  %s = "sec.string.starts_with"(%a, %b) : (!sec.string, !sec.string) -> i1
  %e = "sec.string.ends_with"(%a, %b) : (!sec.string, !sec.string) -> i1
  %c = "sec.string.contains"(%a, %b) : (!sec.string, !sec.string) -> i1
  return %s, %e, %c : i1, i1, i1
}
// CHECK-DAG: llvm.func private @__sec_bytes_equal(%{{.*}}: !llvm.ptr, %{{.*}}: !llvm.ptr, %{{.*}}: i64) -> i1
// CHECK-DAG: llvm.func private @__sec_string_contains(
}

// -----

// Rune-position searches (P23 §§ 13-14; types.md § 9.5(10)): each helper
// returns {rune index, found} and the op's results are its two fields.
module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// CHECK-LABEL: llvm.func hidden @positions
// CHECK: %[[FIRST:.*]] = llvm.call @__sec_string_index_of(%{{.*}}, %{{.*}}, %{{.*}}, %{{.*}}, %{{.*}}) : (!llvm.ptr, i64, !llvm.ptr, i64, i64) -> !llvm.struct<(i64, i1)>
// CHECK: llvm.extractvalue %[[FIRST]][0]
// CHECK: llvm.extractvalue %[[FIRST]][1]
// CHECK: %[[LAST:.*]] = llvm.call @__sec_string_last_index_of(%{{.*}}, %{{.*}}, %{{.*}}, %{{.*}}) : (!llvm.ptr, i64, !llvm.ptr, i64) -> !llvm.struct<(i64, i1)>
func.func @positions(%a: !sec.string, %b: !sec.string, %start: !sec.uint) -> (!sec.uint, i1, !sec.uint, i1) {
  %i, %f = "sec.string.index_of"(%a, %b, %start) : (!sec.string, !sec.string, !sec.uint) -> (!sec.uint, i1)
  %j, %g = "sec.string.last_index_of"(%a, %b) : (!sec.string, !sec.string) -> (!sec.uint, i1)
  return %i, %f, %j, %g : !sec.uint, i1, !sec.uint, i1
}
// CHECK-DAG: llvm.func private @__sec_runes_before(%{{.*}}: !llvm.ptr, %{{.*}}: i64) -> i64
// CHECK-DAG: llvm.func private @__sec_rune_byte_offset(%{{.*}}: !llvm.ptr, %{{.*}}: i64, %{{.*}}: i64) -> i64
}

// -----

// A named string is the base descriptor (layout.md § 18; P23 § 6): its
// signature, storage slot and named.convert carry no extra bits.
module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// CHECK-LABEL: llvm.func hidden @label(%{{.*}}: !llvm.struct<(ptr, i64)>) -> !llvm.struct<(ptr, i64)>
// CHECK-NOT: sec.named
// CHECK: llvm.alloca %{{.*}} x !llvm.struct<(ptr, i64)>
// CHECK: llvm.call @__sec_string_rune_count
func.func @label(%l: !sec.named<"main::Label", !sec.string>) -> !sec.named<"main::Label", !sec.string> {
  %slot = "sec.storage.declare"() {sec.mutable = true, sec.source_name = "label", sec.storage_class = "local-automatic", sec.storage_id = 1 : i32} : () -> !sec.storage<!sec.named<"main::Label", !sec.string>>
  "sec.storage.init"(%slot, %l) : (!sec.storage<!sec.named<"main::Label", !sec.string>>, !sec.named<"main::Label", !sec.string>) -> ()
  %v = "sec.storage.load"(%slot) : (!sec.storage<!sec.named<"main::Label", !sec.string>>) -> !sec.named<"main::Label", !sec.string>
  %s = "sec.named.convert"(%v) : (!sec.named<"main::Label", !sec.string>) -> !sec.string
  %n = "sec.string.rune_len"(%s) : (!sec.string) -> !sec.uint
  %back = "sec.named.convert"(%s) : (!sec.string) -> !sec.named<"main::Label", !sec.string>
  return %back : !sec.named<"main::Label", !sec.string>
}
}

// -----

// Freestanding and rtos plans use the same descriptor at their index width
// (layout.md § 20(8), owner decision 2026-12-13): a 32-bit bare-metal plan
// gets {ptr, i32}, the literal a read-only private global.
module attributes {sec.target_profile = "freestanding", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
// CHECK-DAG: llvm.mlir.global private unnamed_addr constant @{{.*}}("ok")
// CHECK-LABEL: llvm.func hidden @bare() -> i1
// CHECK: llvm.call @__sec_string_equals(%{{.*}}, %{{.*}}, %{{.*}}, %{{.*}}) : (!llvm.ptr, i32, !llvm.ptr, i32) -> i1
func.func @bare() -> i1 {
  %a = "sec.const.string"() <{value = "ok"}> : () -> !sec.string
  %e = "sec.string.equals"(%a, %a) : (!sec.string, !sec.string) -> i1
  return %e : i1
}
}

// -----

module attributes {sec.target_profile = "rtos", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 32>>} {
// CHECK-LABEL: llvm.func hidden @task(%{{.*}}: !llvm.struct<(ptr, i32)>) -> i1
// CHECK: llvm.call @__sec_string_contains
func.func @task(%a: !sec.string) -> i1 {
  %c = "sec.string.contains"(%a, %a) : (!sec.string, !sec.string) -> i1
  return %c : i1
}
}

// -----

// The payload reads byte_at and decode_next call the private walkers over the
// descriptor's data and byte count; their {has, value, next} triple becomes
// the op results, and a rune decodes the 1-4 byte UTF-8 sequence at the
// offset (P23 §§ 5, 10-11).
module attributes {sec.target_profile = "hosted", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
// CHECK-LABEL: llvm.func hidden @reads(
// CHECK: llvm.call @__sec_string_byte_at(%{{.*}}, %{{.*}}, %{{.*}}) : (!llvm.ptr, i64, i64) -> !llvm.struct<(i1, i8, i64)>
// CHECK: llvm.call @__sec_string_decode_next(%{{.*}}, %{{.*}}, %{{.*}}) : (!llvm.ptr, i64, i64) -> !llvm.struct<(i1, i32, i64)>
// CHECK-DAG: llvm.func private @__sec_string_decode_next(%{{.*}}: !llvm.ptr, %{{.*}}: i64, %{{.*}}: i64) -> !llvm.struct<(i1, i32, i64)>
// CHECK-DAG: llvm.func private @__sec_string_byte_at(%{{.*}}: !llvm.ptr, %{{.*}}: i64, %{{.*}}: i64) -> !llvm.struct<(i1, i8, i64)>
func.func @reads(%s: !sec.string, %at: !sec.uint) -> (i1, ui8, !sec.uint, i1, !sec.rune, !sec.uint) {
  %h, %b, %n = "sec.string.byte_at"(%s, %at) : (!sec.string, !sec.uint) -> (i1, ui8, !sec.uint)
  %h2, %r, %n2 = "sec.string.decode_next"(%s, %n) : (!sec.string, !sec.uint) -> (i1, !sec.rune, !sec.uint)
  return %h, %b, %n, %h2, %r, %n2 : i1, ui8, !sec.uint, i1, !sec.rune, !sec.uint
}
}
