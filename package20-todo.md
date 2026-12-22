# SEC-MLIR Package 20 — implementation TODO

Package: `SEC-MLIR-P20` — Floating-Point Semantic Operations and Arith Lowering  
Primary rulebook: `rules/mlir/packages/sec-mlir-dialect_package20.md`  
Package contract: `rules/mlir/packages/sec-mlir-dialect_package20.yaml`

Normative inputs:

- `rules/mlir/normative-sync/sec_float_numeric_sync_v1.md`
- `rules/mlir/semantic-ir/sec_semantic_ir_float_v1.md`
- `rules/mlir/dialect-versions/sec_mlir_dialect_v16.md`
- `rules/mlir/lowering-versions/sec_mlir_lowering_v16.md`
- `rules/mlir/normative-sync/sec_p20_october_compatibility_package21.md`
- `rules/mlir/normative-sync/sec_p20_p21_conversion_compatibility_package22.md`

This is an implementation plan, not a completion report or a new language
decision. It continues P15–P19, whose incomplete items remain their owners.
The historical `e0af215` snapshot is context only; execution starts from the
current checkout and must record a reproducible snapshot before acceptance.

## Inventory snapshot — 2026-10-18

Audited HEAD:

```text
831f6e1
```

The working tree has 134 changed entries. This inventory includes the current
working tree, not only HEAD. Capture the intended predecessor changes and
untracked files before treating any completion claim as reproducible.

| Area | Current implementation | P20 consequence |
|---|---|---|
| Float type facts | Sema and Semantic IR resolve `float32`/`float64` and target-sized plain `float`; MD-014 makes plain `float` binary32 on 32-bit plans and binary64 on 64-bit plans. | Retain selected-plan provenance; do not restore P20's obsolete fixed-binary64 plain-float assumption. |
| Float frontend/IR subset | `internal/sema` resolves float arithmetic/comparisons and `internal/ir/semantic/float_ops.go` represents format-precise constants, negation, binary operations and comparisons. | Treat this as an early, partial P20 implementation; extend rather than duplicate it. |
| Literal payload | `FloatConstant` carries direct-width bits and the emitter writes `sec.const.float` with canonical bits and lexeme. | Complete all source-to-MLIR verification and constant-fold parity; never reparse the lexeme in lowering. |
| Current Sec dialect | ODS/C++ contain `sec.const.float`, `sec.float.neg`, `.binary` and `.cmp`; the unified native track has a `sec-lower-floats` conversion path. | This is not schema-16 acceptance: the full P20 operation set, v16 gate and dedicated verifiers remain absent. |
| Conversions | `ConversionError` is the canonical public failure family, and exact integer conversion proofs already use `numeric.convert-exact`. | Reconcile every P20 reference to the obsolete public `NumericConversionError`; no second source-visible error enum may be created. |
| Core surface | Existing float methods/properties are not yet represented as the complete P20 intrinsic surface or lowered as P20 operations. | Implement only the rulebook-defined subset; keep `SquareRoot`, decimal, formatting and parsing deferred. |
| Compilation track | Sec has one native track via Sec MLIR and standard MLIR to LLVM. | P20 must widen that track; it must not reintroduce the retired legacy backends mentioned by the August package. |

Primary implementation anchors:

```text
internal/sema/analyzer_inference.go
internal/sema/semantic_facts.go
internal/sema/checked_conversions.go
internal/sema/constant/float.go
internal/ir/semantic/float_ops.go
internal/ir/semantic/builder.go
internal/ir/semantic/verifier.go
internal/lowering/secmlir/emitter.go
mlir/include/sec/Dialect/Sec/SecOps.td
mlir/lib/Dialect/Sec/SecOps.cpp
mlir/lib/Conversion/SecToCore/SecToCore.cpp
mlir/lib/Conversion/SecToLLVM/Floats.cpp
```

## Current authority and non-negotiable reconciliation

1. **Plain float width:** MD-014 supersedes P20 §§4–5: plain `float` follows
   the selected CompilationPlan (binary32 on 32-bit, binary64 on 64-bit). The
   source identity remains distinct from `float32` and `float64`.
2. **Conversion errors:** MD-012 and the P20/P21 compatibility note supersede
   P20 §§39–41, 43, 56–58 where they prescribe public
   `NumericConversionError`. Checked P20 conversions use the canonical core
   `ConversionError` and its established variants/mapping. An internal reason
   enum may exist only if it maps deterministically to that public contract.
3. **One compilation track:** P20's legacy-parity wording is historical. All
   accepted lowering runs on the one Sec MLIR → standard MLIR → LLVM track.
   Remove or migrate stale references rather than retaining a second backend.
4. **No semantic invention:** P20 does not settle decimal arithmetic,
   decimal/float conversion, `SquareRoot`, float parsing/formatting, total
   ordering, lossy APIs, fast-math source modes, NaN-payload APIs, or a dynamic
   rounding environment. Record any newly encountered ambiguity in
   `missing-decisions.yaml`.
5. **Package order:** Schema 16 is after P19's schema 15. Do not claim a v16
   module or default schema until predecessor schema work has been reconciled
   in the current unified track.

## Completion boundary

P20 is complete only when the target-plan-aware binary floating core is
represented end-to-end: direct one-rounding literals; unary/binary arithmetic
and IEEE comparison behavior; the specified core properties/methods; checked
numeric conversions using `ConversionError`; constant-folding parity; schema
16 representation and verifiers; and lowering through standard MLIR without
fast-math, contraction, denormal flushing, hidden allocation, or a second
backend.

P20 does not own decimal/decimal128 operations (P21), dynamic/owning array
work (P18), Arena/context work (P19), `SquareRoot`, advanced math, string
materialization/formatting/parsing, total order, lossy APIs, NaN payload APIs,
or a new runtime/ABI model.

## A. Establish the execution baseline and synchronize authority

- [x] P20-01 — Record the exact execution snapshot, untracked-file inventory,
  relevant P15–P19 predecessor matrix, Go/MLIR/Clang versions, and local
  `SEC_MLIR_BIN` setting. Acceptance must be reproducible from that snapshot.
  Done 2026-11-23 (Claude): `rules/mlir/packages/sec-mlir-dialect_package20-implementation-report.md` §§ 1–2, 39
  (5b2e5b29 + 222 entries, 111 untracked; LLVM 24.0.0git 252f31a6893b; Go
  1.26.8; clang 21.1.8 link-only; SEC_MLIR_BIN=build/sec-mlir/bin).
- [x] P20-02 — Run and record predecessor Go, vet, MLIR verification and
  native-track controls. Separate pre-existing failures from P20 failures.
  Done 2026-11-23 (Claude): report § 3 — lit 261/261, full sema/IR/lowering/
  traceability suites, compiler and LSP float subsets, go vet clean; no
  pre-existing failures observed.
- [x] P20-03 — Reconcile the P20 package, both compatibility notes, the float
  sync, current `types.md`, operators, core-library, runtime-checks, layout,
  Semantic IR, dialect and lowering rulebooks. Preserve version history and
  update `language-rulebook-status.md` and owning governance entries.
  Done 2026-12-13 (Codex): canonical types §§ 11/25.3, operators § 24,
  core § 9, runtime-checks § 28 and Semantic IR §§ 58–59/124 now own the
  corrected float contracts. Canonical dialect/lowering books incorporate
  normative v13–v16 modules in order with stable version-local sections.
  Historical inputs retain installation/precedence notices; MD-014/012/047/
  101/150 prevail. Layout width and compiler-known member identity were
  already reconciled and are referenced in report § 4. Explicit floating/
  decimal conversion rounding remains separately tracked; no implementation
  capability is inferred from this specification synchronization.
- [x] P20-04 — Update P20's stale source/error/track assumptions: selected-plan
  plain-float width, `ConversionError`, and one compilation track. Record any
  remaining rule conflict through the correction workflow rather than encoding
  it in Sema.
  Done 2026-11-23 (Claude): the reconciliation section above and the
  package-21/package-22 compatibility notes are the authority; Sema encodes
  MD-014 and ConversionError, the one track is MD-101; remaining dialect
  deviations are recorded in sec_mlir_dialect_v16.md § 18 and report § 43.
- [x] P20-05 — Create or update the sole `lowering.sec-mlir-package20`
  integration in `governance/lowering.yaml` with predecessors, partial state,
  evidence, deferrals and the current baseline; validate with `yamlstatus`.
  Done 2026-11-23 (Claude): the entry carries implemented, remaining and
  verification records; `yamlstatus -paths` reports 0 missing references.

## B. Credit the implemented early subset

- [x] P20-06 — Resolve the binary-float family in Sema and Semantic IR:
  `float32` is 32-bit, `float64` is 64-bit, and plain `float` gets its width
  from the selected scalar plan while preserving source identity.

  Current anchors: `internal/sema/types.go`,
  `internal/platform/target/target.go`, and
  `internal/ir/semantic/builder.go`.

- [x] P20-07 — Represent direct-width float constants in Semantic IR with
  canonical binary bits, resolved 32/64 format, source lexeme and negative-zero
  handling; reject finite literal overflow and avoid a binary64 intermediate
  for binary32 constants.

  Current anchors: `internal/ir/semantic/float_ops.go` and
  `internal/ir/semantic/float_ops_test.go`. This credit does not yet establish
  complete parser/CTE/lowering parity.

- [x] P20-08 — Resolve and build the early unary-negation, add/sub/mul/div/rem
  and comparison subset as Semantic IR `float.neg`, `float.binary` and
  `float.compare`, with verifier coverage and SSA identity for unary plus.

  Current anchors: `internal/sema/semantic_facts.go`,
  `internal/ir/semantic/builder.go`, `internal/ir/semantic/float_ops.go`, and
  `internal/ir/semantic/verifier.go`.

- [x] P20-09 — Emit the early subset as Sec MLIR and provide its existing
  native-track lowering entry point, including canonical `sec.const.float`
  payload emission.

  Current anchors: `internal/lowering/secmlir/emitter.go`,
  `mlir/include/sec/Dialect/Sec/SecOps.td`,
  `mlir/lib/Dialect/Sec/SecOps.cpp`, and
  `mlir/lib/Conversion/SecToLLVM/Floats.cpp`. This is not yet proof that the
  complete P20 schema or semantics are accepted.

## C. Finish frontend and immutable Sema facts

Progress 2026-10-18 for P20-10: untyped literals are now shaped to the float
type beside a float operand (`a + 2.0`), in a float context (let, return,
argument) and through a sign prefix (`-1.5`); compound assignment on floats
resolves; `decimal % decimal` and decimal mixed with another numeric family no
longer type silently as invalid. CTE parity is not audited yet.

- [x] P20-10 — Audit lexer/parser and context shaping for `g` literals,
  unsuffixed float contexts, integer/base-prefixed forms, source spelling,
  direct-width rounding, overflow/underflow, and signed zero. Ensure CTE uses
  exactly the same rules (§§11–19, 82).
  Completed 2026-10-26 (Codex): parser retains exact source spelling even
  when its convenience float64 value underflows/rounds. Sema now shapes g
  literals in explicit-width contexts (including signs and chosen call
  parameters), refreshes stale sign-operator facts, admits unsuffixed integer
  forms in float contexts and preserves explicit non-float family boundaries.
  CTE and Semantic IR share direct-width source rounding; CTE retains negative
  zero through sign application and rechecking. Source overflow rejects rather
  than materializing infinity. Context handling extracted from analyzer.go into
  numeric_literal_context.go. Evidence: P20-29 matrix and native float_literals.

- [x] P20-11 — Publish immutable resolved float-operation facts: common type,
  nearest-even policy, no contraction/fast-math, truncation remainder and the
  exact source comparison predicate (§§20–27).
  Completed 2026-10-26 (Codex): `ResolvedFloatOperation` is a value-only
  snapshot published alongside successful operator/compound-assignment facts.
  It retains common source type, selected binary width (explicitly unknown for
  planless platform float), source operator, canonical comparison predicate,
  nearest-even/no-fast-math/no-contraction/subnormal-preserving policy and
  truncation remainder. Read-only expression/assignment APIs detach all facts;
  source-backed tests cover all 13 kinds and five compound kinds for all three
  primitive float types, all analysis depths and no-plan/32/64-bit plans.

- [x] P20-12 — Add compiler-known property and method facts for `min`, `max`,
  `epsilon`, infinities, NaN, `Abs`, `Min`, `Max`, `Clamp`, classification and
  `Floor`/`Ceiling`/`Truncate`/`Round`; keep `SquareRoot` explicitly outside
  the lowering surface (§§28–38).

  Partial 2026-10-26 (Claude): owner decided PascalCase spellings
  (`core-library.md` §§ 7.1/8.1/9.1, note in P20 § 28). Sema resolves
  `T.Min/Max/Epsilon/Infinity/NegativeInfinity/NaN` and the methods `Abs`,
  `Min`, `Max`, `Clamp` (Result[T, RangeError]), `IsFinite/IsInfinite/IsNaN/
  IsNormal/IsSubnormal`, `Floor/Ceiling/Truncate/Round` on float, float32 and
  float64 (`internal/sema/float_core.go`, registry IDs `CKM-FLOAT-*`), with
  same-type argument and arity checks, a PascalCase misspelling diagnostic,
  and static-property receivers (`float64.NegativeInfinity.Abs()`).
  Remaining: `SquareRoot` (no `MathError` yet, § 37) and named/unit floats.
  Closed 2026-11-23 (Claude): the item requires SquareRoot to stay outside
  the surface (§ 91 defers it). Whether named and unit-carrying floats get
  the members is undecided: MD-150 (governance remaining item); Sema keeps
  them primitive-only (`floatCoreReceiver`).
- [x] P20-13 — Implement a detached, read-only resolved numeric-conversion
  plan for all P20 binary-float pairs, integer widths through 256 bits, and
  float-to-bool. Carry selected-plan width, exactness proof, runtime-check
  classification and canonical `ConversionError` mapping (§§42–61).

  Completed 2026-11-16: `internal/sema/numeric_conversion_plan.go` publishes
  detached plans at successful typed conversion resolution, reusing the
  checked-conversion classifier and retaining source/target identity, selected
  widths (explicitly unknown without a plan), exactness basis and argument
  bounds/constant, ordered canonical `ConversionError` causes, and total
  float-to-bool classification. Queries neither infer nor populate facts;
  repeated analysis clears stale plans. Source-backed tests cover all 96
  primitive pairs through 256-bit integers on both scalar plans and without
  a plan, at all three analysis depths, plus constant/path proofs, invalid
  casts, literal/decimal boundaries and mutation isolation. Corrected the
  classifier's binary32 finite bound: uint128 can fail with OutOfRange as
  well as PrecisionLoss. This completes the Sema plan milestone only;
  P20-14/15/18/19/26 retain validation, integration, CTE and lowering work.
- [x] P20-14 — Enforce typed conversion semantics: exact widening, checked
  narrowing with finite range and round-trip proof, integer-to-float exactness,
  safe finite/range/integral float-to-integer guards, and explicit float-to-bool
  behavior (§§45–55). Constant known failure is a diagnostic, not a guaranteed
  runtime branch.

  Completed 2026-11-16 (Sema): exact rational checks apply finite range
  before precision/integrality, with half-open power-of-two integer bounds.
  Wide integer singleton proofs accept exactly representable values beyond
  the significand's consecutive-integer range, through 256 bits. Immutable
  IEEE NaN/infinity categories survive bindings, signs and proven conversions;
  float narrowing maps them, integer conversion rejects them as NonFinite,
  and bool retains total unordered-inequality-to-zero semantics. Known invalid
  typed constants are diagnosed even under try and acquire no successful
  plan. Mutable values and unresolved platform facts remain conservative.
  Plans publish ordered finite/range/integral, finite-range/significand or
  category/range/round-trip checks and detached integer bounds. Tests cover
  all integer widths, signed boundaries, fractional boundary priority,
  underflow/overflow, wide exact/inexact integers, nonfinite and chained
  constants, all three plan settings and mutation isolation. P20-26 still
  owns the physical guards/casts; P20-19 owns full CTE/runtime parity.
- [x] P20-15 — Integrate plans with existing `try`, local handlers and failure
  sets using `ConversionError`; retain success-only values and do not create a
  hidden union or a second public conversion-error family (§§56–59).

## D. Complete Semantic IR


  Partial 2026-10-26 (Claude): checked built-in integer conversions under
  `try` lower through the existing failure-set router: Sema's
  `TryFailureConversion` point gets `numeric.convert-checked` (candidate,
  failed; static `OutOfRange`), the failure edge builds the payload-less
  core `ConversionError.OutOfRange` and propagates or reaches local handlers,
  and the IR verifier requires every candidate use to sit behind the false
  edge of its own failed flag (`internal/ir/semantic/integer_conversion.go`,
  `checked_conversion_test.go`). Remaining: rune `InvalidScalar`, float
  conversions and their reason mapping (§ 72).
  Float progress 2026-11-19 (Claude): checked float conversions under `try`
  route NonFinite, OutOfRange and PrecisionLoss to the matching core
  `ConversionError` variant through the existing failure-set router, for naked
  propagation and local and catch-all handlers alike; no hidden union or second
  error family. Remaining: rune `InvalidScalar`.
  Completed 2026-11-19 (Claude): integer-family conversions to or from
  char and rune now get Sema integer plans. A rune-target proof also
  excludes the surrogates. Checked integer-to-rune conversions use
  `numeric.convert-checked` with `failure = "InvalidScalar"`; rune-to-char
  and other integer targets use OutOfRange. The MLIR verifier ties
  InvalidScalar to a rune or resolved ui32 rune carrier. The lowering admits
  only 0..0x10FFFF without 0xD800..0xDFFF.
  `testdata/build/native/rune_conversion_checked.sec` exercises every
  boundary through native execution, including Err(InvalidScalar) and
  Err(OutOfRange) handlers.
- [x] P20-16 — Extend the early float subset with explicit operations and
  verifier rules for Abs, NaN-propagating Min/Max, checked Clamp,
  classification, rounding, properties, exact conversion, checked conversion,
  reason mapping and float-to-bool (§§63–72).

  Partial 2026-10-26 (Claude): `float.abs`, `float.minimum`, `float.maximum`,
  `float.classify`, `float.round` and `float.property` with kinds and a local
  verifier (`internal/ir/semantic/float_ops.go`); integer `Min/Max/Bits`
  build exact `const.int`. Clamp (2026-10-26) is `float.clamp-checked`
  (value, failed) building Err(RangeError.InvalidRange) or Ok; the value is
  consumed only on success. Remaining: conversions, float-to-bool.
  Completed 2026-11-19 (Claude): `buildNumericConversion` lowers every Sema
  plan. Float-to-bool is the new total `float.to-bool`. Exact plans (widening,
  same format, constant, proven integer interval) are `numeric.convert-exact`
  with the plan's proof (new bases `identity`, `value-interval`). Runtime
  checked plans are `numeric.convert-checked` (P20-18). The IR verifier admits
  float operands for both and checks the reason flags. Evidence: `internal/ir/semantic/numeric_conversion{,_test}.go`; native fixtures `testdata/build/native/float_conversion_{exact,checked}.sec` (exit 42) via `TestFloatConversionsBuildAndRun`; lit `float-conversions.mlir` (Dialect and SecToLLVM) and `invalid-float-conversions.mlir`.
- [x] P20-17 — Make float-operation metadata explicit and verified: resolved
  binary format, nearest-even policy, no fast-math, no contraction, preserved
  subnormals, comparison predicate, truncation remainder and source scalar
  provenance (§§18, 20–27, 63–69).

  Completed 2026-11-15 (Codex): value-only FloatSemantics facts accompany all
  eleven represented float-operation families, including constants, core
  members and checked Clamp. Source TypeID keeps plain float distinct from
  explicit-width floats. Primitive platform float now takes its width from
  the selected plan; a missing plan remains explicitly unresolved instead of
  retaining the legacy builtin binary64 placeholder. Comparisons retain the
  unordered != predicate, including equality synthesized for membership.
  IR verification rejects absent/contradictory policies, source type/format
  substitutions and mismatched constant payload formats. Dumps and emission
  expose the verified facts; the MLIR verifier checks explicit format,
  scalar/predicate consistency and remainder applicability in addition to
  strict arithmetic policies. Historical schema-11 fixtures without explicit
  attributes keep strict operation defaults; schema 16 remains pending.
  Evidence: full semantic IR/emitter Go suites, policy mutation tests on both
  scalar plans, 224/224 lit tests, five float source native fixtures and
  existing native core/Clamp/remainder differential tests. CTE/conversions
  and target capability acceptance retain their independent open points.
- [x] P20-18 — Model checked conversion candidate/failed/reason results with
  `ConversionError` mapping and prove candidate consumption is success-only.
  Preserve guard order: non-finite, range, then precision/integrality (§§41,
  48–54, 70–72).
  Completed 2026-11-19 (Claude): the float form of `numeric.convert-checked`
  yields candidate, failed and one reason flag per plan failure. The failures
  come in priority order (NonFinite, OutOfRange, PrecisionLoss; the verifier
  rejects any other order, repeats and unknown names). The flags are mutually
  exclusive and `failed` holds exactly when one does (§ 56). The failure edge
  dispatches the flags in that order to static `ConversionError` variants. The
  candidate-dominance verifier now also covers this form; it previously
  skipped any checked op with more than two results. This one-hot encoding
  stands in for `!sec.numeric_conversion_reason`/`from_reason` until schema
  16 (P20-20). Evidence: `internal/ir/semantic/numeric_conversion{,_test}.go`; native fixtures `testdata/build/native/float_conversion_{exact,checked}.sec` (exit 42) via `TestFloatConversionsBuildAndRun`; lit `float-conversions.mlir` (Dialect and SecToLLVM) and `invalid-float-conversions.mlir`.
- [x] P20-19 — Make compile-time folding use the same exact literal rounding,
  arithmetic, comparison, core-method and conversion semantics as runtime;
  add NaN, signed-zero, subnormal, infinity and wide-integer parity tests
  (§§13–18, 82).
  Update 2026-11-23 (Claude): IEEE per-operation folding with signed zero
  and fmod; native parity fixture. Non-finite CTE values and float type
  properties fold (2026-11-23). Exact conversions (via the recorded proven
  plan) and total float core methods fold with native parity fixtures
  `float_cte_conversions.sec` / `float_cte_core.sec` (2026-11-23). Closed;
  Clamp (Result) remains executed code.

## E. Schema 16, emission and verification

- [x] P20-20 — Install schema-16 version gating only after predecessor
  reconciliation. Add/refine the numeric-conversion reason representation and
  all P20 Sec operations in ODS/C++, parser/printer and registration (§§73–75).
  Done 2026-11-23 (Claude): schema 16 admitted; canonical float bits
  required; deviations in sec_mlir_dialect_v16.md.
- [x] P20-21 — Extend the Go emitter to emit every verified P20 operation from
  Semantic IR facts only. It must write canonical float bits and never reparse
  literal text (§§74–76).

  Partial 2026-10-26 (Claude): emitter writes `sec.float.abs/minimum/maximum/
  classify/round/property`; ODS ops and verifiers in SecOps.td/SecOps.cpp,
  admitted early in schema 11 like the arithmetic subset; Clamp emits
  `sec.float.clamp_checked`. Remaining: conversions, schema-16 gating.
  Conversions 2026-11-19 (Claude): the emitter writes
  `sec.numeric.convert_exact` with float types and its proof,
  `sec.float.to_bool`, and `sec.numeric.convert_checked` with
  `failures = [...]` and reason flags. ODS/C++ admit and verify all of them.
  Remaining: schema-16 gating.
  Closed 2026-11-23 (Claude): schema 16 requires canonical bits and the
  emitter refuses lexeme-only constants; early admission from schema 11 and
  the native route's default schema are recorded deviations
  (sec_mlir_dialect_v16.md § 18(1)).
- [x] P20-22 — Add `--sec-verify-float-semantics` to reject invalid formats,
  payloads, non-nearest-even policy, fast-math, contraction/denormal weakening,
  invalid predicates/remainder/method properties and malformed Clamp (§81).
  Completed 2026-10-26 (Codex): standalone module verifier and the same gate
  before `sec-lower-floats`; registered operation validation plus strict inherited
  policies, canonical bits and success-confined Clamp candidates. Analysis lit
  cases cover positive/negative operation, policy and CFG cases. Legacy dialect
  round-tripping remains available without claiming schema-16 acceptance.

- [x] P20-23 — Add `--sec-verify-numeric-conversions` to validate supported
  domains, exact-versus-checked classification, canonical error mapping,
  reason invariants, candidate dominance, guard ordering and try compatibility
  (§§79, 81).

  Completed 2026-11-19 (Claude): `mlir/lib/Analysis/VerifyNumericConversions.cpp`
  registers `--sec-verify-numeric-conversions`, which is part of the
  toolchain's verification passes on every emit and native route. It checks:
  - Exact-versus-checked classification: a source-domain or identity proof
    never makes a narrowing, float-to-integer or significand-exceeding
    integer-to-float conversion exact. Supported domains stay with the
    operation verifiers.
  - An immediate branch on `failed`; the candidate only on the success edge
    and reason flags only on the failure edge (reason invariant).
  - Reasons tested in priority order on the failure edge (guard ordering).
  - Each reason constructs its own variant of ConversionError and of no
    other union (canonical mapping, try compatibility).

  Lit: `Analysis/numeric-conversions.mlir` and eight negative cases in
  `Analysis/invalid-numeric-conversions.mlir` (246/246).


## F. Lower through the single native track

- [x] P20-24 — Lower constants from canonical bits to standard MLIR constants;
  lower arithmetic to `arith` with nearest-even/no-fast-math semantics and no
  FMA contraction; lower remainder and comparisons with the required
  truncation/ordered-or-unordered predicates (§§75–77).

  Done 2026-10-18: `sec-lower-floats` (`mlir/lib/Conversion/SecToLLVM/Floats.cpp`)
  turns `sec.const.float {bits}` into `arith.constant` without reparsing the
  lexeme, `float.binary` into `addf/subf/mulf/divf` (no fastmath flags)
  and exact integer/CF significand reduction for truncation remainder and
  `float.cmp` into `cmpf oeq/une/olt/ole/ogt/oge`; scalar layout gives plain
  float f32/f64 by plan (MD-014). Evidence: `floats.mlir`,
  `invalid-float-ops.mlir`, native fixture `floats.sec`. The LLVM IR is now
  compiled by the same-build `llc` and only linked by clang (system clang 21
  rejected the newer textual float constants).
- [x] P20-25 — Lower properties, Abs, Min/Max, Clamp, classification and
  rounding to standard `arith`/`math`/`cf`, retaining NaN, signed-zero and
  subnormal semantics without a mandatory runtime library (§§78, 80).

  Completed 2026-10-26 (Claude implementation, Codex audit/execution):
  `sec-lower-floats` lowers the core members
  with Arith only (no runtime library or libm call): abs/classify by bitcast
  and field masks (§ 78), minimum/maximum to `arith.minimumf/maximumf` (§ 36),
  rounding through a |x| < 2^p guarded fptosi/sitofp that keeps signed zero,
  NaN and infinities, and properties to exact APFloat constants. Evidence:
  lit `float-core.mlir`, `invalid-float-ops.mlir`, native
  `testdata/build/native/float_core.sec` (float64/float32/plain float).
  Clamp lowers via cmpf uno/ogt and minimumf/maximumf (lit `float-clamp.mlir`).
  Verified by native `float_core_matrix` for all three primitive types and
  45 dialect-native Clamp cases (including NaN bounds/input, invalid/equal
  bounds, signed zeros and infinities). The native harness links no math
  library; public Result/union materialization is not claimed. Target
  capability checks belong to P20-27 and remain open there.
- [x] P20-26 — Lower checked numeric conversion plans to total guarded CFG.
  No `fptosi`, `fptoui`, narrowing or integer-to-float cast may execute before
  its required proof/guards. Map failure deterministically to `ConversionError`
  and existing try control flow (§§48–54, 79).

  Partial 2026-10-26 (Claude): `sec.numeric.convert_checked` (ODS + verifier)
  lowers in `sec-lower-checked-integers`: the source is extended one bit beyond
  both widths by its signedness and compared with the target domain; the
  candidate is the exact width change, used only on success. Evidence: lit
  `convert-checked.mlir`, verifier negatives in `invalid-conversion-proof.mlir`,
  `cmd/compiler` emit-sec-mlir test over the core `ConversionError`. Native
  execution waits for union/Result lowering (ConversionError is a union).
  Completed 2026-11-19 (Claude) for the float forms, in
  `sec-lower-checked-integers`:
  - Narrowing computes `truncf` and checks overflow to infinity and
    `extf` round trip; NaN and infinities succeed.
  - Integer-to-float computes `sitofp`/`uitofp` and checks infinity and an
    exact round trip through an integer one bit wider.
  - Float-to-integer checks unordered/infinite, then exact power-of-two
    bounds (vacuous beyond the format), then integrality through i64 for
    |x| < 2^p.
  - `fptosi`/`fptoui` only ever sees a value selected after all three
    guards. Narrowing and integer-to-float conversions are total and form
    the candidate as § 48 prescribes.
  - Proven-exact float conversions lower to single `extf`/`truncf`/
    `sitofp`/`uitofp`/`fptosi`/`fptoui` operations, and `float.to_bool` to
    `cmpf une` with +0.0.
  - Native execution passes for all three checked directions, with failures
    reaching the right `ConversionError` variant. Evidence: `internal/ir/semantic/numeric_conversion{,_test}.go`; native fixtures `testdata/build/native/float_conversion_{exact,checked}.sec` (exit 42) via `TestFloatConversionsBuildAndRun`; lit `float-conversions.mlir` (Dialect and SecToLLVM) and `invalid-float-conversions.mlir`.
- [x] P20-27 — Add target capability checks for binary32/binary64,
  nearest-even, preserved subnormals, required comparison/remainder semantics
  and signed zero. Unsupported targets reject the operation/profile rather
  than weakening Sec semantics (§§6, 9, 83).
  Done 2026-11-23 (Claude): FloatCapabilities on the plan, IEEE contract for
  LLVM targets, S1260 float.target-capability.
- [x] P20-28 — Register P20 support with `sec-check-lowering-support`, retain
  clear unsupported-lowering boundaries for incomplete surfaces, and verify
  there is no alternate or legacy backend route (§§79–84).

  Completed 2026-10-26 (Codex): all eleven currently represented Sec float
  operations (constants, arithmetic/comparison and core members including
  Clamp) are registered through one focused support classifier. Canonical bits
  are required at native-track entry; legacy lexeme-only constants receive
  `[unsupported-lowering]` before rewriting. Unsupported Sec operations receive
  the same explicit category. Lit covers full float registration, both the
  standalone gate and the unified native pipeline, decimal/decimal128 rejection
  and rejection of unimplemented binary-float conversions/float-to-bool by the
  current schema verifier. Checked integer conversions remain independently
  admitted; full float conversions, schema 16 and target capabilities remain
  their separate package points. Driver audit confirms only the one native
  `sec-lower-to-llvm` route (MD-101), with no alternate/legacy backend route.

## G. Required test matrix

- [x] P20-29 — Add parser/Sema/IR tests for all literal forms, direct f32/f64
  rounding, no-double-rounding witnesses, subnormal/underflow/overflow and
  negative zero (§85).
  Completed 2026-10-26 (Codex): shared source fixture has 63 literal cases
  across float32/float64/plain float, plus local/call/operand contexts. Sema CTE
  and Semantic IR tests run on both selected 32/64-bit plans using independent
  rational oracles. Cases include g/unsuffixed fractional/exponent/integer/base
  forms, separators, signed zero, signed underflow, subnormals, maximum finite
  binary32 and decimal/integer-form no-double-rounding witnesses. Dedicated
  overflow and explicit-family fixtures actually reject. The native fixture
  checks direct rounding and negative zero through executable generation.

- [x] P20-30 — Add source, Semantic IR, Sec MLIR and native tests for every
  arithmetic and comparison kind across float32/float64/plain float, including
  NaN, infinity, signed zero, remainder and `!=` unordered behavior (§86).

  Completed 2026-10-26 (Codex): `float_operator_matrix.sec` exercises all
  five arithmetic and six comparison kinds, unary signs, both NaN operand
  orders, signed zeros, infinities, overflow and gradual underflow for each
  primitive source type. Functions take runtime operands; no constant-only
  remainder acceptance. Source/IR/emitter tests verify the same matrix on
  both selected 32/64-bit plans; native execution covers f32/f64/plain float
  on the hosted 64-bit target (no 32-bit native execution claim).

  The runtime matrix exposed an undeclared fmod/fmodf linker dependency behind
  arith.remf. Fixed with bounded exact integer significand reduction and CF in
  FloatRemainder.cpp, preserving truncation remainder, subnormals and x's zero
  sign. All 584 independent edge/random differential cases execute through
  the native track without a math library. NaN payload identity is not assumed.
- [x] P20-31 — Test properties, Abs/Min/Max/Clamp, all classification cases
  and rounding ties/signs/non-finite values (§87).

  Completed 2026-11-15 (Codex): new shared source fixture exercises all six
  properties, Abs/Min/Max, all five classification kinds, all four rounding
  kinds and checked Clamp for float32/float64/plain float. Source-to-IR tests
  verify the source identity and selected format on 32/64-bit scalar plans;
  emission tests verify every operation/kind for each source type. Native
  differential tests perform 3,434 checks per binary format (6,868 total):
  exact property bits, signed zeros, smallest/largest signed subnormals,
  smallest normal, finite extremes, positive/negative fractions and ties,
  rounding precision cutoffs, infinities, multiple quiet/signaling NaNs and
  deterministic random bit patterns. NaN payload identity is not required.
  Min/Max include both operand orders and NaN propagation. Existing 45-case
  checked Clamp native matrix and both source float-core executables also
  pass. No math library is linked. Native execution is linux/amd64; 32-bit
  target coverage here is source/IR/emission, not native process execution.
  P20-19 CTE parity, schema 16, conversions, target capabilities and full
  package acceptance remain separate open points.
- [x] P20-32 — Test conversions at 2^24/2^53 boundaries; signed/unsigned
  bounds; 128/256-bit values; widening/narrowing; NaN/infinity/subnormals;
  bool conversion; constant failures; and success-only IR values (§88).
  Completed 2026-11-19 (Claude): native cases in
  `float_conversion_checked.sec` and `float_conversion_exact.sec` cover:
  - integer-to-float at 2^24 and 2^24+1 (int32 to float32) and at 2^53 and
    2^53+1 (int64 to float64); int128 max to float32 (PrecisionLoss);
    2^126 int128 (exact); uint256 max to float32 (OutOfRange); 2^200 int256
    to float64 (exact);
  - float64 ±2^127 to int128 (OutOfRange and exact); int32 signed bounds,
    -2^31-0.5, fractional, NaN and infinity; negative to uint8;
  - narrowing exact, PrecisionLoss (0.1), overflow, NaN, infinity, the
    smallest binary32 subnormal (exact) and 1e-40 (PrecisionLoss); 5e-324
    to int32 (PrecisionLoss);
  - widening, same-format, float-to-bool (±0 false, values true).
  Constant known failures are compile-time diagnostics (P20-14). Success-only
  IR values are covered by `TestNumericConversionVerifierRejects`.
- [x] P20-33 — Test naked propagation, local/catch-all handlers, wrong error
  compatibility, canonical `ConversionError` identity and no hidden error
  union (§89).
  Partial 2026-11-19 (Claude): native naked propagation, specific
  (`Err(ConversionError.NonFinite)`, `OutOfRange`) and catch-all handlers
  pass in `float_conversion_checked.sec`. ConversionError identity is the
  core union. Remaining: explicit tests rejecting a wrong enclosing error
  type and proving no hidden error union for float conversions.
  Completed 2026-11-19 (Claude): native naked propagation, specific and
  catch-all handlers (`float_conversion_checked.sec`). ConversionError is the
  core union. `TestFloatConversionErrorChannel` checks that a bodyless try of
  `float32(x)` in a function returning Result[float32, ArithmeticError] is
  S1093. Mixing an ArithmeticError try with a ConversionError channel is also
  S1093, so no hidden error union forms. Constant known failures are
  compile-time diagnostics (P20-14).
- [x] P20-34 — Add schema/verifier negative tests and standard-MLIR/native
  output tests for the required Arith/Math/CF operations (§§90, 93).
  Done 2026-11-23 (Claude): lit `float-standard-output.mlir` (schema 16)
  covers subf/mulf, Arith-only remainder/Abs/Ceiling/Truncate (no remf,
  math.*, fast-math or calls) and fpext/uitofp/fptrunc/guarded fptoui;
  together with `floats.mlir`, `float-core.mlir`, `float-remainder.mlir`,
  `float-conversions.mlir` every § 90 operation or its recorded replacement
  is checked (deviations: sec_mlir_dialect_v16.md § 18(3–5)). Negative:
  `invalid-float-semantics.mlir`, `invalid-float-weakenings.mlir`,
  `invalid-numeric-conversions.mlir`, `invalid-conversion-proof.mlir`,
  `schema16-float-constants.mlir`. Native: `float_core`, `float_conversion_
  {exact,checked}`, `float_literals`, `float_statics`, `float_cte_*`.
- [x] P20-35 — Run focused Go tests, `go vet`, Sec MLIR verification, relevant
  MLIR lit tests, target-plan 32/64 checks and the complete repository suite;
  record exact commands and results in governance (§§85–90, 93).
  2026-12-14: complete repository run attempted; 51 packages passed, while
  compiler/LSP each timed out at 300s and four regression packages failed.
  The three earlier main-Sema regressions and traceability are now fixed;
  main Sema passes in full. Nominal, buildinfo and interfacecatalog follow-up
  regressions pass focused/race runs. The unresolved-Task discard fixture in
  typecompatibility and a completed compiler/LSP/repository rerun still block
  acceptance. This point remains unchecked; focused passes do not close it.
  2026-12-15: the complete rerun finished (90m timeout, sec-mlir-opt enabled).
  54 packages pass, including typecompatibility. 30 test functions fail in
  cmd/compiler, cmd/lsp and nominal, classified in governance/lowering.yaml
  (P20-35 remaining). The float/rune checked-conversion failures were a
  P24-47 regression and are fixed. The rest stays open: S3103 fixtures,
  stdlib sources, string instance calls, stale expectations, Sema match
  typing, ownership actions, LSP presentation, nominal audit. Still unchecked.
  2026-12-22: complete rerun. 55 packages, all 833 `cmd/lsp` and 703 of 707
  `cmd/compiler` test functions pass, none skipped. The four failures analyse
  `sec/stdlib`/`sec/platform` sources only (named in governance/lowering.yaml).
  Closed 2026-12-22: the owner accepts P20 without those four, because the
  sources are not a compile target yet.

## H. Acceptance, governance and handoff

- [x] P20-36 — Reconcile all P20 acceptance criteria with the October
  corrections and the one-track architecture; record deviations rather than
  checking stale requirements literally.
  Done 2026-11-23 (Claude): report § 45 — 41 criteria: 33 met, 5 deviation,
  2 partial (sync/Semantic IR canonical merge, P20-03), 1 not run (go test
  ./..., P20-35).
- [x] P20-37 — Update the owning lowering/types/core/compiler governance
  entries, `language-rulebook-status.md`, package status and missing-decision
  links with implemented, partial, deferred and unsupported boundaries.
  Done 2026-12-13 (Codex): lowering/types/core/compiler governance and the
  rulebook status index agree on installed contracts versus actual support.
  P20 remains partial for full repository acceptance, unit-bearing float
  representation/lowering and decimal/unit static leaves. Report §§ 4/45
  records 35 met, 5 deviations, 0 partial criteria and 1 not run; existing
  historical run evidence remains dated. This closes two existing checklist
  points without adding new work subdivisions.
- [x] P20-38 — Produce the required implementation report with snapshot,
  predecessor status, normative changes, format/conversion representation,
  verifier/lowering evidence, tests, deviations and P21 recommendations (§94).
  Done 2026-11-23 (Claude): `rules/mlir/packages/sec-mlir-dialect_package20-implementation-report.md`, all 44 § 94
  topics plus the § 93 matrix.
- [x] P20-39 — Keep the P21 boundary explicit: decimal/decimal128 arithmetic,
  precision/scale semantics and decimal conversions start only under its
  independent authority (§95).
  Done 2026-11-23 (Claude): decimal/decimal128 operations get
  `[unsupported-lowering]` (`check-float-lowering-support.mlir`), decimal
  statics stay a named boundary, and report § 44 hands decimal ↔ float to P21.

## Recommended execution order

1. A: establish the execution snapshot and reconcile the superseded P20 text.
2. C: complete Sema facts and conversion plans over the existing float subset.
3. D: complete Semantic IR operations and folding parity.
4. E/F: install schema-16 verification and widen the single native track.
5. G/H: run the full matrix throughout and publish only evidence-backed status.

## Decimal static transport checkpoint — 2026-12-13

The existing combined decimal/unit static point remains partial. Exact decimal
pairs now travel from Sema through Semantic IR to verified Sec MLIR recipes,
including struct/array/variant leaves. Scalar primitive and named decimal statics
lower through the decimal pass to LLVM carrier globals, loads and stores;
source-to-binary tests check represented scales, wide/negative coefficients,
fixed grids, CTE, mutation and once-only local initialization. Source-to-LLVM
emission covers 32/64-bit targets. Dialect negatives cover malformed recipes,
overflow and invalid accesses; signed minima and extreme scales survive lowering.

Upstream signed-minimum source CTE facts, physical aggregate/variant static
storage and unit-quantity representation remain open. No allocator, stdlib edits, new source semantics or schema-version bump.
P20 Remaining 2 -> 2, Partial 1 -> 1, Implemented unchanged: one partial advanced,
no whole checklist point closed or divided. See governance verification and
report §43 for scope and measured results.
