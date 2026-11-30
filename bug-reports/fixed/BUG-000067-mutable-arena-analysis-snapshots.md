# BUG-000067 — Arena analysis queries expose mutable compiler-owned facts

## Status

Fixed 2026-11-30.

## Report

AllocationContextRequirements returned its cached map, and ArenaDemandReports detached only the outer slice. Mutating a query result changed subsequent compiler evidence.

## Reproduction

A temporary Go overlay restoring both old query bodies makes TestArenaSummaryContract fail on both alias checks on all depths and 32/64-bit targets.

## Scope

Sema; `lowering.sec-mlir-package19`, P19-28.
Rules: `rules/mlir/packages/sec-mlir-dialect_package19.md` §§79–81,136–137;
`rules/memory/allocation.md` §§6,24.

## Resolution

Return a detached context map, summary slices and arbitrary-precision byte/capacity values.
Regression: `internal/sema/arena_summary_contract_test.go`, using
`testdata/sema/arena_summary_contract.sec`. No physical provider or runtime
support is inferred from the analysis evidence.
