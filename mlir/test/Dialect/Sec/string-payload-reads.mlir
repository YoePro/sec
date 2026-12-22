// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics | FileCheck %s
// Rules: rules/library/core-library.md § 5.3; rules/mlir/packages/
// sec-mlir-dialect_package23.md §§ 5, 10-11: the payload reads of the core
// string-to-array materializations take a string value and a uint byte
// offset and yield (has, element, next offset); byte_at yields ui8 or
// !sec.char, decode_next !sec.rune.

// CHECK-LABEL: func.func @reads
// CHECK: "sec.string.byte_at"
// CHECK: "sec.string.byte_at"
// CHECK: "sec.string.decode_next"
func.func @reads(%s: !sec.string, %at: !sec.uint) -> i1 {
  %h0, %b, %n0 = "sec.string.byte_at"(%s, %at) : (!sec.string, !sec.uint) -> (i1, ui8, !sec.uint)
  %h1, %c, %n1 = "sec.string.byte_at"(%s, %n0) : (!sec.string, !sec.uint) -> (i1, !sec.char, !sec.uint)
  %h2, %r, %n2 = "sec.string.decode_next"(%s, %n1) : (!sec.string, !sec.uint) -> (i1, !sec.rune, !sec.uint)
  return %h2 : i1
}

// -----

func.func @view_source(%s: !sec.string_view, %at: !sec.uint) -> i1 {
  // expected-error @+1 {{requires a !sec.string source}}
  %h, %b, %n = "sec.string.byte_at"(%s, %at) : (!sec.string_view, !sec.uint) -> (i1, ui8, !sec.uint)
  return %h : i1
}

// -----

func.func @signed_offset(%s: !sec.string, %at: !sec.int) -> i1 {
  // expected-error @+1 {{requires a uint byte offset and a next offset of the same type}}
  %h, %r, %n = "sec.string.decode_next"(%s, %at) : (!sec.string, !sec.int) -> (i1, !sec.rune, !sec.int)
  return %h : i1
}

// -----

func.func @next_type(%s: !sec.string, %at: !sec.uint) -> i1 {
  // expected-error @+1 {{requires a uint byte offset and a next offset of the same type}}
  %h, %b, %n = "sec.string.byte_at"(%s, %at) : (!sec.string, !sec.uint) -> (i1, ui8, i64)
  return %h : i1
}

// -----

func.func @byte_rune(%s: !sec.string, %at: !sec.uint) -> i1 {
  // expected-error @+1 {{byte_at must yield ui8 or !sec.char}}
  %h, %b, %n = "sec.string.byte_at"(%s, %at) : (!sec.string, !sec.uint) -> (i1, !sec.rune, !sec.uint)
  return %h : i1
}

// -----

func.func @signed_byte(%s: !sec.string, %at: !sec.uint) -> i1 {
  // expected-error @+1 {{byte_at must yield ui8 or !sec.char}}
  %h, %b, %n = "sec.string.byte_at"(%s, %at) : (!sec.string, !sec.uint) -> (i1, i8, !sec.uint)
  return %h : i1
}

// -----

func.func @decode_char(%s: !sec.string, %at: !sec.uint) -> i1 {
  // expected-error @+1 {{decode_next must yield !sec.rune}}
  %h, %c, %n = "sec.string.decode_next"(%s, %at) : (!sec.string, !sec.uint) -> (i1, !sec.char, !sec.uint)
  return %h : i1
}

// -----

// Schema 19 § 8: the core-private subrange takes uint byte offsets.
func.func @subrange_offsets(%s: !sec.string, %start: !sec.int, %end: !sec.uint) -> !sec.string {
  // expected-error @+1 {{string subrange requires uint byte offsets}}
  %part = "sec.string.subrange_unchecked"(%s, %start, %end) : (!sec.string, !sec.int, !sec.uint) -> !sec.string
  return %part : !sec.string
}

// -----

func.func @subrange_view(%s: !sec.string_view, %start: !sec.uint, %end: !sec.uint) -> !sec.string {
  // expected-error @+1 {{string subrange requires a !sec.string value and result}}
  %part = "sec.string.subrange_unchecked"(%s, %start, %end) : (!sec.string_view, !sec.uint, !sec.uint) -> !sec.string
  return %part : !sec.string
}
