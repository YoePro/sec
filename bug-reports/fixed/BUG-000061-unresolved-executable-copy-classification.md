# BUG-000061 — Unresolved copy classification passes executable IR verification

## Status

Fixed, 2026-11-30.

## Report

Concrete struct and union definitions could retain `conditional` copy
classification and still pass Semantic IR verification and emission preflight.
That classification belongs to unresolved constituent-dependent copyability,
not to a closed executable ownership decision.

## Reproduction

`TestGenericClosureRejectsConditionalExecutableOwnership` builds the source in
`testdata/semantic_ir/generic_storage_closure.sec`, replaces a concrete struct's
classification with `conditional`, and verifies the module. A Go overlay using
the pre-fix `verifier.go` reproduces acceptance (`Verify` returns nil).
This is malformed compiler IR, not an accepted invalid source program.

## Expected and actual behavior

The concrete lowering boundary must reject unresolved copying responsibility.
Previously it accepted the conditional classification. The explicit closure
gate now rejects it with the aggregate identity before emitting any output.

## Scope

- Area: executable generic closure and ownership metadata.
- Rulebooks: `rules/compiler/monomorphization.md` §§13.3,13.6;
  `rules/compiler/generics_lowering.md` §4;
  `rules/memory/copy_move.md` §3.4.
- Governance integration: `compiler.monomorphization`.
- Affected phase: Semantic IR verification, serialization and Sec MLIR preflight.

## Resolution

`VerifyGenericClosure` combines the canonical module/type/operation/cleanup
validators with concrete aggregate copy classification and specialization-fact
validation. `Verify`, serialization, import and emission use that gate. Existing
schema and malformed-IR diagnostic precedence is preserved; generic closure
does not demand physical layout or ABI realization.

Regressions cover structs, unions, type/signature/value corruption,
specialization metadata, imported serialized IR and output rejection at 32/64
bits. Plan-independent closure remains tested with absent physical widths too.
