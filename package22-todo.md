# SEC-MLIR Package 22 — implementation TODO

Package: `SEC-MLIR-P22` — Named-Type Contracts and Runtime Validation Lowering  
Primary rulebook: `rules/mlir/packages/sec-mlir-dialect_package22.md`  
Package contract: `rules/mlir/packages/sec-mlir-dialect_package22.yaml`

Normative inputs:

- `rules/mlir/normative-sync/sec_named_contracts_sync_package22.md`
- `rules/mlir/normative-sync/sec_p20_p21_conversion_compatibility_package22.md`
- `rules/mlir/semantic-ir/sec_semantic_ir_named_contracts_package22.md`
- `rules/mlir/dialect-versions/sec_mlir_dialect_v18.md`
- `rules/mlir/lowering-versions/sec_mlir_lowering_v18.md`
- `rules/mlir/packages/sec-mlir-dialect_package22_decision-index.md`

This is an implementation plan, not a completion report or a new contract
language. It reuses the existing `frontend.type-contracts-v2` governance entry
and continues P15–P21 without claiming their unfinished work is complete.

## Inventory snapshot — 2026-10-18

Audited HEAD:

```text
831f6e1
```

The working tree has 137 changed entries. Its intended predecessor changes and
untracked files must be captured before P22 acceptance can be reproduced.

| Area | Current implementation | P22 consequence |
|---|---|---|
| Source contracts | Sema has named-type contracts, canonical CTE, inherited/effective contract handling, defaults, compile-time diagnostics and contract provenance. | Reuse these facts; P22 must expose immutable plans rather than a second evaluator. |
| Runtime source flow | Constrained conversions and `try` assignments are recognized in Sema, with existing failure-set and diagnostic behavior. | Preserve intrinsic-first and transactional semantics; this is not yet represented end-to-end in Semantic IR. |
| Contract families | Scalar, membership, length, string and unique-contract analyses already have focused Sema packages. | Implement runtime lowering only for families whose resolved predicates and underlying IR operations are genuinely available. |
| Semantic IR | Named scalar construction explicitly rejects named contracts/units; no P22 contract-check sequence or validated nominal construction exists. | P22 Semantic IR work remains real and must fail closed until implemented. |
| Core errors | `ContractKind`, `ContractError` and `ConversionError` are canonical core identities. | Use `ConversionError.Contract(ContractError.Violation { Kind, DeclarationIndex })`; do not create another error family. |
| String/collection dependencies | String contract plans and fixed-array facts exist; MD-050 is decided (every `string` is valid UTF-8), while several collection representations/lowerings remain gated. | Keep MD-010 and the P15–P18/P23 boundaries explicit per predicate family. |
| Schema/track | P22 targets schema 18 after P21 schema 17; Sec has one native lowering track. | Do not claim v18 or restore a legacy backend before executable predecessors exist. |

Primary implementation anchors:

```text
internal/sema/contracts.go
internal/sema/contract_cte.go
internal/sema/contract_values.go
internal/sema/length_contracts.go
internal/sema/stringcontract/plan.go
internal/sema/unique_contracts.go
internal/sema/analyzer_try_assignment.go
internal/ir/semantic/named_scalar.go
internal/ir/semantic/try_assignment.go
internal/lowering/secmlir/emitter.go
sec/core/error.sec
governance/types.yaml
```

## Authority and dependency constraints

1. **MD-012 is settled:** public checked conversion failure is core
   `ConversionError`; a declared-contract failure wraps
   `ContractError.Violation { Kind, DeclarationIndex }`. P22 must not create
   NumericConversionError, ContractCheckError, DecimalConversionError or a new
   Result wrapper.
2. **Contract scope is fixed:** contracts attach to named types, not variables
   or ad hoc fields. No `require`, implicit setter or new source syntax belongs
   to P22.
3. **Existing blockers remain external:** regex execution is MD-010; P21
   D1–D3 (MD-066–MD-068) remain P21-owned. MD-050 is settled (2026-10-17):
   every `string` is valid UTF-8, so string predicates never handle invalid
   UTF-8; their lowering waits on P23 string lowering, not on a decision.
4. **Predecessors are feature-specific:** P15/P17 gate place-sensitive
   transactional assignment; P16/P18 gate slice/dynamic-array predicates; P21
   gates decimal work; schema 17 must exist before v18 activation.
5. **One track only:** accepted work extends Sec MLIR → standard MLIR → LLVM.
   Historical references to legacy lowering do not authorize another backend.

## Completion boundary

P22 is complete only when a runtime conversion to a constrained named type
uses immutable Sema plans to perform exactly one underlying conversion,
intrinsic failure first, ordered inherited/local contract predicates, canonical
first-failure payload construction, and final nominal construction only on the
success path. The same representation must support guarded `try` flow and
transactional checked assignment where the required P15/P17 machinery exists.

P22 does not decide regex semantics, invalid UTF-8 behavior, decimal arithmetic
policy, broad collection iteration, physical named-type ABI/layout, a mandatory
runtime, or any new public error/source syntax.

## A. Establish baseline and synchronize authority

- [x] P22-01 — Record the exact execution snapshot, untracked inventory,
  predecessor matrix, toolchain versions and `SEC_MLIR_BIN` setting.
  Done 2026-12-22: snapshot, untracked inventory, toolchain and predecessor
  matrix in the report, "Closure (2026-12-22)".
- [x] P22-02 — Run and record relevant predecessor Go, vet, dialect/lowering
  and native-track controls; separate pre-existing failures.
  Done 2026-12-22: predecessor controls recorded in the report, "Closure (2026-12-22)";
  the only pre-existing failures are the stdlib-source ones owned by P20-35.
- [x] P22-03 — Reconcile the package inputs with current contracts, types,
  defaults, CTE, errors, runtime checks, collections, Semantic IR, dialect and
  lowering rulebooks without renumbering canonical paragraphs.
  Done 2026-12-17: current-source authority matrix and compatibility audit in
  the P22 report; corrected UTF-8/MD-131/one-track precedence, core InvalidDomain
  variant, v17 specification headers and retained proposal navigation. Schema18
  and default emission remain unchanged; no compiler implementation claimed.
- [x] P22-04 — Confirm MD-010 and P21-D1–D3 (MD-066–MD-068) state in
  `missing-decisions.yaml`; record new genuine ambiguity there rather than in
  P22 code or plans.
  Done 2026-12-17: canonical registry retains MD-010/169; applied corrections
  resolve MD-050 and P21-D1–D3 via MD-066–068. Removed false policy blockers and
  synchronized decision references without duplicating or reopening decisions.
- [x] P22-05 — Update the existing `frontend.type-contracts-v2` governance
  entry in `governance/types.yaml` with P22's accurate partial/dependency
  status. Do not create a duplicate integration ID; validate via `yamlstatus`.
  Done 2026-12-22: frontend.type-contracts-v2 holds the P22 result; its open
  items are regex (MD-010) and collections that need later packages.

## B. Credit the existing frontend contract foundation

- [x] P22-06 — Resolve named-type contracts through canonical semantic CTE,
  preserve named identity, validate known defaults/values at compile time and
  produce existing source diagnostics for statically impossible values.

  Current anchors: `internal/sema/contracts.go`, `contract_cte.go`,
  `contract_values.go` and their focused tests.

- [x] P22-07 — Preserve effective inherited/local contract order and source
  provenance in Sema, including declaration-local ordinals and deterministic
  contract-conjunction diagnostics.

  Current anchors: `internal/sema/contract_conjunction_order_test.go` and
  `internal/sema/contractdiagnostics/locations_test.go`.

- [x] P22-08 — Resolve source-level scalar, membership, parity/divisibility,
  length, string and unique contract facts using established Sema ownership
  packages and semantic equality plans.

- [x] P22-09 — Recognize constrained conversion and checked `try` assignment
  in frontend analysis, including the requirement that a constrained
  destination is handled through the existing fallible-assignment path.

  Current anchors: `internal/sema/analyzer_try_assignment.go` and
  `internal/sema/try_failure_set.go`. This does not prove P22 IR/lowering
  transactionality.

- [x] P22-10 — Reuse the canonical core `ContractKind`, `ContractError` and
  `ConversionError` identities for source semantics and diagnostics; retain
  intrinsic conversion failure separately from declared-contract failure.

## C. Publish immutable resolved contract plans

- [x] P22-11 — Add a detached read-only
  `ResolvedNamedContractConversionPlan` query keyed by conversion identity:
  nominal/underlying/source type IDs, intrinsic conversion plan, effective
  ordered contracts, origin TypeID, declaration-local index, CTE operands,
  equality/length plan, proof class, source location and ConversionError ID
  (§§9–13).
  Done 2026-11-20: `ResolvedNamedContractConversionOf` (detached, read-only)
  carries source/carrier/target types, intrinsic plan, ordered predicates with
  declaration index and the ConversionError type.
- [x] P22-12 — Record an immutable `ContractPredicatePlan` per runtime check;
  reuse current CTE/equality/length analysis and never re-evaluate source AST,
  overload resolution or borrowing in builder/lowering (§§10, 14–17).
  Done 2026-11-20: `ResolvedContractPredicate` per runtime check in
  internal/sema/named_contract_conversion.go; the builder reads only the plan.
- [x] P22-13 — Classify each predicate as proven true, proven false, runtime
  check or unavailable dependency. Permit proof elimination only where it
  cannot alter observable first-failure kind/index (§§12, 17).
  Done 2026-12-17: `ContractProofs` in the detached Sema plan retains every
  effective condition's class, source token and order. Canonical constant and
  extent facts prove conditions; unresolved facts stay unavailable. Invalid
  constants retain S1068 diagnostics. The builder rejects invalid/unavailable
  proofs and elides only the matching true predicate before creating its CFG,
  preserving intrinsic precedence and original indices. Native tests cover
  a true intermediate predicate and an all-proven checked conversion.

- [x] P22-14 — Establish a per-family readiness map: scalar range/parity/
  divisibility/finite/membership first; strings and fixed arrays only with their
  canonical plans; slices, dynamic arrays and unsupported equality/iteration
  families remain explicit capability boundaries (§§14–16).
  Done 2026-12-17: `NamedContractCapabilities` publishes the per-carrier,
  per-family map and the conversion builder preflights every runtime predicate
  before evaluating the source. It reuses canonical scalar element equality;
  fixed-extent checks require Sema proof. String scalar/byte length and text
  equality, slice/dynamic named-carrier ownership, decimal predicate plans and
  MD-010 are explicit boundaries, not successful unchecked conversions.
  Evidence: `rules/mlir/packages/sec-mlir-dialect_package22-implementation-report.md`.
- [x] P22-15 — Preserve intrinsic target-domain conversion failure before every
  declared contract and construct the exact nested core payload only for the
  first failed declared check (§§11–13, 19).
  Done 2026-11-20: intrinsic `numeric.convert-exact`/checked integer
  conversion runs before any predicate; only the first failed check builds
  `ConversionError.Contract(ContractError.Violation{Kind, DeclarationIndex})`.

## D. Semantic IR and control-flow representation

- [x] P22-16 — Add the semantic records for contract predicate plans, ordered
  sequences, validated named construction and checked assignment commit without
  a generic opaque validator (§§23).
  Partial 2026-12-17 (Claude): `ContractCheckPlan` (target, effective ordinal
  into the target's ContractFacts, ContractKind, declaring type, public
  DeclarationIndex, proof) and the ordered `ContractSequenceEntry` list of
  `named.construct-validated` are in place. `CheckedNamedAssignmentCommitPlan`
  stays with P22-19.
  Done 2026-12-18 (Claude): `CheckedNamedAssignmentCommitPlan` completes the
  records with P22-19.
- [x] P22-17 — Add `ContractCheckOp` from a resolved typed predicate and
  `ConstructNamedValidatedOp` only on an all-success-dominated edge; reject
  unchecked nominal construction for P22 paths (§§18, 23).
  Done 2026-12-17 (Claude): every runtime predicate of a checked conversion
  and of a checked float getter is expanded with ordinary operations that
  meet in `contract.check`. The violation is on its false edge.
  `named.construct-validated` carries the ordered sequence and is dominated
  by every check's true edge. The verifier rejects:
  - wrong kind, origin or declaration index;
  - a missing, reordered, misattributed or unproven sequence entry;
  - a wrong guarded value;
  - swapped edges;
  - a second use of a check;
  - a runtime `named.convert` into a constrained type.
  Fixed-scale decimal types keep their MD-049 checks. Schema 18 is not
  installed; the emitter lowers the check through a block argument
  (P22-21/22).
- [x] P22-18 — Build intrinsic conversion CFG first, then ordered contract
  checks, canonical `ContractError.Violation`/`ConversionError.Contract`
  payloads and existing Result/try handler flow. Candidate nominal values must
  never be consumed on failure (§§18–19).
  Done 2026-11-20: internal/ir/semantic/named_contract_conversion.go builds
  intrinsic CFG, ordered predicate branches, the nested payload and Result/try
  routing; the candidate value is only constructed on the success edge.
- [x] P22-19 — Add `CheckedNamedAssignmentCommitPlan` that delegates actual
  copy/move/replacement/destruction to P15/P17 facts after total RHS success;
  reject unsupported paths rather than store-first lowering (§20).
  Done 2026-12-18 (Claude):
  - Sema: `try p = NamedType(x)` uses the conversion's `ConversionError`
    channel and protects its intrinsic and contract points; other value
    checks keep `ContractError` (owner decision 2026-12-18; contracts.md
    § 12(2), errorhandling.md § 23).
  - Semantic IR: `named.construct-validated` carries the commit plan (form
    try/panic, transfer copy/replace-owned from the P17 fact, try channel).
    The store reads only the validated value, after every check succeeded.
  - A place whose evaluation must precede the conversion (operators.md
    § 12(3)) is rejected, not reordered.
  - Tests: internal/ir/semantic/checked_named_assignment_test.go and the
    native cmd/compiler/checked_named_assignment_native_test.go (exit 42).
- [x] P22-20 — Materialize proven valid defaults as prevalidated nominal values
  and reject failed explicit defaults without fallback; gate aggregate work on
  implemented ownership/value packages (§21).
  Done 2026-12-17: scalar defaults retain canonical nominal constants; fixed
  named-array defaults materialize their resolved carrier compactly before
  nominal construction, including struct fields and nonzero element defaults.
  The verifier checks the nominal extent/unique facts; invalid explicit defaults
  cannot fall back. Named-array storage lowers through its physical carrier.
  Non-trivial nominal ownership and unsupported value representations remain
  explicit gates. Decimal-in-struct physical conversion is separately tracked
  as BUG-000082 under P21, with the P22 IR case retained and native scalar
  decimal defaults tested independently. See the P22 implementation report.


## E. Schema 18, emission and verification

- [x] P22-21 — Install schema-18 only after executable schema-17 predecessor
  reconciliation. Reuse `!sec.named`, ordinary enum/union errors and Result;
  add only necessary contract operations/attributes (§24).
  Done 2026-12-18 (Claude): the dialect accepts schema 18, which adds
  `sec.contract.check`, `sec.contract.validated_named`, the module table
  `sec.named_contracts` and `sec.contract_proof = "prevalidated-default"`.
  It adds no `sec.contract.violation` and no new type. Schema 17 is
  executable on request (P21 gates A/B). Default and CLI schemas are
  unchanged. See dialect v18 § 12.
- [x] P22-22 — Emit P22 operations from verified semantic plans only. Preserve
  predicate kind, origin TypeID, declaration index, plan ID, proof and source
  location as compiler metadata—not user-visible error fields (§§23–24).
  Done 2026-12-18 (Claude): from schema 18 the emitter writes the verified
  Semantic IR `contract.check` and `named.construct-validated` as the new
  operations and writes the table from the ContractFacts. The source
  location is the MLIR `loc`. Every native contract fixture runs at schema
  18 with the same results (TestNamedContractsRunAtSchema18).
- [x] P22-23 — Add `--sec-verify-named-contracts` for typed inputs, origin/
  ordinal uniqueness, intrinsic-success dominance, branch polarity, exact core
  error identities, candidate dominance, nominal identity and early-commit
  rejection (§§26).
  Done 2026-12-18 (Claude): mlir/lib/Analysis/VerifyNamedContracts.cpp, run
  with every track verification. Early commit cannot be expressed because the
  nominal value exists only after the construction; transactional assignment
  is P22-19 (done 2026-12-18).
- [x] P22-24 — Add deterministic parse/print and negative fixtures for unknown
  predicate kinds, missing plans, reordered checks, wrong payloads, regex
  success, unsupported collection acceptance and invalid validated construction
  (§§24, 26).
  Done 2026-12-18 (Claude):
  - mlir/test/Dialect/Sec/named-contracts.mlir: round trip, verification and
    lowering.
  - mlir/test/Dialect/Sec/invalid-named-contract-ops.mlir: 17 operation and
    table negatives.
  - mlir/test/Analysis/invalid-named-contracts.mlir: 16 pass negatives.

## F. Lower through the single native track

- [x] P22-25 — Add `--sec-lower-named-contract-predicates` to lower scalar
  range, parity, multipleOf, finite and resolved membership through exact
  Arith/CF after all Sema proofs are present (§25).
  Partial 2026-11-20: scalar range, parity, multipleOf, finite and integer
  membership lower through the existing integer/float ops without a dedicated
  pass; float `in` is reported unavailable; the named pass is not added.
  2026-12-18: `--sec-lower-named-contract-predicates` is registered and runs
  first in `--sec-lower-to-llvm`. It lowers the schema-18 markers. Float `in`
  and plan-driven predicate lowering remain.
  Done 2026-12-18 (Claude):
  - Float `in` already lowers from the plan: ordered equality per member,
    and NaN only by classification. It runs natively at the default schema
    and at schema 18 (named_contract_noalloc).
  - Predicates are plan-driven. Semantic IR expands each resolved predicate
    plan into exact Arith/CF operations that meet in `contract.check`. That
    check keeps origin and ordinal until the pass replaces it. § 25 is met
    without rewriting established code (package22 "Do not rewrite").
  - New: membership of variable-scale named decimals (MD-049 § 1(3)(d)) is
    checked numerically with `decimal.compare eq` (0.50 matches 0.5). It is
    a checked predicate under try and a ContractFailure panic without try.
    Fixture: testdata/build/native/named_contract_decimal_membership.sec.
  - Fixed-scale decimal checks (conversion, T op T, checked core members)
    now also go through `contract.check` and `named.construct-validated`.
    Decimal types carry contract origins. A violation reports the local
    source ordinal: an inherited child's own clause was previously reported
    with its effective index. Fixture: decimal_fixed_scale_origins.
- [x] P22-26 — Lower string rune-count and byte-count predicates from the
  shared string-contract plan (MD-050 is settled: strings are always valid
  UTF-8). Preserve ordered independent byte/scalar checks and avoid
  descriptor-size/grapheme semantics (§§14–15, 25).
  Completed 2026-12-17: detached exact bounds reuse StringLengthContractPlan;
  existing value-form string count operations and ordinary checked CFG lower
  all seven length/notEmpty families. Native tests verify Unicode, embedded
  NUL, exact first-failure payloads, one source evaluation, named inputs and
  bounds beyond uint without truncation. IR verifies/roundtrips at 32/64 bits;
  native execution and armv7 emission pass. Missing bounds/target facts and
  unsupported string families retain explicit gates; no forward prerequisite
  or additional MLIR schema/pass was introduced.
- [x] P22-27 — Lower fixed-array/collection length and `unique` only when
  canonical iteration, equality, ownership and representation support is
  available; otherwise return structured unsupported-lowering (§16, 25).
  Completed 2026-12-17: fixed extent proofs and guarded direct equality share
  a represented element-carrier admission helper. Existing nominal integer/
  binary-float reads now support unique, including constrained scalar aliases;
  canonical copy/destruction facts reject noCopy element reads before source
  evaluation. Other nominal/aggregate equality and dynamic/slice ownership
  plans remain explicit gates. All seven unsupported family controls preserve
  output on IR/Sec MLIR/LLVM routes, asserting each actual first boundary.
  Unique lowering lives in focused named_contract_collection.go; no new
  allocation, schema, runtime registry or forward dependency.

- [x] P22-28 — Preserve first-failure CFG and nominal validation through
  lowering, with no hidden allocation, panic, contract runtime table, ABI
  choice or physical error-layout inference (§§18–19, 22, 25).
  Done 2026-11-20: first-failure CFG survives the native track (ordinary
  compares/branches, no runtime table); native fixtures
  testdata/build/native/named_contract_{conversion,float,panic}.sec run.
- [x] P22-29 — Check target/noalloc capability for each required predicate and
  maintain explicit unsupported boundaries for P15–P18/P21 dependencies.
  Done 2026-12-17: target32/64 IR/LLVM and native matrix covers every represented
  predicate family under canonical @noAlloc verification; scalar/text Result
  checks also preserve @noPanic. Fixed named-conversion allocation coverage and
  constant-remainder no-panic evidence, including signed-minimum divisors. Unknown
  equality/ownership/decimal plans remain conservative; runtime Unique under
  @noPanic has a source-located capability gate until loop safety is represented.

## G. Required test matrix

- [x] P22-30 — Test CTE operands, inherited/local order, origin/local ordinal,
  intrinsic-before-contract failure, proven checks and nominal identity from
  source through Semantic IR (§§9–14, 28).
  Done 2026-12-17: canonical CTE operands and nominal ancestry, detached Sema
  origins/local ordinals, verified/roundtripped IR provenance, forged-metadata
  rejection and native integer/float/fixed-array first-failure matrix; strings
  retain P22-32 differential coverage. Proven checks preserve later local indices.
  Decimal Scale metadata keeps its P21 owner; decimal contract origins and
  schema-18 transport are done (P22-25, 2026-12-18).
- [x] P22-31 — Test scalar range, membership, parity, multipleOf and finite
  predicates across target-sized and 8–256-bit integers plus selected floats/
  decimals, without host-width truncation (§14, 29).
  Partial 2026-11-20: native runs cover integer and f64 carriers; the
  8–256-bit/target-width sweep and decimals remain.
  Completed 2026-12-22: TestNamedContractWidthSweep checks range, membership,
  parity and multipleOf for int, uint and every 8–256-bit width against an
  arbitrary-precision oracle, natively at the default schema and schema 18,
  plus deterministic 32-bit emission; floats and decimals keep their fixtures.
- [x] P22-32 — Test string logical scalar and UTF-8 byte lengths, embedded NUL,
  non-BMP, ordered byte/scalar failures and the string lowering boundary
  (§§14–15, 30).
  Completed 2026-12-17: existing P22-26 matrix plus 16 native differential
  cases against the shared string plan, inherited byte/scalar conjunctions
  through an extra alias, source-once checks and exact nested failure payloads.
  This exposed/fixed inherited string ordinals: public indices are local to
  the owning declaration; EffectiveIndex separately links ordered proofs.
  Valid unsupported membership/mixed families fail with structured diagnostics
  and preserve existing outputs on IR/Sec MLIR/LLVM routes. Existing string
  operations supply the real lowering boundary; no forward prerequisite.

- [x] P22-33 — Test supported fixed-array length/unique checks, equality-plan
  behavior and explicit rejection for unsupported slice/dynamic families
  (§16, 30).
  Completed 2026-12-17: source-to-IR/roundtrip matrix, native direct scalar
  equality (bool/byte/char/rune/int256/uint256/enum/float32/float64), NaN,
  signed zero and enum aliases, zero/singleton string arrays, exact ordinal 4
  after extent proofs, 32-bit emission and explicit unavailable equality/owner
  gates. Fixed nominal-container transport in enum/string leaf conversion;
  dedicated lit regressions preserve the checked wrapper.
- [x] P22-34 — Test Result/naked try/local handlers, exact nested error
  payloads, candidate failure isolation and transactional assignment once P15/
  P17 prerequisites are present (§§18–20, 31).
  Partial 2026-11-20: Result, local handler and panic paths with exact nested
  payloads are tested (cmd/compiler/named_contract_conversion_test.go);
  transactional assignment waits for P22-19.
  2026-12-18: transactional assignment of trivially copyable values runs
  natively (testdata/build/native/checked_named_assignment.sec). An owned
  carrier (a named string) is checked through Semantic IR only, because a
  constant named-string conversion does not lower yet.
  Completed 2026-12-22: TestNamedContractControlFlowRuns (specific and
  catch-all handlers, transactional assignment of an owned named string, enum
  membership, wrong error channel S1093) and TestNamedStringMembershipRuns
  (ordered string failures, proven literals, the untried trap).
- [x] P22-35 — Add Semantic IR/MLIR negative tests, deterministic print/parse,
  target 32/64/noalloc checks and differential native-track controls (§§32–33).
  Completed 2026-12-22: invalid-named-contracts.mlir,
  invalid-named-contract-ops.mlir and named_contract_checks_test.go hold the
  negatives; named-contracts.mlir and named-enum.mlir round-trip; the sweep adds
  the 32-bit deterministic emission and TestNamedContractTargetNoAlloc the @noAlloc
  controls.
- [x] P22-36 — Run focused Go/vet/dialect/lowering/lit suites and full
  repository checks; record exact commands/results in governance.
  Done 2026-12-22 as focused suites plus lit and vet, as for P21-37 (owner
  instruction: cmd/compiler and cmd/lsp are not run whole). The complete
  repository run is owned by P20-35. Commands and results: report, "Closure (2026-12-22)".

## H. Acceptance, governance and handoff

- [x] P22-37 — Reconcile acceptance gate A with current source facts and do
  not count parsing/frontend diagnostics as runtime-lowering completion (§36).
  Done 2026-12-22: every gate A line is mapped to evidence in the report, "Closure (2026-12-22)".
- [x] P22-38 — Enable dependent acceptance gate B only after actual v17,
  P15/P17 and family-specific predicate prerequisites are installed (§36).
  Done 2026-12-22: gate B is mapped in the report, "Closure (2026-12-22)"; the
  whole-repository line is met only by the focused suites and stays with P20-35.
- [x] P22-39 — Synchronize governance, rulebook status, decision references,
  capability boundaries and implementation evidence without duplicate IDs.
  Done 2026-12-22: governance, rulebook status and decision references agree;
  no duplicate ID.
- [x] P22-40 — Produce the required implementation report with snapshot,
  prerequisites, plan/IR/schema/lowering behavior, tests, deviations and the
  next-package boundary (§37–40).
  Done 2026-12-22: report, "Closure (2026-12-22)".

## Recommended execution order

1. A: capture the snapshot and reconcile current rulebooks/MD dependencies.
2. C: extract immutable Sema plans and complete scalar readiness first.
3. D: build intrinsic-first contract CFG and validated nominal construction.
4. E/F: after schema-17 and required P15/P17 work exists, install schema 18
   and widen the single native track one predicate family at a time.
5. G/H: keep every unsupported family explicit and promote status only with
   focused plus end-to-end evidence.
