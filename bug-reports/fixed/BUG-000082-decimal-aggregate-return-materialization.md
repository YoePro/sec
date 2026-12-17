# BUG-000082 — Decimal aggregate return leaves a live materialization cast

## Status

Fixed 2026-12-17 (reproduced the same day).

## Report

Returning a struct containing a named decimal default passes Sema and Semantic
IR verification but fails in Sec-to-LLVM lowering. The decimal pass changes the
field to its LLVM coefficient/scale struct, while a live return/materialization
still carries the earlier struct type. This is a physical conversion defect,
not an unresolved default-selection decision.

## Reproduction

Fixture: `testdata/build/native/named_contract_defaults_decimal_aggregate_unsupported.sec`.
From the repository root:

```sh
SEC_MLIR_BIN="$PWD/build/sec-mlir/bin" go run ./cmd/compiler emit-llvm \
  testdata/build/native/named_contract_defaults_decimal_aggregate_unsupported.sec -o -
```

Observed exit 4 (`go run` exits 1), with `failed to legalize unresolved
materialization` at `return invoice`. The live `func.return` uses an Invoice
whose Money field became `!llvm.struct<(i64, i32)>`, while the remaining cast
input contains `!sec.named<"main::Money", !sec.decimal>`.

## Expected and actual behavior

The accepted default is Money(0.01). Its nominal field, aggregate storage and
return must convert consistently before LLVM translation. No implicit default
fallback or loss of the coefficient/scale value is permitted. Actual emission
stops with a materialization error; no native success is claimed.

The P22 default IR fixture retains a decimal field and verifies successfully.
The P22 native acceptance fixture checks decimal defaults separately from the
aggregate, and tests named integer/float/string/array fields end to end.

## Scope

- Area: MLIR physical decimal/aggregate conversion.
- Rules: `rules/mlir/packages/sec-mlir-dialect_package21.md`,
  `rules/mlir/packages/sec-mlir-dialect_package22.md` §21,
  `rules/types/default_values.md` §§20–23.
- Governance: `lowering.sec-mlir-package21`, existing stages 6–9 physical lowering item.
- Related but distinct: BUG-000038 fails earlier in Semantic IR for a named
  decimal local; this report passes IR and fails physical aggregate conversion.
- Shared handoff notified; no decimal conversion file changed by Codex.

## Resolution

Fixed 2026-12-17 (Claude, P21-31). The fault was general rather than
named-decimal specific. Any mutable local whose aggregate carries a decimal
field or element failed the same way, plain `decimal` included.

Root cause: `--sec-lower-decimals` gave `sec.storage.declare`, `init`,
`store` and `load` a dynamic legality that only asked whether the storage was
itself a decimal. Storage of a struct or array containing a decimal therefore
stayed "legal" with its old element type. The converted `func.return` was left
with a live unrealized cast.

The legality now also requires `converter.isLegal(op)`. The existing generic
transport pattern then rewrites such storage to the converted
`{i64,i32}`/`{i128,i32}` field type.

Separately, the Semantic IR verifier's copy-trivial kinds omitted
`TypeDecimal` (it listed only `TypeDecimal128`). Indexing a `decimal[N]`
array was therefore rejected as "array.extract requires copy-trivial
element". That omission is now fixed too.

Regressions:

- `mlir/test/Conversion/SecToLLVM/decimal-aggregate-storage.mlir`: carrier
  pass over named-decimal struct storage; no cast and no `!sec.named` remain.
- `testdata/build/native/decimal_aggregates.sec`: native and armv7. It covers
  named, plain and decimal128 fields, a nested struct with a `decimal[3]`
  array, field and element updates, parameters and returns; it exits 42.
- The original fixture `named_contract_defaults_decimal_aggregate_unsupported.sec`
  now builds and exits 42.

Validation: lit 342/342; `./internal/lowering/...`, `./internal/ir/semantic`
and `./internal/traceability` pass; the compiler decimal/aggregate subset
passes. No commit was created.
