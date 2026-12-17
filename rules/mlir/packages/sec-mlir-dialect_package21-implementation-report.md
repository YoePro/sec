# SEC-MLIR-P21 Implementation Report — Exact Decimal Semantic Operations

> See the [live implementation ledger](../../../governance/lowering.yaml)
> (`lowering.sec-mlir-package21`) and the work list `package21-todo.md`.

- Status: complete implementation report (P21-41, 2026-12-17). Sections 1–4
  are the 2026-12-16 baseline (P21-01..04) and keep their original wording;
  the per-step sections follow; the § 43 contract section at the end is the
  ordered summary.
- Package specification: `rules/mlir/packages/sec-mlir-dialect_package21.md`
- Work list and acceptance evidence: `package21-todo.md`
- Governance owner: `lowering.sec-mlir-package21` in `governance/lowering.yaml`

Package 21 is **partial**: gates A and B are met (P21-38/39), and the
open work is the `lowering.sec-mlir-package21` remaining list (§ 43 section
below). The baseline sections record:
- the snapshot;
- the state of the predecessor packages;
- the baseline test runs;
- the normative reconciliation that later P21 steps build on.

Schema 17 is not installed. The emitter writes schemas 11–16, and the dialect
accepts schemas 1–16.
*(Baseline 2026-12-16. Since P21-25 the dialect accepts 1–17 and the emitter
writes 11–17 on request.)*

## 1. Repository snapshot (P21-01)

The work is built on `84a2ec9f` plus the uncommitted working tree:
- 70 changed entries;
- 34 of them untracked.

The uncommitted entries are concurrent P19/P24 work by Claude and Codex
(Arena dependencies, allocation contexts, the layout table, projection models
and the obligation ledger). P21 work so far adds only:
- this report;
- dated reconciliation notes in the P21 package texts (§ 4);
- one Sema regression test (§ 4.3).

| Tool | Version |
|---|---|
| Go | go1.26.8 linux/amd64 |
| LLVM/MLIR | 24.0.0git, `/home/jonas/mlir/llvm-project` at `252f31a6893b`, assertions build |
| Clang | Ubuntu clang 21.1.8 (link step only; interim out-of-process tool) |
| `SEC_MLIR_BIN` | `$PWD/build/sec-mlir/bin` (`sec-mlir-opt`, `sec-mlir-apint-differential`) |
| lit | `/home/jonas/mlir/llvm-project/build/bin/llvm-lit` on `build/sec-mlir/test` |

The 2026-10-18 inventory in `package21-todo.md` was taken at `831f6e1`. It is
history only.

## 2. Predecessor matrix P15–P20 (P21-01)

Counts are from the package TODO lists on 2026-12-16.

| Package | Schema | TODO state | Executable state |
|---|---|---|---|
| P15 places/references | 12 | 76/76 done | emitted and verified |
| P16 slices | 12 | 58/58 done | emitted and verified |
| P17 ownership/cleanup | 13 | 64/64 done | emitted and verified |
| P18 dynamic arrays | 14 | 47/47 done | emitted and verified |
| P19 Arena/allocation contexts | 15 | 40/40 done | emitted and verified |
| P20 binary floats/conversions | 16 | 38/39 done | emitted and verified; P20-35 (complete repository suite) open |

`emissionSchema` admits output schemas 11–16, and `SecDialect.cpp` accepts
`sec.dialect_version` 1–16. The canonical dialect and lowering books
incorporate the normative modules v13–v16, installed 2026-12-13 for P20-03.

Schema 16 is executable, so the order in P21 § 1 holds.

P20-35 is the only open predecessor item. It is a full-repository acceptance
run whose known failures (`governance/lowering.yaml` P20-35 entry) are outside
decimal work. It does not block P21's Sema and Semantic IR steps. Schema-17
installation (P21-25) needs the acceptance of every predecessor.

The decimal work already credited in governance is:
- Sema operators, core members and conversions;
- the Semantic IR `decimal.binary-checked`, `decimal.neg-checked` and
  `decimal.compare` operations;
- their Sec MLIR emission as `sec.decimal.*` under the current schema.

These are the foundation that the P21 steps extend. They do not mean that
schema 17 is installed.

## 3. Predecessor regression baseline (P21-02)

All runs below are from 2026-12-16 with `GOTMPDIR=$HOME/.cache/gotmp`,
`SEC_MLIR_BIN=$PWD/build/sec-mlir/bin` and `-count=1`. All of them pass.

| Command | Result |
|---|---|
| `go test -p 4 ./internal/sema/... ./internal/ir/semantic ./internal/lowering/... ./internal/traceability ./internal/layout` | all 21 packages ok (Sema 56.3s, typecompatibility 37.8s, Semantic IR 17.5s, emitter 40.4s) |
| `go vet ./internal/sema/... ./internal/ir/semantic ./internal/lowering/...` | clean |
| `llvm-lit -q build/sec-mlir/test` | 335 discovered, no failures |
| `go test ./cmd/compiler -run 'Decimal\|Rounded\|Unit\|NumericConversion\|CheckedConversion\|Fixed'` | ok (126.3s) |
| `go test ./cmd/lsp -run 'Decimal\|Rounded\|Scale'` | ok (40.7s) |

The decimal-relevant predecessor controls showed no failures, so there was no
pre-existing failure to separate from P21 work.

The complete repository suite is P20-35 and was not run here. Its recorded
failures (`governance/lowering.yaml`, P20-35 entry) are outside these
subsets. They include:
- `TestMatchFieldPatternsAndGuardedArithmeticEmitVerifiedSecMLIR` (a Sema
  match-arm type error);
- `sec/stdlib` sources;
- LSP presentation.


## 4. Normative reconciliation (P21-03, P21-04)

### 4.1 Canonical owners (P21-03)

All three P21 decision gates were decided on 2026-10-28:
- D1 is MD-066;
- D2 is MD-067;
- D3 is MD-068.

Their semantics live in the canonical books below. The P21 package, sync,
Semantic IR, dialect-v17 and lowering-v17 documents are package snapshots.
Where they differ, the canonical owner wins.

| Concern | Canonical owner | State |
|---|---|---|
| Decimal types, signed `int32` scale, literal scale | `rules/types/types.md` "Decimal scale" | MD-066 incorporated |
| Operator scale selection, division rounding, zero divisor | `rules/foundations/operators.md` "Decimal arithmetic" | MD-066 incorporated |
| Core members, `Scale` getter and `try set`, decimal128 mirror | `rules/library/core-library.md` §§ 10.1–10.7 | MD-066 and MD-068 incorporated |
| Operator errors: `ArithmeticError` with `ScaleOverflow`, `PrecisionExhausted` | `core-library.md` § 20.1, `errorhandling.md` § 3.4, `sec/core/error.sec` | MD-067 incorporated; five variants declared |
| Checked-conversion error `ConversionError` | `types.md` § 25.3(5), `sec/core/error.sec` | MD-012; no `NumericConversionError` |
| Explicit rounding, one rounding | `units.md` § 22.5(3), § 30(1); `types.md` § 25.3 | MD-047 |
| Target-sized plain float | `types.md` § 25.1(2); MD-014 correction § 6 | implemented by P20 |
| Decimal carriers `{i64,i32}` / `{i128,i32}` | `rules/memory/layout.md` | P24 resolver uses them |
| Runtime checks and the `DivisionByZero` panic | `rules/errors/runtime_checks.md` | incorporated |
| Semantic IR decimal plans | `rules/compiler/semantic_ir.md` §§ 58(6)–58(7) | incorporated |
| Sec MLIR schema 17 | `rules/mlir/dialect-versions/sec_mlir_dialect_v17.md`, `sec_mlir_lowering_v17.md` | proposed; not incorporated into the canonical books until P21-25 |

No canonical book was overwritten with package text. The canonical dialect and
lowering books keep v13–v16 as their incorporated modules. v17 joins them only
when schema 17 is installed.

### 4.2 Stale package wording corrected (P21-04)

Each correction is a dated "*Updated 2026-12-16 (P21-04)*" note. The earlier
text stays in place as history.

| Document | Stale wording | Current authority |
|---|---|---|
| package21 § 3 | int64 coefficient, `int`/`uint8` Scale, `ToString() string`, schema 11 | `*big.Int` coefficient and `int32` scale; `CKM-DECIMAL(128)-SCALE: int32`; `Result[string, StringError]`; schemas up to 16 executable |
| package21 §§ 9, 23 | `NumericConversionError`, `NotFinite` | `ConversionError`, `ConversionError.NonFinite` (MD-012) |
| package21 § 10 | rounding contract without decision reference | MD-047; decimal division is the single MD-066 § 5 exception |
| package21 § 40 | "keep legacy lowering operational" | one track (MD-101); explicit unsupported diagnostics |
| Semantic IR decimal §§ 4, 7 | `NumericConversionError`, `NotFinite` | `ConversionError`; P20 `numeric.convert-*` family |
| dialect v17 § 10 | P20 `NumericConversionError` identity | `core::ConversionError` as in schema 16 |
| decimal sync § 4 | `NumericConversionError` "subject to synchronization" | the synchronization is complete: `ConversionError` |
| package21.yaml | bugs B1–B5 without status; "legacy regression" | `status_2026_12_16` per bug; "one-track regression (MD-101)" |

MD-014, the target-sized float, was already correct in package21 § 38,
dialect v17 § 10 and sync § 9.

### 4.3 Implementation check of the reconciled facts

- **Observed bugs:**
  - B1 (int64 coefficient) is fixed.
  - B2 (Scale result type) is fixed; Sema accepts `try value.Scale = s`,
    while its Semantic IR and lowering remain (MD-066 § 2(4)).
  - B3 (`ToString` signature) is fixed.
  - B4 (binary64 float) was fixed by P20.
  - B5 (`NumericConversionError`) is superseded by MD-012.
- **Conversions:** Sema's checked decimal conversion plans
  (`numericConversionFailures`) use only `ConversionError` variants:
  - float → decimal: `NonFinite`, `PrecisionLoss`;
  - decimal → float or integer: `OutOfRange`, `PrecisionLoss`;
  - decimal128 → decimal: `PrecisionLoss`.

  Plain `float` resolves to the plan's width.
  `TestCheckedDecimalPlatformFloatConversions` (new; 32- and 64-bit plans)
  checks both the variants and the binary32/binary64 result width. This
  closes the governance remaining item "stage 1 remainder: ConversionError
  mapping … and P20 MD-014 target-sized float width in decimal/float
  conversion plans".
- **Rulebook publication:** `go run ./cmd/yamlstatus books --check` validates
  117 rulebooks and 134 static files after the edits.

## P21-16 — exact conversion infrastructure (2026-12-16, Codex takeover)

Owner moved Codex from P19 to P21 while Claude rests. This completes the existing
P21-16 task, not P21-15's detached ResolvedDecimalConversionPlan publication.
The selected work consumes the existing canonical conversion and rounding paths;
it introduces no source API, error enum, schema or physical decimal backend.
Local main/HEAD was 84a2ec9fdb69138bbb744321f7650ca420a31df2.

Explicit m-literals now undergo exact primitive constant-domain validation under
ordinary and protected conversions. Unsuffixed literals retain their independent
shaping rules: float32(0.1) may shape, whereas float32(0.1m) must reject lost
precision. int(1.5m) rejects PrecisionLoss; huge integral values reject OutOfRange.
The failure classification preserves the existing canonical ConversionError
priority and exact integer domains, including the 128/256-bit families and plain
int/uint under the selected plan. Runtime-dependent inputs retain checked guards.

Rounded decimal conversion computes its exact affine unit transform, then rounds
once. Normal scales use bounded rational arithmetic. Extreme positive scales
compare a signed infinitesimal with rational integer/half-integer boundaries;
extreme negative scales use a rigorous magnitude bound against the target and
offset. No exponent-sized powers, host float approximation, pre-transform
rounding or printing of exponent-sized integer diagnostics is required. An
unavailable proof remains a runtime check; it never becomes a rounded constant.
Invalid literal scales cannot fall back to unbounded rational materialization.

Quantity coordinates are retained compactly in an independent Symbol field.
Only explicit conversion consumes them; ordinary decimal operator folding never
uses raw coordinates before unit normalization. An initial broader implementation
violated that separation and TestUnitQuantitiesInSemanticIR caught it. The final
implementation restores the existing IR operation/normalization behavior. Signed
quantity expressions also retain their exact coefficient. Previously transformed
unit bindings reuse their saved transformed rational rather than their old raw
coefficient; mutable/volatile bindings provide no constant proof. Invalid rounded
conversions invalidate prior checked/rounded facts before returning a diagnostic.

Tests cover every active integer carrier on planless/32/64-bit analysis; signed
extreme legal scales, invalid scale spellings, exact/lossy binary conversion,
ordinary and protected calls, explicit selected rounding, signed unit values and
compact immutable quantity bindings. 144 independent rational oracle cases each
compare a 4097-scale exact rational with the bounded shortcut and repeat at the
int32 scale maximum (288 comparisons), across six modes, signed factors, zero,
integer/half/non-half offsets. Existing unit IR tests guard against accidental
coordinate folding. Wide accepted values include int256(1e76m)/uint256(1e77m).

Accounting: package21-todo unchecked 26 -> 25 (P21-16 complete). The canonical
P21 integration still has 6 implemented/3 remaining/0 partial: its existing
conversion-infrastructure row is updated rather than adding an Implemented slice.
The three broader Remaining entries are not closed by this task. P21 stays partial;
P21-15 remains open. No P19 changes or further work on MD-167.

Validation (final): full Sema 60.955s/IR 15.727s; focused race Sema 2.175s,
native-enabled secmlir subset 2.480s, compiler subset 130.145s and LSP subset
48.450s; vet and traceability 0.469s pass. Ledger zero problems/47 fragments,
all 45 P21 paths exist, fmt/diff clean. Earlier failures (unit-coordinate folding
and signed quantity extraction) were fixed before these final passes. Full
repository/lit/physical decimal execution were not run. No schema/C++/sec/manual/
MCP/P19 change, new MD, manual /tmp files or commit. Existing Claude probe test
is preserved; no other working-tree changes were reverted.

## P21-15 — detached conversion publication (2026-12-16, Codex takeover)

HEAD checked before work: 84a2ec9fdb69138bbb744321f7650ca420a31df2.
The owner transferred unfinished P21-15 while Claude rests; P19 is untouched.

Sema records ResolvedDecimalConversionPlan at the two existing conversion
producers. The public query clones stored records and does not infer, resolve,
parse tokens, classify failures or populate caches. Analyze clears the store;
a failed re-inference removes its old record. Ordinary callable results and
one-argument untyped literal shaping do not become typed decimal conversions.
Explicit RoundingMode conversions of unsuffixed literals retain their plan.

The record includes source/target identities, selected integer/float widths,
plan width, coefficient and scale widths, canonical layout requirement and
selected layout-plan identity, source locations, exact rational or compact
coefficient/scale source facts, canonical ConversionError variants in order,
proof/guard classification and approved exact-or-fail policy. Rounding records
retain the resolved mode, exact affine factor/offset before one rounding and
final rounded integer/range. Fixed-scale constant construction retains its
already checked output pair. Unresolved platform floats have no invented finite
constant or host format. All mutable numeric/unit/contract facts are detached.

This publishes the independently specified conversions; it does not claim their
physical implementation. Existing nonidentity exact-unit conversions without a
resolved coordinate guard and runtime decimal/named predicate boundaries remain
explicit Unavailable records. Their source/target units, affine coordinates and
contracts remain visible, and they cannot become exact proofs. Rounded and
generic named constructions lacking resolved predicates also retain the boundary.
There is no new source rule, decision request, error type, schema or runtime API.

The tests exercise 78 primitive pairs across planless/32/64 and interactive,
standard/deep analysis (702 matrix cases), canonical failure order, every active
integer family, decimal widening/narrowing and binary/boolean directions.
Independent cases cover int256 results beyond host int64, int32-maximum compact
scale, exact binary32 values, unit conversion before rounding, unsuffixed explicit
rounding versus literal shaping, fixed-scale output pairs, runtime contracts,
missing coordinate guards, snapshot mutation, read-only queries, reanalysis,
failed re-inference, invalid calls and ordinary decimal-returning functions.

Files changed in this task:
- internal/sema/decimal_conversion_plan.go (new model/record/query/snapshots)
- internal/sema/decimal_conversion_plan_test.go (new conformance tests)
- internal/sema/analyzer.go (store and analysis reset; prior edits preserved)
- internal/sema/analyzer_inference.go (two producer hooks)
- package21-todo.md (existing P21-15 completed)
- governance/lowering.yaml (existing conversion row, paths and validation)
- this report and mlir/compiler-packages-handoff.md.

Accounting: P21 checklist unchecked 25 -> 24. Canonical P21 remains
6 implemented / 3 remaining / 0 partial; lowering.yaml remains 721 / 84 / 7.
The existing conversion row is enhanced, with no manufactured Implemented row.
The broad Remaining entries continue to own materialization/schema acceptance.
No sec/, manual/, MCP, P19, C++ or schema changes, new MD, manual /tmp files or
commit. Existing Claude probe and concurrent changes are preserved.

Validation: full Sema 55.847s and Semantic IR 15.578s; traceability 0.522s;
final focused race Sema 2.529s and vet pass; native-enabled secmlir decimal/
rounded/unit/numeric subset 2.122s, compiler decimal/rounded/numeric subset
104.198s, LSP decimal/rounded/scale subset 46.471s. Focused cases also validate
that one-argument float32(0.1) is literal shaping while int(1.5, mode) publishes
its rounding plan, and planless platform float has no guessed finite constant.
Governance: zero problems in 47 fragments, 48 valid P21 paths, canonical fmt and
git diff --check pass. main and HEAD both match the recorded SHA. Full repository,
lit and physical decimal execution acceptance were not run.

## P21-19 — mirrored decimal public API and LSP (2026-12-16)

main/HEAD verified: 84a2ec9fdb69138bbb744321f7650ca420a31df2.
The decimal128 trusted-core declarations and compiler-known inventory already
exist. The missing integration was signature help: the LSP projected only
RawPtr compiler-known methods, so decimal/decimal128 methods supplied no help.

The shared Sema decimal descriptor now publishes typed parameter facts and its
trailing optional-parameter count. LSP consumes those facts to display each
approved arity, select the arity being edited and label scale/mode/operand
parameters. There is no signature-string parser or separate LSP API catalog.
Fixed-scale nominal Min/Max/Clamp parameters retain the nominal identity, as do
their resolved results. Semantic call validation, canonical IDs, property syntax
and synthetic navigation identity are unchanged.

The complete MD-068 inventory is checked: 24 compiler-known names per carrier
(six properties and 18 method names), mirrored operand/result signatures,
canonical error types, optional overloads and synthetic documentation. LSP tests
cover all methods and optional signatures on both types, completion/hover/
synthetic navigation for every compiler-owned name, real-source navigation and
signature help for all three ToString overloads, wrong mode type, incomplete
second arguments, zero-argument overload selection, nominal operands/results
and refusal to invent a callable Scale property. An initial audit assertion
incorrectly required synthetic comments to touch the signature with no blank
separator; the audit now checks that documentation precedes the signature.
The synthetic renderer and source comment rules were not weakened or changed.

Changed files:
- internal/sema/decimal_core.go (shared parameter projection)
- internal/sema/compiler_known_members.go (optional-arity presentation fact)
- internal/sema/decimal_api_parity_test.go (new inventory conformance test)
- cmd/lsp/decimal_signature.go (new focused projection)
- cmd/lsp/signature_help.go (dispatch from recorded compiler-known member)
- cmd/lsp/decimal_members_test.go (complete surface, overload and recovery tests)
- package21-todo.md, governance/lowering.yaml, this report and the handoff.

Validation: full Sema 67.653s, Semantic IR 18.342s, traceability 0.624s;
TestDecimalPublicAPIParity 0.004s; all-method signature help 53.389s; full public
surface navigation/recovery 189.780s; RawPtr signature/safety regression subset
115.703s; go vet ./internal/sema ./cmd/lsp passes. Governance has zero problems
in 47 fragments, 53 valid P21 paths and canonical formatting; diff check passes.

Accounting: existing P21-19 closes, package21-todo unchecked 24 -> 23. Canonical
P21 remains 6 implemented / 3 remaining / 0 partial; its existing implementation
row is enhanced, with no manufactured Implemented row. API declarations and
editor support are complete under this task; member evaluation, ToString body
formatting and physical decimal/schema acceptance retain their existing tasks.
P21-17 is still open, not divided or claimed complete. No new decision required.
No sec/, P19, manual/, MCP, C++ or schema changes, commit or manually created
/tmp file. Existing shared work and Claude probe are preserved. Full repository,
full LSP, native compiler, lit and physical decimal execution were not run here.

## P21-20 — detached operator/member facts (2026-12-17, Codex)

HEAD checked: 989c5f50f413ebedda3f9f1110ea64f039946d81. Read Claude's MD-169
release and P21-17/18 reservation before integration. Codex stayed outside the
reserved IR/emitter/operator implementation files. A tentative setter hook was
removed from decimal_scale_setter.go; the final hook lives in analyzer.go.
Claude's probe deletion and rescale/native fixture changes are preserved.

ResolvedDecimalOperatorPlanOf and ResolvedDecimalMemberPlanOf now read recorded
snapshots. Production captures facts while source scopes and canonical resolved
operator/member/assignment facts exist. Queries never infer, reparse tokens,
resolve layout, revisit a scope or populate a cache. Analyze clears the stores;
failed inference/assignments invalidate their records. Both record and query
boundaries clone arbitrary-precision values, nested result/reference types,
nominal/unit contracts, fixed-scale coefficient-grid checks and effect slices.

Operator coverage includes unary identity/negation, arithmetic, comparisons and
compound assignments. The records retain exact compact operands/results, source
order, copy classification, source/layout identity, approved D1 policy ID,
preferred scale, rounding/remainder behavior, canonical ArithmeticError identity
and constant/runtime guard classification. Constant evidence does not erase the
producer's runtime/source-try contract. Effects describe ordinary failure
obligations before enclosing try handling, not a second call-graph summary.

Member coverage includes every approved property/method, explicit or default
rounding modes, fixed-scale nominal construction/selection checks and accepted
Scale writes. Runtime RoundingMode operands remain explicit arguments rather
than becoming default modes. The first implementation incorrectly invoked an
inference/validation helper for that metadata; focused tests caught its extra
diagnostic and it was replaced with the existing read-only resolved-enum fact.
Ordinary methods retain selected declaration identity and unknown call-graph
effects rather than acquiring invented compiler IDs. Scale setters record
transactional receiver mutation and, for compound writes, the canonical int32
operator used before rescaling. No arithmetic/scale/precision rule is changed.

Changed files (Codex only):
- internal/sema/decimal_operation_plans.go (new model/producers/queries)
- internal/sema/decimal_plan_snapshots.go (new detached snapshot helpers)
- internal/sema/decimal_operation_plans_test.go (new conformance coverage)
- internal/sema/analyzer.go (stores/reset and assignment completion hooks)
- internal/sema/analyzer_inference.go (final expression publication hook)
- package21-todo.md, governance/lowering.yaml, this report and the handoff.
No final change to decimal_scale_setter.go. No IR/C++/emitter/native fixture,
sec/, manual/, MCP, missing-decision or schema edits belong to this Codex task.

Tests cover 36 operator forms across planless/32/64 and interactive/standard/
deep analysis (324 cases), 27 member/write forms on both carriers, compact
scale-bearing constants and scoped bindings, named contracts, ordinary method
identity, dynamic enum arguments, compound setter operators, failed inference,
invalid writes, nil/unknown queries, query purity, reanalysis and mutation of
returned big integers/types/grid checks. An initial ordinary-method fixture
incorrectly extended a primitive outside trusted core; it now uses a valid
named decimal type, preserving the existing impl restriction.

Accounting: Codex closes existing P21-20 (21 -> 20 unchecked at closeout).
Claude independently closed P21-17/18, so today's combined checklist is 23 -> 20.
Canonical P21 is 7 implemented / 3 remaining / 0 partial and lowering.yaml is
722 / 84 / 7. Codex enhanced the existing implementation row, without adding an
Implemented slice. MD-169 remains open; no new decision was needed for P21-20.
IR adoption of the new plans remains P21-23. Plan publication itself does not
establish physical execution acceptance. No manual /tmp files or commit.

Validation: final full Sema 49.912s and traceability 0.444s; full Semantic IR
23.269s; focused race Sema 1.610s and vet pass; LSP Decimal/Rounded/Scale subset
300.261s; native decimal host fixtures and 32-bit LLVM emission subset 63.165s.
All completed successfully with the shared P21-17/18 work present. Ledger:
0 problems/47 fragments, 62 valid P21 paths, canonical fmt and diff check pass.
Full repository and lit were not run. The native tests validate the existing
compilation track; the new query APIs are not yet IR inputs (P21-23).

## P21-21/22 — oracle-verified arithmetic and decimal core members (2026-12-17, Claude)

**P21-21.** `internal/testsupport/decimal_oracle.go` is an exact rational
reference written independently of `internal/sema/constant`: exact results
enumerate the legal scales nearest the preferred scale, quotients search the
finest fitting scale ≥ 0 with nearest-even rounding (a tiny quotient is a
rounded zero at scale int32.Max), and classification puts PrecisionExhausted
before ScaleOverflow (MD-066 §§ 3–5, MD-067 § 7). The constant engine matches
it on 12000 generated cases (64- and 128-bit coefficients, scales −24..30) and
the native code on 320 (`TestDecimalArithmeticMatchesOracleNatively`, decimal
and decimal128). The native run found a negative decimal128 m-literal argument
built at the 64-bit operand type; signed decimal literals now lower from the
literal plan at the contextual type.

**P21-22.** `decimal.compare` was already mathematical. Plain-receiver core
members lower from `ResolvedDecimalMemberPlan` (`internal/ir/semantic/decimal_core.go`):

| Member | Semantic IR | Sec MLIR | Failure |
|---|---|---|---|
| IsZero/IsPositive/IsNegative | decimal.compare with 0 | sec.decimal.cmp | — |
| IsInteger | decimal.integral truncate + compare eq | sec.decimal.integral | — |
| Sign | compares, -1/0/1 join | sec.decimal.cmp | — |
| Min/Max | strict compare, receiver wins ties | sec.decimal.cmp | — |
| Clamp | min > max check, then selections | sec.decimal.cmp | RangeError.InvalidRange |
| Floor/Ceiling/Truncate/Round | decimal.integral | sec.decimal.integral | — |
| Normalize | decimal.normalize | sec.decimal.normalize | — |
| Abs | decimal.abs | sec.decimal.abs | OverflowError.Overflow |
| RoundTo(scale[, mode]) | decimal.round-to | sec.decimal.round_to | PrecisionError.PrecisionExhausted |
| Rescale(scale) | decimal.rescale | sec.decimal.rescale | PrecisionExhausted / PrecisionLoss |

The four new MLIR ops have ODS verifiers (plain decimal operand and result of
the same type, si32 scale, a canonical rounding kind) and SecToLLVM lowerings
in `Decimals.cpp`. Fixed-scale receivers (MD-049 § 12(7) plans), named
receivers, a runtime RoundingMode argument and ToInt*/ToFloat* (P21-29) are
named unsupported boundaries; they stay in governance
`lowering.sec-mlir-package21`.

Tests: `TestDecimalOracleMatchesRulebookExamples`,
`TestEvaluateDecimalMatchesIndependentOracle`,
`TestDecimalArithmeticMatchesOracleNatively`, `TestDecimalCoreMembersLower`,
`TestDecimalCoreMemberBoundaries`, `decimal-core-members.mlir`, five new
`invalid-decimal-ops.mlir` cases, `testdata/build/native/decimal_core_members.sec`
(native exit 42; also in the armv7 emission plan). Accounting: package21-todo
20 → 18 unchecked; lowering.yaml remaining unchanged at 84 (the stages 6-9
item shrank), implemented 722 → 724.

## P21-23 — Semantic IR member and conversion plans (2026-12-17, Claude)

Every decimal core member now reads its receiver's plain carrier (a named
receiver through `named.convert`). The fixed-scale T members follow the Sema
`FixedScaleMemberPlan` (MD-049 § 12(7)):

- Min, Max and Clamp select one of their T operands unchanged.
- Floor, Ceiling, Truncate and Round are placed exactly on T's grid with
  `decimal.rescale`. A coefficient that does not fit reaches the
  `fail.arithmetic` endpoint with `precision-exhausted`.
- An unproven result runs T's contract checks (ContractFailure panic, or the
  routed contract point under try).
- Abs keeps the scale.
- Normalize, RoundTo and Rescale return the carrier.

A runtime `RoundingMode` argument compares against the enum cases in
declaration order and runs exactly one fixed-mode rounding.

`ResolvedDecimalConversionPlan` lowers as follows (`internal/ir/semantic/decimal_conversion.go`):

| Conversion | Semantic IR / Sec MLIR | Failures |
|---|---|---|
| integer → decimal/decimal128, decimal ↔ decimal128 | `decimal.convert` / `sec.decimal.convert` | none (proven) or PrecisionLoss |
| decimal → integer, `ToInt*()` | `decimal.to-integer` truncate | OutOfRange, then PrecisionLoss |
| `ToInt*(mode)` | `decimal.to-integer` by mode (runtime mode dispatched) | OutOfRange |
| decimal → bool | `decimal.compare ne` with zero | none (types.md § 9.1) |

`sec.decimal.convert` is new. It has a verifier, a SecToLLVM lowering (exact
value at the nearest exact scale to the source scale) and scalar-layout
registration for target-sized integer sources. `sec.decimal.to_integer`
accepts the exact `[OutOfRange, PrecisionLoss]` form with mode `truncate`.
Named targets, contract checks and unit transforms keep their existing owners.
Decimal↔binary-float conversions and `ToFloat*` stay named boundaries, tracked
under P21-29.

P21-24 was rechecked: the new paths consume candidates only on their success
edges.

Tests:

- IR: `TestDecimalRuntimeModeAndToInt`, `TestDecimalFixedScaleMembers`,
  `TestDecimalExplicitConversions`, and `TestDecimalCoreMemberBoundaries`
  (now only binary-float boundaries).
- lit: new cases in `decimal-core-members.mlir` and `invalid-decimal-ops.mlir`.
- Native: the fixtures `decimal_conversions.sec` and
  `decimal_fixed_scale_members.sec`, and the `member-contract`/`member-grid`
  panic cases.

Accounting: package21-todo 18 → 17 unchecked. lowering.yaml remaining is
unchanged at 84 (the stages 6-9 item shrank again); implemented 724 → 725.

## P21-25/26 — schema 17 and the named decimal verifiers (2026-12-17, Claude)

**P21-25: schema 17 is installed as an explicit schema.**

- The schema-16 reconciliation (P20-36) is closed. The dialect now accepts
  `sec.dialect_version = 17`.
- The emitter writes schema 17 only when it is requested
  (`EmitOptions{DialectVersion: 17}`). The emitter supports schemas 11 to 17.
- The default emission schema does not change before P21 is accepted
  (dialect v17 § 1). P20-35, the full repository suite, is still open in P20.
- Schemas 11–16 still admit the decimal operations (v17 § 13(5)).
- Existing decimal type identities are reused; no type is redeclared.
- The § 4 operation names map to the implemented spellings, listed in v17
  § 13(8).
- `sec.const.decimal` now also rejects a coefficient that does not fit the
  signed 64-bit or 128-bit coefficient.
- The tests that probe an unknown schema now use 18 instead of 17.

**P21-26: the named passes.** They are implemented in
`mlir/lib/Analysis/VerifyDecimals.cpp`.

| Pass | What it rejects |
|---|---|
| `--sec-verify-decimal-values` | A decimal value converted to or from a binary float. Any change of decimal kind outside `decimal.widen` and `decimal.convert`. |
| `--sec-verify-decimal-guards` | A checked candidate used outside its success edge. Failure reasons used outside the failure edge. A candidate forwarded through `cf.br` without its failed flag. |
| `--sec-verify-decimal-conversions` | Narrowing, or an integer source wider than the coefficient, without a `PrecisionLoss` check. A `failures` list without one reason per failure. A conversion with no branch on its failed flag. Reason tests out of priority order. A failure edge that does not construct the matching `core::ConversionError` variant. |

The remaining § 33 checks stay in the op verifiers:

- coefficient and scale validity;
- unapproved D1/D2 policy attributes;
- reason/failed parity;
- operand types.

The passes were first run on real compiler output. That exposed two false
positives, both fixed:

- `sec.call.*` operations were treated as kind changes;
- reasons passed on the guarding branch's failure operands were flagged.

After the fixes, the MLIR of all 12 native decimal fixtures passes all three
passes.

Tests:

- lit: `Analysis/decimals.mlir` (positive, schema 17) and
  `Analysis/invalid-decimals.mlir` (10 negative cases).
- Go: `TestSchema17DecimalVerifiers` emits schema 17 and runs all three
  passes on the output.

Verification:

- lit: 338 tests discovered, none failed.
- `go test ./internal/lowering/... ./internal/ir/semantic ./internal/traceability`
  passed.
- vet is clean.
- The compiler subset `Decimal|Fixed|Rounded|Money|Scale` passed (184.8s).

Accounting:

- package21-todo: 17 → 15 unchecked.
- lowering.yaml: remaining is unchanged at 84; the stages 6-9 item no longer
  lists schema-17 types, ops or verifiers. Implemented went from 725 to 727.

## P21-27/28 — verified emission and `--sec-lower-decimal-core` (2026-12-17, Claude)

**P21-27: decimal emission works from verified facts.**

- All 13 decimal Semantic IR operations emit through `EmitWithOptions`. The
  last two, `decimal.convert` and `to-integer`, were added in P21-23.
- `EmitWithOptions` runs the Semantic IR verifier before writing anything.
- Constants keep the exact coefficient, the semantic scale and the lexeme.
  Operand and result types keep the source and target kinds. Each plan is
  written as typed attributes.
- `TestDecimalSemanticOperationsEmitPlans` emits every operation at schema 17.
  The module then passes the three decimal verifiers, the checked-guard
  verifier and the native pipeline.
- `decimal.abs` needs core's `OverflowError`, so it is covered natively by
  `decimal_core_members.sec` instead.

**P21-28: the arithmetic half of `sec-lower-decimals` is now its own pass.**

| Pass | Lowers | Types afterwards |
|---|---|---|
| `--sec-lower-decimal-core` | `binary_checked`, `unary`, `cmp`, `scale`, `rescale`, `round_to`, `abs`, `integral`, `normalize`, `widen`, `convert`, `to_integer` | unchanged decimal types, including named identities |
| `--sec-lower-decimals` | constants, storage, transport, `parts`/`from_parts`, selects of whole decimals | `{i64,i32}` / `{i128,i32}` carriers |

- The core pass reuses the carrier lowering's exact sequences. They now read
  and build decimals through two new lowering-internal ops,
  `sec.decimal.parts` and `sec.decimal.from_parts` (dialect v17 § 13(10)).
  This is a thread-local core scope around the existing patterns, not a
  second implementation.
- The lowering uses no float, helper call, allocation or `nsw`/`nuw` flag.
  The scale and the failure reasons are exactly Sema's plan.
- The guarded `(candidate, failed, reason)` CFG stays, and the lowered module
  passes `--sec-verify-checked-integer-guards` and
  `--sec-verify-decimal-values` again.
- `--sec-lower-to-llvm` runs the core pass after scalar layout.
- The split exposed one carrier bug, now fixed: the carrier pass treated the
  whole `arith` dialect as legal, so a select of whole decimals was never
  converted. `arith.select` is now dynamically legal based on its types.

Tests:

- lit: `decimals.mlir` gets a two-step run against the existing CHECK lines,
  and a CORE run with re-verification. `decimal-core-members.mlir` and
  `decimal-to-integer.mlir` get two-step runs. `invalid-decimal-ops.mlir`
  gets four `parts`/`from_parts` cases.
- Native: all 14 decimal, unit and named-default fixtures build and exit 42.

Verification:

- lit: 338 tests discovered, none failed.
- `./internal/lowering/...`, `./internal/ir/semantic` and
  `./internal/traceability` pass.
- vet is clean.
- The compiler subset
  `Decimal|Rounded|Unit|NumericConversion|CheckedConversion|Fixed|Money|Scale|NamedContract`
  passed (220.9s).

Still open:

- binary-float conversions (P21-29);
- capability diagnostics for targets without the 256/512-bit working domain
  (P21-30);
- BUG-000082 (aggregate carriers).

Accounting:

- package21-todo: 15 → 13 unchecked.
- lowering.yaml: remaining is unchanged at 84; the stages 6-9 item no longer
  names the core pass. Implemented went from 727 to 729.

## P21-29/30 — binary-float conversions and profile capability (2026-12-17, Claude)

**P21-29: decimal↔binary-float conversions and `ToFloat*` lower natively.**

| Source form | Semantic IR | Sec MLIR | Failures |
|---|---|---|---|
| `float64(d)`, `float32(d)` | `decimal.to-float` (nearest-even) | `sec.decimal.to_float` | `OutOfRange`, then `PrecisionLoss` |
| `d.ToFloat*([mode])` | `decimal.to-float` (the mode, default nearest-even) | `sec.decimal.to_float` | `OutOfRange` only; never an infinity |
| `decimal(f)`, `decimal128(f)` | `decimal.convert` from a float | `sec.decimal.convert` | `NonFinite`, then `PrecisionLoss` |

- Decimal to float is computed exactly as a wide-integer rational. It is
  scaled to the target precision, rounded once by the resolved mode
  (including subnormals and overflow), and assembled as IEEE bits.
- Float to decimal unpacks the bits into the exact `m·2^e`. It represents
  that value at the scale nearest 0, the same scale constant folding picks.
- Neither direction uses float arithmetic or a helper call.
- The op verifiers, `--sec-verify-decimal-values` and
  `--sec-verify-decimal-conversions` cover the new forms (dialect v17
  § 13(11)).

Tests:

- `TestDecimalBinaryFloatConversions`, including verifier mutations.
- lit: `decimal-core-members.mlir`, `invalid-decimal-ops.mlir`, and
  `Analysis/decimals.mlir` / `invalid-decimals.mlir`.
- The native fixture `decimal_float_conversions.sec`. It covers ties around
  2^53, subnormals, underflow to 0, overflow, every mode, scales of
  float→decimal results, `NonFinite` and `PrecisionLoss`. It runs natively
  and in the armv7 32-bit plan.
- `TestDecimalFloatConversionsMatchOracleNatively`. It checks 140
  decimal→float cases (both formats, random modes) against a `big.Float`
  oracle, and 80 float→decimal cases against `constant.NearestDecimal`.
  Forcing nearest-even in the program made the test fail, as intended.

**P21-30: an explicit profile capability boundary.**

- The lowering calls no helper itself. LLVM may still turn its wide-integer
  division, and `i64` division on 32-bit targets, into compiler-builtins
  calls. Cross-compiling the emitted IR with clang -O2 showed:
  - `__divti3`/`__udivti3`/`__modti3`/`__umodti3` on amd64 and arm64;
  - `__aeabi_ldivmod`/`__aeabi_uldivmod` on armv6 and armv7.
- Only the hosted toolchain runtime is known to provide these helpers.
- `--sec-check-lowering-support` therefore rejects every decimal and unit
  operation unless `sec.target_profile = "hosted"`. Freestanding, rtos and
  unrecorded profiles get an explicit `[unsupported-lowering]` capability
  error that names the profile.
- Test: `decimal-profile-gate.mlir`.
- The registry's freestanding and rtos targets are still Planned
  (`CanEmitLLVM: false`) and stop even earlier.
- P21 claims no full LLVM, ABI or physical-layout completion.

Verification:

- lit: 339 tests discovered, none failed.
- `./internal/lowering/...`, `./internal/ir/semantic` and
  `./internal/traceability` pass.
- vet is clean.
- The compiler subset
  `Decimal|Rounded|Unit|NumericConversion|CheckedConversion|Fixed|Money|Scale|NamedContract`
  passed (244.6s).

Still open: BUG-000082 (aggregate carriers), and a verified helper for each
profile before the profile gate can be lifted.

Accounting:

- package21-todo: 13 → 11 unchecked.
- lowering.yaml: remaining is unchanged at 84; the stages 6-9 item no longer
  names the float conversions. Implemented went from 729 to 731.

## P21-31/32 — lowering-support registration, aggregate carriers and the literal matrix (2026-12-17, Claude)

**P21-31: registration and explicit boundaries.**

- `--sec-check-lowering-support` registers every decimal and unit op that the
  two decimal passes lower, as one set. The P21-30 hosted-profile capability
  applies to the whole set.
- The lowering-internal `sec.decimal.parts`/`from_parts` fail as input with
  an explicit `[unsupported-lowering]` error. Before, they got the generic
  "not yet" text (dialect v17 § 13(13)).
- D1/D2/D3 are approved, so no decimal construct needs a normative-decision
  boundary.
- The last incomplete lowering form, BUG-000082, is now fixed rather than
  gated.

**BUG-000082 fixed.**

- The fault was general: any mutable local whose struct or array carries a
  decimal left a live unrealized cast at its return, plain `decimal` fields
  included.
- Cause: the carrier pass decided storage legality only from whether the
  storage was itself a decimal.
- Fix: storage legality now also requires the type converter, so the generic
  transport converts the stored element (lowering v17 § 13(6)).
- A second fault surfaced while testing. The Semantic IR copy-trivial kinds
  lacked `TypeDecimal`, so reading a `decimal[N]` element failed to verify.
  It is fixed too.
- Regressions:
  - lit `decimal-aggregate-storage.mlir`;
  - native `decimal_aggregates.sec`, on the host and for armv7. It covers
    named, plain and decimal128 fields, a nested struct with `decimal[3]`,
    field and element updates, parameters and returns.
- The original reproducer now exits 42. The bug moved to `fixed/`.

**P21-32: the literal matrix.**

| Half | Test | Covers |
|---|---|---|
| Negative | `TestDecimalLiteralMatrixDiagnostics` | one past i64/i128 on both sides, scale beyond int32, a 200000-digit exponent (bounded time), the `d` suffix, a hex-float spelling, a malformed separator |
| Positive | `TestDecimalLiteralsRoundTripToSecMLIR` + native `decimal_literals.sec` | unsuffixed fraction, separators, `.5m`, `0x`/`0b`/`0o` `m`, exponents, trailing zeros, `-0.0m`, i64/i128 max and min, decimal128 beyond i64. Lexeme, coefficient and scale reach Sec MLIR exactly, with no binary float. |

- The fixture keeps its boundary values out of constant folding with runtime
  identity functions, so the carriers hold them at run time. It also runs in
  the armv7 plan.
- Fixed on the way: the literal `-170141183460469231731687303715884105728m`
  passed Sema but failed in Semantic IR. The builder asked for a plan for the
  positive operand 2^127, which has none. It now takes Sema's plan of the
  whole signed spelling.

Verification:

- lit: 342 tests discovered, none failed.
- `./internal/lowering/...`, `./internal/ir/semantic` and
  `./internal/traceability` pass.
- vet is clean.
- The compiler subset
  `Decimal|Rounded|Unit|NumericConversion|CheckedConversion|Fixed|Money|Scale|NamedContract|SignedInteger|Literal|Aggregate|Struct|ArrayExtract`
  passed (290.8s).

Accounting:

- package21-todo: 11 → 9 unchecked.
- lowering.yaml: remaining is unchanged at 84. The stages 6-9 item is trimmed
  to the 32-bit execution matrix and ToString. Implemented went from 731 to
  734 (P21-31, P21-32, BUG-000082).

## P21-33/34 — operator and core-member test matrices (2026-12-17, Claude)

**P21-33: operator matrix (§ 36, DEC-04..12, 20, 21).**

`decimal_operator_matrix.sec` checks every case twice: as a constant, and
through runtime functions. Each check compares the value and the actual
`.Scale`, for `decimal` and `decimal128`. It runs natively and for armv7.

| Area | Checked |
|---|---|
| Scale selection | preferred scale, closest exact scale (`i64max + 3` → scale -1), § 27.1(5a) zero products |
| Remainder | all sign combinations; `%` with a repeating quotient (`1 % 0.3 = 0.1`) |
| Division | `1/2`, `1/4`, `1/8` exact; `1/3`, `2/3`, `1000000000/3` nearest-even at 19 / 38 digits; a terminating quotient that still rounds; rounded zero vs exact zero at scale int32.Max |
| Unary and compound | `+`/`-` keep the scale; `+= -= *= /= %=` follow the binary rules |
| Failures | runtime zero divisor under `try`; i64/i128 boundaries classified `PrecisionExhausted` or `ScaleOverflow` |
| Comparison | equal values at different scales, negative zero |

- `decimal_unit_arithmetic.sec` covers the unit-bearing cases:
  - same-unit `+`, `-` and comparison;
  - a quantity times a decimal;
  - `decimal<m> / decimal<s>` → `2.5<m/s>`;
  - a same-unit quotient as a plain decimal;
  - `try` → `DivisionByZero`.
- Named fixed-scale cases stay in the existing `decimal_fixed_scale*.sec`.

Fixed on the way:

- **Decimal unary `+`.** Sema resolved only `-` for decimal, so `+x` stopped
  as "unsupported operator". Sema now resolves `decimal-unary-plus`, which
  cannot fail, and Semantic IR lowers it to the SSA identity, like float
  (operators.md § 15.1).
- **Same-unit quotient.** `decimal<s> / decimal<s>` returned as `decimal`
  failed IR verification ("return type mismatch"). The IR interned the
  structural `<1>` result as a separate `decimal<[]>` type, although Sema's
  type identity treats it as the carrier. A plain structural dimensionless
  type is now interned as the carrier (units.md § 8). Named dimensionless
  units such as ratio and percent are unaffected.
- **Quantity operands with different units, or with a plain decimal.** These
  stopped at the "mixed operand" boundary. They share the decimal carrier, so
  they are now computed on it. Sema's unit result is unchanged.
- **Test:** `TestDecimalUnaryPlusAndUnitQuotients`.

Observation: the first matrix fixture held about 60 runtime decimal operators
in `main`. That gave 3.2 MB of MLIR and an llc timeout, because each operator
expands to its exact i256/i512 sequence. The fixture now has one runtime
function per operator. This is code size, not a correctness bug.

Owner decision 2026-12-17 (operators.md § 17(9a)): a typed built-in integer
combined with `decimal` or `decimal128` widens exactly to that decimal at
scale 0, in `+ - * / %`, compound assignment and comparisons, in either order.
Sema normalizes the integer side and publishes `IntegerOperand` /
`IntegerOperandExact`; Semantic IR inserts an exact `decimal.convert` before
the operation. `decimal_integer_operands.sec` runs natively and for armv7;
`TestDecimalIntegerOperandsWidenExactly` covers the converts. Widths that are
not always exact in the coefficient (uint64/int128/uint128 into `decimal`,
uint128 into `decimal128`) stop at an explicit boundary; their checked
widening is a remaining P21 item. Named or unit-bearing decimals with an
integer follow the existing named-decimal boundary.

**P21-34: core-member matrix (§ 37, DEC-13..17).**

`decimal_core_matrix.sec` runs natively and for armv7. It covers:

- every `RoundingMode`, applied once through `RoundTo`, with ties of both
  signs on both widths;
- a rounding carry (`9.96` → `10.0`) and negative requested scales;
- Floor, Ceiling, Truncate and Round on both signs and ties;
- decimal128 parity (D3): predicates, Sign, Normalize, Min/Max/Clamp with
  equal values at different scales, Abs at -2^127 (`OverflowError`) and
  Rescale exact, inexact and impossible.

Together with `decimal_core_members.sec` and `decimal_scale_setter.sec`
(transactional `try set` of `.Scale`), every § 37 item is covered.
`TestDecimalCoreMembersMaterializeNoString` checks that the members never
produce a string.

Mutation checks: each changed expectation failed at its own check (18, 37, 5,
2, 22).

Verification:

- Semantic IR, lowering and traceability pass.
- The Sema subset and the LSP subset pass.
- vet is clean.
- The compiler decimal/unit subset passed (346.2s).
- No C++ changed, so lit was not rerun.

Accounting:

- package21-todo: 9 → 7 unchecked.
- lowering.yaml: remaining is unchanged at 84. Implemented went from 734 to
  736.

## P21-35/36 — conversion matrix, negative matrix and differentials (2026-12-17, Claude)

**P21-35: conversion matrix (§§ 9–10, 23, 38).**

`TestDecimalIntegerConversionsMatchOracleNatively` generates 2404 cases and
checks them natively against an independent `big.Rat` oracle. A mutation in
the oracle's NearestEven rule fails at the first tie.

| Direction | Covered |
|---|---|
| integer → `decimal` / `decimal128` | all 14 active widths (8–256 bits, signed and unsigned, `int`/`uint`) at extrema, powers of ten, `max` rounded to powers of ten and random values; exact at the scale closest to 0, otherwise `PrecisionLoss` |
| `decimal` / `decimal128` → integer | every width, exact and by all six `RoundingMode`s, at both range ends, one step outside, ±0.5/±0.4 beyond the ends, half ties of both signs and random scales; `OutOfRange` before `PrecisionLoss` |

`decimal_conversion_matrix.sec` runs natively and for armv7. It covers:

- the plan-sized plain `float` in both directions;
- negative zero, which converts like +0;
- `int256`/`uint256` at coarse scales and through an rpm → Hz unit transform;
- runtime conversion into a range-constrained fixed-scale decimal. The
  sources are `int`, `decimal128` and `uint256`. The checks follow the
  MD-049 § 15(3) order: `PrecisionLoss`, then `OutOfRange`, then `Contract`.

Float32/float64 modes and NaN/Infinity stay in
`TestDecimalFloatConversionsMatchOracleNatively`. Unit rounding stays in
`unit_native.sec`.

Found and fixed:

- **BUG-000083.** `decimal` ↔ `int256`/`uint256` crashed in
  `--sec-lower-decimals` (an i256 → i256 cast). Once that was fixed, a
  coarse-scale decimal converted to `int256` returned a wrong value: the
  integral cap assumed targets of at most 128 bits. The work domain and the
  caps (also `capNegative` in the unit path) now derive from the target width.
- **Runtime conversion into a named fixed-scale decimal.** It was a
  "constrained decimal carrier" boundary.
  - Sema now publishes `FixedScale`/`DecimalChecks` on
    `ResolvedNamedContractConversion`.
  - Semantic IR (`buildFixedScaleDecimalConversion`) widens exactly to
    `decimal128` and places the value with `decimal.rescale`. A 64-bit
    carrier then gets a range check and narrowing. The contract checks
    follow; they are shared with the fixed-scale operators through
    `emitFixedScaleChecksWith`.
  - Float sources stay at an explicit boundary, tracked in the types.yaml
    MD-049 partial.

**P21-36: negative matrix and differentials (§§ 27–33, 39).**

| § 39 category | Semantic IR (`TestDecimalSemanticIRVerifierRejectsTampering`) | MLIR |
|---|---|---|
| coefficient | 2^63 in a `decimal` constant (new rule) | `invalid-decimal-guards.mlir`: 2^63 / −2^127−1 rejected, extremes accepted |
| scale | fixed-scale scale (`TestFixedScaleDecimalVerifierRejectsWrongScale`) | `invalid-decimal-ops.mlir`: requested scale must be the signed 32-bit scale |
| policy / reason | fabricated preferred scale, missing division-by-zero, wrong conversion reason | `invalid-decimal-ops.mlir`, `invalid-decimals.mlir` (reason → variant, family, order) |
| candidate use | swapped guard polarity (new rule for checked decimal conversions and `decimal.rescale`, also through join blocks) | `invalid-decimals.mlir`: swapped, joined without flag, reason on success |
| missing guard | conversion and arithmetic guard replaced by a constant | `invalid-decimal-guards.mlir`: no branch on the failed flag (new test) |
| provenance | lost location on `decimal.binary-checked` (new rule) | `invalid-decimal-provenance.mlir`: `loc(unknown)` (new rule in `--sec-verify-decimal-values`) |
| physical narrowing | unchecked `uint64 → decimal` (new rule) | `invalid-decimals.mlir`: unchecked decimal128 → decimal and wide integer |

The arbitrary-precision differentials are:

- `TestDecimalArithmeticMatchesOracleNatively` (operators);
- `TestDecimalFloatConversionsMatchOracleNatively` (binary float);
- `TestDecimalIntegerConversionsMatchOracleNatively` (integer conversions,
  new).

Accounting:

- package21-todo: 7 → 5 unchecked.
- lowering.yaml: remaining is unchanged at 85. Implemented went from 737 to
  739.
- types.yaml: the MD-049 partial keeps its place, with the done part and a
  narrower remainder.

## P21-37 — verification run (2026-12-17, Claude)

At `989c5f50` plus the working tree, with go1.26.8, LLVM/MLIR 24.0.0git and lit 24.0.0dev:

| Command | Result |
|---|---|
| `cmake --build build/sec-mlir -j 4`; `llvm-lit -q build/sec-mlir/test` | 344 discovered, no failures |
| `go vet ./...` | clean |
| `go test -p 4 ./...` without cmd/lsp and cmd/compiler | ok, except `internal/ir/semantic/nominal` (2 tests): the known P20-35 cause (h), `Box<ID<int>>` erased or unclassified; not decimal |
| `go test ./cmd/compiler -run 'Decimal|…|ThirtyTwo'` | ok, 560.7s: every decimal fixture natively and for the armv7 32-bit plan, plus the oracle differentials |
| `go test ./cmd/lsp -run 'Decimal|Conversion|…'` | ok, 327.2s |

By owner instruction, cmd/lsp and cmd/compiler are not run in full; focused
subsets are run instead. The complete-repository acceptance stays with P20-35.

Accounting for P21-37/38:

- package21-todo: 5 → 3 unchecked.
- lowering.yaml: remaining is unchanged at 85. Implemented went from 739 to
  741.

## P21-38 — acceptance gate A reconciled (2026-12-17, Claude)

Every § 41 item is checked against implementation evidence, not against
package text, parser support or constant folding. Status: **met** (evidence
exists) or **not claimed**.

| § 41 item | Status | Evidence |
|---|---|---|
| repo SHA recorded | met | `989c5f50` plus the uncommitted P21/P22 working tree (§ 1 recorded `84a2ec9f` for the baseline; P21-37 records the final run) |
| canonical rulebooks read | met | § 4 (P21-03/04): types.md § 25, operators.md § 27, core-library.md § 10, MD-047/049/066/067/068, dialect v17 |
| P20 schema-16 prerequisites | met | § 2–3 predecessor matrix; P20-35 is the only open predecessor item, a full-repository acceptance outside P21 |
| `decimal`/`decimal128` retained | met | distinct `DecimalType`/`Decimal128Type` in Sema, `TypeDecimal`/`TypeDecimal128` in IR, `!sec.decimal`/`!sec.decimal128`; kind changes only via widen/convert (`invalid-decimals.mlir`) |
| arbitrary-precision parsing/constants | met | `constant.DecimalLiteral` with `*big.Int` coefficient, exponent bound ±2^40 (P21-12/13); `TestDecimalLiteralsRoundTripToSecMLIR` |
| i64/i128 representability | met | `TestDecimalLiteralMatrixDiagnostics`; IR `const.decimal` width rule and MLIR "coefficient does not fit" (P21-36) |
| no binary-float intermediate | met | `--sec-verify-decimal-values` ("never pass through a binary float"); float conversions decompose the exact binary rational (P21-29) |
| immutable resolved Sema plans | met | detached plans and snapshots (P21-15/20): `TestDetachedDecimalOperatorPlans`, `…MemberPlans`, `…ConstantsAndContracts` |
| P20 checked conversion reused | met | `buildCheckedConversionWith` and the `ConversionError` reason CFG; MLIR verifies reason → variant mapping |
| 6-case `RoundingMode` reused | met | the one core enum for `RoundTo`, `ToInt*`, `T(value, mode)` and unit conversions; all six modes are in the P21-34/35 oracle matrices |
| exact numeric comparison | met | scale-independent `decimal.compare`; equality across scales in `decimal_operator_matrix.sec` |
| verified high-level printer | met | Semantic IR printer/verifier and schema-17 emission (P21-25/26/27); `decimal-ops.mlir`, `md066-decimal-signed-scale.mlir` round-trip |
| public scale type after D1 | met | `Scale` is `int32` (B2), with a transactional `try set` (`decimal_scale_setter.sec`) |
| legacy `ToString` stub diagnosed, not adopted | met | B3 corrected (`Result[string, StringError]`). The `ToString(format)` overloads in sec/core are still placeholders that return `""`. They are recorded as stubs in the stages 6–9 remaining item and are not treated as the formatting norm (§ 10.7) |
| source and MLIR regression tests | met | native fixtures (host + armv7), oracle differentials, lit decimal tests (P21-21…36) |
| governance without duplicates | met | one implemented entry per closed item in `lowering.sec-mlir-package21` |

Gate A does not claim full decimal lowering. These stay open in
`lowering.sec-mlir-package21` remaining:

- the DEC matrix executed on a 32-bit target, beyond emission;
- the `ToString` formatting algorithm;
- MD-049 MLIR scale fidelity;
- non-exact integer widening;
- MD-169.

In types.yaml, float sources into named decimals stay in the MD-049 partial.
Gate B (§ 42) is P21-39.

## P21-39 — acceptance gate B reconciled (2026-12-17, Claude)

The § 42 precondition holds: D1, D2 and D3 were decided on 2026-10-28
(MD-066/MD-067/MD-068) and synchronized into types.md, operators.md,
core-library.md and `sec/core/error.sec` (§ 4, P21-03/04). No gate B item is
therefore **blocked by normative decision**. Each item is checked against
implementation evidence.

| § 42 item | Status | Evidence |
|---|---|---|
| exact arithmetic scale algorithm | met | preferred scale with nearest exact fallback, nearest-even division at the finest admissible scale, truncating remainder (P21-21/33); oracle differential `internal/testsupport/decimal_oracle.go`; `decimal_arithmetic.sec`, `decimal_division.sec`, `decimal_operator_matrix.sec` |
| `.scale` policy and target domain | met | `Scale` is `int32` on both widths with a transactional `try set` (`decimal_scale_setter.sec`, `decimal_scale_edges.sec`); provably zero divisor rejected in Sema (`decimal_zero_divisor.go`) |
| `ArithmeticError` `ScaleOverflow`/`PrecisionExhausted` | met | declared in `sec/core/error.sec` (`ArithmeticError`, no `DecimalArithmeticError`); Sema `arithmetic_error_test.go`; MLIR reason → variant mapping `md067-arithmetic-error-variants.mlir` |
| checked arithmetic and reasons | met | `sec.decimal.binary_checked`/`neg_checked` tuples with the § 15(3) failure order; `decimal_try.sec`; guard verifier `--sec-verify-decimal-guards`, `invalid-decimal-guards.mlir` (P21-21/33/36) |
| `RoundTo`/`Rescale` result scale and errors | met | `decimal_rescale.go` with `PrecisionError` CFG, all six `RoundingMode` cases in `decimal_core_matrix.sec`; `TestDecimalScaleSetterLowersToRescale` (P21-22/34) |
| decimal128 public core members | met | decimal128 mirrors the decimal family (MD-068): `TestDecimalPublicAPIParity`, LSP signature help, `decimal_core_members.sec` at both widths (P21-19/34) |
| schema 17 types/ops/pass/verifiers | met | dialect accepts schema 17, emitter writes it on request (P21-25); `--sec-verify-decimal-values/guards/conversions` and `--sec-lower-decimal-core`/`--sec-lower-decimals` registered (P21-26/28); incorporated into the canonical books in P21-40 |
| checked helper/back-end boundary | met | inline guarded integer lowering, no runtime decimal helper; wide-integer division builtins are gated by profile (`decimal-profile-gate.mlir`: freestanding/rtos stop with a capability error, P21-30) |
| no implicit fallback or invented source API | met | unsupported forms stop at explicit boundaries: non-exact integer widening stops in Semantic IR (`IntegerOperandExact=false`), the profile gate above, the provenance rule (`invalid-decimal-provenance.mlir`); no binary-float route (`--sec-verify-decimal-values`); `ToString` formatting stays a recorded stub, not an API |

Gate B does not close the package. The open work is the
`lowering.sec-mlir-package21` remaining list (32-bit DEC execution, MD-049 MLIR
scale fidelity, non-exact integer widening, MD-169) plus P21-41.

## P21-40 — status synchronization (2026-12-17, Claude)

States after P21-39, written into their owners:

- **Implemented:** D1–D3 (MD-066/067/068). The `sec-mlir-dialect_package21.yaml`
  gates now read "implemented, gate B met"; the package status names gates A
  and B as met and the package as partial.
- **Rulebook status:** dialect and lowering v17 are incorporated in the ordered
  module registries of `rules/mlir/sec_mlir_dialect.md` and
  `rules/mlir/sec_mlir_lowering.md`. The dialect book gains a decimal precedence
  note. The default emitted schema is unchanged.
- **Blocked:** nothing is blocked by a normative decision. The default
  emission switch to schema 17 depends on P20-35, a predecessor acceptance,
  not a decision.
- **Open decision:** MD-169 (unsuffixed literal in an explicit conversion) stays
  open in `missing-decisions.yaml`. MD-049/066/067/068 have already left that
  file; their rulebooks hold them, and the remaining work is in governance.
- **Deferred outside P21:** decimal string formatting (`ToString` bodies,
  P23), runtime text `Parse` and `ToUInt*` (MD-068 deferral), advanced math,
  physical ABI passing (P25).
- **Unsupported, failing closed:** non-exact integer widening (remaining
  item), wide-integer division on freestanding/rtos profiles.
- **P20 compatibility:** `sec_p20_october_compatibility_package21.md` § 6 is
  reconciled in a dated note. P20's P22 conversion note
  (`sec_p20_p21_conversion_compatibility_package22.md`) belongs to P22 and is
  not edited here; P21 uses `ConversionError` only, as that note requires.

## P21-41 — implementation report contract (§ 43) (2026-12-17, Claude)

The § 43 elements in their required order. Each points to the section or
governance entry holding the evidence; test results are actual runs, not
checklist intentions.

1. **Repository HEAD.** `989c5f50` plus the uncommitted working tree
   (162 entries, 89 untracked, shared with concurrent P22/P24 work). The
   baseline was `84a2ec9f` (§ 1).
2. **Dated source inventory.** § 1 (2026-12-16) with tool versions: Go
   1.26.8, LLVM/MLIR 24.0.0git at `252f31a6893b`, clang 21.1.8 for the link
   step. The 2026-10-18 inventory at `831f6e1` is history.
3. **P20 compatibility.** § 2 predecessor matrix; P20 schema 16 executable,
   P20-35 (full-repository acceptance) the only open predecessor item.
   `sec_p20_october_compatibility_package21.md` § 6 reconciled (P21-40).
4. **D1–D3 approvals.** D1 = MD-066, D2 = MD-067, D3 = MD-068, all decided
   2026-10-28 (`rules/corrections/applied/md066-md067-md068-decimal-correction-20261028.md`)
   and synchronized (§ 4.1).
5. **Files touched.** The `code` and `tests` lists of
   `lowering.sec-mlir-package21` (validated by `yamlstatus -paths`), plus the
   rulebook notes of § 4.2 and P21-40.
6. **Original and fixed Sema constant implementation.** Original (B1):
   `decimalLiteralValue` in `internal/sema/constants.go` held the coefficient
   in an `int64`, losing the decimal128 range. Fixed: `sema.DecimalValue` keeps
   a `*big.Int` coefficient and an `int32` scale; `constant.DecimalLiteral`
   parses the exact spelling (exponent bound ±2^40) and `constant.FitDecimal`
   checks the target width separately (P21-12/13).
7. **i128 coverage.** decimal128 uses an i128 coefficient in Sema, IR
   (`TypeDecimal128`) and MLIR (`!sec.decimal128`, 512-bit wide domain);
   the literal matrix, operator/core matrices and the 2404-case integer
   conversion differential run both widths (P21-32/34/36).
8. **Exact arithmetic strategy.** Preferred scale, nearest exact fallback,
   nearest-even division at the finest admissible scale, truncating
   remainder; inline guarded wide-integer lowering, checked against the
   `internal/testsupport/decimal_oracle.go` oracle (P21-21/33).
9. **Scale policy and results.** Public `Scale` is `int32` on both widths with
   a transactional `try set` lowered to `decimal.rescale` (P21-17); signed
   scale per MD-049 (`md066-decimal-signed-scale.mlir`).
10. **Error types and source declarations.** `ArithmeticError` with
    `ScaleOverflow` and `PrecisionExhausted` (five variants,
    `TestArithmeticErrorHasFiveVariants`); conversions use `ConversionError`
    (MD-012); `RoundTo`/`Rescale` use `PrecisionError`. No decimal-specific
    error family.
11. **Core member registry parity.** decimal128 mirrors the decimal family
    (MD-068): `TestDecimalPublicAPIParity`, LSP signature help (P21-19).
12. **Conversion plans and rounding mode.** Detached immutable conversion
    plans (P21-15/16/20); the six-case `RoundingMode` is carried by the plan
    and applied once; float sources decompose the exact binary rational
    (P21-29); named fixed-scale conversions (P21-35/36).
13. **IR/dialect version.** Semantic IR version 1 (unchanged); Sec MLIR
    schema 17 installed as an explicit schema (P21-25) and incorporated into
    the canonical books (P21-40); the default emission stays at its current
    schema until P20-35.
14. **MLIR round trips.** `decimal-ops.mlir`, `md066-decimal-signed-scale.mlir`,
    `decimal-to-integer.mlir` and the Semantic IR → Sec MLIR literal round trip
    `TestDecimalLiteralsRoundTripToSecMLIR`.
15. **Compiler passes.** `--sec-lower-decimal-core` then `--sec-lower-decimals`
    on the one track (P21-27/28), plus `--sec-check-lowering-support`
    registration (P21-31).
16. **Guard verifiers.** `--sec-verify-decimal-values` (no binary-float
    intermediate), `--sec-verify-decimal-guards` (candidate used only on the
    success edge), `--sec-verify-decimal-conversions`, and the provenance rule
    (P21-26/36); negative tests `invalid-decimals.mlir`,
    `invalid-decimal-guards.mlir`, `invalid-decimal-provenance.mlir`.
17. **Target plan matrix.** Host 64-bit fixtures run natively (21 decimal
    native fixtures); every decimal fixture lowers for linux-armv7
    (`TestDecimalFixturesLowerForThirtyTwoBitPlan`); freestanding/rtos stop
    at the profile gate (P21-30). Execution on a 32-bit target is not claimed.
18. **Tests, commands and outputs.** P21-37 (final run): lit 344 with no
    failures; `go vet ./...` clean; every package outside cmd/lsp and
    cmd/compiler ok except the two known `internal/ir/semantic/nominal`
    failures (P20-35 cause (h)); compiler subset 560.7s ok; LSP subset 327.2s
    ok. Per-step runs are the `verification` list of the governance entry.
19. **Governance changes.** One implemented entry per closed item in
    `lowering.sec-mlir-package21`; BUG-000082/083 fixed; MD-066..068 left
    `missing-decisions.yaml` after incorporation; MD-169 opened 2026-12-16.
20. **Remaining unsupported stages.** In `lowering.sec-mlir-package21`
    remaining: the DEC matrix executed on a 32-bit target; MD-049 MLIR scale
    fidelity; non-exact integer widening (fails closed in Semantic IR); MD-169
    (open owner decision). Deferred outside P21: `ToString` formatting (P23),
    runtime `Parse`/`ToUInt*`, advanced math, physical ABI passing (P25).
21. **Next-package recommendation (§ 44).** P22 (named contracts and runtime
    checks) is already selected from the current backlog and is in progress.
    The P21 remainder should close inside P21 rather than move: MD-169 needs an
    owner decision first; MD-049 fidelity and non-exact widening are bounded
    compiler items; 32-bit execution needs an ARM-capable LLVM or a target
    runner. Physical decimal layout follows P24, the ABI P25.

## MD-049 MLIR scale fidelity (2026-12-17, Claude)

Closes the remaining item "MD-049 MLIR decimal scale fidelity" (correction
§ 16; `sec_mlir_dialect.md` § 44).

- **Signed scale.** `sec.const.decimal` keeps the signed coefficient/scale
  pair (`md066-decimal-signed-scale.mlir`). The schema-v2 non-negative scale
  (v2 § 21) is now checked only in a module declaring schema 2;
  `decimal-scale-schema.mlir` covers both sides (v2 rejects −2 and accepts 2;
  v17 accepts −2).
- **Fixed-scale metadata.** Before this change, MLIR saw
  `!sec.named<"main::Cents", !sec.decimal>` without its frozen scale, so no
  verifier could check § 44(2). The emitter now writes
  `sec.decimal_fixed_scales = {"main::Cents" = 2 : i32, ...}`
  (`decimal_fixed_scale_emit.go`). The dialect validates the attribute's shape.
- **Verifier.** `--sec-verify-decimal-values` rejects:
  - a constant or static leaf (also inside struct/array/union/Result
    statics) of a fixed-scale type at another scale;
  - an operand of a `fixed_scale = S` operation that is not proved at S;
  - a `sec.named.convert` into the type whose operand is not proved at S
    (an unchecked nominal cast).
  
  Proof sources are:
  - constants;
  - fixed-scale operations;
  - `rescale`/`round_to` to the constant S;
  - `abs`, `widen`, `convert` and non-fixed `neg` over a proved value;
  - an integer source at S = 0;
  - joins whose incoming values all prove S.
  
  Tests: `Analysis/decimal-fixed-scale.mlir` (one accepted module, eight
  rejected cases) and `TestFixedScaleDecimalTableIsEmittedAndVerified`
  (emission, verification and a tampered off-grid constant).
- **Fail closed in the compiler.** Until now the three P21 decimal verifiers
  ran only in tests. They are now part of `secVerificationPasses`
  (`internal/mlir/toolchain.go`), so every emission and native lowering runs
  them. All 29 decimal and named-contract native fixtures emit modules that
  pass them.
- **Constant folding.** Sema's exact evaluation keeps the observed scale
  (T31–T36, T50). MLIR registers no decimal folder, and a `--canonicalize`
  run keeps `1.50m` at scale 2 (`decimal-scale-schema.mlir`).
- **Provenance, width and reason** checks were already in place: the
  provenance rule and the guard verifier (P21-36), the coefficient-width rule
  of `sec.const.decimal`, and the reason lists of the checked operations.

## Integer operands that are not always exact (2026-12-17, Claude)

Closes the remaining item "non-exact integer widening into decimal"
(`operators.md` § 17(9a), § 27.4(2)).

**Before.** Sema marked an integer type with values that have no exact
coefficient as `IntegerOperandExact = false`, and Semantic IR stopped there
with an explicit `[unsupported-lowering]`. The affected types are `uint64`,
`int128` and `uint128` with `decimal`, and `uint128` with `decimal128`.

**Now.**

- **Semantic IR.**
  - The integer stays a raw operand of `decimal.binary-checked` or
    `decimal.compare`. The new field `Operation.DecimalIntegerOperand`
    (1 left, 2 right) records which one.
  - This applies to both operand orders and to compound assignment.
  - Exact integer types keep the earlier `decimal.convert`.
  - The verifier requires a builtin integer at the named position, a plain
    plan without a fixed scale, and `PrecisionExhausted` in the failure
    list.
- **Sec MLIR.** `integer_operand = 0 | 1 : i32` on
  `sec.decimal.binary_checked` and `sec.decimal.cmp`, with op verifiers
  (dialect v17 § 13(14)).
- **Lowering** (`Decimals.cpp`).
  - **Widening.** The integer becomes the exact decimal nearest scale 0,
    following `decimal.convert`'s rule. An integer whose minimal
    coefficient does not fit fails the operation with `PrecisionExhausted`.
    The widening comes before the operation, so this failure also comes
    before a zero divisor.
  - **Preferred scale.** The preferred-scale rule reads the integer's
    nominal scale 0 (`Operand.nominal`). Alignment and the far-operand
    limit still use the actual scales.
  - **Comparison.** Comparisons use an exact wide comparison
    (`compareExactParts`).
- **Tests.**
  - `decimal-integer-operand.mlir`: a round trip and seven rejected cases.
  - `Conversion/SecToLLVM/decimal-integer-operand.mlir`.
  - `TestDecimalInexactIntegerOperandsWidenInTheOperation`: the IR form
    and two tampered operations.
  - The native fixture `decimal_integer_widening.sec` (exit 42; added to
    the host and 32-bit lists of `decimal_native_test.go`). It covers:
    - 10^19 at scale −1;
    - 1e19 + 1.5 as an operation `PrecisionExhausted`;
    - `uint64.Max` and 2^63 as widening failures, also for `0m * n` and
      before a zero divisor;
    - `n − 1e2m` at the nominal scale 0;
    - 10^38 at scale −20 (decimal) and at scale 0 (decimal128);
    - `int128.Min`, 2^127 and `uint128.Max`;
    - compound assignment;
    - exact comparisons beyond the coefficient.

## DEC matrix on a 32-bit plan (2026-12-17, Claude)

Closes the 32-bit part of the stages 6-9 remaining item (correction § 14
DEC-22: the same values, scales and errors on 32- and 64-bit plans). The
DEC-19 `ToString` formatting stays remaining.

**Before.** The decimal fixtures ran natively on the 64-bit host. For the
32-bit plan they were only lowered to LLVM for `linux-armv7`. The local
LLVM has no ARM backend and there is no emulator, so the 32-bit code was
never executed.

**Now.** `cmd/compiler/decimal_thirty_two_bit_native_test.go` executes the
32-bit plan's code on i386.

- **Route.**
  1. Lower the program for the 32-bit `linux-armv7` plan.
  2. The LLVM module carries no data layout, so only its triple is
     replaced with `i686-pc-linux-gnu`.
  3. Link it freestanding: a small `_start` that calls `main` and exits
     with its status, the i386 compiler-rt builtins for the 64-bit
     division and multiplication libcalls, and `ld.lld`. No C runtime and
     no crt files are needed.
  4. Run it on the host.
- **Coverage.**
  - All 21 native decimal fixtures exit 42, as on the 64-bit host.
  - The six decimal failures without `try` reach the panic endpoint.
  - The P21 § 38 integer conversion matrix matches the `big.Rat` oracle.
    The case generator is now plan-aware: `int`/`uint` are 32 bits on
    this plan.
- **Toolchain.** The local MLIR/LLVM build writes textual IR that the
  system clang 21 cannot parse (`f0x…` float constants). The module is
  therefore compiled by the `llc` of the MLIR build, as on the host track,
  with a five-minute timeout: i256/i512 arithmetic expands into many 32-bit
  operations. The system clang only links.
- **Bug found (BUG-000084).** On this plan Sema accepts `decimal(v)` for
  `v: uint` without `try`, because 32 bits are exact in a 64-bit
  coefficient. The Semantic IR verifier read target-sized `int`/`uint` as
  64 bits and rejected it. It now reads `Module.PointerWidthBits`
  (`TestDecimalConvertOfTargetSizedIntegerUsesPlanWidth`; the old verifier
  fails it).
- **Scope.** This executes the 32-bit plan's wide coefficient arithmetic in
  32-bit registers. It does not test the armv7 memory layout: i686 aligns
  `i64` at 4 bytes, armv7 at 8. The `{i64,i32}` carrier layout (DEC-01)
  stays covered by the plan and emission tests
  (`TestDecimalFixturesLowerForThirtyTwoBitPlan`). Predecessor and schema
  rejection is unchanged.
- **Skips.** The test skips only when the host is not linux/amd64 or clang,
  `ld.lld` or the i386 builtins are missing.
