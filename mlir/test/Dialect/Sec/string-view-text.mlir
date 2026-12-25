// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics | FileCheck %s
// Rules: rules/library/core-library.md § 5.8; rules/memory/borrowing.md § 5.5;
// rules/mlir/dialect-versions/sec_mlir_dialect_v21.md § 18: the text of a view
// shares the view's bytes, so only string observations and a materialization
// read it.

// CHECK-LABEL: func.func @reads
// CHECK: "sec.string_view.text"({{.*}}) : (!sec.string_view) -> !sec.string
module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "string-views", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
func.func @reads(%v: !sec.string_view, %at: !sec.uint) -> i1 {
  %text = "sec.string_view.text"(%v) : (!sec.string_view) -> !sec.string
  %h, %r, %n = "sec.string.decode_next"(%text, %at) : (!sec.string, !sec.uint) -> (i1, !sec.rune, !sec.uint)
  return %h : i1
}
}

// -----

module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "string-views", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
func.func @string_source(%s: !sec.string) {
  // expected-error @+1 {{text requires a StringView and a !sec.string result}}
  %text = "sec.string_view.text"(%s) : (!sec.string) -> !sec.string
  return
}
}

// -----

module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "string-views", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
func.func @view_result(%v: !sec.string_view) {
  // expected-error @+1 {{text requires a StringView and a !sec.string result}}
  %text = "sec.string_view.text"(%v) : (!sec.string_view) -> !sec.string_view
  return
}
}

// -----

module attributes {sec.dialect_version = 13 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "string-views", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
func.func @escapes(%v: !sec.string_view) -> !sec.string {
  // expected-error @+1 {{the text of a view may only feed a string observation or materialization}}
  %text = "sec.string_view.text"(%v) : (!sec.string_view) -> !sec.string
  return %text : !sec.string
}
}
