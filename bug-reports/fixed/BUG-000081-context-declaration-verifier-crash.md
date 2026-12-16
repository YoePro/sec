# BUG-000081 — Allocation-context verifier crashes on declaration-only callable

## Status

Fixed 2026-12-16

## Report

A valid schema-15 declaration-only internal callee with a hidden allocation-context signature crashed sec-mlir-opt in MutableArrayRef<BlockArgument>::operator[]. The verifier read body block arguments instead of signature types.

## Reproduction

Permanent regression: `mlir/test/Dialect/Sec/schema15-context-lifetime.mlir`.

## Expected and actual behavior

The established context contract must be verified without accepting expired authority or crashing. See the report above for reproduced actual behavior.

## Scope

- Area: Semantic IR / allocation-context verification.
- Rulebooks: `rules/mlir/packages/sec-mlir-dialect_package19.md`.
- Governance integration: `lowering.sec-mlir-package19`.
- Affected phase: logical IR/native verification, not physical allocation.

## Resolution

Read callable argument types from the function signature instead of nonexistent body block arguments. The native lifetime regression keeps a declaration-only internal hidden-context callee and exercises actual sec.call.direct forwarding without crashing.

Validation: full Semantic IR and native-enabled emitter suites pass; focused
race tests and vet pass; rebuilt sec-mlir-opt; 335/335 lit tests plus the final
expanded lifetime fixture pass. Traceability passes. No physical allocation
execution or whole-repository/CLI/LSP suite is claimed. No commit was created.
