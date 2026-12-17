# Sec MLIR Lowering — v17 Decimal Amendment

- **Status:** Implemented on the native track (2026-12-17, P21-28; see § 13); the D1–D3 gates were decided 2026-10-28 (MD-066/MD-067/MD-068)
- **Created:** 2026-10-16
- **Last updated:** 2026-12-17 (--sec-lower-decimal-core split from the carrier pass; integer operands that are not always exact)
- **Document revision:** 1.1
- **Sec language version:** 0.1
- **Canonical repository path (proposed):** `rules/mlir/lowering-versions/sec_mlir_lowering_v17.md`
- **Package:** `SEC-MLIR-P21`
- **Reviewed repository:** `YoePro/sec`, `main`, October 16, 2026
- **Repository SHA:** Not independently verifiable through the accessible GitHub view; record exact SHA at implementation time.
- **Predecessor:** `SEC-MLIR-P20` (schema 16 specification)

## § 1. Version and sequencing

Lowering v17 requires verified schema v17 and all P20 numeric-conversion prerequisites. It does not replace the current v11 canonical implementation until the intervening packages are installed. Keep earlier pass behavior and regression fixtures intact.

## § 2. Literal materialization

Exact literal parsing and coefficient/scale checks happen before lowering. Materialize high-level decimal constants through canonical signed arbitrary-precision attributes. When plan-resolved physical representation is required, check before narrowing to signed i64/i128 and signed i32. No `f32`, `f64`, decimal context with implicit rounding, or host-long conversion.

## § 3. Precision-safe arithmetic

Use exact big-integer/rational reference semantics to define lowering. Checked target integer operations or compiler-versioned helpers may implement the behavior provided they preserve exact scale policy D1 and error classification D2, do not require a heap, and do not rely on signed integer UB. Operations that require an unresolved D1/D2 result must remain high-level or be rejected as normative-decision-blocked, not guessed.

## § 4. Division and remainder

For division, reduce exact rational and check terminating decimal representability using factors 2 and 5; never round implicitly. *Superseded in part 2026-10-28 (MD-066 § 5):* when the exact quotient has no representation, lowering implements the rounding Sema planned: one nearest-even rounding from the exact quotient at the finest admissible signed `int32` scale that keeps the whole-number part, falling back to the next coarser scale on a rounding carry. Lowering does not choose the scale independently, never double-rounds, saturates or wraps, and a rounded quotient takes the success branch. For remainder calculate truncation quotient and exact remainder; handle negative signs per `operators.md`, divisor zero via the accepted error contract. No binary `arith.divf`, `arith.remf` or nearest-remainder helper.

## § 5. Comparison

Normalize mathematical scale only inside an arbitrary-precision comparison plan, preserving source value scale. Check exact comparison regardless of trailing zeroes. Do not compare physical components lexicographically or rely on target float conversion.

## § 6. Conversions and rounding

Integer-to-decimal is exact subject to coefficient/scale representation. Decimal-to-integer requires integral/in-range unless explicit `RoundingMode` authorizes a single rounding step. Float-to-decimal converts the *exact* binary rational significand/exponent and then checks decimal representation; decimal-to-float checks exactness unless a mode is provided. `NotFinite` for NaN/infinity into decimal. Preserve one-rounding-after-unit-transform policy.

## § 7. Method lowering

Use resolved compiler-known IDs, not source method spellings. Documented decimal `.scale`, `Abs`, `Min/Max/Clamp`, classification and rounding remain high-level until representation/error policy verified. Do not implement ToString/formatting in this numerical lowering package.

## § 8. Failure branches

Run verified checked decimal guard before downstream lowering. Branch `failed=true` to error/panic, `false` to success. Result candidate never used on failure. Map specific error only by approved D2 type, reuse P10/P11 handlers; don't widen errors or change panic effects in a backend. D2 (MD-067) maps decimal reasons to `core::ArithmeticError` (`DivisionByZero`, `ScaleOverflow`, `PrecisionExhausted`, `Overflow`). A runtime zero divisor without `try` reaches the panic endpoint with reason `DivisionByZero`; a provably zero divisor never reaches lowering because Sema rejects it.

## § 9. Pass registration

```text
--sec-verify-decimal-values
--sec-verify-decimal-guards
--sec-verify-decimal-conversions
--sec-lower-decimal-core
```

Recommended order: verify source Semantic IR → canonical schema v17 verify → decimal values/conversions/guard verify → lower with proof-preserving helpers → re-verify. Do not erase evidence needed by downstream physical layout/ABI checks.

## § 10. Target capability and resource model

CompilationPlan resolves i64/i128 and i32 layout, alignment, ABI, and helper availability. A strict/bare-metal target must either support a bounded exact implementation or reject the operation with an explicit capability diagnostic. Pure decimal scalar arithmetic must not introduce hidden dynamic allocation or universal runtime dependencies.

## § 11. Verification and differential tests

Use a host-independent arbitrary-precision reference evaluator; test 64/128 boundaries, negative, zero and `int32`-boundary scales under the approved D1, exact fractions, rounded nonterminating division, large exponents, negative remainder, 32/64-bit target width interaction, round modes, and active 128/256-bit integer conversions. Compare constant folding vs helper runtime behavior and MLIR parse/print. Capture actual commands and outputs.

## § 12. No unsupported shortcuts

Forbidden: silently converting decimal operations to binary float; choosing a scale in lowering; lossy coeff truncation; treating decimal128 as not active; narrowing the `int32` scale to any other type; emitting any DecimalArithmeticError (rejected by MD-067); declaring `decimal128` methods beyond the MD-068 mirror of `decimal`; rounding any decimal operation other than division; automatically appending a hidden allocation context; calling `malloc` without an approved ABI.

## § 13. Implementation notes (2026-12-17, P21-28)

1. **Core pass.** `--sec-lower-decimal-core` lowers the following ops before
   physical layout: `sec.decimal.binary_checked`, `unary`, `cmp`, `scale`,
   `rescale`, `round_to`, `abs`, `integral`, `normalize`, `widen`, `convert`
   and `to_integer`.
   - It produces signless `arith` sequences over `sec.decimal.parts` and
     `sec.decimal.from_parts` (dialect v17 § 13(10)).
   - Every value keeps its decimal type, including named identities.
   - The working domain is 256 bits for `decimal` and 512 bits for
     `decimal128`.
   - The scale and the failure reasons are exactly Sema's plan (§§ 3-4).
   - The pass uses no binary float, no helper call, no allocation and no
     `nsw`/`nuw` flag (§§ 3, 10, 12).
   - The `(candidate, failed, reason)` values keep their guarded failure CFG
     (§ 8). `--sec-verify-checked-integer-guards` and
     `--sec-verify-decimal-values` accept the lowered module (§ 9 re-verify).
2. **Carrier pass.** `--sec-lower-decimals` then materializes the
   `{i64, i32}` / `{i128, i32}` carriers (`layout.md` § 19).
   - It lowers constants, storage, transport, `parts` and `from_parts`, and
     selects of whole decimals.
   - It still lowers an operation that the core pass has not lowered,
     onto the carrier with the same sequence. The two-step and one-step lit
     runs are checked against the same CHECK lines.
3. **Pipeline.** `--sec-lower-to-llvm` runs the core pass after scalar layout
   (`--sec-resolve-scalar-layout`), and immediately before the carrier pass.
   - The core pass expects resolved integer types. An unresolved
     `to_integer` candidate fails the conversion closed instead of guessing a
     width.
4. **Binary-float conversions (P21-29).** Both passes also lower
   `sec.decimal.to_float` and `sec.decimal.convert` from `f32`/`f64` (§ 6).
   - Decimal to float: the exact rational `c·10^-s` is scaled to the
     target format's precision in a wide integer (for example `i1408` for
     `decimal128` → `f64`, `i320` for `decimal` → `f32`). The pass then
     rounds once by the resolved mode, including subnormals, and assembles
     the IEEE bits. No float arithmetic and no helper call are involved.
     Overflow sets `OutOfRange`, and an inexact result sets `PrecisionLoss`.
   - Float to decimal: the bit pattern is unpacked into its exact binary
     rational `m·2^e`. NaN and infinity report `NonFinite`. The value is
     represented exactly with the scale nearest 0, or reports
     `PrecisionLoss`.
   - Tests:
     - `mlir/test/Conversion/SecToLLVM/decimal-core-members.mlir`;
     - the native fixture `testdata/build/native/decimal_float_conversions.sec`;
     - the differential oracle test
       `cmd/compiler/decimal_float_differential_test.go`, which checks 140
       decimal→float cases over both formats and every mode, and 80
       float→decimal cases.
5. **Profile capability (P21-30).** The lowering uses no helper call itself.
   LLVM, however, may lower its wide-integer and (on 32-bit targets) `i64`
   division to compiler-builtins helpers. Seen with clang -O2:
   `__divti3`/`__udivti3`/`__modti3`/`__umodti3` on amd64 and arm64, and
   `__aeabi_ldivmod`/`__aeabi_uldivmod` on armv6/armv7.
   - Only the hosted profile's toolchain runtime provides these helpers.
   - `--sec-check-lowering-support` therefore rejects every decimal and unit
     operation unless the module records `sec.target_profile = "hosted"`
     (dialect v17 § 13(12)). Freestanding, rtos and unrecorded profiles stop
     with an explicit `[unsupported-lowering]` capability error.
   - The registry's freestanding and rtos targets are still Planned
     (`CanEmitLLVM: false`) and stop earlier at `UnsupportedStageError`.
   - Lifting the gate needs a verified helper for each profile.
   - P21 claims no full LLVM, ABI or physical-layout completion.
6. **Aggregate carriers (BUG-000082).** The carrier pass also converts
   storage whose element is a struct or array that carries a decimal.
   - Its `declare`/`init`/`store`/`load` are legal only once the type
     converter accepts them. The generic transport then rewrites the stored
     element to the `{i64,i32}`/`{i128,i32}` field type.
   - Before the fix, a mutable local of such an aggregate left a live
     unrealized cast at its return.
   - Tests: `mlir/test/Conversion/SecToLLVM/decimal-aggregate-storage.mlir`
     and the native fixture `decimal_aggregates.sec`.
7. **Integer operands that are not always exact (2026-12-17).** The
   lowering of an `integer_operand` (dialect v17 § 13(14)) works as follows.
   - **Widening.** The integer is widened inside the operation to the exact
     decimal nearest scale 0 (`decimal.convert`'s rule). If its minimal
     coefficient does not fit, the operation fails with
     `precision-exhausted` (`operators.md` § 27.4(2)). This is checked before
     the operation, so it also comes before a zero divisor.
   - **Preferred scale.** For the preferred-scale rule the integer counts
     with its nominal scale 0, even when its representation needs a
     negative scale. Example: `n - 1e2m` with
     `n = 9223372036854775810` gives scale 0.
   - **Comparison.** `sec.decimal.cmp` compares the exact values in a
     width that holds both magnitudes.
   
   Tests: `mlir/test/Conversion/SecToLLVM/decimal-integer-operand.mlir` and
   the native fixture `decimal_integer_widening.sec`. The fixture covers
   `uint64` 2^63, `uint64.Max`, 10^19, `int128.Min`, 10^38, 2^127 and
   `uint128.Max`.
