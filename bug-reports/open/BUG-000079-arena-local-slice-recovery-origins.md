# BUG-000079 — Mixed Arena/local slice recovery lacks a validity join

## Status

Open

## Report

A recovery join between an Arena allocation and a mutable local-buffer slice
passes source analysis, but one dynamic-epoch holder-read policy cannot cover
both the proven-local and dynamic-Arena incoming values in the current IR
contract. Current IR construction rejects it with a source-located unsupported
validity-join diagnostic before malformed Semantic IR can be serialized. This is separate from BUG-000078: ordinary
`.Len` reads reproduce it too, without discarding the holder.

## Reproduction

`testdata/lowering/package19_discard_mixed_origin.sec` contains the source.
Analyze/build it using the target-backed `buildPackage19TargetSource` test helper
on armv7 or amd64. `TestPackage19MixedRecoveryValidityBoundary` currently expects
a source-located `UnsupportedFeatureError` for the joined validity policy, before
module serialization. The earlier failure was `validity, address space or
provenance differ (proven/local vs dynamic-epoch/arena)` during serialization.
Both `discard values` and ordinary `.Len` reads remain valid source whose mixed
policy is not yet represented; the located rejection is not a fix.
The permanent positive handled-discard fixture instead uses same-Arena recovery.

## Expected and actual behavior

Expected: preserve every possible incoming storage/validity origin and apply
canonical checks to the selected holder; do not treat an Arena reference as a
proven local reference. Actual: mixed-policy IR production fails closed at the
located readiness boundary; no successful joined representation is emitted. This report does not establish that
Sema alone is at fault; the mixed-policy representation/coverage is incomplete. No verifier weakening is authorized by this report.

## Scope

- Area: Sema/IR try recovery origin and holder-read facts.
- Rulebooks: `rules/memory/lifetime_analysis.md` §11;
  `rules/mlir/packages/sec-mlir-dialect_package15.md` §101;
  `rules/memory/arena.md` §§18,31.
- Governance integration: `lowering.sec-mlir-package19`.
- Affected phase: saved reference facts consumed by Semantic IR verification.

## Resolution

Not fixed. No new language decision is proposed.


## Progress — 2026-12-15

The source-side origin loss is fixed. Result recovery types now join the
protected success origin with every continuing handler origin; expression and
block handlers reuse their saved source facts. Recovery backing Places remain
borrowed for the receiving holder. All three analysis depths on armv7/amd64
reject mutation of the possible local fallback and escape of that local backing
through a caller-supplied Arena success type. Try query snapshots detach their
origin lists. Arena reborrows retain the referent's Arena storage/domain/epoch,
not the local holder's storage. Same-domain/same-epoch joins remain represented;
mixed storage, domains and generations cannot acquire that certificate.

Mixed Arena/local holder reads are now explicitly uncheckable instead of being
misclassified as one Arena policy. IR construction fails with a source-located
UnsupportedFeatureError naming joined origins and their unrepresented validity
policy; it no longer proceeds to malformed IR serialization. Both ordinary
`.Len` and direct discard paths are covered. This is a readiness boundary, not
an error in valid source and not full implementation of mixed-policy joins.

The bug stays OPEN. Selected-policy IR/dialect representation and verification
remain under the existing P19 remaining point. MD-167 records the separate
canonical question introduced by layout.md §§21(6),22(6): safe-slice epoch
metadata association and representation selection for proven/dynamic joins.
No physical P24/P27 execution is made a P19 acceptance prerequisite.

Regression files: internal/sema/result_try_reference_origins_test.go,
testdata/sema/result_recovery_origins_invalid.sec and
internal/lowering/secmlir/package19_planned_states_test.go. The negative fixture
must remain a source error; the mixed-origin source fixture remains valid source
with a named IR support boundary. The original source-acceptance/internal-IR-error
reproduction above is historical and is superseded by this progress record.
