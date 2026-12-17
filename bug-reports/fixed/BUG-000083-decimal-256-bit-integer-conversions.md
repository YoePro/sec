# BUG-000083 — Decimal conversions with 256-bit integers fail to lower or lose values

## Status

Fixed 2026-12-17 (found the same day by the P21-35 conversion matrix).

## Report

Explicit conversions between `decimal` (64-bit coefficient) and `int256` or
`uint256` passed Sema and Semantic IR but failed in `--sec-lower-decimals`.
A 256-bit conversion into `decimal128`, which uses a 512-bit work domain,
worked. After the crash was fixed, a coarse-scale decimal converted to
`int256` disagreed with the exact value.

## Reproduction

```sec
fn F(v: uint256) Result[decimal, ConversionError] { return Ok(try decimal(v)) }
fn G(v: decimal) Result[int256, ConversionError] { return Ok(try int256(v)) }
```

`emit-llvm` stopped with `'arith.extui' op operand type 'i256' and result type
'i256' are cast incompatible`. `int256 -> decimal` failed the same way with
`arith.extsi`, and `decimal -> int256/uint256` with `arith.trunci`. With the
crash fixed, `int256(-5789604461865809771e58m)` did not return
-57896044618658097710000000000000000000000000000000000000000000000000000000000.

## Cause

`DecimalConvertLowering` (integer source) and `DecimalToIntegerLowering`
computed in `domain.wide`, which is 256 bits for a 64-bit coefficient:

- A 256-bit integer could not be extended into it.
- A `uint256` value with its top bit set would have been negative there.
- The integral path capped `c·10^(-s)` at `10^40`. This assumed that no
  nonzero value with `-s > 39` fits any target, which is false for 256-bit
  targets.
- `UnitToIntegerLowering` had the same 128-bit assumption in `capNegative`.

## Resolution

- The work domain is at least the integer width plus a sign bit.
- The integral cap is the target's decimal digits plus one: 40 for 128 bits
  and 79 for 256 bits.
- `capNegative` in the unit path derives from the target width in the same way.

## Scope

- Area: MLIR decimal conversion lowering (`mlir/lib/Conversion/SecToLLVM/Decimals.cpp`).
- Rules: `rules/mlir/packages/sec-mlir-dialect_package21.md` §§ 23, 30, 38;
  `rules/types/types.md` § 25; `rules/types/units.md` § 30.
- Governance: `lowering.sec-mlir-package21` (P21-35).
