# SEC-MLIR-P20 Implementation Report — Binary Floating Point

> See the [live implementation ledger](../../../governance/lowering.yaml)
> (`lowering.sec-mlir-package20`) and the work list `package20-todo.md`.

- Status: report for package 20 (§ 94), written 2026-11-23 (P20-38)
- Package specification: `rules/mlir/packages/sec-mlir-dialect_package20.md`
- Work list and acceptance evidence: `package20-todo.md`
- Governance owner: `lowering.sec-mlir-package20` in `governance/lowering.yaml`

Package 20 is **not complete**. The binary-float core is implemented end to
end on the one native track. What is still open:

- the complete repository suite (P20-35), which the owner runs;
- MD-150 unit-bearing float representation/lowering;
- decimal static MLIR/LLVM transport and unit static leaves (P21 and units).

P20-03 and P20-37 were completed on 2026-12-13: the float contracts are
installed in their canonical owners and schema/lowering modules 13–16 are
incorporated in order. This synchronization does not close implementation
work for unit quantities, decimal/static leaves or full repository acceptance.

The acceptance matrix is in § 45 at the end of this report.

## 1. Repository HEAD

The work is built on `5b2e5b29` plus the uncommitted working tree:

- 222 changed entries;
- 111 of them untracked.

The 2026-10-18 inventory was taken at `831f6e1`. The historical `e0af215`
baseline is context only, as stated in `package20-todo.md`.

## 2. Local P18/P19 predecessor status

- P13–P17 are closed.
- P18 has a report (`sec-mlir-dialect_package18-implementation-report.md`)
  and is partial.
- P19 is partial; its schema 15 is admitted.
- All predecessors are local in this working tree.

Schema 16 is admitted after schema 15, so the order in package 20 § 73 holds.

## 3. Previous package status

These regressions stay green on 2026-11-23:

- **Lit:** 261/261 for schemas 1–16.
- **Go suites in full:** `internal/sema/...`, `internal/ir/semantic`,
  `internal/lowering/...`, `internal/traceability`.
- **Compiler subset:** `cmd/compiler -run
  'Float|Static|Conversion|Contract|Default|CTE|CompileTime'` passes.
- **LSP subset:** `cmd/lsp -run 'Float|CTE|CompileTime|Conversion'` passes.
- **`go vet`:** clean on the touched packages.

No pre-existing failures were observed in these runs.

## 4. Float/numeric normative synchronization

The authority for the current implementation is the reconciliation section of
`package20-todo.md`:

- **MD-014:** plain `float` follows the selected plan.
- **MD-012 and the package-22 compatibility note:** `ConversionError`
  replaces `NumericConversionError`.
- **MD-101:** there is one compilation track.

Completed 2026-12-13 (P20-03, with P20-37 status synchronization):

| Input / concern | Canonical destination |
|---|---|
| Float formats, literal direct rounding and no-mode conversions | types.md §§ 11, 25.3 |
| Nearest-even, preserved subnormals, no contraction or reassociation | operators.md § 24(7) |
| Constants, Min/Max/Clamp, classification and rounding properties | core-library.md §§ 9.1, 9.3.1; MD-150 §§ 9.3–9.4 keep source shape/inheritance |
| Guard priority and success-only conversion candidate | runtime_checks.md § 28(5) |
| Float constants, operation policy, effects, folding and conversion plans | semantic_ir.md §§ 58(8)–(10), 59(7)–(10), 124(1) |
| Ownership → arrays → Arena → floats | canonical dialect/lowering ordered normative module registries, v13–v16 |
| Layout and compiler-known members | layout.md § 18(4a) already uses the one selected-plan width; compiler_known_members.md MD-150 amendment already supplies canonical property identities |

The August inputs remain intact as history with installation/precedence notices.
MD-014, MD-012, MD-047, MD-101 and MD-150 prevail over their fixed-width,
public-error, conversion-rounding, legacy-route and old method-form assumptions.
No new source semantics, physical representation, provider or compilation route
was invented. Schema installation is independent of emission selection; default
schema 11 and explicit schemas 12–16 remain implementation facts, not a document
version choice. Explicit float/decimal conversion rounding remains separately
tracked in frontend.units-v2, not silently reported as implemented by P20.

### Reconciliation verification — 2026-12-13

Rulebook publication validation passes for 117 books and 134 static files.
Focused float/numeric race suites pass: Sema 7.791s, IR 5.622s, emitter 3.861s
and LSP 44.181s; the smaller compiler diagnostic/IR subset passes 56.699s.
Vet passes those five packages. The broader compiler float suite is not green:
sec-mlir-opt failed to start with permission denied in two conversion execution
rows, and the suite reached its 150s timeout during
TestFloatMembershipConversionRunsNatively. This is no native/full acceptance
claim. P20-35 stays open. Source support for unit quantities/static leaves and
explicit floating/decimal target rounding retains the existing boundaries.

## 5. Files added

Sema:

- `float_core.go`, `float_operation_facts.go`, `float_defaults.go`,
  `float_literal_range.go`, `float_intervals.go`
- `float_target_capabilities.go`
- `numeric_conversion_plan.go`, `numeric_conversion_validation.go`
- `contract_cte_operators.go` (float part), `contract_cte_conversions.go`,
  `contract_cte_float_core.go`

Semantic IR:

- `float_ops.go`, `float_semantics.go`, `numeric_conversion.go`

Layout:

- `float_capabilities.go`

MLIR:

- `Analysis/VerifyFloatSemantics.cpp`, `Analysis/VerifyNumericConversions.cpp`
- `Conversion/SecToLLVM/Floats.cpp`, `FloatRemainder.cpp`, `FloatLowering.h`

Native fixtures, all in `testdata/build/native/`:

- `floats`, `float_literals`, `float_operator_matrix`
- `float_core`, `float_core_matrix`
- `float_conversion_exact`, `float_conversion_checked`
- `float_statics`
- `float_cte_parity`, `float_cte_nonfinite`, `float_cte_conversions`,
  `float_cte_core`

Lit tests:

- **Arithmetic and core lowering:** `floats`, `float-core`, `float-clamp`,
  `float-clamp-execution`, `float-remainder`, `float-standard-output`.
- **Conversions:** `float-conversions`, `convert-checked`,
  `numeric-conversions`.
- **Statics, schema and policy:** `float-statics`,
  `schema16-float-constants`, `float-policy-facts`, `verify-float-semantics`,
  `check-float-lowering-support`.
- **Negative tests:** `invalid-float-ops`, `invalid-float-semantics`,
  `invalid-float-weakenings`, `invalid-float-conversions`,
  `invalid-numeric-conversions`, `invalid-conversion-proof`,
  `invalid-float-static`, `invalid-unresolved-float-lowering`.

## 6. Files modified

- **Sema:** `analyzer_inference.go`, `semantic_facts.go`,
  `checked_numeric_conversions.go`, `contract_cte.go`, `static_initializers.go`.
- **Semantic IR:** `builder.go`, `verifier.go`, `static_storage.go`.
- **Emitter:** `emitter.go`, `emitter_options.go`.
- **Platform:** `internal/platform/target/target.go`.
- **Layout:** `internal/layout/scalar_plan.go`.
- **Diagnostics:** `internal/diagnostics/diagnostics.go` (S1260).
- **MLIR:** `SecOps.td`, `SecOps.cpp`, `SecDialect.cpp`, `SecToLLVM.cpp`.

## 7. NumericConversionError implementation

There is no `NumericConversionError`. The canonical core `ConversionError`
(MD-012) carries `NonFinite`, `OutOfRange` and `PrecisionLoss`. Sema never
creates a second public error family. `TestFloatConversionErrorChannel`
checks that a mismatched channel is S1093.

## 8. Float format representation

- `float32` is binary32 and `float64` is binary64.
- Plain `float` takes its width from the selected scalar plan. Without a plan
  its width is explicitly unknown, and the source TypeID stays distinct.
- `FloatSemantics` facts record the following on every operation family:
  - format;
  - nearest-even;
  - no fast-math or contraction;
  - preserved subnormals;
  - the comparison predicate;
  - truncation remainder.

## 9. Direct literal parser and rounder

- The parser keeps the exact source spelling.
- `constant.FloatLiteralBits` rounds the exact rational once, directly to the
  resolved format. CTE and Semantic IR share it (P20-10).

## 10. No-double-rounding tests

The 63-case literal matrix (P20-29) uses independent rational oracles on both
plans. It includes decimal and integer-form double-rounding witnesses, and
native `float_literals` executes them.

## 11. `sec.const.float` lowering

- The constant carries canonical `bits`, and lowering produces `arith.constant`
  from those bits without reparsing the lexeme.
- From schema 16 the `bits` are required, and the emitter refuses a
  lexeme-only constant.

## 12. Float arithmetic lowering

`add`, `sub`, `mul` and `div` lower to `arith.addf`, `subf`, `mulf` and `divf`
with no fast-math flags. `--sec-verify-float-semantics` gates the lowering.

## 13. Remainder lowering

The truncation remainder uses exact integer significand reduction in CF
(`FloatRemainder.cpp`) instead of `arith.remf`. This removes the undeclared
`fmod` dependency. The test is 584 differential cases (P20-30).

## 14. Compare predicates

- `==` lowers to `oeq` and `!=` to `une`.
- `<`, `<=`, `>` and `>=` lower to the ordered predicates.
- Membership equality uses the same predicates.

## 15. Legacy UNE correction

Source `!=` is unordered-not-equal everywhere: Sema facts, IR, MLIR and CTE.
`NaN != NaN` is true.

## 16. No-fast-math enforcement

`--sec-verify-float-semantics` rejects:

- non-empty fast-math;
- contraction;
- denormal flushing;
- weakened inherited policies.

The negative tests are in `invalid-float-weakenings.mlir`.

## 17. Rounding-mode enforcement

Only nearest-even is admitted. Explicit `RoundingMode` conversions (MD-047)
are a named unsupported-lowering boundary until P21.

## 18. Property constants

`Min`, `Max`, `Epsilon`, `Infinity`, `NegativeInfinity` and `NaN` lower to
exact APFloat constants. `NaN` is the canonical quiet NaN. CTE folds the same
values.

## 19. Classification implementation

`IsFinite`, `IsInfinite`, `IsNaN`, `IsNormal` and `IsSubnormal` use
`arith.bitcast` and format-specific field masks. No runtime library is
needed.

## 20. Rounding methods

`Floor`, `Ceiling`, `Truncate` and `Round` (ties to even) use a
`|x| < 2^p`-guarded `fptosi`/`sitofp`. Signed zero, NaN and infinities are
preserved.

## 21. Min/Max/Clamp

- `Min` and `Max` lower to `arith.minimumf` and `maximumf`, which propagate
  NaN.
- `Clamp` lowers to `sec.float.clamp_checked`, which yields
  `RangeError.InvalidRange` on failure.
- The value is consumed only on the success edge.
- Native tests: 45 Clamp cases, and 6,868 core differential checks.

## 22. ResolvedNumericConversionPlan

- The plan is a detached, read-only snapshot. It covers all 96 primitive pairs
  through 256-bit integers.
- It records:
  - the selected widths;
  - the exactness basis;
  - the ordered failures;
  - the checks;
  - the integer bounds.
- Queries never infer.

## 23. Exact conversion lowering

`sec.numeric.convert_exact`, which carries its proof, lowers to a single
`extf`, `truncf`, `sitofp`, `uitofp`, `fptosi` or `fptoui`.

## 24. Checked conversion lowering

- `sec.numeric.convert_checked` returns the candidate, a `failed` flag and one
  reason flag per listed failure.
- The flags are tested in priority order and lower to guarded CF in
  `sec-lower-checked-integers`.

## 25. Int-to-float exactness algorithm

`sitofp`/`uitofp` produces the candidate. The conversion is checked for
infinity and for an exact round trip through an integer one bit wider. Sema
proves wide singleton constants exactly.

## 26. Float-to-int guard algorithm

The guards run in this order:

1. unordered or infinite;
2. exact power-of-two bounds (vacuous beyond the format);
3. integrality through i64 for `|x| < 2^p`.

`fptosi`/`fptoui` sees only a value selected after all three guards.

## 27. Float-narrow exactness algorithm

- The candidate is `truncf`.
- Overflow to infinity fails.
- The `extf` round trip must be exact.
- NaN and infinities succeed.

## 28. Float-to-bool

`sec.float.to_bool` lowers to `cmpf une` with +0.0, so NaN is true. CTE folds
the same value.

## 29. Result/try integration

The failure edge dispatches the reason flags to static `ConversionError`
variants through the existing failure-set router. This covers naked
propagation, local handlers and catch-all handlers. No hidden union is
created.

## 30. Schema-v16 types and ops

- Schema 16 is admitted.
- The P20 operations have been admitted since schema 11, which is a deviation
  (§ 43).
- The reason type is represented as one-hot `i1` flags.

## 31. Float verifier

`--sec-verify-float-semantics` checks:

- formats and payloads;
- policies and predicates;
- remainder and method properties;
- that Clamp candidates are used only on success.

It runs standalone and before `sec-lower-floats`.

## 32. Numeric conversion verifier

`--sec-verify-numeric-conversions` checks:

- the classification;
- the immediate `failed` branch and success-only use of the candidate;
- the reason priority order;
- the canonical variant mapping.

It runs on every emit and native route.

## 33. Target capability checks

`layout.FloatCapabilities` is part of the plan:

- Every target with an LLVM triple is IEEE-preserving.
- A target without a triple is Unknown.
- Sema reports S1260 `float.target-capability` when a known contract lacks a
  required semantic.

## 34. Constant folding parity

CTE folds float `+ - * / %` with IEEE per-operation rounding, signed zero and
fmod. It also folds:

- IEEE comparisons;
- non-finite values;
- type properties;
- proven-exact conversions;
- the total core methods.

Each area has a native fixture comparing the folded value with the runtime
value: `float_cte_parity`, `float_cte_nonfinite`, `float_cte_conversions` and
`float_cte_core`.

## 35. Wide-integer conversion tests

Native and Sema tests cover:

- `int128` max → `float32`;
- `2^126` (`int128`) and `2^200` (`int256`) exact;
- `uint256` max → `float32` (`OutOfRange`);
- `±2^127` → `int128`.

## 36. NaN, signed-zero and subnormal tests

The operator matrix, the core matrix and the conversion fixtures cover:

- both NaN operand orders;
- ±0;
- the smallest and largest subnormals;
- the smallest normal;
- infinities.

NaN payload identity is not assumed.

## 37. Unsupported SquareRoot/decimal/string tests

- **SquareRoot** is outside the surface (no `MathError`, § 37).
- **decimal/decimal128** get `[unsupported-lowering]`, tested in
  `check-float-lowering-support.mlir`.
- **Float formatting** stays with P23.

## 38. CMake commands

`cmake --build build/sec-mlir -j 4` (ninja `-j 4`).

## 39. Exact LLVM/MLIR version

- LLVM/MLIR 24.0.0git at llvm-project `252f31a6893b` (2026-07-22).
- Go 1.26.8.
- System clang 21.1.8. It only links; `llc` comes from the same LLVM build.
- `SEC_MLIR_BIN=build/sec-mlir/bin`.

## 40. check-sec-mlir result

`llvm-lit build/sec-mlir/test` passes 261/261.

## 41. go test ./... result

The full suite was not run in this report. The focused Go suites and subsets
of § 3 pass. The complete repository run is P20-35 and belongs to the owner.

## 42. End-to-end source → schema-v16 → Arith/Math results

Source fixtures execute natively through Sec MLIR → Arith/CF → LLVM.
`float-standard-output.mlir` checks the schema-16 Arith output and the absence
of `arith.remf`, `math.*`, fast-math and `llvm.call`.

## 43. Deviations

The deviations are recorded in `sec_mlir_dialect_v16.md` § 18:

1. The P20 operations are admitted early, from schema 11. Schema 16 adds the
   canonical-bits rule. The native route keeps schema 11 until schema-13+
   constructs have a physical native entry.
2. Reason flags replace `!sec.numeric_conversion_reason` and `from_reason`.
3. Abs, rounding and remainder stay Arith/CF only instead of `math.*` and
   `arith.remf`, so no libm is needed.
4. Conversions lower in `--sec-lower-to-llvm`.
5. LLVM is the end of the one track.

The following are superseded:

- plain `float` as binary64 (MD-014);
- `NumericConversionError` (MD-012);
- legacy backend parity (MD-101).

### Decimal static producer checkpoint — 2026-12-13

The existing combined decimal/unit static point is partial. Decimal/decimal128
static publication now retains detached CTE coefficient/scale pairs; declared
fixed-scale scalar statics are placed exactly on their grid before dependent
static evaluation, and known placement failures are compile-time diagnostics.
Semantic IR stores, prints, verifies and serializes the pair (including aggregate
and variant leaves) without reparsing text, rational normalization or float
conversion. Verification enforces coefficient width, fixed scale and exactly one
leaf kind. Nil Decimal fields are omitted from transport; old scalar meanings and
numeric schema authorities are unchanged. The maintenance SCHEMA.md now describes
the existing verified loader instead of the obsolete no-loader statement.

The CLI now exposes the pair through verified emit-ir and emit-sec-mlir.
Dialect §44(3) records a compatible typed initializer recipe in schemas 11–16;
recursive struct/array/variant recipes verify canonical coefficient spelling,
signed carrier width and signed i32 scale. The emitter consumes the verified pair
without lexeme reconstruction. Scalar decimal/decimal128 and named-decimal globals
lower during the decimal pass to unpacked LLVM {i64|i128,i32} constants, loads
and mutable stores. Function-local statics initialize once, not per invocation.
Pre-conversion checks reject missing symbols, type mismatches, immutable stores
and reference-dependent decimal globals. No allocator or new source semantics.

Physical aggregate/variant statics and unit-quantity representations remain
unsupported; they keep the existing named native boundary with no emitted module.
The combined governance point remains partial, without subdivision or a claimed
whole closure. Source tests cover two scalar-width plans and schemas 11/16,
fixed grids, represented scales, wide/negative coefficients, CTE, mutation and
persistent local storage. Dialect tests additionally cover both signed minima,
int32 scale extrema, malformed recipes and carrier overflow. The source spelling
of a decimal signed-minimum initializer still lacks upstream frozen CTE facts;
only its already-typed dialect pair is covered by the signed-minimum lowering test.
See current governance verification for exact commands/results.

## 44. Recommendations for Package 21

1. Reuse `ResolvedNumericConversionPlan` and the proven-exact CTE path for
   decimal ↔ float. Do not add a second classifier.
2. Add decimal and unit leaves to `StaticInitializer` and `sec.static.global`.
   MD-150 unit-bearing lowering and repository acceptance remain separately tracked.
3. Carry an explicit `RoundingMode` (MD-047) in the plans instead of
   defaulting to nearest-even.
4. Build further P21 integration on the canonical P20 contracts installed
   2026-12-13; preserve the exactness/explicit-rounding and error boundaries.

## 45. Acceptance matrix (§ 93, P20-36)

Status values:

- **met:** the criterion holds with the evidence cited.
- **deviation:** the criterion is reconciled with a later authority
  (§ 4, § 43).
- **partial:** part of the criterion holds; the rest is open.
- **not run:** the required run has not been done.

| # | Criterion | Status | Evidence |
|---|---|---|---|
| 1 | baseline e0af215 + P18/P19 chain | deviation | § 1; current checkout is the baseline |
| 2 | previous regressions green | met | § 3 |
| 3 | float/numeric sync applied | met | § 4; P20-03 installed 2026-12-13 |
| 4 | NumericConversionError in core | deviation | § 7; ConversionError (MD-012) |
| 5 | Semantic IR float amendment applied | met | canonical §§ 58–59, 124, installed 2026-12-13 |
| 6 | schema-v16 rulebook installed | met | `sec_mlir_dialect_v16.md` |
| 7 | lowering-v16 rulebook installed | met | `sec_mlir_lowering_v16.md` |
| 8 | binary32/binary64 format facts | met | § 8 |
| 9 | nearest-even policy | met | §§ 8, 16 |
| 10 | no fast-math | met | § 16 |
| 11 | no denormal flush | met | § 16 |
| 12 | direct literal rounding | met | § 9 |
| 13 | no f64 intermediate for f32 literal | met | §§ 9–10 |
| 14 | const.float → arith.constant | met | § 11 |
| 15 | add/sub/mul/div/rem | met | §§ 12–13 (rem: deviation 3) |
| 16 | compare predicates | met | § 14 |
| 17 | ONE → UNE fix | met | § 15 |
| 18 | properties | met | § 18 |
| 19 | Abs/Min/Max/Clamp | met | § 21 |
| 20 | classification | met | § 19 |
| 21 | Floor/Ceiling/Truncate/Round | met | § 20 |
| 22 | ResolvedNumericConversionPlan | met | § 22 |
| 23 | exact/checked conversion ops | met | §§ 23–24 |
| 24 | conversion error mapping | deviation | § 29; ConversionError |
| 25 | float narrowing exactness | met | § 27 |
| 26 | int → float 128/256 | met | § 35 |
| 27 | float → int checked | met | § 26 |
| 28 | float → bool | met | § 28 |
| 29 | try/local handlers | met | § 29 |
| 30 | float verifier registered | met | § 31 |
| 31 | conversion verifier registered | met | § 32 |
| 32 | checked conversion lowering | met | § 24 |
| 33 | float core lowering | met | §§ 19–21 |
| 34 | constant-fold parity | met | § 34 |
| 35 | target capability checks | met | § 33 |
| 36 | SquareRoot deferred | met | § 37 |
| 37 | decimal deferred to P21 | met | § 37 |
| 38 | no LLVM dialect required | deviation | § 43(5); Arith output tested |
| 39 | check-sec-mlir | met | § 40 |
| 40 | go test ./... | not run | § 41; P20-35 |
| 41 | legacy paths operational | deviation | MD-101 one track |

Totals over the 41 criteria:

- 35 met;
- 5 deviation;
- 0 partial;
- 1 not run.

## P20-35 acceptance attempt — 2026-12-14

The complete repository suite was attempted with `SEC_MLIR_BIN` pointing to
`build/sec-mlir/bin`, `-p 4 -count=1 -timeout=300s`. It is not green: 51
packages passed, four regression packages failed, and compiler and LSP each
reached 300 seconds. Their active tests were TestAnalyseLifetimeDepthCLI and
TestAllocationConsumerParity. The full main Sema suite now passes (59.806s),
as do IR, emission, formatting, parsing and traceability. A misplaced,
logging-only root formatter experiment had blocked the first attempt;
it was removed, with asserting snapshot coverage retained in the formatter.

Successful user method selection now clears earlier speculative fallback
metadata. This fixes UserText's erroneous whole-value parameter demand and
prevents tooling from identifying that chosen ToString as a compiler fallback.
The regression tests cover all analysis depths. The impl/unit tests now accept
current parser-phase rejection instead of requiring invalid syntax to pass.
Rule references were added to nineteen existing semantic helpers, two stale
baseline entries removed, and completed LT-B3c matrix rows linked to their
actual defer regressions. Traceability passes without baseline additions.

Follow-up nominal, buildinfo and interfacecatalog regressions now pass focused
and race checks. Their fixtures preserve lifecycle ownership and use wildcard
patterns for intentionally unobserved values; known selector metadata is kept
separate from a successful call target. The remaining typecompatibility matrix
still discards an unresolved Task owner. That fixture and complete compiler/LSP
acceptance remain open. No P20 point was closed, subdivided or moved merely to
reduce counts (Remaining 2, Partial 1). No physical provider or unit-quantity
support is claimed by this acceptance work.

## P20-35 closure — 2026-12-22

The complete repository run of 2026-12-22 covered 55 packages. All 833
`cmd/lsp` and 703 of 707 `cmd/compiler` test functions passed, none skipped;
`go vet ./...` was clean and lit passed 387 of 387. The four failures analyse
`sec/stdlib` and `sec/platform` sources, which are not a compile target yet:
`TestCompilerLoadsIOWriteSeekAndDirectoryAPIs`,
`TestCompilerLoadsIOReadFileIntoAPI`,
`TestTemporalArithmeticErrorKeepsCoreIdentity` and
`TestStringMaterializationConsumers` (`url`, `io`).

The owner accepted P20 without those four on 2026-12-22, which closes P20-35
and the P20 checklist. The run was not completely green; the four tests stay
in the repository and pass when the sources are updated. Statements above that
P20-35 is open describe their own dates.
