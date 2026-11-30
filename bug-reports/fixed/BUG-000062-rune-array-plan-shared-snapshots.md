# BUG-000062 — Rune-array materialization queries shared retained facts

## Status

Fixed 2026-11-30.

## Report

`ResolvedRuneArrayMaterializationOf` promised a detached result but shared
the view's storage/origin slices and nested result/allocation types. A caller
could mutate the facts consumed by a later query or lowering. Enum constant
payloads also remained shared through the common type snapshot helper.

## Reproduction

`TestRuneArrayMaterializationSnapshot` analyzes
`testdata/semantic_ir/package18_core_materialization.sec`, queries its plan,
mutates a returned nested fact and compares a fresh query to the original.
Before the fix, all five original cases failed: view storage, view origin,
result payload, allocation element and allocation error variants. The final
regression also mutates an exact enum constant value.

## Expected and actual behavior

Mutating a returned snapshot must not change retained compiler facts.
Previously the later query changed. This is a compiler-query isolation
defect, not an invalid Sec source program accepted by Sema.

## Scope

- Phase: post-Sema materialization facts.
- Rules: `rules/compiler/compiler_analysis.md` (immutable analysis results),
  `rules/mlir/packages/sec-mlir-dialect_package18.md` §§72–73.
- Governance: `lowering.sec-mlir-package18`.

## Resolution

Clone the view and nested result/allocation types with canonical snapshot
helpers. Type snapshots also detach integer and string enum payload pointers.
The source-backed mutation regression covers the previously shared facts.
