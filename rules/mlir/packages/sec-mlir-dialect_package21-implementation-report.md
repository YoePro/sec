# SEC-MLIR-P21 Implementation Report — Exact Decimal Semantic Operations

> See the [live implementation ledger](../../../governance/lowering.yaml)
> (`lowering.sec-mlir-package21`) and the work list `package21-todo.md`.

- Status: baseline sections for package 21. Started 2026-12-16 for P21-01
  to P21-04; the complete report is P21-41.
- Package specification: `rules/mlir/packages/sec-mlir-dialect_package21.md`
- Work list and acceptance evidence: `package21-todo.md`
- Governance owner: `lowering.sec-mlir-package21` in `governance/lowering.yaml`

Package 21 is **not complete**. These sections record:
- the snapshot;
- the state of the predecessor packages;
- the baseline test runs;
- the normative reconciliation that later P21 steps build on.

Schema 17 is not installed. The emitter writes schemas 11–16, and the dialect
accepts schemas 1–16.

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
