# SEC-MLIR-P22 implementation report

## Scope and snapshot — 2026-12-17

Completed the existing **P22-14** (per-family readiness), **P22-13**
(predicate proof classification) and **P22-20** (prevalidated defaults) tasks.
P22 remains incomplete. The initial sections below document P22-14; the final
sections record subsequent tasks and their accounting. This is not gate A/B acceptance or
completion of the baseline/predecessor audit (P22-01–05).

HEAD: `989c5f50f413ebedda3f9f1110ea64f039946d81`. The shared checkout contains
uncommitted P21 work. Claude reserves P21-21/22 decimal algorithms and core-member
lowering; this change does not edit those producers, emitters, C++ or native
fixtures. Coordination is recorded in `mlir/compiler-packages-handoff.md`.

## Implementation

`internal/ir/semantic/named_contract_readiness.go` exposes a deterministic,
detached `NamedContractCapabilities(types, carrier)` query. This is capability
metadata, not a new predicate evaluator or a proof that a value is valid.
`namedContractReadiness` is consumed by `buildNamedContractConversion` after
carrier interning, before evaluating the source, constructing target values or
emitting predicate CFG. The complete predicate sequence is preflighted so an
unsupported later check cannot leave earlier checks/source evaluation emitted.
Existing Sema `Unavailable` evidence retains priority.

| Carrier/family | Current conversion-boundary capability |
| --- | --- |
| Integer/byte range, membership, odd/even, multipleOf | Existing integer CFG; exact arbitrary-precision operands retained |
| Selected binary32/64 range, membership, finite | Existing float compare/classify CFG; predicate format must match carrier |
| Fixed-array length/notEmpty | Requires Sema extent proof; cannot be emitted as an unresolved runtime predicate |
| Fixed-array unique, extent > 1 | Existing pairwise CFG with the same `membershipScalarType` equality admission used by sequence membership |
| Fixed-array unique, extent 0/1 | Requires Sema static proof; no fabricated runtime success |
| Non-scalar fixed-array unique | Explicit resolved semantic equality lowering boundary |
| String logical length | Canonical Unicode-scalar predicate plan/lowering boundary |
| String byte length | Canonical UTF-8 payload-byte predicate plan/lowering boundary |
| String membership | Canonical text equality predicate boundary |
| Named slices/mutable slices/dynamic arrays | Named-carrier length/equality and failure-ownership plan boundary |
| Decimal/decimal128 contracts on this constructor path | Resolved decimal predicate plan boundary; does not replace existing fixed-scale paths |
| Regex | MD-010; never admitted as runtime validation |

Unknown predicate kinds, missing/zero multipleOf divisors, mismatched float
formats and unresolved static-only checks produce the existing structured
`UnsupportedFeatureError` with the conversion location. This does not install a
new diagnostic family, schema, runtime service, ownership rule or error payload.
The map describes this conversion builder, not every separate source-level
contract path. In particular it does not claim that existing string operations,
sequence iteration or decimal arithmetic are unavailable everywhere.

No dependency on a later numbered package is introduced: each unavailable row
names the actual missing facts/operations at the P22 boundary. MD-050 is settled
(strings are valid UTF-8) and is not used as a blocker. MD-010 remains open;
there was no new normative ambiguity requiring another MD.

## Changed files

- `internal/ir/semantic/named_contract_readiness.go` — capability query/preflight.
- `internal/ir/semantic/named_contract_conversion.go` — preflight consumption.
- `internal/ir/semantic/named_contract_readiness_test.go` — family matrix, detached
  query, equality boundary, invalid-plan rejection before evaluation and source IR.
- `testdata/semantic_ir/named_contract_readiness.sec` — source conversion fixture.
- `package22-todo.md` — existing P22-14 checked off, with evidence.
- `governance/types.yaml` — existing P22 partial item updated, paths and actual
  verification; no duplicate integration or invented Implemented slice.
- This report and `mlir/compiler-packages-handoff.md`.

No change to `sec/`, `manual/`, missing decisions, schema version or package rules.
No manually created `/tmp` artifacts; native tests use automatically cleaned
`testing.T.TempDir` directories. No commit created.

## Validation

| Command | Actual result |
| --- | --- |
| `go test ./internal/ir/semantic -run TestNamedContract -count=1` | PASS, 0.009s |
| `go test ./internal/ir/semantic -count=1` | PASS, 16.821s |
| `go test -race ./internal/ir/semantic -run TestNamedContract -count=1` | PASS, 1.042s |
| `go test ./internal/traceability -count=1` | PASS, 0.449s |
| `go vet ./internal/ir/semantic` | PASS |
| `go run ./cmd/yamlstatus check` | PASS, 0 problems in 47 fragments |
| `go run ./cmd/yamlstatus -paths -id frontend.type-contracts-v2` | PASS, 135 paths checked |
| `go run ./cmd/yamlstatus fmt -check governance/types.yaml` | PASS, canonical; two pre-existing command-string quotation differences normalized without changing values |
| `git diff --check` | PASS |
| `SEC_MLIR_BIN="$PWD/build/sec-mlir/bin" go test ./cmd/compiler -run 'TestNamedContractConversion|TestNamedFixedArrayContractConversion' -count=1` | PASS, 26.554s; native success exits 42, expected violation traps, first-failure nested payload and intrinsic precedence |

The first source-test draft assumed the lightweight IR helper loaded core error
definitions. It does not; a redeclaration attempt was also correctly rejected by
Sema. The final unit fixture uses ordinary non-try scalar/fixed-array conversion
and checks verified IR; the existing compiler tests above load real core and
cover checked Result/error payloads. No language rule or core trust check was
relaxed to accommodate the test harness.

Full repository, full Sema, LSP and MLIR lit suites were not run for this bounded
Go-only readiness change. No C++ dialect or emitter change was made.

## Accounting and next boundary

P22 TODO unchecked tasks: **30 → 29**. P22-14 is complete; no task was split.
Canonical `frontend.type-contracts-v2` remains **80 implemented / 1 remaining /
12 partial**; `types.yaml` remains **374 implemented / 17 remaining / 18 partial**.
The existing P22 pipeline item stays partial because runtime-plan/provenance,
proof classification, schema/verifier, assignment and additional predicate
families are still owned by the other P22 tasks. This task updates that existing
item rather than pretending that an entire canonical Remaining item closed.


## P22-13 — predicate proof classification — 2026-12-17

Completed the existing task without subdivision. The detached Sema conversion
plan now publishes `ContractProofs []ResolvedContractProof`, one record per
canonical effective condition. Each retains Kind, EffectiveIndex, original
Source token, Class and any Unavailable reason. This metadata includes conditions
that are absent from the runtime operand list because fixed extents or constants
already decide them. It does not duplicate or renumber runtime failure payloads.

The four classes are `ProvenTrue`, `ProvenFalse`, `RuntimeCheck` and
`UnavailableDependency`. Canonical integer constant/satisfaction queries, known
fixed lengths, zero/single-element uniqueness and divisibility by ±1 provide
static facts. Missing operands or unsupported conversion plans do not establish
success. Other conditions conservatively remain runtime obligations. No second
CTE interpreter, source syntax, overload resolver or ownership rule was added.
Read-only queries copy the proof records; tests remove the source AST operands
after analysis and still obtain identical cached facts.

Known false required constant values retain the established S1068 diagnostic,
help and contract source; the producer avoids duplicating the same source error.
The IR preflight rejects false/unavailable/unknown proof classes and unordered
proof sequences before evaluating the conversion operand. Only a matching true
proof can elide its runtime predicate; the source and intrinsic carrier
conversion still execute, and subsequent Kind/DeclarationIndex values are kept.
If all predicates are proved and the intrinsic conversion is infallible, the
existing try route is marked satisfied without a fabricated error branch.

### Regression found and fixed

The new native fixture initially found a type mismatch during Sec-to-LLVM
lowering for `multipleOf 1`: the old builder made an unreferenced violation
block even though the predicate could never fail. Eliding the matching true
proof before block construction removes that invalid leftover CFG. The fixture
checks all-proven try flow, an intrinsic OutOfRange before contracts, a Range
failure at index 0 and a later Odd failure at index 2 across a proved intermediate
predicate. The source-to-IR fixture also requires a single block for a fully
proved conversion. This fix stays in the Go P22 builder, outside Claude's P21
MLIR/decimal working set.

### P22-13 changed files

- `internal/sema/named_contract_proofs.go` (new classification/publication).
- `internal/sema/named_contract_conversion.go` (plan field, publisher and cloning).
- `internal/sema/named_contract_proofs_test.go` (new classification/diagnostic/query tests).
- `internal/ir/semantic/named_contract_readiness.go` (proof preflight and safe elimination query).
- `internal/ir/semantic/named_contract_conversion.go` (elide before CFG; all-proven try route).
- `internal/ir/semantic/named_contract_readiness_test.go` (invalid proof and actual CFG tests).
- `testdata/sema/named_contract_proofs_valid.sec` (new source fixture).
- `testdata/sema/named_contract_proofs_invalid.sec` (new invalid constants fixture).
- `testdata/semantic_ir/named_contract_readiness.sec` (proved conversion fixture).
- `testdata/build/native/named_contract_proofs.sec` (new native failure-order fixture).
- `cmd/compiler/named_contract_proofs_test.go` (new native regression).
- `package22-todo.md`, `governance/types.yaml`, this report and the shared handoff.

No P21/decimal file, C++/emitter, core/stdlib source, missing decision or schema
was changed by this task. No manually created /tmp artifacts or commit.

### P22-13 actual verification

- Full Sema passed, **84.695s**.
- The first full IR run failed `TestDecimalCoreMemberBoundaries`: Claude's
  concurrent P21-23 implementation began accepting runtime RoundingMode while
  that test still expected a boundary. This was flagged in handoff; the P22
  change did not alter that test or decimal core lowering.
- `go test ./internal/ir/semantic -skip '^TestDecimalCoreMemberBoundaries$' -count=1`
  passed, **13.809s**. This is explicitly the suite with one in-flight P21 test
  excluded, not an unconditional full-suite pass.
- Focused Sema/IR race run passed, **1.235s / 1.094s**.
- `SEC_MLIR_BIN="$PWD/build/sec-mlir/bin" go test ./cmd/compiler -run
  'TestNamedContract|TestNamedFixedArrayContractConversion' -count=1` passed,
  **24.777s**, including the new proof-elimination/order fixture (exit 42).
  An earlier retry saw a transient permission error while Claude relinked
  sec-mlir-opt; no permissions or alternate executable were substituted.
- Vet initially passed, later briefly failed on the in-flight P21
  `decimal_conversion.go:73:45` (`ratOne` undefined), then passed again after
  the concurrent edit completed; Codex did not change that file.
- A final full IR recheck (**16.268s**) failed three in-flight P21 tests:
  `TestDecimalCoreMemberBoundaries`,
  `TestDecimalRoundedConversionVerifierRejectsTampering` (old expected failure
  wording), and `TestFixedScaleConstantConversionLowersToConstant` (package-15
  fixed-scale constant caught by the new decimal conversion path). These exact
  failures were sent through handoff. The earlier one-test-skip pass is a
  historical run, not a current full-IR pass.
- Traceability initially passed (**1.114s**) during the combined full run; a
  later run caught concurrent P21 helper `sameFailures` without a rulebook doc
  plus two baseline entries requiring shrinkage. Exact feedback is in handoff;
  the traceability baseline was not expanded or changed by Codex.
- Full repository, LSP and MLIR lit were not run for this bounded change.

P22-13 accounting: TODO unchecked tasks **29 → 28** for that task, **30 → 28** across
the two Codex P22 tasks. Canonical owner remains **80 implemented / 1 remaining /
12 partial**; `types.yaml` remains **374 / 17 / 18**. The broader P22 integration
continues in its existing partial item; no new Implemented slice was invented.
No new normative decision is required for P22-13.


## P22-20 — prevalidated nominal defaults — 2026-12-17

Completed the existing task with the specified ownership/value capability gates.
The canonical Sema `DefaultValueOf` remains the default-selection authority.
Integer, float, decimal and string defaults use their existing typed nominal
constants and independent constant-contract verification. Invalid explicit-default
flags and `NoDefault` resolutions now reject materialization before any value is
emitted; neither can silently substitute an implicit/default representation zero.

A reproduced defect was `array.default result type mismatch` for a named fixed
array default, including one nested in a struct. Named arrays now build their
resolved carrier first and then `named.convert` to the canonical nominal type.
Carrier materialization recursively uses compact `array.fill` templates for
positive lengths and empty `array.construct` for zero length, operations already
supported by the native track. Each template consumes the resolved element
default; a Positive element defaults to 1, not representation zero. Zero length
constructs no element, even when the element is non-defaultable.

The existing DefaultOrigin metadata records the actual declaration/field/element
context. Independent IR verification now checks the nominal array's length,
notEmpty and unique contracts; repeated default elements cannot satisfy unique
for lengths greater than one. Tests mutate these facts and scalar element values,
require rejection, and round-trip the accepted module through serialization.
No new unchecked public cast, predicate evaluator, source syntax or schema is
introduced. Dedicated validated runtime operations remain owned by P22-17.

The native test exposed a second defect: storage of a named array stayed
`!sec.storage<!sec.named<...>>` while the stored value became an LLVM array.
TaggedValues.cpp now unwraps nominal aggregate carriers when converting storage
to an LLVM pointer; the named-array lit fixture covers declare/init/load/return.
No other C++ pass or emitter was modified. `sec-mlir-opt` was rebuilt successfully
(existing upstream deprecated-builder warnings, no errors).

### Actual capability boundaries

- Scalar nominal defaults, represented struct fields and copy-trivial fixed
  named-array defaults are supported; native fixtures cover named integer,
  binary64, UTF-8 string and array fields plus a scalar decimal default.
- Non-trivial named-array ownership cannot be erased through an immediate
  `named.convert`: it is explicitly rejected pending its nominal ownership
  transfer/default plan. Existing ordinary P17 array defaults keep their behavior.
- A zero-length array of non-defaultable reference-containing elements is verified
  in Semantic IR. Its native type representation remains gated by the existing
  reference capability; the native success fixture does not claim that support.
- A named decimal field in a struct verifies as a prevalidated default in IR, but
  physical aggregate conversion leaves a live cast at return. This distinct P21
  implementation bug is reproduced in
  `testdata/build/native/named_contract_defaults_decimal_aggregate_unsupported.sec`
  and tracked as **BUG-000082**, with the existing P21 physical-lowering Remaining
  item updated. It is not a new default-selection decision or a hidden P22 task;
  the native success fixture checks the decimal default outside the aggregate.

### P22-20 changed files

- `internal/ir/semantic/defaults.go`
- `internal/ir/semantic/named_contract_defaults.go` (new)
- `internal/ir/semantic/named_contract_facts.go`
- `internal/ir/semantic/named_contract_defaults_test.go` (new)
- `testdata/semantic_ir/named_contract_defaults.sec` (new)
- `testdata/semantic_ir/named_contract_defaults_unsupported.sec` (new)
- `testdata/sema/named_contract_defaults_invalid.sec` (new)
- `testdata/build/native/named_contract_defaults.sec` (new)
- `cmd/compiler/named_contract_defaults_test.go` (new)
- `mlir/lib/Conversion/SecToLLVM/TaggedValues.cpp`
- `mlir/test/Conversion/SecToLLVM/named-array.mlir`
- `testdata/build/native/named_contract_defaults_decimal_aggregate_unsupported.sec` (new reproducer)
- `bug-reports/open/BUG-000082-decimal-aggregate-return-materialization.md` (new)
- `bug-reports/index.yaml`
- `governance/types.yaml`, `governance/lowering.yaml` (existing P21 item/evidence)
- `package22-todo.md`, this report and the shared handoff.

### P22-20 verification

- Full Semantic IR **15.186s**, traceability **0.487s**, focused race **1.830s**
  and vet passed. No baseline edit was necessary.
- Native default/no-fallback tests passed **6.033s**: host executable exits 42;
  `emit-llvm --target linux-armv7` succeeds (32-bit LLVM emission, not execution);
  invalid explicit defaults emit no IR.
- Rebuilt optimizer; full MLIR lit **338/338 passed**, including the new named
  array storage regression.
- Broader native named-contract/fixed-array subset passed **31.288s** after the
  storage fix; no prior failure-order or checked-conversion regression.
- Governance check: 0 problems in 47 fragments, canonical formatting, 152 current
  owner paths and 77 P21 paths verified; `git diff --check` passes.
- BUG-000082 intentionally reproduces an emission failure; it is not counted
  as native success. The source/report paths and unique bug IDs were validated.
- Full repository, full Sema and LSP suites were not run for this IR/lowering task.
  No core/stdlib/manual source, MD or commit was changed; no manual /tmp files.

P22 unchecked tasks: **28 → 27**. Canonical owner stays **80 implemented /
1 remaining / 12 partial**, `types.yaml` **374 / 17 / 18**. The broader P22
pipeline remains in its existing partial item; no new Implemented slice was
invented. P21's existing physical-lowering Remaining item records BUG-000082
without creating another work ledger or splitting that task.

## P22-33 — Collection contract test matrix (2026-12-17)

Completed the existing task without subdivision. Nineteen source cases exercise
Sema → Semantic IR, independent verification and serialization roundtrips:

- Direct bool/byte/char/rune/int256/uint256/ordinary integer enum/binary32/binary64
  equality, preserving the represented comparison operations and nominal result.
- Static min/max/exact length and notEmpty; zero/singleton string arrays need
  no element-equality operation or runtime failure CFG.
- Valid source with unavailable string, nested-array, struct, zero-width struct,
  nominal scalar and decimal equality or owning dynamic-array conversion receives
  a structured UnsupportedFeatureError with source location, rather than an
  unchecked successful conversion.

Shared/mutable slices have separate builder preflight tests: an absent operand
would fail if evaluated, but the missing failure-ownership plan rejects first
with exact file/line/column. These tests do not claim that reference-type source
declarations themselves accept collection contracts. No new language rule or
missing decision is introduced.

The native fixture tests all nine supported direct scalar families, wide values
beyond 64 bits, enum aliases, NaN (unequal to itself), signed zero (equal), and
repeated infinity. It checks the exact Unique ordinal **4**, after four proven
extent predicates, and exercises zero/singleton string arrays. Existing native
fixed-array tests retain first/last/separated duplicate and panic coverage.

### Defects fixed by the matrix

Enum and string leaf conversion recursively changed container types but omitted
transport for `sec.named.convert`. This caused legalization failure before the
aggregate pass. IntegerEnums.cpp now reuses its existing verified transport;
Strings.cpp transports nominal containers while excluding scalar string
conversions, leaving the dedicated scalar identity lowering responsible for them.
No tagged physical representation or decimal lowering change was needed.
Dedicated lit regressions cover both named array wrappers.

### Changed files

- `internal/ir/semantic/named_collection_contract_matrix_test.go`
- `testdata/semantic_ir/named_collection_contract_matrix.sec.in`
- `cmd/compiler/named_collection_contract_matrix_test.go`
- `testdata/build/native/named_collection_contract_matrix.sec`
- `mlir/lib/Conversion/SecToLLVM/IntegerEnums.cpp`
- `mlir/lib/Conversion/SecToLLVM/Strings.cpp`
- `mlir/test/Conversion/SecToLLVM/named-enum-array.mlir`
- `mlir/test/Conversion/SecToLLVM/named-string-array.mlir`
- `governance/types.yaml`, `package22-todo.md`, this report and shared handoff.

### Verification and accounting

- Full Semantic IR **17.458s**, traceability **0.465s**, final focused race
  **1.706s**, vet passed.
- Rebuilt optimizer; final full lit **342/342** passed. Initial enum/string
  legalization failures are fixed and covered by the final passing run.
- Native/compiler subset **19.633s** passed: new matrix exits 42 and emits
  armv7 LLVM; previous array contract/panic and named default tests also pass.
  32-bit execution, full repository, full Sema and LSP suites were not run.
- No sec/, manual/, MD, traceability-baseline changes or commit. Build log
  removed after inspection; no manual /tmp files were created.

P22 unchecked tasks **27 → 26**. The broader P22 integration remains in its
existing partial item: owner **80 implemented / 1 remaining / 12 partial**,
`types.yaml` **374 / 17 / 18**. Canonical Remaining did not decrease; this closes
one existing package acceptance task rather than inventing another ledger row.

## P22-26 — String scalar/byte length contracts (2026-12-17)

Implemented the complete existing point. Sema snapshots the shared immutable
`StringLengthContractPlan` into source-ordered conversion predicates with exact,
detached `big.Int` bounds. The read-only query deep-copies those bounds; each
published length obligation has a RuntimeCheck proof. Unknown string families
remain unavailable rather than being dropped from a conjunction.

The builder evaluates the source once, reads a named string through its existing
carrier conversion, and uses the represented value-form `string.rune-len` and
`string.byte-len` operations. Min/max/exact scalar and byte length plus notEmpty
use the ordinary ordered Result/try CFG and exact nested core failure payload.
Nominal construction stays after total success. Bounds beyond the selected uint
domain are handled as mathematically constant comparisons, never truncated into
target-sized constants. Missing/negative bounds and absent target width reject
before operand evaluation; regex and string membership keep separate gates.

No new runtime, public string member, schema, pass or dependency on a later
package was introduced. Existing count operations already exist in the track;
MD-050's safe-string valid UTF-8 invariant is settled in types.md §9.5(4)–(5).
The source's mandatory try behavior is preserved.

### Tests and files

- `internal/sema/named_string_contract_conversion.go` (new plan producer)
- `internal/sema/named_contract_conversion.go` (dispatch, exact bound field/copy)
- `internal/sema/named_string_contract_conversion_test.go` (new snapshot tests)
- `internal/sema/named_contract_proofs_test.go` (string proof is now runtime)
- `internal/ir/semantic/named_string_contract_conversion.go` (new predicate lowering)
- `internal/ir/semantic/named_contract_conversion.go` (string operand/check dispatch)
- `internal/ir/semantic/named_contract_readiness.go` (represented length families)
- `internal/ir/semantic/named_contract_readiness_test.go` (updated capability expectation)
- `internal/ir/semantic/named_string_contract_conversion_test.go` (new invalid-plan gates)
- `testdata/semantic_ir/named_string_length_contracts.sec` (Sema plan fixture)
- `testdata/build/native/named_string_length_contracts.sec` (new native matrix)
- `cmd/compiler/named_string_length_contracts_test.go` (native + 32/64 IR roundtrips)
- `governance/types.yaml`, `package22-todo.md`, this report and shared handoff.

The native fixture covers ASCII, BMP/non-BMP, combining marks, embedded NUL,
empty strings, every length/notEmpty family, exact first failure kind/index,
Result propagation and local handlers, a named string input and a byte bound
of 2^64. A counter verifies one operand evaluation on success and failure.
The compiler test deserializes, verifies and roundtrips the real core-loaded IR
for amd64 and armv7, verifies one Source call and independent count operations,
runs the host binary (exit 42), and emits 32-bit LLVM without claiming execution.

Historical BUG-000082 note: Claude's P21-31/32 release reports it fixed and the
report moved to bug-reports/fixed/. Earlier P22-20 failure evidence above records
its state at that run, not a current blocker. This task does not rename its
reproducer or modify decimal lowering.

### P22-26 verification and accounting

- Full Semantic IR **19.617s**, traceability **0.567s**, full Sema **63.590s**
  passed. The initial combined run had one obsolete proof expectation
  (`Text` still expected UnavailableDependency); it was updated to RuntimeCheck,
  then the entire Sema suite passed on rerun.
- Final focused race **1.387s / 1.103s**, vet passed for Sema, IR and compiler.
- Focused native/compiler string test **15.257s** passed, then the broader native
  named-contract/fixed-array/collection subset passed **60.188s**.
- Ledger: 0 problems in 47 fragments, 167 owner paths valid, canonical formatting
  and `git diff --check` pass. Full repository/LSP/lit suites were not rerun;
  this task changed no C++ pass or schema and rebuilt no optimizer.
- No sec/, manual/, MD, traceability-baseline changes or commit; no manual /tmp
  files. Claude's P21-33/34 decimal work is preserved and untouched.

P22 unchecked tasks **26 → 25**. Canonical counts are unchanged: owner
**80 implemented / 1 remaining / 12 partial**, `types.yaml` **374 / 17 / 18**.
The overall P22 pipeline remains in its existing partial item; string membership,
regex, broader collection work, schema operations and checked assignment retain
separate tasks. No additional Implemented slice was invented.

## P22-32 — Complete string runtime matrix (2026-12-17)

Completed the existing point using the P22-26 matrix plus new inherited and
capability-boundary tests. Sixteen deterministic valid UTF-8 inputs compare the
native result with the shared immutable string-contract evaluator: empty/ASCII,
BMP/non-BMP, combining marks, embedded NUL, 2 scalars/4 bytes, boundary scalar
U+10FFFF, and independent byte/scalar failures. Effective ancestor order passes
through Base → Child → Alias; failures must retain the owning declaration's
local ordinal. P22-26 retains all seven families, source-once counters, exact
nested core errors, Result/local handlers and 32/64 IR roundtrips.

### Defect exposed and fixed

The single-emoji case reproduced a wrong payload: Child.minLen should report
local index 0, but received flattened index 2. StringLengthContractPlan now
follows nominal ancestry to resolve the clause's declaration-local index.
ResolvedContractPredicate.EffectiveIndex separately associates a predicate with
its ordered proof; public DeclarationIndex no longer doubles as that key.
Existing integer/float/array producers initialize the effective field without
changing their payload behavior. String snapshot tests cover both Child and a
further Alias, retaining exact detached bounds and RuntimeCheck facts.

This completes string inheritance; broader numeric origin/local-ordinal work
remains within the already open P22-30 task. It is not silently claimed here.
No missing decision or new Remaining row was necessary.

### Actual boundaries

Both pure string membership and a conjunction of membership with a supported
length clause pass source checking. Each is rejected on emit-ir, emit-sec-mlir
and emit-llvm with one structured compiler-capability diagnostic, nonzero source
line/column and help. Every route preserves an existing output file.
Thus a supported length clause cannot erase an unsupported family. Existing
string operations supply actual native support for counts; no artificial
forward dependency on a future package is introduced. Regex retains MD-010.

### P22-32 changed files

- `cmd/compiler/named_string_inherited_contracts_test.go` (new)
- `testdata/build/native/named_string_inherited_contracts.sec.in` (new)
- `cmd/compiler/named_string_contract_boundary_test.go` (new)
- `testdata/semantic_ir/named_string_contract_boundary.sec.in` (new)
- `internal/sema/string_contracts.go`
- `internal/sema/named_string_contract_conversion.go`
- `internal/sema/named_contract_conversion.go`
- `internal/sema/named_contract_proofs.go`
- `internal/sema/float_checked_getters.go` (mechanical effective-index initialization)
- `internal/ir/semantic/named_contract_readiness.go`
- `internal/sema/named_string_contract_conversion_test.go`
- `testdata/semantic_ir/named_string_length_contracts.sec`
- `governance/types.yaml`, `package22-todo.md`, this report and shared handoff.

### P22-32 verification and accounting

- Full Sema **73.013s**, Semantic IR **21.342s**, traceability **0.594s** pass.
- Focused race **1.503s / 1.121s**, final alias snapshot race **1.044s**, vet
  pass. No traceability-baseline changes.
- Combined inherited/native string/structured boundary subset passed **29.481s**.
  The initial inherited differential had reproduced exit 5 (wrong local index),
  now fixed. Test source quoting uses Sec's braced escapes; membership-before-
  length syntax keeps the mixed-family source valid. Boundary checks require
  category/classification, source line/column and help; optional notes are not
  mandatory for a diagnostic that already carries its primary source span.
- No C++, schema, decimal/P21, sec/ or manual edits; no optimizer rebuild.
  Full repository/LSP/lit suites were not run for this Go-only plan/test task.
  Temporary compiler sources/output files use testing.T.TempDir cleanup;
  no manually created /tmp files or commit.

P22 unchecked tasks **25 → 24**. Canonical owner stays **80 implemented /
1 remaining / 12 partial**, `types.yaml` **374 / 17 / 18**. The wider P22
pipeline remains partial; the existing package task closes without adding an
Implemented slice or changing canonical Remaining counts.

Final P22-32 native/capability/numeric-proof-order subset: **19.669s passed**,
including the strengthened source-column/help and output-preservation checks.
Ledger final checks: 0 problems/47 fragments, 172 owner paths, canonical fmt and
diff checks pass.

## P22-27 — Collection predicate lowering (2026-12-17)

Completed the existing capability-bounded collection task. Fixed-array length,
notEmpty and zero/single-element unique remain canonical extent proofs; runtime
unique compares direct represented elements using guarded extracts and bounded
nested loops. Unsupported source legality never substitutes for a missing
ownership/equality/representation plan.

Added the existing nominal integer/binary-float carrier read to direct element
equality. Array extracts still have their original nominal element type; only
comparison operands read the represented carrier through named.convert. The
validated result retains its nominal array identity. No value-byte comparison,
recursive uniqueness, speculative nominal construction, hidden allocation or
unchecked cast was introduced.

Only already represented nominal reads are admitted. Named bool/char/rune/enum
reads, string/decimal/aggregate equality and owning dynamic/slice conversion
retain explicit capability gates. The canonical Sema non-fixed carrier diagnostic
now names missing collection length/equality/failure-ownership plans. Ordinary
P16/P18 operations alone do not supply those named-conversion plans.

Extracted the cohesive fixed-array unique builder into
`internal/ir/semantic/named_contract_collection.go`. It reuses existing membership
equality and verifier-recognized nominal carrier reads; the global membership
feature was not broadened. Readiness and actual construction share the same
admission helper.

### P22-27 changed files

- `internal/ir/semantic/named_contract_collection.go` (new focused helper)
- `internal/ir/semantic/named_contract_conversion.go` (unique extraction/ownership preflight)
- `internal/ir/semantic/named_contract_readiness.go`
- `internal/ir/semantic/named_contract_readiness_test.go`
- `internal/ir/semantic/named_collection_contract_matrix_test.go`
- `internal/sema/named_contract_conversion.go` (ownership-boundary explanation)
- `cmd/compiler/named_collection_contract_boundary_test.go` (new)
- `testdata/build/native/named_collection_contract_matrix.sec`
- `governance/types.yaml`, `package22-todo.md`, this report and shared handoff.

### Test coverage and boundaries

- Source-to-IR verification/roundtrip matrix now admits named integer and
  binary-float equality and keeps nominal bool reads gated.
- Carrier capability tests cover named/alias integer, unsigned, byte and float
  admission, and unsupported nominal bool/character/rune/enum/text/decimal/
  aggregate reads. Zero/singleton static proofs need no runtime read capability.
- Native matrix adds constrained int8 elements through a second alias, duplicate
  and distinct values, nominal binary-float NaNs and signed-zero duplicates;
  exact Unique ordinal remains 4. Existing nine scalar families and 32-bit LLVM
  emission remain covered.
- Seven legal unsupported families are checked before emission and tested across
  IR, Sec MLIR and LLVM publication boundaries. One capability error is required;
  the valid naked conversion's A2011 information advisory remains allowed.
  Existing output files must remain unchanged.
- Shared/mutable slice preflight rejection remains covered by the existing
  matrix. This does not claim that reference-type source declarations accept
  collection contracts or that named dynamic owners have failure-transfer plans.

The selected native entry rejects dynamic-owner type representation before it
can consume a named conversion plan; emit-ir/Sec MLIR reach the more specific
named-carrier plan gate. The boundary test asserts each actual first gate,
rather than pretending every route reaches the same stage.

Canonical Sema copy/destruction facts are checked before source evaluation for
runtime unique reads. A represented scalar carrier cannot override a nominal
noCopy policy. A regression with an intentionally absent operand verifies this
preflight gate; static zero/single-element proofs require no element read.

P22-27 boundary suite: **61.254s passed**, covering all seven valid unsupported
families on all three emission routes. Earlier test assertions were corrected
to preserve A2011 informational diagnostics and assert the native dynamic-owner
route's actual earlier type gate.

### Final P22-27 verification and accounting

- Full Sema **75.344s** passed after the explanatory ownership-gate change.
- Final IR **16.831s**, traceability **0.556s**, race **2.102s**, vet passed
  after adding the canonical noCopy/destruction preflight.
- Final native/32-bit-emission/duplicate-panic subset **17.276s** passed;
  the seven-family/three-route boundary suite passed **61.254s**.
- Ledger 0 problems/47 fragments, 174 owner paths, canonical fmt and diff checks
  pass. No full repository/LSP/lit rerun, no C++/schema/optimizer/P21 decimal/
  sec/manual/MD/baseline changes or commit. Generated boundary sources/output
  use T.TempDir cleanup; no manually created /tmp files.

P22 unchecked tasks **24 → 23**. Canonical owner stays **80 implemented /
1 remaining / 12 partial**, `types.yaml` **374 / 17 / 18**. The wider P22
pipeline remains partial; this completes the existing capability-bounded
lowering task, including its deliberate unsupported boundaries, rather than
claiming universal collection support or adding another Implemented slice.

## P22-30 — source-to-IR order, origin and failure matrix (2026-12-17)

Completed the existing task without another checklist slice. Shared Sema ancestry
identifies each effective clause's nominal owning declaration, source token and
zero-based ordinal inside that declaration. Integer, binary-float, fixed-array
Unique and string predicates use it; EffectiveIndex remains the separate proof
position. This fixes inherited numeric/float/array payload indices, including
repeated Range clauses. Getter/conversion queries detach origins/exact operands.

Optional ContractFact.Origin retains actual Semantic IR TypeIDs, local ordinals
and locations. ContractFact.DeclarationIndex keeps its effective-index meaning.
The nominal builder installs complete inherited bundles; independent verification
rejects changed inherited content/owners, wrong local ordinals, truncated prefixes
and partial/invalid bundles. Strict JSON roundtrips the facts; diagnostics show a
separate origin list. Absence preserves legacy metadata semantics; locations are
structural, not authenticated source content. This additive leaf keeps Semantic
IR/transport versions unchanged under SCHEMA.md. Decimal Scale retains separate
P21 metadata rather than an incomplete origin bundle; decimal predicate plans and
schema-18 dedicated operations/emitter remain explicitly with existing owners.

Source tests freeze arithmetic CTE range/divisor/length operands and cover aliases,
separate nominal result IDs, static/dynamic proofs and constant construction
without runtime checks. Mutation cases verify origin/content/prefix invariants.
The native matrix checks intrinsic OutOfRange first, ancestor-before-descendant
failure, statically true intermediate multipleOf 1, local Odd/Range/Finite indices
and Unique index 0 after inherited extent proofs. Existing inherited Unicode
string differential tests pass. Native integer reads explicitly go through their
int8 carrier before widening; no new width-changing named conversion is claimed.

Changed files:
- internal/sema/named_contract_origin.go, named_contract_snapshots.go (new)
- internal/sema/named_contract_conversion.go, named_contract_proofs.go,
  named_string_contract_conversion.go, string_contracts.go, float_checked_getters.go
- internal/ir/semantic/named_contract_origins.go (new), named_scalar.go,
  named_contract_facts.go, verifier.go, printer.go, SCHEMA.md
- internal/sema/named_contract_origin_test.go,
  internal/ir/semantic/named_contract_origins_test.go,
  cmd/compiler/named_contract_origins_test.go (new)
- testdata/sema/named_contract_origins.sec,
  testdata/build/native/named_contract_origins.sec (new)
- governance/types.yaml, package22-todo.md, this report and shared handoff.

Verification:
- Full Sema58.605s / Semantic IR15.995s / traceability0.506s passed; vet passed.
- Final focused race: Sema1.152s / IR2.341s passed.
- Native/compiler subset11.681s passed; new fixture exits42. CLI JSON verifies
  and roundtrips. ARMv7 LLVM emission passes; ARM execution is not claimed.
- Ledger0 problems/47 fragments,184 owner paths; canonical format/diff pass.
- No full repo/LSP/lit run, C++/optimizer/schema/P21 decimal/sec/manual/MD/baseline
  changes or commit. Early tests caught the separate decimal Scale fact shape
  and overly restrictive fixture assumptions, corrected before final passes.
  Manually created temporary log/owner snapshot removed; test outputs use TempDir.

P22 unchecked tasks23->22. Owner80 implemented/1 remaining/12 partial;
types.yaml374/17/18. The wider P22 pipeline stays partial; canonical Remaining
does not decrease for completion of this task within that partial work item.

## P22-29 — target and restricted-effect capability matrix (2026-12-17)

Completed the existing capability-check task. Seventeen @noAlloc functions cover
all represented integer range/membership/parity/divisibility, binary float
range/membership/finite, string scalar/UTF-8 byte length/notEmpty and fixed-array
extent/Unique families. Real-core compiler JSON verifies and roundtrips on
linux-amd64 and linux-armv7; both LLVM targets emit, and the host matrix exits42.
Scalar/text functions also retain @noPanic. ARM execution is not claimed.

Fixed canonical allocation coverage: recorded non-decimal named conversions now
supply positive evidence for represented primitive checks instead of being
classified as unknown calls. The AST walk still visits operand calls, copies and
cleanup. Unknown ownership/equality/decimal plans stay conservative. Root-level
noalloc policy is tested at32/64 bits on a covered scalar graph; the larger native
fixture's main is not marked @noAlloc because canonical Result cleanup coverage
is still conservative. This does not claim whole-program noalloc qualification
for incomplete cleanup graphs or any missing allocator/provider implementation.

Two bugs exposed by the matrix are fixed:
- Constant multipleOf remainder guards no longer contradict @noPanic solely
  because an impossible failure endpoint exists. Independent IR evidence from
  the actual constant divisor (magnitude >1) refines reachability. All ordinary
  checked-operation guards remain mandatory. Zero/-1/unknown operands and
  unproved division do not gain that proof.
- Retain the already carrier-shaped divisor's sign: abs(MinInt) would overflow
  the signed carrier. A native int8 multipleOf -128 regression checks -128/1.
  Out-of-carrier/unsigned-negative divisors remain Sema errors, never truncation.

Runtime Unique under @noPanic still lacks represented loop-index/bounds safety
proofs. It now fails before source evaluation with UnsupportedFeatureError and
source-located compiler-capability diagnostics instead of an internal verifier
failure. Existing outputs are preserved across emit-ir, emit-sec-mlir and
emit-llvm. @noAlloc Unique remains supported; no generic equality or ownership
plan is invented. Existing capability tests retain slice/dynamic-owner,
nonrepresented equality, decimal, missing format/extent and MD-010 boundaries.

Changed files:
- internal/sema/named_contract_allocation.go (new), allocation_facts.go
- internal/ir/semantic/remainder_effects.go (new), panic.go,
  named_contract_conversion.go (restricted gate and divisor sign only; concurrent
  P21 fixed-scale branch preserved)
- internal/sema/named_contract_noalloc_test.go (new)
- internal/ir/semantic/remainder_effects_test.go (new)
- cmd/compiler/named_contract_noalloc_test.go (new)
- testdata/build/native/named_contract_noalloc.sec (new)
- governance/types.yaml, package22-todo.md, this report and shared handoff.

Verification:
- Final compiler/native/profile-boundary matrix25.586s passed; host exit42,
  target32/64 JSON/LLVM and unchanged-output capability checks.
- Final full IR18.410s / traceability0.552s passed; vet passed.
- Focused race Sema1.472s / IR1.195s passed, including canonical allocation
  effect guards, unknown ownership/decimal boundaries and negative remainder
  reachability evidence. Sema noalloc root graph passes on32/64 bits; operand
  allocation and naked contract panic effects retain diagnostics.
- Full Sema failed74.122s at the concurrent P21 test
  TestResolvedDecimalConversionGuardBoundaries, decimal_conversion_plan_test.go:262
  (old contract-bypass expectation versus the newly available decimal plan).
  Flagged in handoff; reserved decimal files preserved. An early concurrent
  decimal-negative test helper compile collision was resolved before final IR.
  These failures are not reported as full-suite passes.
- Governance0 problems/47 fragments,192 owner paths present; fmt/diff pass.
- No full repo/LSP/lit run, C++/optimizer/schema change, P21 decimal/sec/manual/
  MD/baseline edits or commit. Test outputs use TempDir; no manual /tmp files.

P22 unchecked tasks22->21. Canonical owner80 implemented/1 remaining/12 partial;
types.yaml374/17/18. The P22 pipeline stays partial and canonical Remaining
therefore does not decrease for this task closure. No new Implemented slice.

Final P22-29 Sema isolation run: `go test ./internal/sema -skip
'^TestResolvedDecimalConversionGuardBoundaries$' -count=1` passed61.981s.
Exactly that concurrent P21 expectation was skipped; all other Sema tests ran.
The unfiltered failure remains recorded separately and was not edited away.

## P22-03/04 — current authority and decision reconciliation (2026-12-17)

Completed both existing audit tasks. This is specification/governance integration,
not a new compiler implementation or schema-18 activation. The October baseline
in the original package remains historical; it is not a live prerequisite verdict.
No numbered canonical paragraph was renumbered and no MD was created/reopened.

| Current authority | P22 obligation and reconciliation |
| --- | --- |
| contracts.md §§2–13.1,16 | Named-only conditions, effective ancestor/local sequence, exact CTE operands, declaration-local ordinals. MD-131 allows ordinary checked mutation with ContractFailure; try preserves typed failures. Scale facts follow MD-049. |
| types.md §§25–28,45A | Missing relations are source errors; intrinsic checks precede declared contracts. Fixed-scale decimal checks preserve placement/width/error order. MD-169 remains the existing unsuffixed-literal question. |
| default_values.md §§4,6–13,20–23 | Explicit defaults must be statically valid/materializable; invalid explicit defaults never fall back. Named constants retain nominal identity. Aggregate/owner materialization needs actual plans. |
| compile_time_evaluation.md §§1–6, required contexts | The owning construct supplies the required type/domain; canonical semantic CTE establishes operands once. No local contract interpreter or optimistic runtime proof. |
| operators.md §§24–26,44 | Numeric arithmetic and rounding are separate from conversion/contract failures. Preserve current named and decimal operator identities. |
| collections.md §§3.1,8.3–8.4 and contracts.md §9 | Logical count differs from payload bytes; direct semantic equality differs from object bytes. Indexed writes and collection ownership use their canonical typed plans. |
| runtime_checks.md §§24,28,50.1 | Protected checked failures use their error channel; naked try does not catch arbitrary callee panic. Scalar/text noalloc/noPanic and unsupported equality/owner gates remain explicit. |
| errorhandling.md §§8,12,23,35 | Partial handlers, propagation, candidate isolation and checked assignment failure order remain canonical; no artificial source-level Ok(()) assignment result. |
| MD-012/MD-048 and sec/core/error.sec | Complete ConversionError declaration order is OutOfRange, InvalidScalar, PrecisionLoss, ScaleOverflow, NonFinite, Contract, InvalidDomain. The latter was missing in the retained compatibility note. No new public family, payload field or physical tag rule. |
| MD-050/071/072 applied correction | Strings are always valid UTF-8; scalar/byte length checks are independent. Removed the false open invalid-string policy from the P22 proposal/manifest/amendment/decision index. |
| semantic_ir.md §§7–8,10–16,25,40–48,54,58–59,71,96–108,124 and SCHEMA.md | Canonical type/Place/ownership/try evidence is authoritative. P22 records/operations are still proposed where not installed. Executable Semantic IR and transport versions remain1; document versions and output schema are independent. |
| sec_mlir.md, sec_mlir_dialect.md, sec_mlir_lowering.md | One MD-101 track, represented operations and explicit capability boundaries. Existing module registries include v17; fixed the two stale current-specification16 headers to17. No automatic output-schema change. |
| P22 amendment crosswalk and retained version18 snapshots | Existing frontend.type-contracts-v2 owner retained. Existing v17 admission is evidence for its own boundary only; P22 contract.check/validated construction/pass/schema18 tasks remain open. No forward-package prerequisite introduced. |

Decision reconciliation against current missing-decisions.yaml and applied
corrections:
- MD-010 remains open: S1058 and the dedicated-regex-rulebook boundary remain.
- MD-050 is resolved by the applied2026-10-17 correction and is absent from the
  open registry intentionally. No replacement-character policy is invented.
- P21-D1/D2/D3 are resolved by MD-066/067/068 (approved2026-10-28), respectively:
  signed int32 decimal scale/result policy, ArithmeticError including
  ScaleOverflow/PrecisionExhausted, and decimal128 member parity. Decision
  acceptance does not itself prove a backend/package implemented.
- MD-169 remains open under its existing source/P21 owner; P22 does not decide
  unsuffixed explicit-conversion literal shaping.
- New missing decisions use canonical MD IDs after duplicate checks; historical
  Pxx-Dy labels remain references, not a second decision registry.

Changed files:
- rules/mlir/normative-sync/sec_p20_p21_conversion_compatibility_package22.md
- rules/mlir/semantic-ir/sec_semantic_ir_named_contracts_package22.md
- rules/mlir/packages/sec-mlir-dialect_package22.md/.yaml
- rules/mlir/packages/sec-mlir-dialect_package22_decision-index.md
- rules/mlir/sec_mlir_dialect.md and sec_mlir_lowering.md (one header line each)
- language-rulebook-status.md (current specification inventory clauses)
- package22-todo.md, governance/types.yaml, this report and shared handoff.

Validation includes changed Markdown targets, every manifest normative source,
manifest YAML and registry/applied-decision consistency, plus existing schema
selection/default-preservation and rulebook publication tests. No new unit test
mirrors these reversible documentation edits. Full compiler/native/LSP/lit suites
are not rerun for this audit. No Go/C++/sec/manual/compiler-schema change or commit;
no manual /tmp files. P22 unchecked21->19; canonical owner80/1/12 and
types374/17/18 stay unchanged because the P22 integration remains partial.

Final P22-03/04 validation: schema/default-preservation controls0.007s,
rulebook-publication tests1.170s and cached traceability passed. Changed Markdown
links, all manifest sources/YAML, decision references and unchanged numbered
heading identities validated. Ledger0 problems/47 fragments,195 owner paths;
canonical formatting and diff checks pass. Current owner80/1/12 and types374/17/18
remain unchanged. Shared handoff was reread and our claim replaced with a release.

## P22-17 — ContractCheckOp and ConstructNamedValidatedOp (2026-12-17, Claude)

Closes P22-17. Part of P22-16 is also done: the predicate plan and the
ordered-sequence records. `CheckedNamedAssignmentCommitPlan` stays with
P22-19.

**Before.** Each runtime predicate branched directly to its violation
block. Predicate identity lived only in Sema's detached plans, the nominal
`ContractFact` origins and the error payload. The nominal value was an
ordinary `named.convert`.

**Now.**

- **`contract.check`.** The predicate's ordinary expansion (integer/float
  compares, parity, remainder, membership, string counts, fixed-array
  unique) branches to a rejected block. The passing path and the rejected
  block meet in a block whose bool parameter feeds `contract.check`.
  - The op's operands are the carrier value and the expansion result.
  - Its `ContractCheckPlan` names the target, the effective ordinal into
    the target's `ContractFacts`, the `ContractKind`, the declaring type,
    the public `DeclarationIndex` and the `runtime-check` proof.
  - A `cond.br` on the result continues on the true edge. The false edge
    holds the violation: the `ContractFailure` panic without `try`, or
    `ConversionError.Contract(ContractError.Violation { Kind,
    DeclarationIndex })` under `try`.
- **`named.construct-validated`.** This is the only way the nominal value is
  constructed in these paths. Its `ContractSequence` lists every effective
  contract in order, as a runtime check (naming its `contract.check`) or a
  Sema proof. A proven constant becomes an all-proven validated
  construction.
- **Paths covered.** Checked conversions into constrained named integer,
  float, string and fixed-array types, and checked float getters (MD-150).
- **Verifier.**
  - A check must match its target's fact: kind, origin and declaration
    index.
  - Its result has one use, the `cond.br` ending its block, and both edges
    enter blocks reached only from it.
  - The false edge must panic with `ContractFailure` or build the matching
    `ContractError.Violation`.
  - The construction needs one entry per effective contract, in order. Each
    runtime entry names the check of that contract over the same value, and
    that check's true edge dominates the construction. Checks run in
    effective order.
  - A runtime `named.convert` into a constrained type is rejected.
    Constants, signed constant literals, prevalidated defaults and MD-049
    fixed-scale decimal types are still admitted.
- **Consumers.** String facts, layout references and layout obligations
  classify the construction like `named.convert`.
- **Emission.** Schema 18 is not installed (P22-21), so no `sec.contract.*`
  op exists yet. The emitter lowers `contract.check` to its expansion result
  through a `cf.br` block argument, and the construction to
  `sec.named.convert`. Generated code is unchanged after canonicalization.
- **Version.** Semantic IR `Version` stays 1 (§ 23); see the note in
  `internal/ir/semantic/SCHEMA.md`.

**Tests.**

- `TestContractChecksGuardValidatedConstruction`.
- `TestContractCheckVerifierRejectsTampering`: wrong kind, wrong
  declaration index, missing entry, reordered entries, misattributed check,
  unproven skip, swapped edges, unchecked construction and a second use.
- Existing expectations updated from `named.convert` to `contract.check` /
  `named.construct-validated`:
  - `named_collection_contract_matrix_test.go`,
    `named_contract_origins_test.go`, `named_contract_readiness_test.go`;
  - `cmd/compiler`: `named_contract_conversion_test.go`,
    `named_contract_array_test.go`,
    `named_string_length_contracts_test.go`.

**Remaining.**

- P22-19: the checked assignment commit plan.
- P22-21..24: schema 18, `sec.contract.*` emission and
  `--sec-verify-named-contracts`.
- The decimal predicate transport, including MD-049 fixed-scale checks.

## P22-21..24 — Schema 18, emission and `--sec-verify-named-contracts` (2026-12-18, Claude)

Closes P22-21, P22-22, P22-23 and P22-24, and advances P22-25 (its pass is
registered). The exact spellings are in dialect v18 § 12.

**Before.** Schema 18 was not installed. Semantic IR's `contract.check`
became a `cf.br` block argument, and `named.construct-validated` became
`sec.named.convert`. Contract identity did not reach Sec MLIR.

**Now.**

- **Dialect (P22-21).** Schema 18 is accepted and adds:
  - `sec.contract.check (value, accepted : i1) -> i1`, with the properties
    `contract_target`, `contract_kind`, `contract_origin_type`,
    `contract_declaration_index`, `contract_predicate_plan_id` and
    `contract_proof`;
  - `sec.contract.validated_named (value, checks…) -> !sec.named`, with
    `contract_sequence`;
  - the module table `sec.named_contracts`;
  - `sec.contract_proof = "prevalidated-default"` on `sec.named.convert`.

  `!sec.named` and the core enum/union errors are reused. No
  `sec.contract.violation` and no new type are added. The operation
  verifiers check:
  - the schema;
  - the admitted ContractKind names; `Regex` is never admitted;
  - kind/carrier applicability; fixed arrays are the only collection;
  - the carrier type, the sequence order and check attribution.
- **Emission (P22-22).** From schema 18 the emitter writes the verified
  Semantic IR plans as the new operations and the table from the
  `ContractFacts` origins. The source location is the operation's `loc`.
  - Schema 17 and earlier are unchanged.
  - The default and CLI schemas are unchanged.
  - A test-only hook (`explicitDialectSchema`, set through
    `SEC_TEST_DIALECT_SCHEMA` in the CLI test subprocess) runs native
    programs at schema 18.
- **Verifier (P22-23).** `--sec-verify-named-contracts` runs with every
  track verification. It checks:
  - plan match: kind, declaring type and declaration index;
  - one guarding `cf.cond_br` ending the check's block, with polarity;
  - single-predecessor edges;
  - the exact `ContractError.Violation` payload, wrapped only in
    `ConversionError.Contract`, or the `ContractFailure` panic;
  - intrinsic success before a candidate check;
  - ordered success dominance of the construction;
  - no runtime `sec.named.convert` into a constrained type, except a widening
    from a derived type, a constant, a prevalidated default, or an MD-049
    fixed-scale type.
- **Lowering.** `--sec-lower-named-contract-predicates` runs first in
  `--sec-lower-to-llvm` and replaces the markers with the accepted flag and
  `sec.named.convert`. Float `in` and plan-driven predicate lowering remain
  P22-25.
- **Fixtures (P22-24).**
  - `named-contracts.mlir`: round trip, verification and lowering.
  - `invalid-named-contract-ops.mlir`: 17 negatives, covering unknown kind,
    regex, inapplicable kinds and unsupported collection families, carrier,
    proof, reordered, misattributed, other value, missing/extra checks,
    unknown proof, duplicate table origin, regex in the table, schema 17,
    and a misplaced proof attribute.
  - `Analysis/invalid-named-contracts.mlir`: 16 negatives, covering missing
    plan, plan range, misattribution, wrong origin index, swapped edges,
    wrong payload index/kind, ConversionError substitution, wrong panic
    reason, a reused check, reordered checks, failure edge into the
    construction, unchecked construction, intrinsic order, sequence length
    and sequence kinds.

**Tests.**

- `TestNamedContractsEmitAtSchema18Only`: schema 17 has no schema-18
  spelling; schema 18 has the table and the operations, verifies, and
  rejects a misattributed check and an unchecked construction.
- `TestNamedContractsRunAtSchema18`: all twelve native named-contract and
  fixed-scale decimal fixtures build at schema 18 and exit 42; a violation
  without `try` traps.
- The unknown-schema boundary in `emitter_options_test.go`,
  `ownership_capabilities_test.go` and `slice_verification_matrix_test.go`
  moved from 18 to 19.
- `TestVerifySecUsesSecAwareDriver` expects the new pass.

**Remaining.** P22-19 (checked assignment commit), P22-25 (float `in`,
plan-driven predicate lowering), and making schema 18 the default emission
schema together with the earlier schema switches.

## P22-19 — Checked named assignment commit (2026-12-18, Claude)

Closes P22-19 and the rest of P22-16.

**Before.** `try p = Percent(x)` was rejected in Semantic IR, and Sema gave
every try assignment into a constrained target the `ContractError` channel.

**Now.**

- **Sema.** The error channel follows the right-hand side (owner decision
  2026-12-18). A checked conversion uses `ConversionError` and protects its
  own intrinsic and contract points; checks inside its argument keep their
  own behavior. Other value checks (`try p += n`, `try p = q`) keep
  `ContractError`. contracts.md § 12(2) and errorhandling.md § 23 state this.
- **Semantic IR.** `CheckedNamedAssignmentCommitPlan` sits on the
  `named.construct-validated` that a constrained assignment stores. It holds:
  - the form, `try` or `panic`;
  - the transfer: `copy`, or `replace-owned` from the assignment's P17
    replacement fact;
  - for the try form, the `ConversionError` channel.

  It prints as `{commit=form:transfer[:!channel]}`.
- **Lowering.** The conversion is built once with its points routed to the
  ConversionError failure edge. The success edge stores through the ordinary
  assignment lowering of the target. The failure edge propagates, fails the
  test invocation or enters the local handlers. The destination is unchanged
  there: no old destructor runs and no cleanup registration changes.
- **Rejected.** A place whose evaluation must precede the conversion
  (operators.md § 12(3)) is rejected, not reordered. Examples are an index
  with a call, or an index that is not proven.
- **Verifier.** Checks the form/transfer vocabulary and the try-only
  ConversionError channel.

**Tests.**

- `TestCheckedNamedAssignmentCommit`, `TestCheckedNamedAssignmentCommitVerifier`
  (four tamper cases) and `TestCheckedNamedAssignmentRejectsEffectfulPlace`.
- Native `TestCheckedNamedAssignmentRuns`: local, field and constant element,
  propagation and handlers. Failures leave the old value. Intrinsic
  OutOfRange, Range and Even all leave through ConversionError. Exit 42.
  The referent form is checked through Semantic IR, because the native track
  does not lower references yet.

## P22-25 — Predicate lowering and variable-scale decimal membership (2026-12-18, Claude)

Closes P22-25.

**Findings.**
- Float `in` was already lowered from the plan: ordered equality per member,
  and NaN only by classification. `named_contract_noalloc` runs it at the
  default schema and at schema 18. The todo note was out of date.
- The predicates are plan-driven. Semantic IR expands each resolved
  predicate plan into exact Arith/CF operations that meet in
  `contract.check`. The check keeps the origin and the declaration ordinal
  until `--sec-lower-named-contract-predicates` replaces it with its
  accepted flag. This meets § 25 without rewriting established code.

**New.**
- **Sema.** A named decimal without a fixed scale (MD-049 § 1(3)(d)) gets
  ordinary `In` predicates with exact members (`ResolvedDecimalValue`, the
  smallest exact scale). Gates:
  - another source type (intrinsic conversion), a unit-bearing operand and
    any other contract family stay explicitly unavailable;
  - constant arguments keep their Sema proof.
- **Semantic IR.** The predicate compares the value with each member through
  `decimal.compare eq`, so the match is numeric and does not depend on scale.
  It then goes through `contract.check` and `named.construct-validated`. Its
  try form gives `ConversionError.Contract(ContractError.Violation { In, … })`
  and its panic form gives ContractFailure. The readiness map admits `In` for
  decimal and decimal128 carriers.

**Tests.**
- `TestDecimalMembershipContractCheck` and
  `TestDecimalMembershipContractGatesIntrinsicSource`.
- The native fixture `named_contract_decimal_membership` in
  `TestNamedContractConversionRuns` and at schema 18 in
  `TestNamedContractsRunAtSchema18`.
- `TestDecimalMembershipConversionPanics` (trap).

**Fixed-scale decimal (also closed here).**
- Conversions, T op T and checked core members of a fixed-scale decimal type
  now check their grid contracts as `contract.check`, with an exact
  `decimal.compare` expansion. The plan holds the ContractFacts position and
  the public source ordinal. The value is published only through
  `named.construct-validated`. The verifier no longer exempts fixed-scale
  types from the rule against unchecked `named.convert`.
- Decimal types now carry contract origins. The scale clause has no fact but
  counts in source order. `ContractFact.DeclarationIndex` is the fact
  position.
- **Bug fixed.** `ConversionError.Contract` reported the effective index
  instead of the declaring type's local ordinal. For
  `type Sub Price in [2.5, 50] range 2..60` over
  `type Price decimal range 0..100 scale 2`, Sub's membership was reported
  as index 2 instead of 0.
- Tests: `TestFixedScaleDecimalContractChecks` and the native
  `decimal_fixed_scale_origins` at the default schema and at schema 18.

## Closure (2026-12-22)

Closes P22-01, 02, 05, 31 and 34–40. All 40 checklist points are done.

### Snapshot and toolchain (P22-01)

- Started at `be901f2f`. The implementation is in `7a6fdcff`. The closing
  edits (owner decision on untried strings, stale tests, this report) are
  uncommitted on top of it.
- Untracked at closure: `cmd/compiler/named_slice_contract_boundary_test.go`
  and `testdata/semantic_ir/named_slice_contract_boundary.sec.in`, renamed
  from their string counterparts.
- Go 1.26.8, clang 21.1.8, LLVM/MLIR 24.0.0git with assertions, linux-amd64.
- `SEC_MLIR_BIN` is `build/sec-mlir/bin` of the checkout. Without it the
  native tests skip.

### Predecessors (P22-02)

| Package | State |
| --- | --- |
| P13–P19, P21 | Every checklist point closed |
| P20 | One point open: P20-35, one complete green repository run |
| Schemas | 17 and 18 installed; the emitter default stays 14 |

The only pre-existing failures in the runs below are `url` and `io` in
`TestStringMaterializationConsumers`. They come from `sec/stdlib` sources,
which are not yet a compile target.

### New behaviour

- **Constrained named enums** (§ 29). A constrained enum is `sec.named` over
  its enum. Runtime membership compares integer values, so an alias matches
  every case of the same value. Constants, defaults, comparison and `match`
  work.
- **Runtime string membership** (§§ 14–15). `in` compares decoded content
  through `string.equals`, in declaration order with the length contracts. A
  string literal conversion is proven by Sema and lowers without a check.
- **Handlers of proven conversions** (§ 18). A handled `try` whose contracts
  are all proven yields the value without a failure edge.
- **Untried named-string conversions** (contracts.md § 12(2)–(4)). They panic
  with `ContractFailure` like every other constrained conversion (owner
  decision 2026-12-22, § 12(4)). Sema demanded `try` before.
- **Named integers of another width** (types.md § 25). `int(percent)` over
  `int8` was accepted by Sema and stopped in Semantic IR. It now converts on
  the carriers.
- **Literal shaping** (operators.md § 17(7)). The sweep showed that `v + 1`
  with `v: int32` became `int64`. The literal now takes the operand's type.

### Supported matrix

| Carrier | Runtime contracts |
| --- | --- |
| Integer, byte | Range, In, Odd, Even, MultipleOf |
| Float32, float64 | Range, In, Finite |
| Decimal, fixed scale | Value contracts on the grid (P21, MD-049) |
| Decimal, variable scale | In |
| Enum (integer) | In |
| String | In, notEmpty, rune and byte lengths |
| Fixed array | Unique; lengths are proven from the extent |
| Slice, dynamic array | Named boundary: needs the collection ownership plans of later packages |
| Any, regex | Undefined until MD-010 |

A conversion outside `try` whose *intrinsic* step can fail is also a named
boundary.

### Acceptance gate A (P22-37)

| Criterion | Evidence |
| --- | --- |
| Repository SHA, reused governance | Snapshot above; `frontend.type-contracts-v2`, no new ID |
| Read-only plan, ordering and origins | P22-07 to 13, P22-30; detached-query tests |
| Compiled operands reused | Plans take Sema's resolved values |
| Exact error model, first failure | P22-34 payload tests, P22-30 origin matrix |
| Intrinsic first | `TestNamedContractWidthSweep`, P22-30 |
| Scalar checker and provenance | P22-13, P22-25, P22-31 |
| No regex placeholder | The readiness map refuses `Regex`; S1058 in Sema |
| No hidden allocation or side effect | `TestNamedContractTargetNoAlloc`; source evaluated once |

Frontend diagnostics are not counted as runtime lowering.

### Acceptance gate B (P22-38)

| Criterion | Evidence |
| --- | --- |
| String predicates end to end | P22-26, 32, `TestNamedStringMembershipRuns` |
| Fixed arrays | P22-27, 33 |
| Transactional assignment | P22-19, `TestNamedContractControlFlowRuns` |
| Schema 17, schema 18 round trip | P21-25, P22-21 to 24 |
| Result and `try` payloads kept | P22-34 at the default schema and schema 18 |
| Family verifiers | `--sec-verify-named-contracts`, invalid-named-contract*.mlir |
| 32/64-bit and differential tests | Width sweep against a big-integer oracle |
| lit and `go test ./...` | lit passes; the complete run is done with four failures outside P22 (standard library sources), which stay with P20-35 |
| Governance synchronized | P22-05, P22-39 |

### Verification (P22-36)

Complete repository run on the final tree (2026-12-22, about 50 minutes,
`SEC_MLIR_BIN` set, no skipped tests). The two large packages ran as compiled
test binaries split into disjoint `-test.run` shards (4 and 2) that together
name every test function; the rest ran as `go test -p 2 -count=1`.

| Scope | Result |
| --- | --- |
| 55 other packages, including Sema, Semantic IR, lowering and layout | all pass |
| `cmd/lsp` | 833 of 833 test functions pass |
| `cmd/compiler` | 703 of 707 pass |
| `llvm-lit build/sec-mlir/test` | 387 of 387 pass |
| `go vet ./...` | clean |

The four failing compiler tests analyse sources under `sec/stdlib` and
`sec/platform`, which are not a compile target yet:
`TestCompilerLoadsIOWriteSeekAndDirectoryAPIs`,
`TestCompilerLoadsIOReadFileIntoAPI`,
`TestTemporalArithmeticErrorKeepsCoreIdentity` and
`TestStringMaterializationConsumers` (cases `url` and `io`). None concerns named
contracts; they stay with P20-35.

### Next package

P23. Its open points mostly wait for P24-48 (references and owning dynamic
arrays above the native ceiling), P27 and MD-109, so P24-48 is the work that
unblocks most.
