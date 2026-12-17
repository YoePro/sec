# Sec MLIR Dialect — Schema v17 Decimal Amendment

- **Status:** Installed as an explicit schema (2026-12-17, P21-25); the emitter's default schema is unchanged until P21 is accepted. Its D1–D3 gates were decided 2026-10-28 (MD-066/MD-067/MD-068)
- **Created:** 2026-10-16
- **Last updated:** 2026-12-17 (schema 17 installed; named verification passes; integer_operand)
- **Document revision:** 1.1
- **Sec language version:** 0.1
- **Canonical repository path (proposed):** `rules/mlir/dialect-versions/sec_mlir_dialect_v17.md`
- **Package:** `SEC-MLIR-P21`
- **Reviewed repository:** `YoePro/sec`, `main`, October 16, 2026
- **Repository SHA:** Not independently verifiable through the accessible GitHub view; record exact SHA at implementation time.
- **Predecessor:** `SEC-MLIR-P20` (schema 16 specification)

## § 1. Version and prerequisites

Schema 17 follows schema 16 from P20; currently canonical `rules/mlir/sec_mlir_dialect.md` still advertises schema 11. Before changing the current canonical schema, merge/verify intervening packages and retain old numbered clauses and snapshots. Compiler-generated v17 module declares `sec.dialect_version = 17 : i32` only after P21 passes.

## § 2. Reused decimal types

Reuse existing `!sec.decimal` and `!sec.decimal128` type identities from earlier schema. Do not redeclare or represent them as `f64`, as IEEE 754 decimal128, or as `!llvm.struct` within the high-level dialect.

## § 3. Failure reason type (D2-gated)

Proposed `!sec.decimal_failure_reason` enum values: `none`, `overflow`, `division-by-zero`, `precision-loss`, `scale-overflow`, `precision-exhausted`. The single error mapping op may exist only after DecimalArithmeticError is approved. Failed flag and reason must agree.

*D2 decided 2026-10-28 (MD-067):* `DecimalArithmeticError` is rejected. `!sec.decimal_failure_reason` may remain a compiler-internal reason domain, but the operator reasons are `none`, `overflow`, `division-by-zero`, `scale-overflow` and `precision-exhausted`. `precision-loss` is not an operator reason: a rounded division quotient is a success with `failed = false` and reason `none`. `sec.decimal.error_from_reason` constructs `!sec.core_error<"core::ArithmeticError">` with the five canonical variants `Overflow`, `DivisionByZero`, `InvalidShift`, `ScaleOverflow` and `PrecisionExhausted`; it never constructs a second nominal decimal error type.

## § 4. Required operations

```text
sec.decimal.constant
sec.decimal.unary
sec.decimal.binary_checked
sec.decimal.cmp
sec.decimal.scale
sec.decimal.core
sec.decimal.round_to_checked
sec.decimal.rescale_checked
sec.decimal.convert_exact
sec.decimal.convert_checked
sec.decimal.error_from_reason
```

The final op is D2-gated; core method op availability is gated by D3 for decimal128. Both gates are decided (2026-10-28); the ops still require schema v17 installation.

## § 5. Decimal constant

`sec.decimal.constant` has no operands and returns one `!sec.decimal` or `!sec.decimal128`. Typed attributes carry exact base-10 coefficient in unbounded canonical signed-decimal textual form, semantic scale, original literal spelling and proof that the value is representable in chosen target. Verifier rejects overflow and invalid scale. No host-float conversion.

## § 6. Unary/binary checked

Unary kinds `plus`, `neg`; binary kinds `add`, `sub`, `mul`, `div`, `rem`. Checked binary result shape: `(decimal candidate, i1 failed, !sec.decimal_failure_reason reason)` **after D2**. Operator attrs include immutable Sema-resolved type, scale-policy identity D1, source operation/provenance, and resolved failure error ID. No implicit widening between decimal kinds. Under D1 (MD-066) the attrs also carry the preferred and selected signed `int32` result scale and whether a `div` result is exact or rounded (nearest-even); the verifier rejects a lost or changed selected scale and any failure flag on a rounded quotient.

## § 7. Comparison

`sec.decimal.cmp` has predicates `eq`, `ne`, `lt`, `le`, `gt`, `ge`; returns `i1`. Exact comparison ignores representational scale for numeric order; it must not lower to `arith.cmpf` or compare raw composite fields.

## § 8. Scale/core methods

`sec.decimal.scale` returns the type from canonical core declaration, which is `int32` for both `decimal` and `decimal128` since MD-066 (2026-10-28; formerly `uint8`). The `Scale` setter is a checked exact rescale reporting `PrecisionError` and leaves the receiver unchanged on failure. `sec.decimal.core` contains a closed compiler-known ID and exact result/error signature from the accepted registry. Method spelling alone is not its semantic identity.

## § 9. RoundTo/Rescale

Use separate total checked operations for the documented `decimal` signatures, output candidate/error `PrecisionError`; require accepted D1 details. No new public implicit rounding parameters. D1 is accepted: the target scale is `int32`, `Rescale` never rounds, `RoundTo(scale)` uses nearest-even and the approved `RoundTo(scale, mode)` overload carries one explicit `RoundingMode`. Explicit typed conversions reuse the existing `RoundingMode` enum and one-rounding contract.

## § 10. Numeric conversion

Conversion ops carry concrete source/target types, checked/exact classification, explicit optional mode, P20 NumericConversionError source identity, and result guard. Do not create `DecimalConversionError` as another unrelated family. Source `float` width is resolved by active CompilationPlan (MD-014), not the old P20 fixed-f64 assumption.

*Updated 2026-12-16 (P21-04):* the error identity is the canonical `!sec.core_error<"core::ConversionError">` family that schema 16 already uses (MD-012). `NumericConversionError` names no type, and its `NotFinite` is `ConversionError.NonFinite`.

## § 11. Parsing and verification

Required parse/print/verify round-trips, type/scale validity, no implicit signless erosion, reason/failed parity, fallible candidate guard, error nominal identity, source provenance, and exact numeric equivalence. Provide negative fixtures for missing mode, unsupported methods, unapproved D1/D2 IDs, and wrong 128-bit values.

## § 12. No physical layout in schema v17

Physical component layout remains owned by `rules/memory/layout.md`. These ops are high-level; no direct LLVM lowering, no silent helper ABI, no guessed struct offsets, and no backend-chosen rescaling.

## § 13. Implementation notes (2026-11-23)

1. **Implemented operators.** `sec.decimal.binary_checked` (`add`, `sub`,
   `mul`, `div`, `rem`), `sec.decimal.unary` (`neg`) and `sec.decimal.cmp`
   are implemented. Unary plus is the SSA identity.
2. **Plan attributes.** The checked forms carry the following attributes:
   - `coefficient_bits`, which is 64 or 128 and follows the type;
   - `failures`, which lists the MD-067 reasons;
   - `kind`;
   - `preferred_scale`, which is `max-operand-scale`,
     `sum-of-operand-scales` for `mul`, or `operand-scale` for `neg`;
   - `scale_policy = "nearest-exact"`;
   - `quotient = "nearest-even"`, only on `div`;
   - `remainder = "truncating"`, only on `rem`.
3. **Failure reasons.** The reason result reuses
   `!sec.arithmetic_failure_reason`, extended with `scale-overflow` and
   `precision-exhausted`, instead of a separate `!sec.decimal_failure_reason`.
   - `sec.arithmetic_error.from_reason` then constructs the one
     `core::ArithmeticError` (§ 3).
   - `precision-loss` is no decimal reason.
   - A rounded quotient succeeds.
4. **Failure CFG.** The checked forms share the integer failure CFG and
   `--sec-verify-checked-integer-guards`: an immediate `failed` branch, a
   dedicated failure block, and the panic category `division`, `remainder` or
   `overflow`.
5. **Schema admission.** Like the P20 operations (v16 § 18(1)), the ops are
   admitted early, without a schema-17 gate. Constant decimal constants still
   use `sec.const.decimal`.
6. **Native lowering.** *Superseded 2026-12-17:* the native track lowers
   every decimal operation in `SecToLLVM` (`Decimals.cpp`) to exact integer
   sequences on the coefficient/scale pair; no decimal operation is rejected
   with `[unsupported-lowering]` any longer.
7. **Operand scope.** Only primitive `!sec.decimal` and `!sec.decimal128`
   operands of one type are admitted. Named decimals without a fixed scale
   share the carrier type.
8. **Schema installation (2026-12-17, P21-25).**
   - The dialect accepts `sec.dialect_version = 17 : i32`, and the emitter
     produces it when schema 17 is requested explicitly. The default schema
     is unchanged until P21 is accepted (§ 1).
   - Schemas 11–16 keep admitting the decimal operations (note 5).
   - The § 4 names map to the implemented spellings as follows:

     | § 4 name | Implemented spelling |
     | --- | --- |
     | `constant` | `sec.const.decimal` |
     | `core` | `sec.decimal.abs`, `integral`, `normalize`, `widen` |
     | `round_to_checked` | `sec.decimal.round_to` |
     | `rescale_checked` | `sec.decimal.rescale` |
     | `convert_exact`, `convert_checked` | `sec.decimal.convert`, `sec.decimal.to_integer`, `sec.decimal.to_float` (exact or checked by their `failures` list) |
     | `error_from_reason` | `sec.arithmetic_error.from_reason` |

   - `sec.const.decimal` also checks that its coefficient fits the signed
     64-bit (`decimal`) or 128-bit (`decimal128`) coefficient.
9. **Named verification passes (2026-12-17, P21-26).**
   - `--sec-verify-decimal-values` (module): no decimal value passes through
     a binary float, and only `decimal.widen` or `decimal.convert` changes
     the decimal kind.
   - `--sec-verify-decimal-guards` (function):
     - a checked decimal candidate is used only on its success edge, and its
       reasons only on the failure edge;
     - a candidate forwarded through `cf.br` must travel with its failed
       flag.
   - `--sec-verify-decimal-conversions` (module):
     - narrowing, and integer sources wider than the coefficient, carry
       their `PrecisionLoss` check;
     - a checked conversion carries one reason per failure and is guarded by
       a branch on its failed flag;
     - its failure edge tests the reasons in priority order and constructs
       the matching `core::ConversionError` variant.
   - Op verifiers cover the remaining rules: scale validity, the result
     shape, reason/failed parity and the plan attributes. Tests:
     `mlir/test/Analysis/decimals.mlir` and `invalid-decimals.mlir`.
10. **Lowering-internal parts (2026-12-17, P21-28).**
    - `sec.decimal.parts` splits a decimal into its signless coefficient
      (`i64` or `i128`, by the type behind named or distinct identities) and
      its `i32` scale.
    - `sec.decimal.from_parts` builds a decimal of its result type from the
      same pair.
    - Only `--sec-lower-decimal-core` creates them, and
      `--sec-lower-decimals` materializes them. The emitter never writes
      them.
    - Their verifiers reject a non-decimal value and a coefficient of the
      wrong width.
11. **Binary-float conversions (2026-12-17, P21-29).**
    - `sec.decimal.to_float` converts a decimal to `f32`/`f64` (or a
      named float over them). It carries one resolved `mode` and a
      `failures` list:
      - empty: a constant proven in range, candidate only;
      - `["OutOfRange"]`: `ToFloat*([mode])` (core-library § 10.6), which
        never produces an infinity;
      - `["OutOfRange", "PrecisionLoss"]`: the exact `float(d)` conversion,
        whose mode must be `nearest-even`.
      Underflow follows the binary rules of the mode.
    - `sec.decimal.convert` also accepts a binary-float source. It is
      checked with `(failed, NonFinite, PrecisionLoss)`, or unchecked only
      for a `sec.const.float` source proven exact. The result is the exact
      decimal with the scale nearest 0, the same scale as constant folding.
    - `--sec-verify-decimal-values` exempts these explicit conversions.
      `--sec-verify-decimal-conversions` requires the checks for runtime
      operands. Tests: `mlir/test/Dialect/Sec/invalid-decimal-ops.mlir`,
      `mlir/test/Analysis/decimals.mlir` and `invalid-decimals.mlir`.
12. **Profile capability (2026-12-17, P21-30).**
    - `--sec-check-lowering-support` stops every decimal and unit operation
      unless the module records `sec.target_profile = "hosted"`. It reports
      `[unsupported-lowering] exact decimal and unit lowering on target
      profile '…' needs wide-integer division helpers`.
    - Test: `mlir/test/Conversion/SecToLLVM/decimal-profile-gate.mlir`.
13. **Lowering-support registration (2026-12-17, P21-31).**
    - `--sec-check-lowering-support` accepts every decimal and unit
      operation that the two decimal passes lower, as one set. The
      profile capability of item (12) applies to the whole set.
    - `sec.decimal.parts` and `sec.decimal.from_parts` are not accepted as
      lowering input. They exist only between the core and carrier passes,
      and input that already carries them fails with an explicit
      `[unsupported-lowering]` error.
14. **Integer operands that are not always exact (2026-12-17).**
    `operators.md` § 17(9a) widens a typed integer operand to the decimal at
    scale 0. An integer type whose every value fits the coefficient is still
    widened by an exact `sec.decimal.convert` first. For any other type
    (`uint64`, `int128` and `uint128` with `decimal`; `uint128` with
    `decimal128`) the integer stays a raw operand:
    - `sec.decimal.binary_checked` and `sec.decimal.cmp` take the optional
      `integer_operand = 0 | 1 : i32` (left or right);
    - the named operand must be a signed or unsigned builtin integer, and
      the other operand fixes the decimal type;
    - a checked form with `integer_operand` must list `precision-exhausted`
      and never carries `fixed_scale`.
    
    Tests: `mlir/test/Dialect/Sec/decimal-integer-operand.mlir`.
