# BUG-000080 — Explicit Arena contexts survive terminal authority invalidation

## Status

Fixed 2026-12-16

## Report

Semantic IR Verify and native allocation-context verification accepted source-built non-trivial array growth after the selected Arena was Released. The context was produced before Release; no array existed at Release, so the existing dependent-array check did not catch later capability use.

## Reproduction

Permanent regression: `internal/lowering/secmlir/package19_array_arena_lifetime_test.go`.

## Expected and actual behavior

The established context contract must be verified without accepting expired authority or crashing. See the report above for reproduced actual behavior.

## Scope

- Area: Semantic IR / allocation-context verification.
- Rulebooks: `rules/mlir/semantic-ir/sec_semantic_ir_arena_v19.md`.
- Governance integration: `lowering.sec-mlir-package19`.
- Affected phase: logical IR/native verification, not physical allocation.

## Resolution

Both logical verifiers now track ended explicit Arena authority through moves, replacement, cleanup and CFG joins/backedges. All represented context consumers and reselection reject ended domains, including functions without array allocations. Reset preserves authority; fresh creation revives only the successful continuation. Source-built non-trivial array regression rejects through public Verify, Serialize, Emit and independent native verification on armv7/amd64. Focused dataflow and native direct-call tests cover positive Reset/terminating branches and negative joins, loops and owner destruction.

Validation: full Semantic IR and native-enabled emitter suites pass; focused
race tests and vet pass; rebuilt sec-mlir-opt; 335/335 lit tests plus the final
expanded lifetime fixture pass. Traceability passes. No physical allocation
execution or whole-repository/CLI/LSP suite is claimed. No commit was created.
