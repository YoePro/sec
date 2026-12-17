# BUG-000084 — Semantic IR rejects exact int/uint to decimal conversions on a 32-bit plan

## Status

Fixed 2026-12-17 (found the same day by the conversion matrix on the 32-bit
plan).

## Report

On a 32-bit plan (`linux-armv7`), `int` and `uint` are 32 bits. Every value
is exact in a 64-bit decimal coefficient, so Sema accepts the conversion
without `try`. The Semantic IR verifier then rejected the build.

## Reproduction

```sec
fn FromUint(v: uint) decimal { return decimal(v) }
```

`emit-llvm --target linux-armv7` stopped with `decimal.convert from an
integer wider than the decimal coefficient needs its PrecisionLoss check`.

## Cause

`verifyDecimalConvert` (`internal/ir/semantic/decimal_conversion.go`) read
a target-sized integer (bit width 0) as 64 bits, whatever the module's
plan said. A 64-bit `uint` does not fit a signed 64-bit coefficient, so the
unchecked form was rejected.

## Resolution

A target-sized `int`/`uint` now takes the module plan's
`PointerWidthBits`. The verifier uses 64 bits only when there is no plan.

## Scope

- Area: Semantic IR verifier, decimal conversions.
- Rules: `rules/types/types.md` § 25.3;
  `rules/mlir/packages/sec-mlir-dialect_package21.md` §§ 28, 39.
- Governance: `lowering.sec-mlir-package21`.
