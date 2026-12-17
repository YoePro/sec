# P20/P21 Compatibility Note — ConversionError after MD-012

- **Status:** Required correction to prior package proposals; already normative, not a decision request
- **Created:** 2026-10-16
- **Last updated:** 2026-12-17 (P22 input reconciliation)
- **Document revision:** 1.1
- **Sec language version:** 0.1
- **Canonical path:** `rules/mlir/normative-sync/sec_p20_p21_conversion_compatibility_package22.md`
- **Replaces:** None; additive package amendment only
- **Package:** `SEC-MLIR-P22`

---

## § 1. Conflict

An August P20 package proposed introducing `NumericConversionError`. The current October repository has **already resolved conversion errors** through MD-012, including concrete canonical declarations in `sec/core/error.sec`. A duplicate error family is incorrect.

## § 2. Required mapping

```text
Old proposed NumericConversionError.OutOfRange    -> ConversionError.OutOfRange
Old proposed NumericConversionError.PrecisionLoss -> ConversionError.PrecisionLoss
Old proposed NumericConversionError.NotFinite     -> ConversionError.NonFinite
```

This mapping is for **runtime conversions only**. Follow full canonical conversion semantics for `ConversionError.InvalidScalar`, `.ScaleOverflow`, or `.Contract(ContractError)` where applicable. Do not change the meaning of arithmetic errors or core `PrecisionError` merely because conversion uses the same underlying number.

## § 3. Correct source error declarations

The core file already declares:

```text
ContractKind enum
ContractError union error: Violation { Kind, DeclarationIndex }
ConversionError union error:
    OutOfRange
    InvalidScalar
    PrecisionLoss
    ScaleOverflow
    NonFinite
    Contract(ContractError)
    InvalidDomain
```

`InvalidDomain` is the later MD-048 addition for finite values outside a
conversion's mathematical domain (`rules/types/units.md` § 22.5(11)–(12)).
The list above is declaration order, not a physical tag/ABI prescription.
`ContractError.DeclarationIndex` remains local to the declaring named type;
inherited conditions retain their original declaration and ordinal.

Do not generate duplicates, reorder public variants, replace the union with an enum, or change original error identity.

## § 4. Correct previous plans

Review and correct P20 numeric checked conversion plan, Result type, local try handlers, error mapping ops and tests. Review P21 decimal/integer/float conversion plan similarly; **do not decide its arithmetic error or scale policy here**. Preserve P20's other October corrections, including target-dependent `float` width from MD-014.

## § 5. Authority and installation boundary

Read current `rules/mlir/sec_mlir_dialect.md` and `sec_mlir_lowering.md`
with their incorporated v16/v17 modules. MD-066 defines decimal scale/result
policy; MD-067 uses the existing `ArithmeticError` with `ScaleOverflow` and
`PrecisionExhausted`; MD-068 mirrors the decimal member family on decimal128.
None creates a separate public decimal conversion or arithmetic error family.
MD-047 keeps exact-only numeric conversion as the no-mode default and retains
an explicit `RoundingMode` when present. MD-131 permits ordinary untried named
contract checks to panic; `try` preserves the typed failure boundary. MD-150
keeps the approved core properties and their distinct `ContractError` channels.

MD-101 requires one source-to-native track; retained August "legacy backend"
comparisons are historical, not permission to introduce another backend.
Installing v17 does not install P22's v18 operations or change default emitted
schema. Specification synchronization is not implementation acceptance and
introduces no unresolved D# issue. Live implementation evidence belongs to
`governance/lowering.yaml`, `governance/types.yaml` and the package reports;
[P22's input reconciliation](../packages/sec-mlir-dialect_package22-implementation-report.md)
records the current audit without changing these language rules.
