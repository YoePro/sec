# BUG-000069 — Demand reports omit owned Arena creation domains

## Status

Fixed 2026-11-30.

## Report

ArenaDemandSummariesOf collected only FromBuffer creations, omitting demand for WithCapacity and Growable domains.

## Reproduction

Before the fix TestArenaSummaryContract reported only Borrowed and failed the three-domain demand assertion; Owned and Growing now retain their domains and demand.

## Scope

Sema; `lowering.sec-mlir-package19`, P19-28.
Rules: `rules/mlir/packages/sec-mlir-dialect_package19.md` §§79–81,136–137;
`rules/memory/allocation.md` §§6,24.

## Resolution

Collect every represented Arena constructor domain; keep constructor requests distinct from verified backing capacity.
Regression: `internal/sema/arena_summary_contract_test.go`, using
`testdata/sema/arena_summary_contract.sec`. No physical provider or runtime
support is inferred from the analysis evidence.
