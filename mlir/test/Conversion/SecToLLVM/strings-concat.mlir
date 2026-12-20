// RUN: sec-mlir-opt %s --sec-lower-strings | FileCheck %s
// Rules: rules/memory/allocation.md § 28A(4); rules/platform/target_profiles.md
// § 41A; rules/mlir/packages/sec-mlir-dialect_package23.md §§ 19, 21-22.
// The hosted target-provided context is an empty implicit Arena state in the
// entry frame, destroyed at every return; one materialization stores its
// segment descriptors and calls __sec_string_concat once.

module attributes {sec.dialect_version = 15 : i32, sec.semantic_ir_version = 1 : i32, sec.module_id = "strings", sec.source_files = [], sec.target_os = "linux", sec.target_arch = "amd64", sec.target_triple = "x86_64-pc-linux-gnu", sec.target_abi = "gnu", sec.target_profile = "hosted", sec.target_endianness = "little", dlti.dl_spec = #dlti.dl_spec<#dlti.dl_entry<index, 64>>} {
  // CHECK-LABEL: func.func @entry
  // CHECK-DAG: %[[STATE:.*]] = llvm.alloca %{{.*}} x !llvm.struct<(ptr, ptr, ptr)>
  // CHECK-DAG: %[[PARTS:.*]] = llvm.alloca %{{.*}} x !llvm.array<2 x struct<(ptr, i64)>>
  // CHECK: llvm.store %{{.*}}, %[[STATE]]
  // CHECK: llvm.call @__sec_string_concat(%[[STATE]], %[[PARTS]], %{{.*}}) : (!llvm.ptr, !llvm.ptr, i64) -> !llvm.struct<(ptr, i64)>
  // CHECK: llvm.call @__sec_arena_destroy(%[[STATE]])
  // CHECK-NEXT: return
  func.func @entry(%s: !sec.string) -> !sec.uint {
    %ctx = "sec.alloc_context.target"() <{origin_plan = "target-provided:hosted"}> : () -> !sec.alloc_context
    %m = "sec.string.materialize"(%ctx, %s, %s) <{segment_kinds = ["string", "constant-string"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.string
    %n = "sec.string.byte_len"(%m) : (!sec.string) -> !sec.uint
    return %n : !sec.uint
  }

  // A callee receives the context as its hidden pointer parameter.
  // CHECK-LABEL: func.func @callee(%{{.*}}: !llvm.ptr, %{{.*}}: !llvm.struct<(ptr, i64)>) -> !llvm.struct<(ptr, i64)>
  // CHECK-NOT: __sec_arena_destroy
  // CHECK: llvm.call @__sec_string_concat
  func.func @callee(%ctx: !sec.alloc_context, %s: !sec.string) -> !sec.string {
    %m = "sec.string.materialize"(%ctx, %s, %s) <{segment_kinds = ["string", "string"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.string
    return %m : !sec.string
  }

  // A rune segment encodes into a 4-byte entry slot; a char widens to the
  // scalar U+0000 + c first (operators.md § 29.1(3)).
  // CHECK-LABEL: func.func @scalars
  // CHECK-DAG: llvm.alloca %{{.*}} x !llvm.array<4 x i8>
  // CHECK: llvm.call @__sec_utf8_encode(%{{.*}}, %{{.*}}) : (!llvm.ptr, i32) -> i64
  // CHECK: %[[WIDE:.*]] = llvm.zext %{{.*}} : i8 to i32
  // CHECK: llvm.call @__sec_utf8_encode(%{{.*}}, %[[WIDE]]) : (!llvm.ptr, i32) -> i64
  // CHECK: llvm.call @__sec_string_concat
  func.func @scalars(%ctx: !sec.alloc_context, %s: !sec.string, %r: ui32, %c: ui8) -> !sec.string {
    %m = "sec.string.materialize"(%ctx, %s, %r, %c) <{segment_kinds = ["string", "rune", "char"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string, ui32, ui8) -> !sec.string
    return %m : !sec.string
  }

  // Bool and integer builtin-formatted segments write their canonical text
  // into a 48-byte entry slot; narrower integers widen to i64 first
  // (compiler_known_members.md §§ 55-56).
  // CHECK-LABEL: func.func @formatted
  // CHECK-DAG: llvm.alloca %{{.*}} x !llvm.array<64 x i8>
  // CHECK: llvm.call @__sec_format_bool(%{{.*}}, %{{.*}}) : (!llvm.ptr, i1) -> i64
  // CHECK: %[[SIGNED:.*]] = llvm.sext %{{.*}} : i32 to i64
  // CHECK: llvm.call @__sec_format_i64(%{{.*}}, %[[SIGNED]]) : (!llvm.ptr, i64) -> i64
  // CHECK: %[[UNSIGNED:.*]] = llvm.zext %{{.*}} : i8 to i64
  // CHECK: llvm.call @__sec_format_u64(%{{.*}}, %[[UNSIGNED]], %{{.*}}) : (!llvm.ptr, i64, i1) -> i64
  // CHECK: llvm.call @__sec_string_concat
  func.func @formatted(%ctx: !sec.alloc_context, %b: i1, %n: si32, %u: ui8) -> !sec.string {
    %m = "sec.string.materialize"(%ctx, %b, %n, %u) <{segment_kinds = ["builtin-formatted", "builtin-formatted", "builtin-formatted"], formatters = ["CKM-TOSTRING-BOOL", "CKM-TOSTRING-SIGNED-INTEGER", "CKM-TOSTRING-UNSIGNED-INTEGER"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, i1, si32, ui8) -> !sec.string
    return %m : !sec.string
  }

  // A float writes its shortest round-trip text (f32 widened, single set),
  // a decimal carrier its R text from an i128 coefficient (§ 56(7);
  // core-library.md § 10.7).
  // CHECK-LABEL: func.func @reals
  // CHECK-DAG: llvm.alloca %{{.*}} x !llvm.array<64 x i8>
  // CHECK: %[[WIDE:.*]] = llvm.fpext %{{.*}} : f32 to f64
  // CHECK: %[[SINGLE:.*]] = llvm.mlir.constant(true) : i1
  // CHECK: llvm.call @__sec_format_float(%{{.*}}, %[[WIDE]], %[[SINGLE]]) : (!llvm.ptr, f64, i1) -> i64
  // CHECK: %[[COEFF:.*]] = llvm.extractvalue %{{.*}}[0] : !llvm.struct<(i64, i32)>
  // CHECK: %[[SCALE:.*]] = llvm.extractvalue %{{.*}}[1] : !llvm.struct<(i64, i32)>
  // CHECK: %[[WIDECOEFF:.*]] = llvm.sext %[[COEFF]] : i64 to i128
  // CHECK: llvm.call @__sec_format_decimal(%{{.*}}, %[[WIDECOEFF]], %[[SCALE]]) : (!llvm.ptr, i128, i32) -> i64
  func.func @reals(%ctx: !sec.alloc_context, %f: f32, %d: !llvm.struct<(i64, i32)>) -> !sec.string {
    %m = "sec.string.materialize"(%ctx, %f, %d) <{segment_kinds = ["builtin-formatted", "builtin-formatted"], formatters = ["CKM-TOSTRING-FLOAT", "CKM-TOSTRING-DECIMAL"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, f32, !llvm.struct<(i64, i32)>) -> !sec.string
    return %m : !sec.string
  }

  // A fixed char or rune array is stored into an entry slot and encoded
  // element by element into 2N or 4N bytes (§§ 59-61).
  // CHECK-LABEL: func.func @sequences
  // CHECK-DAG: llvm.alloca %{{.*}} x !llvm.array<3 x i8>
  // CHECK-DAG: llvm.alloca %{{.*}} x !llvm.array<6 x i8>
  // CHECK-DAG: llvm.alloca %{{.*}} x !llvm.array<2 x i32>
  // CHECK-DAG: llvm.alloca %{{.*}} x !llvm.array<8 x i8>
  // CHECK: llvm.call @__sec_encode_scalars(%{{.*}}, %{{.*}}, %{{.*}}, %{{.*}}) : (!llvm.ptr, !llvm.ptr, i64, i1) -> i64
  // CHECK: llvm.call @__sec_encode_scalars
  func.func @sequences(%ctx: !sec.alloc_context, %c: !sec.array<ui8, "3">, %r: !sec.array<ui32, "2">) -> !sec.string {
    %m = "sec.string.materialize"(%ctx, %c, %r) <{segment_kinds = ["builtin-formatted", "builtin-formatted"], formatters = ["CKM-TOSTRING-CHAR-SEQUENCE", "CKM-TOSTRING-RUNE-SEQUENCE"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.array<ui8, "3">, !sec.array<ui32, "2">) -> !sec.string
    return %m : !sec.string
  }

  // CHECK-DAG: llvm.func @snprintf(!llvm.ptr, i64, !llvm.ptr, ...) -> i32
  // CHECK-DAG: llvm.func private @__sec_format_decimal
  // CHECK-DAG: llvm.func private @__sec_format_i64
  // CHECK-DAG: llvm.func private @__sec_utf8_encode
  // CHECK-DAG: llvm.func @malloc(i64) -> !llvm.ptr
  // CHECK-DAG: llvm.func @free(!llvm.ptr)
  // CHECK-DAG: llvm.func private @__sec_arena_alloc
  // CHECK-DAG: llvm.func private @__sec_arena_destroy
  // CHECK-DAG: llvm.func private @__sec_string_concat
}
