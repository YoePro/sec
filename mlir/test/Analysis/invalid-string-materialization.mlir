// RUN: sec-mlir-opt %s --split-input-file --sec-verify-string-materialization --verify-diagnostics
// Rules: rules/mlir/packages/sec-mlir-dialect_package23.md §§ 19, 22, 36:
// no hidden allocator, failure-branch polarity and candidate dominance.

!serr = !sec.union<identity = "core::StringError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfBounds", kind = "empty", fields = []>]>
func.func @hidden_allocator(%raw: i64, %a: !sec.string) -> !sec.string {
  %ctx = builtin.unrealized_conversion_cast %raw : i64 to !sec.alloc_context
  // expected-error @+1 {{materializes through a hidden allocator}}
  %m = "sec.string.materialize"(%ctx, %a, %a) <{segment_kinds = ["string", "string"], failure = "panic", panic_reason = 11 : i32}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.string
  return %m : !sec.string
}

// -----

!serr = !sec.union<identity = "core::StringError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfBounds", kind = "empty", fields = []>]>
func.func @unchecked_candidate(%ctx: !sec.alloc_context, %a: !sec.string) -> !sec.string {
  %m = "sec.string.materialize"(%ctx, %a, %a) <{segment_kinds = ["string", "string"], failure = "try"}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.result<!sec.string, !serr>
  // expected-error @+1 {{reads the materialized string outside the success edge}}
  %s = "sec.result.unwrap_ok"(%m) : (!sec.result<!sec.string, !serr>) -> !sec.string
  return %s : !sec.string
}

// -----

!serr = !sec.union<identity = "core::StringError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfBounds", kind = "empty", fields = []>]>
func.func @inverted_polarity(%ctx: !sec.alloc_context, %a: !sec.string) -> !sec.string {
  %m = "sec.string.materialize"(%ctx, %a, %a) <{segment_kinds = ["string", "string"], failure = "try"}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.result<!sec.string, !serr>
  %failed = "sec.result.is_err"(%m) : (!sec.result<!sec.string, !serr>) -> i1
  cf.cond_br %failed, ^error, ^ok
^error:
  // expected-error @+1 {{reads the materialized string outside the success edge}}
  %s = "sec.result.unwrap_ok"(%m) : (!sec.result<!sec.string, !serr>) -> !sec.string
  return %s : !sec.string
^ok:
  return %a : !sec.string
}

// -----

!serr = !sec.union<identity = "core::StringError", typeArguments = [], variants = [#sec.union_variant<index = 0, name = "OutOfBounds", kind = "empty", fields = []>]>
func.func @error_on_success(%ctx: !sec.alloc_context, %a: !sec.string) -> !serr {
  %m = "sec.string.materialize"(%ctx, %a, %a) <{segment_kinds = ["string", "string"], failure = "try"}> : (!sec.alloc_context, !sec.string, !sec.string) -> !sec.result<!sec.string, !serr>
  %failed = "sec.result.is_err"(%m) : (!sec.result<!sec.string, !serr>) -> i1
  cf.cond_br %failed, ^error, ^ok
^ok:
  // expected-error @+1 {{reads the materialization error outside the failure edge}}
  %e = "sec.result.unwrap_err"(%m) : (!sec.result<!sec.string, !serr>) -> !serr
  return %e : !serr
^error:
  %e2 = "sec.result.unwrap_err"(%m) : (!sec.result<!sec.string, !serr>) -> !serr
  return %e2 : !serr
}

// -----

// Schema 21 does not exist yet (dialect v20 § 1 is the newest schema).
// expected-error @+1 {{unsupported Sec dialect schema version}}
module attributes {sec.dialect_version = 22 : i32} {
}
