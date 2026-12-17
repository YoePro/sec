# SEC-MLIR Package 21 — implementation TODO

Package: `SEC-MLIR-P21` — Exact Decimal Semantic Operations  
Primary rulebook: `rules/mlir/packages/sec-mlir-dialect_package21.md`  
Package contract: `rules/mlir/packages/sec-mlir-dialect_package21.yaml`

Normative inputs:

- `rules/mlir/normative-sync/sec_decimal_numeric_sync_package21.md`
- `rules/mlir/normative-sync/sec_p20_october_compatibility_package21.md`
- `rules/mlir/normative-sync/sec_p20_p21_conversion_compatibility_package22.md`
- `rules/mlir/semantic-ir/sec_semantic_ir_decimal_package21.md`
- `rules/mlir/dialect-versions/sec_mlir_dialect_v17.md`
- `rules/mlir/lowering-versions/sec_mlir_lowering_v17.md`

This is an implementation plan, not a completion report or a language
decision. It follows P20 and preserves the ownership of all incomplete P15–P20
work. D1–D3 are normative gates: their dependent implementation must remain
blocked until an approved rulebook decision exists.

## Inventory snapshot — 2026-10-18

Audited HEAD:

```text
831f6e1
```

The working tree has 137 changed entries. This inventory includes those changes
as well as HEAD; capture their exact intended snapshot and untracked inventory
before acceptance work starts.

| Area | Current implementation | P21 consequence |
|---|---|---|
| Active types | `decimal` and `decimal128` are active Sema and Semantic IR kinds; wide integer types remain active. | Preserve both decimal kinds end-to-end; do not demote `decimal128` to planned or emulate either through binary float. |
| Exact literals | Sema parses decimal values with `big.Int` coefficients and width checks; Semantic IR retains `DecimalConstant` coefficient, scale and lexeme. | Credit exact constant infrastructure, then make publication immutable and complete bounded exponent/scale diagnostics. |
| Scale surface | Decimal `Scale` is a read-only `uint8` compiler-known property, with a regression test; `decimal128` members remain withheld. | The old package-YAML `int` bug is already corrected. Since MD-066/MD-068 (2026-10-28) the canonical surface is `Scale: int32` with getter and `try set` on both `decimal` and `decimal128`; the `uint8` property is now a divergence to correct (P21-17, P21-19). |
| Existing semantics | Sema resolves decimal arithmetic, truncation remainder, comparisons, unit carriers, defaults and some exact constant evaluation. | These are frontend facts, not proof of approved checked arithmetic, D1 scale policy, D2 error CFG, schema 17, or native lowering. |
| Existing IR/emission | `TypeDecimal`, `TypeDecimal128` and `const.decimal` emit high-level types and constants. | Reuse them; add P21 operations only from immutable resolved plans. |
| Core string surface | `sec/core/decimal.sec` declares fallible `ToString() Result[string, StringError]`, but its body is a stub. | Retain the correct signature; string materialization remains outside P21. |
| Track and schema | The one native track is authoritative; the current canonical schema is still below P21's target schema 17. | P21 cannot claim v17 emission until P20 schema-16 and intermediate package work is reconciled. |

Primary implementation anchors:

```text
internal/sema/constants.go
internal/sema/analyzer_inference.go
internal/sema/compiler_known_members.go
internal/sema/constant/numeric.go
internal/sema/rounded_conversion.go
internal/ir/semantic/model.go
internal/ir/semantic/builder.go
internal/ir/semantic/verifier.go
internal/lowering/secmlir/emitter.go
sec/core/decimal.sec
sec/core/rounding.sec
```

## Authority, corrections and decision gates

1. **Exact public conversion error:** the P20/P21 compatibility note maps old
   `NumericConversionError` references to the existing public
   `ConversionError`: `OutOfRange`, `PrecisionLoss` and `NonFinite` as
   applicable. Do not declare a duplicate numeric-conversion error type.
2. **Target-sized float:** MD-014 makes plain `float` binary32 on 32-bit plans
   and binary64 on 64-bit plans. Decimal/float conversions must consume the
   selected plan rather than assuming f64.
3. **Rounding:** reuse the six existing `RoundingMode` cases. A legal explicit
   mode is applied once to the exact mathematical value after unit conversion;
   no implicit rounding or binary-float intermediate is permitted. The one
   exception is decimal division (MD-066 § 5), which rounds an inexact
   quotient once with nearest-even.
4. **D1 (MD-066) — scale/canonicalization:** decided 2026-10-28
   (`rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md`).
   The public scale is `int32` with a fallible exact setter; operations
   select the exact scale closest to their preferred scale; division alone
   rounds (nearest-even, finest admissible scale); a provably zero decimal
   divisor is a compile-time error. Owners: `types.md` "Decimal scale",
   `operators.md` "Decimal arithmetic", `core-library.md` §§ 10.1, 10.5.
5. **D2 (MD-067) — arithmetic error:** decided 2026-10-28. No
   `DecimalArithmeticError`; `core::ArithmeticError` gains `ScaleOverflow`
   and `PrecisionExhausted`, chosen by the most-specific-applicable-error
   rule (`errorhandling.md` § 3.4, `core-library.md` § 20.1).
6. **D3 (MD-068) — decimal128 core members:** decided 2026-10-28.
   `decimal128` mirrors the complete `decimal` member family
   (`core-library.md` § 10.4). `Parse()` and `ToUInt*` stay deferred.
7. **One compilation track:** P21 widens only Sec MLIR → standard MLIR → LLVM.
   The historical legacy-path requirement is not permission to restore a
   parallel backend.

## Completion boundary

P21 completes exact `decimal` and `decimal128` only after approved D1–D3
semantics are represented through immutable Sema plans, Semantic IR, verified
schema-17 Sec MLIR and proof-preserving checked lowering. Arithmetic and
comparison use exact integer/rational semantics; physical materialization is
separate and never selects binary float, host `int64`, hidden allocation, a
mandatory runtime or ABI layout by accident.

P21 excludes string formatting/materialization, decimal parsing from runtime
text, advanced math, unapproved decimal128 API, physical ABI/layout decisions,
new allocation policy, and any decimal behavior whose normative gate remains
open.

## A. Establish an executable and synchronized baseline

- [x] P21-01 — Record the exact working snapshot, untracked inventory,
  predecessor matrix (P15–P20), Go/MLIR/Clang versions and `SEC_MLIR_BIN`.
  Done 2026-12-16 (Claude): `rules/mlir/packages/sec-mlir-dialect_package21-implementation-report.md` §§ 1–2.
  - Snapshot: `84a2ec9f` plus 70 working-tree entries, 34 of them untracked.
  - Tools: LLVM/MLIR 24.0.0git `252f31a6893b`, Go 1.26.8, clang 21.1.8
    (link step only), `SEC_MLIR_BIN=build/sec-mlir/bin`.
  - Predecessors: P15–P19 are closed, and P20 has only P20-35 open.
    Schemas 11–16 are executable.
- [x] P21-02 — Run relevant predecessor Go, vet, MLIR-verifier and native-track
  controls; distinguish pre-existing failures from P21 work.
  Done 2026-12-16 (Claude): report § 3. All runs pass:
  - Sema, Semantic IR, lowering, traceability and layout suites in full;
  - `go vet`;
  - lit, 335 tests;
  - the decimal/rounding/unit/conversion subsets of `cmd/compiler` and the
    decimal subset of `cmd/lsp`.

  No decimal failure predates P21 work. The full-repository failures belong
  to P20-35 and are outside these subsets.
- [x] P21-03 — Reconcile all P21 inputs with current canonical types,
  operators, layout, core-library, errors, runtime checks, units, Semantic IR,
  dialect and lowering rulebooks. Preserve version history rather than
  overwriting canonical rulebooks with package snapshots.
  Done 2026-12-16 (Claude): report § 4.1 maps each concern to its canonical
  owner:
  - types, operators, core-library §§ 10/20.1, errorhandling § 3.4,
    `sec/core/error.sec`, units/MD-047, layout, runtime checks and
    semantic_ir §§ 58(6)–(7) contain MD-066/067/068;
  - dialect/lowering v17 stay proposed modules, outside the canonical books,
    until P21-25.

  No canonical book was overwritten.
- [x] P21-04 — Update P21 text and planning to the current `ConversionError`,
  MD-014 float width, MD-047 rounding contract and one-track architecture.
  Done 2026-12-16 (Claude), report §§ 4.2–4.3.
  - Dated "Updated 2026-12-16 (P21-04)" notes went into package21 §§ 3, 9,
    10, 23 and 40, Semantic IR decimal §§ 4 and 7, dialect v17 § 10 and sync
    § 4.
  - `package21.yaml` gives B1–B5 a status, and the regression is now
    "one-track (MD-101)".
  - New `TestCheckedDecimalPlatformFloatConversions` checks the Sema
    decimal/float plans on 32- and 64-bit plans: only `ConversionError`
    variants, and plain float at the plan's width. This closed the
    governance "stage 1 remainder".
  - The governance predecessor line is updated.
- [x] P21-05 — Confirm D1–D3 in `missing-decisions.yaml`; update their owner
  entries if evidence has changed, but do not implement gated semantics before
  a normative decision is applied. Done 2026-10-28: MD-066/MD-067/MD-068 are
  `decided-implementation-pending` and synchronized into their owning
  rulebooks; implementation follows the correction's § 13(3) step order.
- [x] P21-06 — Create or update the sole `lowering.sec-mlir-package21`
  integration in `governance/lowering.yaml` with exact gates, dependencies,
  evidence, partial state and deferrals; validate with `yamlstatus`.
  Done 2026-12-16 (Claude): the one existing entry is now `partial` (revised
  2026-12-16). Its summary records:
  - the implemented Sema, Semantic IR and Sec MLIR state;
  - the decided D1–D3 gates;
  - the dependencies: schema 17 after P20-35 acceptance (P21-25), P24
    carriers for physical layout, P25 for ABI passing;
  - the package deferrals: ToString bodies/formatting (P23), runtime Parse
    and ToUInt* (MD-068), advanced math, allocation policy.

  It also gains `code` and `tests` anchors and the P20 predecessor state. The
  baseline evidence is the P21-01..04 verification entry. `yamlstatus check`
  passes, and `-paths` finds every P21 path (the one missing path belongs to
  the pre-existing P17 entry).

## B. Credit the implemented decimal foundation

- [x] P21-07 — Keep `decimal`, `decimal128`, `int128`, `int256`, `uint128`
  and `uint256` active in Sema and Semantic IR with distinct type identity and
  no binary-float fallback.

- [x] P21-08 — Parse and retain exact decimal literal coefficients, scale and
  lexeme using arbitrary-precision integers; validate decimal and decimal128
  coefficient widths without an `int64` gate.

  Current anchors: `internal/sema/constants.go`, `internal/sema/analyzer_test.go`,
  `internal/ir/semantic/model.go`, and `internal/ir/semantic/builder.go`.

- [x] P21-09 — Represent and verify high-level `const.decimal` values and emit
  `!sec.decimal` / `!sec.decimal128` constants without converting them to
  binary floating values.

  Current anchors: `internal/ir/semantic/verifier.go` and
  `internal/lowering/secmlir/emitter.go`. This is constant support only, not
  full decimal operation lowering.

- [x] P21-10 — Expose decimal `Scale` as the authoritative read-only `uint8`
  property; withhold decimal128 members until D3. The core `ToString` signature
  is fallible and correct, while its string-producing body remains outside P21.
  *Superseded 2026-10-28 (MD-066):* the property must become `int32` with a
  transactional `try set`; that change is tracked by P21-17.

  Current anchors: `internal/sema/compiler_known_members.go`,
  `internal/sema/decimal_scale_member_test.go`, and `sec/core/decimal.sec`.

- [x] P21-11 — Resolve existing frontend decimal arithmetic, exact constant
  evaluation, mathematical comparison, truncation remainder, unit carriers and
  nominal constraints without implicit decimal/float promotion.

  This credit does not approve a result-scale policy, operator failure contract
  or lowering surface.

  Correction 2026-10-18: the truncation remainder was in fact unresolved —
  `decimal % decimal` typed silently as invalid — and decimal mixed with a
  non-decimal numeric family returned invalid without a diagnostic. Both are
  fixed in `inferDecimalInfixExpression` (`TestFloatOperatorsAndLiteralShaping`).

## C. Complete safe infrastructure before gated arithmetic

- [x] P21-12 — Publish immutable `ResolvedDecimalLiteralPlan` and
  `DecimalRepresentationPlan`: cloned coefficient, source lexeme/radix/exponent,
  target decimal kind, bounded intermediate scale/exponent, source location and
  selected layout reference (§§7–8, 25–27).
  Done 2026-12-16 (Claude): `internal/sema/decimal_literal_plan.go`.
  - `Analyzer.ResolvedDecimalLiteralPlanOf(expr)` and
    `DecimalLiteralPlanFor(expr, target)` (for literals shaped by context,
    such as `price: 2` into a named fixed-scale decimal) publish:
    - lexeme, radix (2/8/10/16), spelled exponent and sign;
    - the exact value as `ExactCoefficient` × 10^-`SpellingScale`, bounded by
      the int32 exponent the lexer accepts;
    - the selected legal `Coefficient`/int32 `Scale` for the target width
      (MD-066 § 3(7));
    - the target, its `DecimalRepresentationPlan` and the source token.
  - `DecimalRepresentationPlanOf(typ)` gives the kind, a 64- or 128-bit
    coefficient, a 32-bit scale, the layout requirement identity and the
    plan-resolved carrier layout.
  - Every big integer is a fresh copy, and an unrepresentable literal
    publishes no plan.
  - The Semantic IR builder (`decimalFromLiteralPlan`) now builds every
    integer-form, decimal-form and signed decimal literal constant from the
    plan instead of reparsing the token with `parseDecimalFor`.
  - Tests: `TestDecimalLiteralPlans`,
    `TestDecimalLiteralPlanRejectsUnrepresentableTarget`; existing IR/emitter
    decimal suites and the compiler decimal subset pass.
- [x] P21-13 — Audit literal grammar and context shaping for unsuffixed,
  `m`-suffixed, exponent and base-prefixed forms; add bounded deterministic
  diagnostics for extreme input without `strings.Repeat`, host-width overflow
  or float parsing (§§7–8).

  Verified 2026-10-28: the unsuffixed host-float64 parse gate is removed.
  Exact large/tiny decimal literals reach Semantic IR; resolved binary literal
  ranges are checked in Sema after context shaping with mandatory S1175.
  The broader extreme-input/exponent audit remains part of P21-13.

  Done 2026-12-16: `constant.DecimalLiteral` parses the exponent as int64 and
  bounds it at ±2^40 (zero clamps to the int32 scale extreme, a nonzero value
  beyond it has no representation), so no spelling materializes a huge power
  of ten. `decimalValueRat` refuses scales beyond ±4096 instead of building
  10^2147483647 for binding constants. `NegateDecimal` negates at a legal scale
  without a rational. Sema checks every literal whose final type is decimal or
  decimal128, also without a declared target and through unary minus
  (`validateResolvedDecimalLiterals`, one diagnostic per literal, source
  order).
  - Tests: `TestDecimalLiteralBoundsExtremeExponents`,
    `TestNegateDecimalAtExtremeLegalScales`, `TestDecimalLiteralExtremeInputs`
    (15 cases, each bounded at 5 s; they run in milliseconds).
  - Historical finding resolved by P21-16 on 2026-12-16: explicit m-literal
    constant conversions now receive exact domain checks, including under try;
    unsuffixed numeric literal shaping keeps its separate rule. Extreme scales
    use bounded coefficient/scale reasoning instead of giant rationals.
- [x] P21-14 — Correct all remaining stale decimal assumptions in package YAML,
  comments and governance: old int64 literal limits, old `Scale: int`, old
  NumericConversionError, fixed-f64 plain float and the retired legacy track.

  Done 2026-12-16 (together with P21-04's notes):
  - `sec-mlir-dialect_package21.yaml`: the locked P20 `NumericConversionError`
    list is replaced by MD-012's `ConversionError` variants; the status reads
    partial; the snapshot and observed schema are dated; the MD-068 gate is
    marked decided; the proposed op names are mapped to the implemented
    spellings; B1–B5 carry statuses.
  - `sec-mlir-dialect_package21.md` § 27 dates the int32 scale domain and the
    bounded spelling scale.
  - Go comments: the stale lexer bound in the `ResolvedDecimalLiteralPlan`
    comment is fixed. No other decimal comment states an int64 literal limit,
    `Scale: int`, `NumericConversionError` or a fixed f64.
  - Governance: the P21 entry's old claims are already recorded as fixed or
    historical evidence.
  - Not decimal-specific, left unchanged: the test environment variable
    `SEC_LEGACY_MLIR_BIN` (the LLVM tool directory for native runs in three
    secmlir tests and the governance commands) keeps its name.
- [x] P21-15 — Publish a detached resolved decimal-conversion plan for the
  independently specified conversion directions. Include source/target,
  target-plan float format, exact mathematical proof/guard, optional resolved
  RoundingMode, canonical `ConversionError` mapping and unit/contract facts
  (§§9–10, 23–26).

  Completed 2026-12-16: ResolvedDecimalConversionPlanOf reads recorded,
  detached facts for both conversion syntax nodes. Records include exact or
  compact source constants, selected float/integer widths, coefficient/scale
  and layout-plan references, source tokens, ordered ConversionError guards,
  canonical rounding mode/affine coordinates, final rounded integer and fixed
  scale decimal constants, and detached named/unit/contract facts. Queries do
  not infer, reparse tokens, classify or publish. Reanalysis and failed
  re-inference invalidate old records. Existing missing exact-coordinate guards
  and runtime decimal contract predicate producers remain explicit Unavailable
  boundaries; this publication does not implement their later IR/lowering.
  Tests cover 78 primitive pairs across planless/32/64 and three analysis depths,
  compact extreme scales, wide integer results, unit-before-rounding, named
  constants/runtime guards, snapshot mutation and invalidation. Existing P21
  Remaining entries continue to own materialization and schema acceptance.
- [x] P21-16 — Implement conversion infrastructure determined by current
  rules: exact source-value preservation, no binary-float decimal evaluation,
  exact integer-domain checks and one rounding after unit transformation.

  Completed 2026-12-16: explicit m-literals retain exact ConversionError checks
  under ordinary and protected conversion while unsuffixed literal shaping stays
  separate. Every active integer carrier is covered on planless/32/64-bit
  analysis, including int256/uint256 results beyond host int64. Explicit rounded
  decimals use exact rational affine coordinates and one selected rounding;
  extreme tiny values use rational-boundary proofs and huge values use rigorous
  target-domain bounds without materializing giant powers of ten. Invalid source
  scales reach existing literal diagnostics without unbounded rational fallback.
  Immutable unit coordinates have separate compact facts; ordinary decimal
  folding cannot consume an unnormalized quantity coordinate. Assignments,
  mutable/volatile sources and unavailable constant proofs retain runtime guards.
  Rejected rounded conversions clear stale plans. D1/D2 are decided; independent
  operator/member and published conversion-plan work retain their existing owners.
  P21-15 ResolvedDecimalConversionPlan publication is not claimed here.
  Tests: TestDecimalConstantConversionInfrastructure,
  TestDecimalRoundedConstantInfrastructure, TestDecimalRoundingBoundaryOracle,
  TestDecimalConversionIntegerWidths, TestRoundedDecimalInvalidScaleDoesNotExpand;
  existing unit IR, rounding-mode, conversion and CLI/LSP regressions.
  No schema-17 or physical decimal arithmetic/lowering support is claimed.

## D. Normative-decision-gated semantic work

- [x] P21-17 — **D1 decided 2026-10-28 (MD-066); unblocked.** Implement the
  preferred-scale/nearest-exact-scale policy, the `int32` public scale with
  its transactional `try set`, zero behavior, literal scale, rounded division
  and provably-zero-divisor rejection for all plans (§§13, 16–17, 21–22).
  Partial 2026-10-28: Sema `Scale: int32` (decimal and decimal128 identities)
  with a checked `try set` reporting `PrecisionError`; Semantic IR
  `DecimalConstant.Scale` and the `sec.const.decimal` verifier accept negative
  scales (lit `md066-decimal-signed-scale.mlir`). Getter/setter lowering fails
  closed. Literal scale done 2026-10-28 (signed spelled scale, shared
  `constant.DecimalLiteral`/`FitDecimal`, width diagnostic). Operator scale
  plans, rounded division and the zero-divisor rule remain; the concrete list
  is in governance `lowering.sec-mlir-package21`.

  Done 2026-12-17 (Claude):
  - The operator scale policy, rounded division and zero-divisor rule were
    already in Sema and run natively. The last gap was the Scale setter.
  - Compound `try value.Scale op= n` now lowers: it reads `decimal.scale`
    once, applies the checked int32 operator, then `decimal.rescale`. Plain,
    unconstrained named and unit-bearing receivers are covered.
  - Native `decimal_scale_setter` gained the `+=`/`-=` cases.
  - New `TestDecimalFixturesLowerForThirtyTwoBitPlan`: every decimal fixture
    lowers to LLVM for linux-armv7, with the same `{i64,i32}` carrier.
  - Governance closes the MD-066 § 2(4) remaining item. Error widening of the
    propagated `PrecisionError` stays with errors.yaml.
- [x] P21-18 — **D2 decided 2026-10-28 (MD-067); unblocked.** Map decimal
  failures onto `core::ArithmeticError` (adding `ScaleOverflow` and
  `PrecisionExhausted`) by the most-specific-applicable-error rule, and into
  Result/try/panic behavior. No `DecimalArithmeticError`, no `PrecisionError`
  for operators, no inferred union (§§14, 18–19).

  Done 2026-12-17 (Claude): audit. The five-variant `ArithmeticError`,
  most-specific mapping, try propagation, panic endpoint and exhaustive
  matches were already implemented and tested. `decimal_try` now also proves
  natively, by mathematical cause rather than check order:
  - too many digits wins over an out-of-range scale (`PrecisionExhausted`);
  - a quotient below the finest quantum is a rounded zero (MD-066 § 5(5));
  - a remainder by zero is `DivisionByZero`;
  - a large exact product picks a legal coarser scale.
- [x] P21-19 — **D3 decided 2026-10-28 (MD-068); unblocked.** Add the
  decimal128 core declarations mirroring `decimal` (`core-library.md` § 10.4),
  compiler-known IDs, synthetic navigation, LSP presentation and tests
  (§§11, 15, 21).

  Completed 2026-12-16: audited the existing decimal128 core declarations and
  all 24 mirrored compiler-known members (six properties, 18 method names),
  including canonical IDs, error types, optional overloads and synthetic
  documentation. Added typed parameter/optional-overload facts to the shared
  Sema descriptor and LSP signature help for every decimal/decimal128 method.
  The editor shows each approved arity independently, including mode and scale
  parameters, chooses the overload being edited and keeps named fixed-scale
  operand/result identities. Properties stay properties. Completion, hover,
  synthetic navigation and all three real-core ToString overloads are covered.
  This closes the public declaration/registry/tooling task; the existing member
  evaluation, formatting and physical lowering tasks remain open.
- [x] P21-20 — After D1/D2, publish immutable `ResolvedDecimalOperatorPlan`
  and `ResolvedDecimalMemberPlan` carrying exact operands/type, approved scale
  policy, error identity, source order, copy/effect facts and guard status.

  Completed 2026-12-17 (Codex): both read-only queries return detached records
  produced while resolved expression/assignment and lexical constant facts are
  available. Operators include unary identity/negation, arithmetic, comparison
  and compound updates; members include all approved properties/methods,
  selected ordinary declarations, named-grid checks and transactional Scale
  writes with their canonical int32 compound-update operator. Records retain
  exact compact operands/results, approved D1 policy identity, source order,
  representation/layout reference, error channels and copy/failure/effect facts.
  Constant evidence does not erase the existing runtime/try contract. Explicit
  runtime RoundingMode arguments remain explicit runtime operands; queries do
  not infer or inspect popped scopes. Reanalysis and invalid expression/write
  paths invalidate old records. Big integers, nested types/contracts and grid
  checks are cloned. Existing IR consumers keep their P21-23 owner; no physical
  execution is claimed merely from these queries.
- [x] P21-21 — After D1/D2, implement unary and binary checked decimal
  operations with arbitrary-precision add/sub/mul/div/rem algorithms, exact
  rational division termination checks, truncation remainder, no implicit
  rounding outside division, and MD-066 § 5 nearest-even rounding of an
  inexact quotient (§§16–19).
  Done 2026-12-17 (Claude): the constant engine and the native lowering
  match an independent exact rational oracle (internal/testsupport
  decimal_oracle.go) on 12000 and 320 generated cases for decimal and
  decimal128; a negative decimal128 m-literal argument now lowers at its
  contextual type.
- [x] P21-22 — Implement exact numeric comparison independent of stored scale;
  lower only the already accepted decimal core methods. `Abs`, `Clamp`,
  `RoundTo` and `Rescale` preserve their individually declared error contracts
  and remain D1-gated where required (§§20–22).
  Done 2026-12-17 (Claude): decimal.compare is mathematical; plain receivers
  lower IsZero/IsPositive/IsNegative/IsInteger/Sign, Min/Max/Clamp,
  Floor/Ceiling/Truncate/Round, Normalize, Abs, RoundTo and Rescale with their
  declared OverflowError/RangeError/PrecisionError cases (new sec.decimal.abs,
  round_to, integral, normalize). Fixed-scale/named receivers, a runtime
  RoundingMode argument and ToInt*/ToFloat* (P21-29) stay unsupported
  boundaries, tracked in governance lowering.sec-mlir-package21.

## E. Semantic IR, schema 17 and verified emission

- [x] P21-23 — Add Semantic IR decimal literal/operator/member/conversion
  plans and the P21 operation family from the approved facts only. Big integers
  are cloned on publication; builder code must never reparse AST text (§§25–28).
  Partial 2026-11-23 (Claude): operators done — `decimal.binary-checked`,
  `decimal.neg-checked`, `decimal.compare` from Sema's ResolvedDecimalOperation
  (`internal/ir/semantic/decimal_ops.go`); folded constants become
  `const.decimal`. Scale (P21-17) and the plain-receiver core members
  (P21-22, 2026-12-17) lower too.
  Done 2026-12-17 (Claude): every member reads its receiver's plain carrier;
  fixed-scale T members follow their MD-049 § 12(7) FixedScaleMemberPlan
  (selections keep a T operand, integral roundings are placed on T's grid
  with a PrecisionExhausted panic endpoint, unproven results check T's
  contracts); a runtime RoundingMode argument dispatches over the enum
  cases. ResolvedDecimalConversionPlan lowers integer/decimal to decimal as
  `decimal.convert` (exact or PrecisionLoss), decimal to integer and ToInt*
  as `decimal.to-integer` (exact truncation with OutOfRange then
  PrecisionLoss, or the selected mode) and decimal to bool as a comparison
  with zero. Binary-float sides (decimal↔float, ToFloat*) stay named
  boundaries for P21-29.
- [x] P21-24 — Represent checked candidates, failure flag and reason such that
  candidates are success-only; preserve evaluation order and existing Result,
  try, ownership and cleanup semantics (§§18–19, 28).
  Done 2026-11-23 (Claude): decimal checked operators use the checked-integer
  (candidate, failed, reason) CFG — panic endpoint, try propagation and local
  handlers — with the IR and MLIR guard verifiers; reasons map to
  `core::ArithmeticError` (scale-overflow, precision-exhausted added).
  Rechecked 2026-12-17 (P21-23): the new conversion, member and grid
  placement paths consume candidates only on their success edges.
- [x] P21-25 — Install schema-17 only after schema-16 and predecessor work is
  reconciled. Reuse existing decimal type identities and add only missing P21
  operations, attributes, parsing, printing and registration (§29).
  Done 2026-12-17 (Claude): schema-16 reconciliation (P20-36) is closed, so
  the dialect accepts `sec.dialect_version = 17` and the emitter produces it
  when schema 17 is requested explicitly. The default emission schema is
  unchanged until P21 is accepted (dialect v17 § 1); P20-35 (full repository
  suite) stays open in P20. No type was redeclared, and the § 4 names map to
  the implemented spellings (dialect v17 § 13(8)). `sec.const.decimal` now
  checks the coefficient width.
- [x] P21-26 — Add decimal value, guard and conversion verifiers. Reject bad
  coefficient/scale, stale/unapproved D1/D2 IDs, wrong error identity, float
  intermediates, loss of source provenance, unsafe candidate consumption and
  unproved physical narrowing (§§27–29, 33).
  Partial 2026-11-23 (Claude): operator verifiers in Semantic IR and
  SecOps.cpp (types, width, preferred scale, rounding/remainder policy,
  admissible reasons, no float operands) and the shared guard verifier.
  Done 2026-12-17 (Claude): `--sec-verify-decimal-values`,
  `--sec-verify-decimal-guards` and `--sec-verify-decimal-conversions`
  (VerifyDecimals.cpp) cover float intermediates, kind changes, candidate and
  reason confinement through `cf.br` joins, unproved narrowing, reason flags,
  priority order and the ConversionError identity. Lit
  `Analysis/decimals.mlir` plus 10 cases in `invalid-decimals.mlir`. Every
  native decimal fixture and TestSchema17DecimalVerifiers pass all three
  passes.
- [x] P21-27 — Extend the Go emitter from verified Semantic IR facts only;
  preserve exact coefficient, semantic scale, source kind and plan metadata.
  Partial 2026-11-23 (Claude): operators emit `sec.decimal.binary_checked`,
  `sec.decimal.unary` and `sec.decimal.cmp` with the plan attributes
  (dialect v17 § 13); ODS ops/verifiers and lit positive/negative tests
  exist. Member ops `sec.decimal.scale/rescale/abs/round_to/integral/
  normalize` emit since P21-17/22. Remaining: conversion ops.
  Done 2026-12-17 (Claude):
  - `decimal.convert` and `to_integer` emit since P21-23, so all 13 decimal
    Semantic IR operations now emit.
  - `EmitWithOptions` verifies the module before writing anything.
  - `TestDecimalSemanticOperationsEmitPlans` checks the constant's
    coefficient, scale and lexeme, the source and target kinds in the types,
    and each operation's plan attributes. Its schema-17 module passes the
    four verifiers and the native pipeline.
  - `decimal.abs` needs core's OverflowError, so it is covered natively by
    `decimal_core_members.sec`.
  - Binary-float conversions are P21-29.

## F. Lowering boundary

- [x] P21-28 — Add `--sec-lower-decimal-core` as a proof-preserving,
  high-level lowering pass. It may use checked exact integer/scaling sequences
  or a versioned compiler helper but must not choose policy, allocate secretly,
  use signed-overflow UB or use binary float (§§30–32).
  Done 2026-12-17 (Claude): the arithmetic half of `sec-lower-decimals` is
  split into `--sec-lower-decimal-core` (Decimals.cpp `LowerDecimalCorePass`).
  - Twelve decimal ops become exact signless integer sequences over the new
    `sec.decimal.parts` / `sec.decimal.from_parts`, and every value keeps
    its decimal type, including named identities.
  - The guarded failure CFG is unchanged and re-verifies.
  - `sec-lower-decimals` then materializes the carriers.
  - The pipeline runs the core pass after scalar layout.
  - Tests: lit two-step and CORE runs in `decimals.mlir`, two-step runs in
    `decimal-core-members.mlir` and `decimal-to-integer.mlir`, four new
    invalid cases. All 14 decimal/unit/named-default native fixtures pass.
  - Capability diagnostics stay P21-30.
- [x] P21-29 — Lower comparison mathematically rather than by raw component
  layout; lower conversions from exact integer/binary-rational values using the
  selected target float format and the single resolved rounding mode (§§20, 23,
  30–31).
  Done 2026-12-17 (Claude): `sec.decimal.to_float`, plus `sec.decimal.convert`
  from a float source. Both lower by exact wide-integer rational rounding
  (all six modes, subnormals and overflow) and need no float arithmetic.
  Covered by a native fixture and a native oracle test (lowering v17 § 13(4)).
- [x] P21-30 — Add target/profile capability diagnostics when bounded exact
  arithmetic or its verified helper is unavailable. Do not claim full LLVM,
  ABI or physical-layout completion in P21 (§§30–33).
  Done 2026-12-17 (Claude): `sec-check-lowering-support` rejects decimal and
  unit operations unless the profile is hosted. The reason is possible
  compiler-builtins division helpers (lowering v17 § 13(5)). P21 claims no
  full LLVM, ABI or physical-layout completion.
- [x] P21-31 — Register supported P21 constructs with
  `sec-check-lowering-support`; incomplete and D1/D2/D3-blocked operations
  must fail as explicit normative-decision or unsupported-lowering boundaries.
  Done 2026-12-17 (Claude):
  - One registered set covers every lowered decimal and unit op, behind the
    P21-30 hosted-profile capability check.
  - The lowering-internal `parts`/`from_parts` fail as input with an explicit
    `[unsupported-lowering]` error.
  - BUG-000082 (decimal aggregate carriers) is fixed, so the last incomplete
    lowering form needs no boundary.
  - D1/D2/D3 are approved, so no decimal construct needs a normative-decision
    boundary.

## G. Required test matrix

- [x] P21-32 — Test all literal forms, coefficient boundaries for i64/i128,
  extreme exponent/scale diagnostics, direct decimal128 shaping and no
  binary-float intermediate (§§7–8, 35).
  Done 2026-12-17 (Claude):
  - `cmd/compiler/decimal_literal_matrix_test.go` checks the negative
    diagnostics and the lexeme → constant → Sec MLIR round-trip with no
    float.
  - The native fixture `decimal_literals.sec` runs on the host and for armv7.
  - The Semantic IR builder now builds the i128 minimum literal correctly.
- [x] P21-33 — After D1/D2, test add/sub/mul/div/rem, terminating and
  nonterminating quotients, zero divisor, negative remainder, numeric equality
  across scales and named/unit-bearing cases (§§16–20, 36).
  Done 2026-12-17 (Claude):
  - `decimal_operator_matrix.sec` checks every case as a constant and at
    runtime, by value and actual scale, on both widths.
  - `decimal_unit_arithmetic.sec` covers the unit-bearing cases.
  - Fixed on the way: decimal unary `+`, same-unit quotients and unit
    operands over the same decimal carrier.
  - The open question of a typed `int` combined with `decimal` goes to the
    owner.
- [x] P21-34 — Test decimal core members, `Scale: int32` with `try set`, error contracts,
  all rounding modes and any approved decimal128 parity surface (§§21–22, 37).
  Done 2026-12-17 (Claude):
  - `decimal_core_matrix.sec` covers all six modes with ties in both signs,
    the integral members, and decimal128 parity including Abs at -2^127.
  - `TestDecimalCoreMembersMaterializeNoString` checks that the members never
    materialize a string.
- [x] P21-35 — Test conversions through all active integer widths, 32/64-bit
  plain float, fixed float widths, nonfinite values, exactness, rounding,
  ConversionError mapping, unit transforms and named contracts (§§9–10, 23,
  38).
- [x] P21-36 — Add Semantic IR/MLIR negative tests for invalid scale,
  coefficient, policy/reason, candidate use, missing guard/provenance and
  physical narrowing; add differential tests against an arbitrary-precision
  evaluator (§§27–33, 39).
- [x] P21-37 — Run focused Go tests, `go vet`, dialect/lowering verification,
  MLIR lit tests, 32/64 target-plan checks and the full suite. Record exact
  commands and results in governance (§§35–40).

## H. Acceptance, governance and handoff

- [x] P21-38 — Reconcile acceptance gate A with current implementation and
  corrections; never treat a package file, parser support or constant support
  as full decimal lowering (§41).
- [x] P21-39 — Do not begin acceptance gate B until D1, D2 and D3 are each
  normatively approved and synchronized into their owning rulebooks (§42).
  Approval and synchronization were completed 2026-10-28; gate B now waits on
  implementation evidence only.
- [x] P21-40 — Update governance, language-rulebook status, missing decisions,
  package status and P20 compatibility evidence with exact implemented,
  blocked, deferred and unsupported states.
- [x] P21-41 — Produce the required implementation report: snapshot,
  corrections, decision status, plans, exact representation, verifier/lowering
  evidence, test results, deviations and the bounded next-package handoff
  (§43–44).

## Recommended execution order

1. A: capture the baseline and resolve P20/P21 compatibility drift.
2. B/C: complete exact literal and conversion infrastructure that requires no
   unapproved scale/error/API policy.
3. Stop at D1–D3 where required; obtain normative corrections before operator,
   error-CFG or decimal128-member implementation.
4. E/F: after decisions and P20 schema prerequisites, install schema 17 and
   widen the single native track.
5. G/H: verify every stage with focused and end-to-end evidence before moving
   an item to complete.
