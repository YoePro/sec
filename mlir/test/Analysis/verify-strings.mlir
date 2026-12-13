// RUN: sec-mlir-opt %s --split-input-file --sec-verify-strings --verify-diagnostics
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md §§ 8, 32, 36:
// static literal bytes are valid UTF-8, string values come only from Sec or
// func operations and stay inside Sec/func/cf until sec-lower-strings, and a
// byte count is never a rune position.

// Accepted: literals, named strings, calls, branches, storage and searches.
func.func private @make() -> !sec.string
func.func @ok(%a: !sec.string, %flag: i1) -> !sec.uint {
  %l = "sec.const.string"() <{value = "h\C3\A9j"}> : () -> !sec.string
  %n = "sec.named.convert"(%l) : (!sec.string) -> !sec.named<"main::Label", !sec.string>
  %b = "sec.named.convert"(%n) : (!sec.named<"main::Label", !sec.string>) -> !sec.string
  %c = func.call @make() : () -> !sec.string
  cf.cond_br %flag, ^next(%b : !sec.string), ^next(%c : !sec.string)
^next(%s: !sec.string):
  %runes = "sec.string.rune_len"(%s) : (!sec.string) -> !sec.uint
  %i, %found = "sec.string.index_of"(%a, %s, %runes) : (!sec.string, !sec.string, !sec.uint) -> (!sec.uint, i1)
  return %i : !sec.uint
}

// -----

func.func @invalid_literal() -> !sec.string {
  // expected-error @+1 {{static string literal payload is not valid UTF-8}}
  %l = "sec.const.string"() <{value = "\FF"}> : () -> !sec.string
  return %l : !sec.string
}

// -----

func.func @fabricated(%p: i64) -> !sec.string {
  // expected-error @+1 {{fabricates a string value outside the Sec string operations}}
  %s = builtin.unrealized_conversion_cast %p : i64 to !sec.string
  return %s : !sec.string
}

// -----

func.func @reinterpreted(%a: !sec.string) -> i64 {
  // expected-error @+1 {{reinterprets a string value outside the Sec string operations}}
  %p = builtin.unrealized_conversion_cast %a : !sec.string to i64
  return %p : i64
}

// -----

func.func @byte_start(%a: !sec.string, %b: !sec.string) -> i1 {
  %bytes = "sec.string.byte_len"(%a) : (!sec.string) -> !sec.uint
  // expected-error @+1 {{uses a byte count as its rune start position}}
  %i, %found = "sec.string.index_of"(%a, %b, %bytes) : (!sec.string, !sec.string, !sec.uint) -> (!sec.uint, i1)
  return %found : i1
}

// -----

// A constant-string segment is static literal bytes, not a runtime value.
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @runtime_constant(%ctx: !sec.alloc_context, %s: !sec.string) -> !sec.string {
    // expected-error @+1 {{has a constant-string segment that is not a static literal}}
    %m = "sec.string.materialize"(%ctx, %s) <{segment_kinds = ["constant-string"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string) -> !sec.string
    return %m : !sec.string
  }
}
