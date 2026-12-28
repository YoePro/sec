// RUN: sec-mlir-opt %s --split-input-file --verify-diagnostics
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md §§ 21-22, 34:
// the context comes first, every segment has one matching kind and the
// result follows the failure mode.

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @no_context(%s: !sec.string) -> !sec.string {
    // expected-error @+1 {{requires the selected !sec.alloc_context as its first operand}}
    %m = "sec.string.materialize"(%s, %s) <{segment_kinds = ["string"], failure = "panic", panic_reason = 11 : i32}> : (!sec.string, !sec.string) -> !sec.string
    return %m : !sec.string
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @count(%ctx: !sec.alloc_context, %s: !sec.string) -> !sec.string {
    // expected-error @+1 {{requires one segment kind per segment and at least one segment}}
    %m = "sec.string.materialize"(%ctx, %s) <{segment_kinds = ["string", "string"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string) -> !sec.string
    return %m : !sec.string
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @kind(%ctx: !sec.alloc_context, %c: !sec.char) -> !sec.string {
    // expected-error @+1 {{segment kind 'rune' does not match its operand type '!sec.char'}}
    %m = "sec.string.materialize"(%ctx, %c) <{segment_kinds = ["rune"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.char) -> !sec.string
    return %m : !sec.string
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @formatted(%ctx: !sec.alloc_context, %s: !sec.string) -> !sec.string {
    // expected-error @+1 {{has unsupported segment kind 'user-formatted'}}
    %m = "sec.string.materialize"(%ctx, %s) <{segment_kinds = ["user-formatted"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string) -> !sec.string
    return %m : !sec.string
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @panic_reason(%ctx: !sec.alloc_context, %s: !sec.string) -> !sec.string {
    // expected-error @+1 {{with failure "panic" requires a !sec.string result and a panic_reason}}
    %m = "sec.string.materialize"(%ctx, %s) <{segment_kinds = ["string"], failure = "panic"}> : (!sec.alloc_context, !sec.string) -> !sec.string
    return %m : !sec.string
  }
}

// -----

!other = !sec.union<identity = "main::Other", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "Bad", kind = "empty", fields = []>]>
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @try_error(%ctx: !sec.alloc_context, %s: !sec.string) -> !sec.result<!sec.string, !other> {
    // expected-error @+1 {{with failure "try" requires a !sec.result<!sec.string, core::StringError> result and no panic_reason}}
    %m = "sec.string.materialize"(%ctx, %s) <{segment_kinds = ["string"], failure = "try"}> : (!sec.alloc_context, !sec.string) -> !sec.result<!sec.string, !other>
    return %m : !sec.result<!sec.string, !other>
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @try_string(%ctx: !sec.alloc_context, %s: !sec.string) -> !sec.string {
    // expected-error @+1 {{with failure "try" requires a !sec.result<!sec.string, core::StringError> result and no panic_reason}}
    %m = "sec.string.materialize"(%ctx, %s) <{segment_kinds = ["string"], failure = "try"}> : (!sec.alloc_context, !sec.string) -> !sec.string
    return %m : !sec.string
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @mode(%ctx: !sec.alloc_context, %s: !sec.string) -> !sec.string {
    // expected-error @+1 {{requires failure "panic" or "try"}}
    %m = "sec.string.materialize"(%ctx, %s) <{segment_kinds = ["string"], failure = "retry"}> : (!sec.alloc_context, !sec.string) -> !sec.string
    return %m : !sec.string
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @missing_formatter(%ctx: !sec.alloc_context, %n: !sec.int) -> !sec.string {
    // expected-error @+1 {{requires a formatter exactly for builtin-formatted segments}}
    %m = "sec.string.materialize"(%ctx, %n) <{segment_kinds = ["builtin-formatted"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.int) -> !sec.string
    return %m : !sec.string
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @stray_formatter(%ctx: !sec.alloc_context, %s: !sec.string) -> !sec.string {
    // expected-error @+1 {{requires a formatter exactly for builtin-formatted segments}}
    %m = "sec.string.materialize"(%ctx, %s) <{segment_kinds = ["string"], failure = "panic", panic_reason = 11 : i32, formatters = ["CKM-TOSTRING-STRING"]}> : (!sec.alloc_context, !sec.string) -> !sec.string
    return %m : !sec.string
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @formatter_count(%ctx: !sec.alloc_context, %n: !sec.int) -> !sec.string {
    // expected-error @+1 {{requires one formatters entry per segment}}
    %m = "sec.string.materialize"(%ctx, %n) <{segment_kinds = ["builtin-formatted"], failure = "panic", panic_reason = 11 : i32, formatters = []}> : (!sec.alloc_context, !sec.int) -> !sec.string
    return %m : !sec.string
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @formatted_aggregate(%ctx: !sec.alloc_context, %c: !sec.alloc_context) -> !sec.string {
    // expected-error @+1 {{segment kind 'builtin-formatted' does not match its operand type '!sec.alloc_context'}}
    %m = "sec.string.materialize"(%ctx, %c) <{segment_kinds = ["builtin-formatted"], failure = "panic", panic_reason = 11 : i32, formatters = ["CKM-TOSTRING-SIGNED-INTEGER"]}> : (!sec.alloc_context, !sec.alloc_context) -> !sec.string
    return %m : !sec.string
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @int_sequence(%ctx: !sec.alloc_context, %v: !sec.dynamic_array<!sec.int>) -> !sec.string {
    // expected-error @+1 {{segment kind 'builtin-formatted' does not match its operand type '!sec.dynamic_array<!sec.int>'}}
    %m = "sec.string.materialize"(%ctx, %v) <{segment_kinds = ["builtin-formatted"], failure = "panic", panic_reason = 11 : i32, formatters = ["CKM-TOSTRING-VALUE"]}> : (!sec.alloc_context, !sec.dynamic_array<!sec.int>) -> !sec.string
    return %m : !sec.string
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @user_not_string(%ctx: !sec.alloc_context, %n: !sec.int) -> !sec.string {
    // expected-error @+1 {{segment kind 'materialized-string' does not match its operand type '!sec.int'}}
    %m = "sec.string.materialize"(%ctx, %n) <{segment_kinds = ["materialized-string"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.int) -> !sec.string
    return %m : !sec.string
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @repeat_first(%ctx: !sec.alloc_context, %n: !sec.uint) {
    // expected-error @+1 {{requires repeat-count to follow the one text segment of a "try" materialization}}
    %m = "sec.string.materialize"(%ctx, %n) <{segment_kinds = ["repeat-count"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.uint) -> !sec.string
    return
  }
}

// -----

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @repeat_panics(%ctx: !sec.alloc_context, %s: !sec.string, %n: !sec.uint) {
    // expected-error @+1 {{requires repeat-count to follow the one text segment of a "try" materialization}}
    %m = "sec.string.materialize"(%ctx, %s, %n) <{segment_kinds = ["string", "repeat-count"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string, !sec.uint) -> !sec.string
    return
  }
}

// -----

// Strict UTF-8 decoding is a materialization of its own: a second segment has
// no offset to report.
!serr = !sec.union<identity = "core::StringError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfBounds", kind = "empty", fields = []>]>
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @decode_beside_text(%ctx: !sec.alloc_context, %b: !sec.array<ui8, "2">, %s: !sec.string) -> !sec.result<!sec.string, !serr> {
    // expected-error @+1 {{requires the UTF-8 decoding formatter to be the only segment}}
    %m = "sec.string.materialize"(%ctx, %b, %s) <{segment_kinds = ["builtin-formatted", "string"], formatters = ["CKM-STRING-FROMBYTEARRAY", ""], failure = "try"}> : (!sec.alloc_context, !sec.array<ui8, "2">, !sec.string) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
}

// -----

// string.Concat joins one borrowed string sequence and nothing beside it.
!serr = !sec.union<identity = "core::StringError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfBounds", kind = "empty", fields = []>]>
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @concat_beside_text(%ctx: !sec.alloc_context, %b: !sec.array<!sec.string, "2">, %s: !sec.string) -> !sec.result<!sec.string, !serr> {
    // expected-error @+1 {{requires the Concat formatter to be the only segment}}
    %m = "sec.string.materialize"(%ctx, %b, %s) <{segment_kinds = ["builtin-formatted", "string"], formatters = ["CKM-STRING-CONCAT", ""], failure = "try"}> : (!sec.alloc_context, !sec.array<!sec.string, "2">, !sec.string) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
}

// -----

!serr = !sec.union<identity = "core::StringError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfBounds", kind = "empty", fields = []>]>
module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  func.func @concat_bytes(%ctx: !sec.alloc_context, %b: !sec.array<ui8, "2">) -> !sec.result<!sec.string, !serr> {
    // expected-error @+1 {{does not match its operand type}}
    %m = "sec.string.materialize"(%ctx, %b) <{segment_kinds = ["builtin-formatted"], formatters = ["CKM-STRING-CONCAT"], failure = "try"}> : (!sec.alloc_context, !sec.array<ui8, "2">) -> !sec.result<!sec.string, !serr>
    return %m : !sec.result<!sec.string, !serr>
  }
}
