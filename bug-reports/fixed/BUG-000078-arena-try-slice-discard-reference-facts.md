# BUG-000078 — Discard of an Arena try slice loses reference facts

## Status

Fixed (2026-12-15)

## Report

Source analysis accepts an explicitly discarded mutable slice returned by
`try arena.Alloc[T](count)`, but Semantic IR construction can fail with
`discarded slice holder has no reference facts`. Ending the slice holder must
preserve its existing reference/borrow facts; it must not reclaim Arena backing.
This was found while validating P19-12 operation plans and is separate from
that completed read-only planning contract.

## Reproduction

The historical reproduction replaced four `discard slice.Len` uses in
`testdata/sema/arena_allocation_checks.sec` with direct slice-holder discards.
Both armv7 and amd64 then failed IR construction after successful Sema analysis.
The fixture now uses direct discards permanently as the regression test.
`testdata/lowering/package19_discard.sec` also covers a terminating local handler,
same-Arena recovery/reborrow and repeated no-op discard.

```sh
SEC_MLIR_BIN="$PWD/build/sec-mlir/bin" go test ./internal/lowering/secmlir \
  -run 'TestPackage19PlannedStateTransitions|TestPackage19HandledSliceDiscard' -count=1
```

Both fixtures now reach serialized IR and actual schema-15 verification on
armv7 and amd64. Tests require each explicit slice end to use canonical
holder-read metadata with matching borrow and lifetime identities.

## Expected and actual behavior

Expected: construct valid reference-end/discard IR for the holder, retaining the
Arena domain/epoch provenance until the borrow ends. Actual: construction fails
before IR verification. Using `.Len` exercises a different use path and does not
establish that direct holder discard works.

## Scope

- Area: Semantic IR reference/slice holder lowering after Arena Result unwrap.
- Rulebooks: `rules/control-flow/discard.md` §§5,9;
  `rules/mlir/packages/sec-mlir-dialect_package16.md` §§42,63;
  `rules/memory/arena.md` §§18,22,31.
- Governance integration: `lowering.sec-mlir-package19`.
- Affected phase: Semantic IR construction, including `discardSliceHolder`.

## Resolution

`buildDiscard` now uses the existing `referenceHolder` path when a joined slice
SSA value has no directly recorded reference facts. Sema already recorded the
facts at this use. The resulting holder read supplies the canonical metadata to
`discardSliceHolder`; no element is read and no Arena storage is released.
Normal reads, Result unwraps, try-join semantics and validity checks are unchanged.
Repeated unavailable discards retain their existing no-op convergence behavior.

The full source/transport/native verification and existing P19/reference/slice
regressions cover the change. Mixed Arena/local recovery has a different,
pre-existing origin-join defect, independently reproduced with `.Len` reads and
tracked as BUG-000079; it is not claimed fixed by this holder-end repair.
