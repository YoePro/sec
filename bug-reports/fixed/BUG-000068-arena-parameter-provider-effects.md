# BUG-000068 — Arena parameter allocations omit provider uncertainty

## Status

Fixed 2026-11-30.

## Report

New/Alloc through a ref mut Arena parameter use caller-supplied backing. Their effect plan incorrectly reported no provider work although the caller can supply growable backing.

## Reproduction

The source-backed TestArenaSummaryContract failed before the fix because no according-to-backing provider effect was retained.

## Scope

Sema; `lowering.sec-mlir-package19`, P19-28.
Rules: `rules/mlir/packages/sec-mlir-dialect_package19.md` §§79–81,136–137;
`rules/memory/allocation.md` §§6,24.

## Resolution

Preserve according-to-backing and unknown provider effects for caller-supplied backing; zero-element allocation keeps its no-growth proof.
Regression: `internal/sema/arena_summary_contract_test.go`, using
`testdata/sema/arena_summary_contract.sec`. No physical provider or runtime
support is inferred from the analysis evidence.
