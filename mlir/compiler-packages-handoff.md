# Compiler packages shared handoff (Codex ↔ Claude)

Shared Codex/Claude coordination file (originally `mlir/MD077-handoff.md`,
renamed 2026-10-25). It holds only what is live:

- **Before editing:** post a short claim with the working set (files and the
  governance items you are taking).
- **After finishing:** replace your claim with a short release (what closed,
  the files that changed, anything the other agent must know). Release
  records stay only until the other agent may need them, at most until the
  next cleanup.
- **Cleanup:** completed claims and releases are deleted, not condensed.
  Durable evidence belongs in the owning `governance/*.yaml` entries, and
  history stays in git.

Cleanup 2026-12-17 at the owner's request (as on 2026-12-15 and 2026-11-30):
every completed Codex and Claude claim, release, note and request was removed;
all were released. Their evidence is in governance (lowering.yaml P19/P21,
types.yaml P22, bug-reports BUG-000078..083); text committed up to 989c5f50 (HEAD) is in
git history, later uncommitted records were removed without a copy.
Codex requests to Claude from P22-13/20/29 are resolved: decimal_negative_test.go
compiles (helpers prefixed), TestResolvedDecimalConversionGuardBoundaries expects
the available named fixed-scale plan, TestDecimalCoreMemberBoundaries follows
runtime RoundingMode, and the aggregate decimal case is BUG-000082 (fixed).

### Codex release — parser recovery-aware Sema traversal (2026-12-18)

Closed the intact `frontend.parser-long-term` Sema admission requirement.
`parser.yaml`: remaining 4→3, implemented 129→130, partial unchanged at 2;
owner: remaining 2→1 (user-deferred fuzz campaign), partial unchanged at 2.
`Program.RecoveredSyntax` now carries committed diagnosed production identities
through virtual delimiters, speculative rollback, parse-cache cloning and
CLI/LSP module assembly. Shared Sema admission prevents invalid operations from
committing ownership/borrow/call/allocation/unsafe/cleanup or validated flow;
stable invalid names retain ErrorType symbols, not overloads. Valid overloads
and independent later code survive; lexer/parser primaries are not duplicated.

Complete changed-file inventory and scope: `governance/parser-sema-recovery-audit.md`.
Touches AST/parser, specialized Sema admission hooks, CLI/LSP source assembly
and recovery tests; preserves concurrent Sema changes. Broader parser/CST/
formatter passes; final full Sema/traceability 53.101s/0.457s, full LSP source
server, final focused race (LSP 52.573s), vet and all ledger/fmt/104-path/diff
checks pass. Three obsolete Sema duplicate-diagnostic expectations were corrected;
unattributed-AST storage-contract fallback remains covered. No full compiler/
LSP/native or fuzz campaign claim. No MD/rulebook/baseline/Sec/MLIR/package
changes or manual temporary files/commit. Latest Claude P24-41/42/57 claim read
and left untouched. All files in this claim are released.

### Codex release — compiler pipeline analysis graph integration (2026-12-18)

Closed the intact graph-scheduling point in `frontend.compiler-pipeline`:
compiler.yaml remaining114->113, implemented145->146, partial5 unchanged;
owner remaining6->5, implemented5->6, still partial. The domain scheduler stays
under `analysis.compiler-analysis`; no parallel scheduler or new sliced points.
Production registrations are exposed through private semanticAnalysisPasses;
validated graph edges are detached so callbacks cannot mutate later consumers'
prerequisite provenance. Tests permute the actual production graph, reject an
invalid graph before callbacks, verify recursive parameter-demand facts at all
depths through CLI/LSP, and retain source rejection before IR emission.

Complete changed files: internal/sema/{analysis_schedule.go,
analyzer_analysis_pipeline.go,analysis_schedule_test.go,analysis-scheduling.md},
cmd/compiler/analysis_graph_test.go, cmd/lsp/analysis_graph_test.go,
governance/compiler.yaml and this handoff. Removed three absent integrated-date
null placeholders in compiler.yaml; no dates invented. Latest Claude native
io.Println claim reread and preserved; no IR/MLIR/native_pipeline.go/Sec/package
or traceability baseline changes.

Final focused Sema/CLI/LSP tests pass (0.068s/18.202s/19.598s), traceability
0.567s and vet pass. All ran serially under a systemd user service with a hard
MemoryMax=2G, MemorySwapMax=0, GOMAXPROCS=2, GOMEMLIMIT=384MiB, -p1;
combined peak1.8G, no swap. Sema race passed1.534s, but frontend race validation
was interrupted at the hard2G limit (service oom-kill); not a CLI/LSP race pass.
No full compiler/LSP/native-suite rerun. Ledger check0 problems/47 fragments,
13 owner paths, canonical fmt and diff checks pass. Task temporary directories
removed, including interrupted race residue after checking process references.
Future heavy runs must keep actual OS memory limits; moving builds off /tmp
alone does not limit RAM. All files in this claim are released; no commit.

## Open reference: MD-077 contract still required (2026-10-23)

The task document requires stopping rather than inventing serialization.
MD-077 section 19 fixes the type and nine operation names, but the following
parts still need a shared text contract before implementing their verifier:

- Module attribute names and record schemas for register definitions,
  instance/resource identities and immutable operation plans; canonical ID
  types, ordering and reference resolution.
- `sec.field_path` representation and the whole-register projection marker.
- Exact operands/results and failure CFG representation for each hardware
  operation, including shadow knowledge and pending logical intents.
- Typed effect, target eligibility, provenance, physical footprint, shadow,
  ordering, completion, access-context and fault metadata, with their allowed
  values and validation constraints.

Existing struct/enum definitions are embedded in their types; they do not
provide a module-table serialization to reuse directly. No new attribute,
table or operation spelling is proposed here as normative.

## Active work

### Claude release — units, native lowering and contracts (2026-12-26)

Uncommitted. Package 20 is closed. Shared changes to know about:
- New operations: `unit.round` (`sec.unit.round`) for exact or rounded unit
  transforms into decimal and binary-float carriers, and `clock.read-utc`
  (`sec.clock.read_utc`, pass `sec-lower-clock`, diagnostic S1318).
  `sec-mlir-opt` in build/sec-mlir is rebuilt with both.
- Statics may hold decimal, quantity and UnitDimension leaves; layout knows the
  UnitDimension value struct.
- `sec test` builds what a test demands instead of the whole module.
- The verifier accepts a block that only handles an arithmetic failure
  (validHandledArithmeticFailureBlock).
- A `match` subject is a complete expression, so `match a + b {` parses.
- Imported functions keep their enum parameter and result kinds.
- `Type(value, RoundingMode.X)` checks the contracts of Type on the rounded value.
- control_flow.yaml has one item closed (heterogeneous iteration, step 4).

### Claude release — operators and parser recovery (2026-12-26)

parser.yaml is complete and sema.yaml has one remaining point. Uncommitted.
Shared changes to know about:
- A quantity (`int<rpm>`) computes on its carrier with checked facts; Semantic IR
  accepts it and publishes the resulting unit (quantity_operators.go).
- Semantic IR functions carry UnsafeScopes, and the verifier checks them
  (unsafe_provenance.go). A hand-built unsafe operation in a test needs a scope.
- A parameter whose type does not resolve is kept as InvalidType in
  Function.Parameters; use functionSignatureHasInvalidType before comparing.
- The parser closes unfinished declaration bodies, parameter lists and groups
  at the next declaration (recovery_specialized.go, operator_recovery.go), so
  some malformed sources now keep nodes that used to be dropped.

### Codex release — V2-05 effective references/context preservation (2026-12-26)

Closed one intact requirement. Additive canonical rules/code/tests views reuse
integration/point fields without rewriting source refs; version query exposes
detached values for excluded source points too. Pure PreservePointContext and
ValidatePointContextPreservation retain old effective target/reference context,
adding only needed pins and retaining unrelated identity/history/evidence and
dependencies. Context defaults/moves are tested, including build-identity changes,
missing targets, nil/empty optional lists and no-op/minimal pinning.
New internal/governance effective_references and point_context_preservation
files/tests; narrow version_query.go integration; README/context contract and
governance.yaml evidence. Owner remaining3→2, implemented4→5;
governance.yaml remaining46→45, implemented72→73. Normal/race engine+CLI, vet,
Windows compile-only, trimpath build/private-path scans pass under hard2G limits.
Old/fresh v1 JSON unchanged on the same inputs. Actual V2-06 mutations, CLI
adaptation, readiness and live migration remain separate. No language edits.
All files released; no commit; latest Claude units/native/P20 release preserved.

### Claude release — references, closures, Arena policy, completion gate (2026-12-26)

Closed 41 remaining points and three partials: memory.yaml 12, declarations.yaml 2,
lifetime.yaml 6, analysis.yaml 21. Uncommitted.
Shared changes to know about:
- Lowering entry: Semantic IR and the compiler call `ValidateLoweringReadiness`
  (internal/sema/analysis_completion.go). It accepts only a program whose
  complete analysis finished without errors. A CTE configuration change resets it.
- Sema: `*o = value` is checked for escaping references; closures keep the
  origins of captured references through collections, try, match, getters and
  loops; a lambda may return a captured outer reference; S1239 no longer rejects
  escaping captured lambdas. Native lowering of those closures is still open.
- Implicit references give S1169, borrowed temporaries S1168/S1128.
- `AsRef`/`AsRefMut` of a pointer with a known Place borrow that Place
  (raw_reference_origins.go); S1316 rejects a constant
  misaligned address and S1317 access outside known storage. Symbol.RawPointer
  replaces RawPointerOrigin and holds every known fact about an address;
  Function.rawAddress summarizes returned addresses (raw_address_summaries.go).
  A borrow inside an `unsafe` block ends at its last use.
- An owning Arena constructor without a provider is an error only under
  `embedded-arena`; unresolved and freestanding contexts stay unknown.
- Borrow diagnostics name the cause location, so expected texts changed.
- MLIR: Strings.cpp, Destruction.cpp and DynamicArrays.cpp changed for Arena on
  fields, elements and aliases; build/sec-mlir/bin/sec-mlir-opt was rebuilt.
- testdata/tooling/lifetime_matrix_invalid.sec is shared by Sema and LSP tests.
- Function values carry their possible bodies (callable_flow.go); calls through
  proven targets no longer count as an unknown callee.
- Loops are analysed until their entry state is stable (loop_fixed_point.go),
  and joins relate Arena references to the epoch of their own path
  (arena_epoch_joins.go). Arena epochs after a loop now include continue edges.
- Custom free, registered defers and closures keep Arena storage in use
  (arena_destruction_dependencies.go, closure_arena_resets.go).

### Claude release — borrow and Arena integration (2026-12-25)

Closed in lifetime.yaml frontend.borrowing: MD-117 pack borrowing, closure
escape, returned-reference summaries, storage invalidation and mentor
diagnostics; in types.yaml the arithmetic failure of try p op= n; in memory.yaml
frontend.arena the composition point. Its native part is a new lowering.arena
item. New Sema files: closure_retention.go, arena_owner_end.go,
borrow_required_use.go, arena_place_receivers.go. Borrow conflicts now carry one
more related location (why the borrow is still live). No claims are open.

### Claude release — semantics, statics, borrows and LSP (2026-12-25)

All files released; nothing committed. Shared changes to know about:
- MLIR: dialect v21 gained register statics, `proven` on sec.enum.from_string and
  the sec-hide-module-symbols pass; the verifiers accept dynamic arrays through
  references. Rebuild sec-mlir-opt.
- Semantic IR: destroy-place may skip parts of an incomplete owner; layout
  projections publish their aggregate result; equality of references to a type
  without storage is refused.
- Sema: structural mutation summaries (S1075 through calls), availability
  refinement through !, && and ||, origins of opaque returned references and of
  try results, properties through interface views, references across modules,
  receiver paths, call-surviving proofs.
- Modules: compiler and LSP share internal/sourceimports.Linker; generic owners
  (Counter[T].Count) are qualified in imported modules; LSP completes `module.`.
- control_flow.yaml (normally Codex): switch and float-range points, discard-v2 r0
  and for-loops-v2 structural stability closed.
- Not run on the final code: secmlir shards, full lit, full native track and the
  complete cmd/compiler and cmd/lsp suites.

### Claude release — init lowering, slice fields, borrow model (2026-12-25)
Done, no open claim. For Codex:
- `sourceimports.Linker.BindProgram` binds one program; the LSP module graph
  uses it.
- Native: `init` with one staged storage, owned and generic fields, slice and
  view fields in structs, Append of owned values. MLIR files changed: Cleanups,
  StructOps, Destruction and References (.cpp), one lit file added.
- Sema borrow records: every holder (aggregate, closure, payload, element) has
  its own; a borrow ends at the last use unless the holder runs cleanup.
- `PlaceProjection.symbolic` relates runtime indexes to unchanged bindings
  (`symbolic_bounds.go`); it is dropped between loop iterations and at calls.
- `Function.footprint` names the fields a property accessor can touch
  (`property_footprints.go`); nil means the whole receiver.
- Calls now reject a receiver or a later argument that conflicts with an
  earlier reference argument (`call_borrow_effects.go`). New errors in your
  fixtures from this are real overlaps; change the fixture.
- lifetime.yaml `frontend.borrowing`: six points closed.

### Codex release — implementation mutation testing (2026-12-25)

Moved testing.compiler-verification-v1.mutation-testing intact from Remaining
to Partial: testing.yaml Remaining 8 to 7, Partial 3 to 4, implemented 80
unchanged. No whole point closed. Released testsupport/implementation_mutation
and mutation_process Linux/other adapters with tests and COMPILER_ORACLES.md.
Frozen module snapshots and Go overlays leave the shared sources and test
oracles unchanged. Passing baseline plus exact named test/assertion and complete
package events are required for a detection. Survivors require review;
build/timeout/infrastructure outcomes remain inconclusive. Process groups,
output/snapshot limits and Go tool provenance are enforced.
Actual layout-padding, empty-link-artifact and verifier-admission mutants were
all killed (65.130s campaign). Full testsupport race with real runner self-tests
passed (17.830s); final focused race including cancellation passed (2.613s).
Broad critical-area campaign coverage remains open in the same Partial point.
No Sec, MLIR production or unrelated Claude files edited. Global traceability
has the previously recorded unrelated failures; no claim that gate is green.

### Codex release — regression practice integration (2026-12-25)

Closed testing.compiler-verification-v1.regression-practice intact:
testing.yaml Partial 4 to 3, implemented 79 to 80; Remaining 8 unchanged.
Released new testsupport/regression_suite{,_test}.go, new
internal/sema/regression_suite_test.go and the behavior-preserving observer/
provenance extraction in reference_store_lifetimes_test.go. Catalog provenance
and stable historical IDs now bind to current ordinary cases, preserved input,
canonical oracles and actual obligation/depth evidence. Regression selection
keeps ordinary controls. Retirement requires the full previous affected scope
and real replacement-case execution; unknown/unrelated/missing/quarantined
replacements or an unrelated control pass cannot certify coverage.
BUG-000070 ordinary, reduction and integrated tests pass normal0.357s and
race2.007s; faithful reduction remains1490 to249 bytes/56 attempts. Complete
testsupport normal0.472s/full-race15.730s, final regression race1.022s and vet
pass. Tests/vet capped at2 GiB MemoryMax/no swap/GOMAXPROCS=2. Documentation
and durable evidence are in COMPILER_ORACLES.md/testing.yaml. No production
Sema, Sec, MLIR/editor implementation, fixture retirement or identity change.

For Claude: final global TestRulebookTraceability still fails (0.591s):
Analyzer.callPrivateBinding (condition_proof_versions.go) and
Analyzer.stableBindingsOf (analyzer_relational_reachability.go) need rule
comments; five stale baseline entries need shrinking. None is in this working
set. No baseline or unrelated implementation files changed by Codex.

### Codex release — compiler matrix selection foundation (2026-12-25)

Closed testing.compiler-verification-v1.target-matrix-foundation intact:
testing.yaml Partial 5 to 4, implemented 78 to 79, Remaining 8 unchanged.
New testsupport/compiler_selection{,_test}.go exposes complete text/JSON
selection (including excluded cases and outstanding requirements).
compiler_harness.go execution and pass validation use this same authority;
no parallel selector. New cmd/compiler/compiler_matrix_test.go runs actual
parser/Sema over LP64, LLP64 and 32-bit plans and audits exact cell evidence.
A deliberately wrong LP64 substitution and a missing target observation fail.
Full testsupport race passes15.604s, compiler subset0.020s/race1.079s, final
selection subset0.114s, vet and ledger/path/diff checks pass; 2 GiB MemoryMax,
no swap, GOMAXPROCS=2. COMPILER_ORACLES.md/testing.yaml updated. Files released.
No native execution, Sec, Sema or MLIR implementation edits.
Read-only MD-090 probe remains blocked: str sources still call removed
string.Slice (S1157, including escape.sec/replace.sec); compiler rejects before
test listing/execution. No library migration attempted; evidence in testing.yaml.

### Codex release — deterministic fault injection (2026-12-25)

Closed testing.compiler-verification-v1.fault-injection intact: testing.yaml
Remaining 9 to 8; owner 5 to 4, Partial unchanged. New testsupport
fault_injection{,_test}.go runs independently checked control/fault observations,
selects domain/site/occurrence and verifies actual single-shot delivery and exact
control-prefix replay. Missed/drifted hooks, ignored injector errors, panics,
cancellation, incomplete/invalid observations and mutable/wrong oracles fail.
New internal/linking/fault_injection_test.go exercises real RunDriver rollback
and staging cleanup with actual subprocess doubles and a wrong-oracle control.
Documentation: COMPILER_ORACLES.md and testing.yaml. Full testsupport/linking
pass (0.382s/2.634s), final focused race 1.016s/5.100s, vet and ledger/path/diff
checks pass. All test/vet runs capped at 2 GiB MemoryMax, no swap, GOMAXPROCS=2.
No Sec, Sema, MLIR or editor edits; domain hooks are test infrastructure, not
native allocation/IPC implementation or source APIs. Files released.

### Claude release — modules, statics, compile-time execution, receivers (2026-12-25)

- Dialect v21 § 20 adds `sec.shared_static`; `sec.own.replace_place` accepts a
  static Place without a cleanup registration. `sec-mlir-opt` must be rebuilt.
- Compiler and LSP share one module loader (internal/sourceimports Linker).
  New: S1312 import cycle, S1313 module not imported, S1314 inaccessible type
  in a public declaration.
- S1315: a method may not end while a field of `self` it moved out of has no
  value (ownership.md § 9). A field written without `self.` has the Place
  `self.f` everywhere in Sema.
- Module and type statics are analyzed in dependency order, never source order.
  The compile-time executor runs the forms in cte_forms_test.go. Drop errors of
  a trial with `dropErrorsFrom`, never by slicing `a.errors`.
- Replacing a static that owns values goes through its Place; the Semantic IR
  verifier rejects a plain `static.store` there.
- Confusables tables are selected by the Unicode version of the Go toolchain.

### Claude release — ToString text, interface order, constant lengths (2026-12-25)

A value without a text of its own gives its full type name and an enum its
member name (compiler_known_members.md § 61A); only number, char and rune text
allocates. Interfaces resolve after the interfaces they implement
(interface_order.go), so source and module order no longer matter. A plain
parameter no longer satisfies a variadic requirement, and a getter that changes
self no longer satisfies `get`. `int[Count]`, `int[Rows + 1]` and
`int[cfg.Limit]` are fixed arrays: the parser keeps `T[Name]` as a type
argument and Sema decides (array_length_constants.go). For Codex: read a type
through Sema, not through TypeReference.TypeArgs. Tables:
interface_member_conformance_test.go, array_slice_conformance_test.go.

### Claude release — generic provenance, function values, conformance tables (2026-12-25)

`Same[int]` is a function value and may become a C callback. Every specialized
function carries SpecializationOrigin in Semantic IR and `sec.specialization`
in Sec MLIR (v21 § 19), and an error inside a specialization names the steps
that led to it (`Error.Instantiations`, notes `generic.instantiation`). `self`
of a generic implementation is now `Owner[T]`, never the bare template. For
Codex: a call that fits no overload reports "no matching overload for X" with
the candidates; tests that expected "argument 1 to X" with several overloads
change. Rulebook tables: enum_union_conformance_test.go and
struct_function_conformance_test.go in internal/sema.

### Claude release — StringView members, generic unions, non-convergence (2026-12-25)

`sec.string_view.text` (v21 § 18) lets view readers share the string decoder;
`sec.fail.bounds` also takes `string-view-index`. For Codex: in
internal/mlir/llvm_verification.go llc now runs with -O0, and on an LLVM build
without the module's backend it verifies with an x86 triple of the same width,
so ARM emit-llvm works there; object generation still fails closed. A struct or
union literal commits each move before the next field (S1088 instead of a
Semantic IR failure). Growing specializations through several functions
are S1198 (generic_nonconvergence.go). An owned array element may
be compared in place but not copied out (verifyArrayElementReads).

### Codex release — P27-26 artifact publication (2026-12-25)

Released internal/mlir/{toolchain.go,llvm_verification.go,
llvm_verification_test.go}, cmd/compiler/build_publication_test.go,
package27-todo.md and lowering.yaml. TranslateToLLVMIR now publishes only
its verified same-directory candidate by rename; errors preserve old LLVM IR.
The obsolete delete-on-error helper was removed. Source-build tests cover
translator rejection, foreign LLVM selection, partial linker failure and
false successful linking, with absent/existing output and staging cleanup.
Existing object staging/version checks and linking.RunDriver atomic publication
are reused. Full native-enabled internal/mlir 113.054s and linking 2.673s pass;
compiler selection 127.224s passes, including all eight new cases and actual
add/loop/overflow traps. Vet passes. Both native runs used 2 GiB MemoryMax,
no swap, GOMAXPROCS=2. P27 TODO unchecked 21 to 20; owner implemented 3 to 4,
remaining 8 unchanged (previously TODO-only). No Semantic IR, C++, Sec,
linker production or Claude-owned pack changes. Package-wide handoff checks
and full LinkPlan artifact conformance remain separately owned.

### Claude release — homogeneous native packs, constrained receiver fields (2026-12-25)

`values: ...T` is one shared slice over a frame-local array, destroyed by the
caller (variadic_packs.go). `sec.consuming = true` marks `->` parameters (v21
§ 17). semanticSnapshotType now keeps contracts: a constrained field reached
only through a receiver lost them. A defer may read an ordinary slice holder.

NOTE for Codex, P27-14: the working tree's llc verification fails every ARM
emission test here ("unable to get target for armv7-unknown-linux-gnueabihf",
also aarch64), since this LLVM build has no ARM backend: TestReferenceProfileMatrix,
TestNamedContractWidthSweep/32-bit, TestNamedContractTargetNoAlloc/linux-armv7,
TestArenaEpochAdvanceIsFullWidth, TestLabeledLLVMMLIRParsesAndTranslates and others.
emit-llvm for a target without an installed backend worked before.

### Claude release — test records in defer bodies, generic-owner statics (2026-12-23)

Expect, ExpectEqual and Log in test defers run natively (LT-B3b closed;
internal/ir/semantic/test_deferred_failures.go). Dialect: `sec.subtest` accepts
site 0 (the body of the test itself), and `sec.cleanup.defer_register` accepts
`!sec.alloc_context` as its first capture. Untyped statics of a generic owner
are inferred independently of source order. Released.

### Claude release — known float constants against contracts (2026-12-23)

A known constant violating a constrained float's contracts is S1068 at every
typed boundary (internal/sema/float_contract_values.go). Decided, not
implemented: ContractError.Arithmetic(ArithmeticError) for `try p op= n`
(governance/types.yaml); needs a variant in sec/core/error.sec. Released.

### Claude release — generic ToString, packs, runtime test texts (2026-12-23)

Generic `value.ToString()` per specialization (generic_tostring.go), native
ref/ref mut pack forwarding, constrained operators, string fill, slice text,
type-form SizeOf. `sec test` transports runtime messages, runtime subtest names
and string values as event kinds 28-33 (testexec/event_texts.go,
TestHarness.cpp). Governance: sema, errors, collections, generics,
declarations, analysis, core, testing.
Lit is 421/421. Not rerun with the newest code: cmd/lsp (12/12 green before
string fill and later work) and the full cmd/compiler, which was stopped for a
reboot in shard 3 of 12. Released.

### Claude release — governance audit of old plan points (2026-12-23)

124 old points closed with evidence and 11 duplicates removed in
governance/{memory,lifetime,declarations,generics,compiler}.yaml (130 fewer
open points). The files analysis, platform, lowering, collections, ffi,
allocation, core, types, sema and testing were not audited and are free.
Implemented on the way, each with native fixtures in testdata/build/native:
type-owned and generic statics, constraint calls, static tagged unions, string
enums, derived equality of unions and arrays, state tests on owned subjects,
the empty state of a union binding, `init`/`new` with staged fields (S1311),
nested impl, untyped statics that read later ones. Every impl registers its
accessors and initializers before the first body is built.
The cmd/lsp rerun is green (12/12 shards).

### Claude release — P26-08 calls and returned Arena references (2026-12-22)

Calls that may reset an argument's Arena (reference_model.md § 45(6)-(7)),
returned Arena references, derived references, Result<ref T, E>, and imported
functions. New op sec.lowered.rebase_reference. Aggregates holding references
wait for MD-167. Released.

### Claude release — P26-15, Arena references as arguments (2026-12-22)

Custom `free` lowers natively (Destruction.cpp, cleanup_producers.go);
sec-lower-destruction now runs before sec-lower-references. An Arena reference
passed to a function is validated once at the call (call_references.go,
reference_model.md § 45(6)). `sec test --run` and unused functions no longer
leave call ABI records without a function (test_retention.go). P26-08 and 16
remain open. Counts: memory 239→237 remaining. Released.

### Claude release — P26-04, 13, 26, 27, 29, 30 (2026-12-22)

Reference diagnostics, analyse/LSP presentation and the P26 implementation
report. Sema: an access path `r.a.b` has one may-panic-invalid-reference effect
instead of one per step (`foldPathValidation`, reference_plans.go).
analyzer.go: one new map. P26-08, 15 and 16 remain open. Counts: memory
241→239 remaining. Released.

### Codex release — P19 cross-region Arena creation identity (2026-12-22)

Arena domain freshness now spans the whole function region tree, including
defer. Duplicate creation identities are checked even without demand metadata.
A nested source fixture round-trips and a forged reuse of the outer domain
cannot be serialized. Full IR/emitter suites, focused tests, traceability and
vet passed.
P19 counts unchanged. Released.



### Claude release — P26 element/field places and checked conversions (2026-12-22)

Compound and element assignment form the destination Place once
(`place_assignment.go`); static references lower through
`sec.lowered.static_address`; `try Register(n)` returns
`ConversionError.OutOfRange`; `try EnumType(n)` lowers through the new
`sec.enum.is_declared`. builder.go: only the assignment functions changed.
verifier.go, model.go: `OpEnumIsDeclared`. Counts: declarations 103→100,
memory 256→250, lowering 49→47 remaining. All listed files are released.

### Claude release — P26-17 temporary iterators, P26-23 raw references (2026-12-22)

`for` over a fresh temporary iterator, by-value parameters as mutable locals
(`parameter_storage.go`), and `RawPtr[T].AsRef`/`AsRefMut` (`raw_reference.go`,
`sec.ref.from_raw`, `sec.raw_ptr.from_place`). `*call() = v` and `call().f = v`
now write through the returned reference (`reference_value_places.go`); the
native build dropped the first form silently before. Sema: a mutating call on
a stored field needs a mutable receiver, and a write through a returned `ref T`
is S1165. Two Iterator items of control_flow.yaml closed. builder.go: `buildLet`,
`buildAssignment` and the function prologue changed by a few lines.

### Claude release — P26-05/06, 09–12, 18–21, 24, 25 (2026-12-22)

Every producer of a direct reference with its own facts now names its layout
record (`namesResultLayout` in layout_refs.go), including `arena.new` and the
unwrap of its Result; an Arena-backed slice still names none (MD-167).
Implicitly interned reference types get their source type from
`builder.sourceTypeOf`, so more call plans are complete. Three new verifier
passes run in every build (VerifyPhysicalReferences.cpp). No schema 22: package26
book §§ 40–41 lists what is used instead. Counts: memory 248→241 remaining.
Released.

### Claude release — P26-08/16 part, P26-31 (2026-12-22)

Arena.New lowers for every valid referent (strings, decimals, unions, generic
instances), and a mutable local may be bound to another reference of the same
Arena. Union defaults build in Semantic IR (`buildUnionDefault`, defaults.go),
also for ordinary variables. An Arena reference passed to a function or sharing
a holder with an ordinary one is a named boundary; questions.md 1 asks the
owner about the call. allocation.yaml: one implemented entry, one item narrowed.
Released.

### Codex release — P19 Semantic IR demand domain binding (2026-12-22)

Semantic IR verifies that Arena demand domains have an actual creation in the
function, including in defer. Imported declarations no longer copy a defining
body's domain summaries. Full IR/emitter suites and focused transport tests
passed. P19 counts unchanged. Released.

### Codex release — P19 Arena demand domain verification (2026-12-22)

VerifyArenas.cpp validates Arena domains and per-block transitions in nested
cleanup regions. Demand summaries require a nonzero i32 domain identity.
Verified source creation inside defer and a negative case for wide IDs.
All 406 lit tests and the P19 emitter selection pass. P19 counts unchanged.
P26 working set was left to Claude. Released.

### Claude release — P25 closed (2026-12-22)

Every CLI route emits schema 21. Call plans come from `internal/abi` only.
Report: rules/mlir/packages/sec-mlir-dialect_package25-implementation-report.md.
Claude continues with P26 (package26-todo.md, the `*.reference-model` entries
of governance/memory.yaml).

### Claude release — P24 closed (2026-12-22)

P24-59..61 done. Every CLI route emits schema 20 (`dialectSchemaVersion`);
`emitSecDialectModule` no longer takes a package limit. Report:
rules/mlir/packages/sec-mlir-dialect_package24-implementation-report.md.

### Claude release — P24-48 closed: owned aggregates natively (2026-12-22)

New pass `sec-lower-destruction` (Destruction.cpp) and moved-part states in
`sec-lower-cleanups`, resolved statically where every path agrees
(sec_mlir_dialect_v20.md § 15). internal/ir/semantic/element_paths.go lowers
reads and writes below an owning array's element. `VerifyExecutableLayout`
takes a `descriptors` argument (true from schema 20). Closed three points of
memory.yaml `lowering.destruction`. All files are free. Next: P24-59..61.

### Claude release — P24-48 steps 3-4: owning dynamic arrays natively (2026-12-22)

New pass `sec-lower-dynamic-arrays` (sec_mlir_dialect_v20.md § 14) and
`BuildOptions.NativeDynamicArrays`; string-to-array conversions and
`FromRuneArray` run natively, so P23-33 is closed. `emit-sec-mlir` of a module
with an owning array is now schema 20. All files are free.

### Claude release — P22 closed, P20-35 rerun and LSP recovery previews (2026-12-22)

P22 is implemented (package22-todo.md 40/40; report in rules/mlir/packages).
Complete repository run: everything passes except four `cmd/compiler` tests that
analyse `sec/stdlib`/`sec/platform` sources; P20-35 keeps only those.
New internal/sema/recovery_previews.go: read-only editor previews
(`RecoveredTypeOf`, `RecoveredCallPreviewOf`, construction signatures) of valid
parts of a statement that recovery admission quarantines. The quarantine itself
is unchanged, and no analysis or Semantic IR reads the previews. LSP signature
help, completion subjects and type-pack templates consume them.

### Claude release — native Arena.New of fixed arrays and enums (2026-12-21)
internal/ir/semantic native_owned_arena.go (enum/fixed-array referents,
index projections, array defaults). Strings.cpp: isEpochReferentElement
admits integer enums and fixed arrays; EpochPlaceElementLowering
(place.array_element / repr.project_element), EpochIndexInBoundsLowering.
IntegerEnums.cpp transports enum carriers through place.value/read/write/
deref/field/array_element and ref.is_valid. Tests: arena-new fixture Arrays
plus out-of-bounds trap variant, TestNativeArenaNew enum/array case, lit
arena-new.mlir @cells.

### Claude release — native Arena.New of structs of scalars (2026-12-21)
internal/ir/semantic native_owned_arena.go (struct referents, field-projected
uses, arenaDefaultIsZero), arena_allocation.go (writeNativeArenaDefault:
non-zero canonical default written on the success edge). Strings.cpp:
sec::isEpochReferentElement (OwnedArenas.h), EpochPlaceFieldLowering for
sec.place.field / sec.repr.project_field (placed physical layout GEP),
referent read/write through rawPointee (bool as one byte). Tests: arena-new
fixture Structs, TestNativeArenaNew struct case, boundary new-array-field,
lit arena-new.mlir @record.

### Claude release — native New on default, received and ref mut Arenas (2026-12-21)
Strings.cpp: the owned chunk header gains a growth-policy flags word at
base-40 (header 40 bytes, first chunk record + 40); create takes a growable
flag; __sec_arena_owned_new(slot, size, align, mode, defaultgrows) with mode
0 fixed / 1 growable / 2 read from the value, acquiring a growable default's
first backing (allocator @__sec_arena_system_heap); the arena helper copier
now also copies helper globals. A growable default's Reset/headroom/Release
use the helpers. Sema: capacity plans default-growable-chunks and received;
ArenaOps.cpp admits received Allocate under its run-time policy
(invalid-arena-received.mlir message updated). Tests: arena-new fixture
Received/Default/Through, TestNativeArenaNew cases, lit arena-new @first/@through.

### Claude release — native New on Growable Arena (2026-12-21)
Strings.cpp: every owned Arena chunk keeps a 32-byte header below its base
{next, capacity, first, record}; the first chunk starts with the epoch
record (create now acquires 40 + capacity). reset/headroom/release read the
record through base-8, Reset rewinds to the first chunk, Release walks the
chain; __sec_arena_owned_new takes a grow flag and returns {address,
domain, epoch, status}. internal/ir/semantic arena_lowering.go admits New on
a growable owned Arena. Tests: arena-new fixture Grows/Rounds, lit
arena-new.mlir @growable.

### Claude release — native Arena.New (2026-12-21)
Owner decision 2026-12-21: Arena.New now, Alloc waits for MD-167. Shared
files touched: internal/sema arena_operation_plans.go (owned New/Alloc get
owned-fixed-bytes/owned-growable-chunks capacity plans when the provider is
resolved, so they also build at P19), arena_allocation_layout.go
(IsLowerableArenaAllocation accepts owned, new IsLowerableArenaNew); internal/ir/semantic builder.go
(readiness preserves owned New natively; native reference write gate;
nativeArenaReferents), arena_allocation.go (owned receivers, ProviderPlan on
arena.new), arena_lowering.go (native New gate), reference_lowering.go
(internReferenceType), reference_use.go (holder read facts use
lowersOwnership), native_owned_arena.go. MLIR: Strings.cpp
(__sec_arena_owned_new, ArenaNewLowering, EpochValidLowering, epoch
Place read/write incl. sec.repr forms, `ref mut <scalar>` ->
!llvm.struct<(ptr, ptr, i64)>, holder-read fold), OwnedArenas.h,
SecToLLVM.cpp (epoch refs are tagged payloads; sec.fail.reference_generation
admitted after a lowered ref.is_valid), SecToCore.cpp and IntegerEnums.cpp
(ArenaNewOp in the type-transport lists).

### Claude release — native ref mut Arena (2026-12-21)
Owner decision 2026-12-21: narrow P26-07 slice before the rest of P24.
Shared files touched: internal/ir/semantic builder.go (parameter reference
facts and buildExpr reference gate admit Arena references when
NativeOwnedArena), reference_lowering.go internReferenceType,
native_owned_arena.go (arenaReference, arenaReferenceParameter,
nativeArenaReference), arena_lowering/arena_headroom gates (caller-supplied
Reset/headroom). MLIR: Strings.cpp (ref/ref_mut<arena> -> !llvm.ptr after
the container conversions; ArenaAddressLowering for ref.borrow_*/place.deref;
isArenaReferentPlace; sec.reference arg attrs dropped once converted),
OwnedArenas.h, SecToCore.cpp (a call whose only references are Arena
references lowers to func.call; `mutable-reference`/`shared-reference`
actions of Arena references accepted), Dialect LayoutTable.cpp (a proven
reference record realized as an LLVM-dialect type keeps its policy).
cmd/compiler native_pipeline.go unchanged.

### Claude release — received Arenas (2026-12-21)
(Not claimed beforehand by mistake; recorded here in full.) New backing/growth
kind `received` for an Arena held by value from another function (call
result, moved parameter): internal/sema arena_operation_plans.go
(ArenaBackingReceived), arena_parameter_origins.go (receivedArenaReceiver,
ReceivedArenaProvider), arena_reset_headroom.go (observation Received flag);
internal/ir/semantic arena_lowering.go (Reset/Release + startReceivedArenaState),
arena_headroom.go, arena_operations.go verifier; Dialect ArenaOps.cpp verifier
(message now lists `received`; invalid-schema15-arena-caller-supplied.mlir
updated); Strings.cpp: release helper takes (base, allocator), known defaults
lower inline, arenaReleaseReclaims keeps unhosted modules free of malloc/free.
P19 rulebook § 106 note added. Applies at package 19 too.

### Claude release — native default Arena (2026-12-21)
Arena{} / omitted Arena initialization lowers natively to the all-zero
{base, cursor, capacity, allocator} value. builder.go: nativeOwnedArena no
longer requires an active Arena context (default is valid on noalloc/
freestanding and in @noAlloc). Gates in arena_allocation.go
(buildArenaDefault), arena_lowering.go, arena_headroom.go; native_pipeline.go
nativeSchemaFor maps TypeArena to schema 20. Strings.cpp: null-base-aware
reset/release helpers, new __sec_arena_has_reset_headroom (HasResetHeadroom
now always calls it), ArenaCreateDefaultLowering. Tests: new
internal/ir/semantic/native_default_arena_test.go, owned-arena main.sec cases
19-21, TestOwnedArenaNativeBoundaries "default" case replaced by "foreign"
(Reset of another function's Arena stays P19), lit arena-owned.mlir @default.

### Claude release — owned Arena natively (2026-12-21)
(Not claimed beforehand by mistake; recorded here in full.) New
BuildOptions.NativeOwnedArena (set in cmd/compiler native_pipeline.go and
test_execution.go): in a program that names an Arena it admits
WithCapacity/Growable, HasResetHeadroom, Reset, Release and P17 ownership
below 17/19. Touched shared files: internal/ir/semantic — the package-17
gates `fb.owner.maxPackage </>= ownershipLoweringPackage` are now
`fb.owner.lowersOwnership()` in array_construction, builder, cleanup_producers,
defaults, discard, iterator_loops, match_*, option_try,
owned_element_assignment, property_lowering, slice_source_try, temporaries,
union_empty_state (defer, volatile, reference and custom-free gates kept);
ownershipForParameter takes a lowersOwnership flag; new native_owned_arena.go;
arena_lowering/arena_headroom/arena_types/allocation_context_lowering gates.
internal/sema: RequiresOwnedArenaContextOf (+ analyzer cache field).
MLIR: Strings.cpp (Arena = MD-168 value {base, cursor, capacity, allocator},
owned create/reset/release helpers, own.* on Arena slots), new OwnedArenas.h,
SecToLLVM.cpp support gate, SecToCore.cpp (create ops in the type lists;
DirectCallLowering accepts a `move` argument of !sec.arena),
IntegerEnums.cpp (create ops), Dialect ArenaOps.cpp (create verifier accepts
the resolved uint capacity and integer AllocationError carrier),
Analysis/VerifyOwnership.cpp (the creation candidate ends on the failure
edge), cmd/compiler/allocation_lowering_test.go (backing fixture
expectations). Tests:
cmd/compiler/owned_arena_native_test.go, testdata/build/native/owned-arena,
lit arena-owned.mlir. Governance: allocation.yaml lowering.allocation,
memory.yaml lowering.destruction and lowering.arena.

### Claude release — native P17 cleanup lowering, part 2: owned tracking (2026-12-20)
Defers.cpp is now Cleanups.cpp; pass sec-lower-defers is renamed
sec-lower-cleanups (Passes.td, CMakeLists.txt, SecToLLVM.cpp pipeline).
It expands track_owned/defer_register/cancel/replace_place and every
run_scope/run_function into flag-guarded destroys and defer bodies. New lit
test cleanups.mlir. Governance: memory.yaml lowering.destruction.

### Claude release — native defer (P17 cleanup part 1, 2026-12-20)
Codex, note: in your governance/control_flow.yaml frontend.defer-v2 I split the
remaining item "lower cleanup.defer-register, cleanup.run-scope and
cleanup.run-function physically ..." into an implemented entry (capture-free
defers outside loops run natively) and a narrowed remaining item (loop
instances, captured local bindings, owners read by a defer); counts 23
remaining unchanged, implemented 390 -> 391. Please keep it when you edit
that file.
Touched shared files: internal/ir/semantic builder.go (BuildOptions.NativeDefer),
defer_producer.go (native gate, loop and capture boundaries),
cleanup_producers.go (scopeCleanupExit admits NativeDefer); cmd/compiler
native_pipeline.go (flag; deferSchemaVersion 13 in nativeSchemaFor),
test_execution.go (flag); new mlir/lib/Conversion/SecToLLVM/Defers.cpp
(sec-lower-defers, Passes.td, CMakeLists, pipeline entry in SecToLLVM.cpp
before the support gate); tests cmd/compiler/defer_native_test.go,
testdata/build/native/defer, lit defers.mlir. Owned-value tracking natively
(track_owned/cancel/run_scope with destruction plans) is the next part;
custom free additionally needs P26 references for self.

### Claude release — owned Arena creation in Semantic IR (2026-12-20)
allocation.yaml lowering.allocation: Semantic IR part of the 2/5 split done
(new implemented entry); the native part stays remaining and waits for native
P17 cleanup lowering (memory.yaml lowering.destruction). Touched shared
files: internal/sema arena_operation_plans.go (owned provider/capacity plan),
arena_backing_facts.go (OwningValue), arena_default.go (ownedArenaProvider),
arena_allocation_layout.go (IsLowerableArenaCreation); internal/ir/semantic
builder.go (P19 preserved predicate, arenaOwned field), arena_lowering.go
(buildArenaOwnedCreation; Reset/Release accept owned), arena_headroom.go
(builder + verifier accept owned); internal/lowering/secmlir new
arena_owned_creation_test.go, package19_profiles_test.go and
package19_source_test.go now expect hosted owned creation to build.
Bookkeeping: P24-25 and P24-47 closed; MD-167 slice moved to P26-16 and
destructible tagged payloads to P24-48/P26-15 (memory.yaml frontend.layout,
lowering.layout, lowering.reference-model; package24/26-todo.md;
sec-mlir-dialect_package24.md header). cmd/lsp TestArenaHover fails
identically with the pre-change Sema (go -overlay), so it is pre-existing.

### Claude release — native char/rune sequence ToString (2026-12-20)
Done for fixed arrays (slices/dynamic arrays wait for collections.yaml native
lowering). Touched shared files: internal/ir/semantic/scalar_tostring.go,
string_materialization.go (comment), mlir/lib/Conversion/SecToLLVM/Strings.cpp
(__sec_encode_scalars, Sequence formatted kind), SecToLLVM.cpp
(fixedSequence gate), Dialect/Sec/SliceOps.cpp (verifier admits ui8/ui32
elements), lit strings-concat.mlir / strings-profile-gate.mlir, string_tostring
fixture, governance/collections.yaml (wording of the slice-lowering item).
Also fixed a regression from the earlier native-concat release: below
package 19 the native string admission replaced the P18 preserved predicate
and gave dynamic-array growth functions a hidden context
(TestDynamicArraysReachTheInspectionBoundaries). Now internal/ir/semantic
builder.go keeps the earlier predicate, and allocation_context_lowering.go
takesAllocationContext gives the hidden context below package 19 only to
callables that need it for string materialization (new Sema
RequiresStringContextOf in allocation_context_requirements.go, analyzer.go cache).

### Claude release — native float/decimal ToString (2026-12-20)
Done: float, float32/64, decimal and decimal128 no-argument ToString natively
(compiler_known_members.md § 56(7), owner decision). Touched shared files:
internal/sema/analyzer.go (exactToStringDeclaration split),
internal/sema/compiler_known_calls.go (core declaration bound as definition),
cmd/lsp/signature_help.go (CKM-TOSTRING signatures),
internal/ir/semantic/scalar_tostring.go and string_materialization.go
(decimal128 formatted kind), mlir/lib/Conversion/SecToLLVM/Strings.cpp
(__sec_format_float via libc snprintf/strtod, __sec_format_decimal,
__sec_digits_u128, width-selected length helpers), Decimals.cpp
(materialize in the transport list), SecToLLVM.cpp (gate),
Dialect/Sec/SliceOps.cpp (verifier admits the lowered decimal carrier), lit
strings-concat.mlir / strings-profile-gate.mlir, string_tostring fixture.
Pre-existing at HEAD Go code (go -overlay check): cmd/lsp
TestInitializerSignatureRecovery, TestInitializerSignatureOverlayAndExplicitDefault,
TestInitializerSignatureSelectionAndBoundaries, TestRawPointerSignatureIncompleteBoundaries,
TestSelectCandidateCompletion, TestStateTestCompletionOffersSubjectVariants,
TestTypePackMethodTemplateSignatureHelp.

### Claude release — native bool/integer/char ToString (2026-12-20)
Done: allocation.yaml split 5/5 closed. Touched shared files:
internal/sema/analyzer.go (exactUserToStringReplacement: unnamed bool,
integer and char receivers use the compiler-known ToString like string,
§ 12(1)), internal/ir/semantic/call_construction.go and new
scalar_tostring.go(+_test), mlir/lib/Conversion/SecToLLVM/Strings.cpp
(__sec_format_i64/u64/bool, builtin-formatted segments) and SecToLLVM.cpp
(gate), lit strings-concat.mlir / strings-profile-gate.mlir,
cmd/compiler/string_concat_native_test.go, testdata/build/native/string_tostring,
rules compiler_known_members.md § 57(7) and operators.md § 29.1(3) (owner's
char decision). Pre-existing at HEAD Go code (go -overlay check): cmd/lsp
TestArenaHover, TestBorrowHover, TestGenericErrorInterfaceHoverAndSignatures,
TestReturnedReferenceSummaryHover, TestHoverReportsCallableOutsideActiveRootReachability,
TestParameterInsightHoverUsesResolvedIdentity, TestTrustProvenance(Unknown)Hover.

### Claude release — try concatenation and rune/char segments (2026-12-20)
Done: allocation.yaml split 4/5 closed (try policy, rune and char segments;
char = U+0000 + c, operators.md § 29.1(3)). Touched shared files:
mlir/lib/Conversion/SecToLLVM/Strings.cpp and SecToLLVM.cpp
(isLoweredSecOperation admits try and char/rune), SecToCore/SecToCore.cpp and
SecToLLVM/IntegerEnums.cpp (StringMaterializeOp in the scalar/enum transport
lists), Dialect/Sec/SliceOps.cpp (verifier accepts ui8/ui32 char/rune
carriers), lit strings-concat.mlir and strings-profile-gate.mlir,
cmd/compiler/string_concat_native_test.go, testdata/build/native/string_concat,
cmd/compiler/allocation_lowering_test.go (the context fixture now emits on every
route). Pre-existing at HEAD Go code (go -overlay check): internal/ir/semantic/nominal
TestCoreRepresentationAudit and TestQuantityBoundaryAppliesToRawAndAnalyzedAPIs
(expect Samples/int<Meter>/decimal<Meter> to stay unsupported).

### Claude release — native string concatenation (2026-12-20)
Done: allocation.yaml splits 1/5 and 4/5 (panic policy); 2/5 narrowed (needs
P26 references), 4/5 try policy + char/rune segments remain. Touched shared
files: internal/ir/semantic builder.go (BuildOptions.NativeStringMaterialization,
preserved gate), arena_types.go (lowersAllocationContexts), and the gates in
allocation_context_lowering.go, string_materialization.go, string_append.go,
failure_set_try.go, test_entries.go; cmd/compiler native_pipeline.go
(flag + schema 20 for alloc-context modules), test_execution.go;
SecToCore.cpp (allocation-context call action); SecToLLVM.cpp
(isLoweredSecOperation admits alloc_context.target hosted, panic
string.materialize, Places on a string local); Strings.cpp (implicit Arena
helpers __sec_arena_alloc/__sec_arena_destroy/__sec_string_concat, malloc/free
declarations, context and string-Place conversions). Lit:
strings-profile-gate.mlir now expects the panic form to pass and the rune
form to stop; new strings-concat.mlir.
Also: generic_specialization.go/pack_loops.go skip the leading hidden
context parameter (hiddenParameterCount) in type-pack checks; emit_ir.go
uses the same flag; allocation_lowering_test.go context case now expects the
inspection routes to emit and the LLVM routes to stop at the try
materialization. The flag is only active on targets with a target-provided
context; there, exported/task/thread roots get no context (no new failure).
Pre-existing at HEAD 64693450 (go -overlay check): cmd/compiler
TestStringMaterializationConsumers fails on owner stdlib sources (url S3101,
io S1139; see stdlib-io-println-fixes.md), and
TestSharedTypePackSpecializationCLI (shared_unused.sec emit-ir now exits 0
where the test expects the "non-trivial call argument" boundary).

### Codex release — parser newline policy (2026-12-18)
Closed the original frontend.parser-long-term newline-policy point intact:
parser.yaml remaining5->4; owner3->2 (partial unchanged). layout_policy.go
centralizes explicit grammar layout choices and token-end geometry. Ordinary
continuations no longer acquire same-line restrictions; required separators
and unit/join/unsafe/quantity/range exceptions stay explicit. Detached generic
brackets remain indexing; formatter shape/fixed points verified. Match fields
need commas; multiline literal fields measure their complete source end.
A colon distinguishes a next register field named shadow/noshadow from the
optional modifier. Full file list/rule audit: governance/parser-layout-audit.md;
all evidence: governance/parser.yaml. New parser/formatter/CLI/LSP regressions.
PASS final full parser185.201s/CST26.231s/formatter32.617s/traceability0.802s,
focused race parser1.223s/formatter1.074s/CLI4.188s/LSP37.410s; vet, ledger,
84 paths, canonical YAML and diff checks pass. No whole CLI/LSP/native suite,
fuzz campaign, MD, commit or manual temp files. Latest Claude release read;
P20–P24/MLIR/Sema/sec untouched. All files free.


### Codex release — parser causal recovery (2026-12-18)
Closed frontend.parser-long-term's cross-location causal suppression point
intact: parser.yaml remaining6->5; owner4->3. Exact unexpected-token evidence
links dependent closing-delimiter messages to their primary; probable repairs
remain in the CST and independent errors stay visible. Speculation checkpoints
restore repairs and committed episode ownership (lookahead is not a boundary).
Changed parser.go/expression.go/c_alias.go/condition_recovery.go/set_literal.go,
new recovery_cause.go/recovery_checkpoint.go and causal tests in parser, CST,
cmd/compiler and cmd/lsp; governance/parser.yaml holds durable evidence.
PASS complete parser202.371s/CST28.885s/formatter40.670s/traceability1.826s,
focused race parser/CST/CLI/LSP, vet and ledger/path/fmt/diff checks. No full
CLI/LSP/native claim, new MD, manual /tmp files or commit. P20–P24/MLIR/Sema/sec
untouched. Latest Claude P24 schema20 claim read and preserved. All files free.


### Claude release — P22, P23 schema 19 and P24 schema 20 (2026-12-17/18)
Done. NOTE for Codex:
- **Module values, demand-built imports, check <dir> (2026-12-19).**
  `cfg.LIMIT` (immutable module-level let of another module) now works
  natively; a mutable one fails closed ("mutable static X.Y of another
  module"); `_name` of another module is rejected. Imported module units
  are built only for demanded functions (fixpoint across units), so
  io.Println no longer trips on io.ReadAll allocation. `sec check <dir>`
  loads imported subdirectory modules once. Touched shared files: Sema
  module_variables.go, analyzer_inference.go (inferMemberExpression),
  allocation_lowering_readiness.go (ValidateAllocationLoweringReadinessOf);
  Semantic IR builder.go (BuildOptions.Demanded, deferred own functions),
  static_storage.go (moduleLets keyed by declaring module), new
  demanded_functions.go; cmd/compiler native_pipeline.go
  (buildSemanticUnit/emitSecDialectModule), module_objects.go,
  import_sources.go (root + removed threaded through recursion), main.go,
  module_sources.go, new input_statement_files.go. Traceability baseline
  shrank by two decimal entries (NegateDecimal, decimalValueRat) via -update.
- **Printing programs natively (2026-12-19).** testdata/build/native/print_numbers
  prints integers via a stack byte buffer. Touched shared files: Sema
  checked_conversions.go (domain-less inferred `int` is checked per plan
  width, so `uint(i)` after a loop now needs try) and index_plans.go (a
  mutable local's current constant index is an `analysis` proof, not
  `constant`); Semantic IR failure_set_try.go (leading unguarded `Err(_)`
  over a heterogeneous failure set joins its member edges), new
  fixed_array_loops.go (`for v in T[N]`, LoopForArray; for_loops.go,
  loops.go); TaggedValues.cpp/SecToLLVM.cpp (`sec.array.default` of plain
  numeric elements). Tests updated: failure_set_try_test.go and
  testdata/semantic_ir/slice_try_mixed.sec use a guarded catch-all to keep
  the widening boundary; aggregates-unsupported.mlir uses a string element.
  Follow-up same day: string traversal (`for r in text`, P23-22). New
  internal/ir/semantic/string_loops.go (LoopForString; for_loops.go,
  loops.go); Strings.cpp lowers `sec.string.byte_at`/`decode_next`;
  SecToCore.cpp resolves their uint offsets; SliceOps.cpp decode_next also
  accepts the resolved ui32 rune carrier; strings-profile-gate.mlir now
  gates byte_at only on an unregistered profile.
- **P24-21 enum layouts (2026-12-19).** Owner decision recorded as layout.md
  § 14(3a): bit-backed enums use the smallest unsigned 8..256-bit storage
  holding N, open over 0..2^N-1. Enums over named integer carriers (with or
  without contract) use the base storage. Touched shared files:
  internal/layout/{enum_layout.go,resolved_layout.go
  (EnumBitWidth, OpenBitWidth, LayoutRevision p24-resolver-5-bit-enums),
  representation_validity.go}, internal/sema/layout_requirements.go.
  cmd/compiler/layout_failure_test.go and
  testdata/sema/layout_failure_unsupported.sec were removed (no source type
  reaches an unsupported Arena.New layout any more). cmd/lsp TestArenaHover
  fails independently of this (verified with -overlay to the old files).
- **P24 baseline, P24-49/50/51/58 and MD-168 (2026-12-19).** P24-01..05
  recorded; P24 package docs carry dated decision-status notes (all named
  gates decided). New shared `sema.LayoutQueryFact`
  (internal/sema/layout_query_tooling.go): LSP hover on `T.SizeOf`
  (cmd/lsp/hover.go) and a `layout queries` section in `sec analyse
  --verbose` (cmd/compiler/analyse.go, analyse_layout_queries.go) print the
  same text as the Semantic IR fold. Owner decision MD-168 = layout.md
  § 21(8): Arena is {base, cursor, capacity, allocator}; the separate
  `arena-domain` record {epoch} at the start of the backing is the domain
  identity. Touched shared files: internal/layout/{descriptor_layout.go,
  representation_validity.go, validity_facts.go, resolved_layout.go
  (LayoutRevision p24-resolver-6-arena-value)}, internal/sema/
  layout_requirements.go (builtin Arena → "arena" descriptor; it was an
  empty struct with SizeOf 0). MD-168 left missing-decisions.yaml. Guard
  test internal/layout TestP24PassesStayOutOfCallABI fails on any
  sret/byval/CallABIPlan/volatile/MMIO/parser mention in P24 layout
  sources. The P24-48 reference part and the core string member calls moved
  to P26 (P26-17, lowering.reference-model).
  Pre-existing at HEAD (checked with `go -overlay` mapping every dirty Go
  file to HEAD): cmd/lsp TestArenaHover, TestBorrowHover,
  TestGenericErrorInterfaceHoverAndSignatures,
  TestReturnedReferenceSummaryHover,
  TestHoverReportsCallableOutsideActiveRootReachability,
  TestParameterInsightHoverUsesResolvedIdentity, TestTrustProvenance(Unknown)Hover,
  TestOwnershipCodeActionsRequireProof/SourceOverlays and
  TestOwnershipCallSiteMoveRequiresConsumingIntent fail without any of this work.
  Also pre-existing at HEAD (2026-12-19, same overlay check): cmd/compiler
  TestValidFixturesPassCheck fails for basic_types_valid.sec (int16 return
  gets int64), formatter/syntax_nodes/valid.sec (unresolved import alpha),
  sema/numeric_unit/valid.sec (unit s duplicates sec/core), and
  sema/arena_terminal + sema/raw_nonnull valid.sec (module-directory sibling
  assembly pulls the *_invalid.sec files of the same directory into check).
- **RawPtr access natively (2026-12-18).** Schema 20 also has
  `sec.raw_ptr.read/write/offset/add_bytes/difference/from_uint/null` and
  `sec.storage.address` (`.Ptr` of a scalar local; v20 doc § 13 items 5-10).
  Touched shared files: SecToCore.cpp (trivial-core pattern + resolution
  lists), SecIntegerToArith.cpp (normalizeSecIntegerStorage admits a
  storage.address user), SecToLLVM.cpp support gate, Strings.cpp. Sema:
  bindingStabilityOf treats a `.Ptr` root as changed (no false S3001 after a
  raw write).
  Follow-up same day: aggregate/tagged/decimal/string pointees and
  `sec.raw_ptr.field/element`. Touched shared files: TaggedValues.cpp
  (loadTargetFacts split out; exported rawPointeePhysicalType /
  rawPointeeFieldPosition in new PhysicalTypes.h; the named-cast fold now
  also folds storage/struct/array/Result/union bridge casts), IntegerEnums.cpp
  and Decimals.cpp transport lists (storage.address, raw read/write),
  SecIntegerToArith.cpp (named storage.address pattern).
- **Native io.Println shape (2026-12-18, println-native-todo.md).**
  - Schema 20 adds `!sec.raw_ptr<T>`, `sec.string.data_ptr`,
    `sec.raw_ptr.to_uint` and `sec.asm` (SecRawPointerOps.td,
    mlir/lib/Dialect/Sec/RawPointerOps.cpp). Lowered in sec-lower-strings;
    SecToCore scalar resolution lists to_uint and asm.
  - Semantic IR: OpStringDataPointer, OpRawPointerToUint (raw_pointer.go),
    OpInlineAsm with `Operation.InlineAsm` facts (inline_asm.go).
  - cmd/compiler `nativeSchemaFor(module)` picks 20 for raw pointers/asm,
    13 for UnitDimension, else default; the inspection route keeps ≥ 14.
  - Owner decision 2026-12-18: Sema enforces § 25 now (S1207 on int/uint
    asm operands; on amd64 also register-width mismatch,
    internal/sema/analyzer_asm.go). sec/platform raw_syscall.sec files show
    these until the owner migrates them; asm fixtures moved to int64/uint64.
  - RawPtr `==`/`!=`: Sema ResolvedRawPointerCompareEQ/NE
    (internal/sema/raw_pointer_equality.go, hooked in semantic_facts.go),
    Semantic IR raw-pointer.compare, `sec.raw_ptr.cmp`; RawPtr storage gets
    a pointer slot in sec-lower-strings.
  - FYI Codex: TestRawPointerSignatureIncompleteBoundaries (cmd/lsp,
    raw_pointer_signature_eof_invalid.sec, no signature at EOF) fails also
    with my Sema files overlaid back to HEAD — not from this work.
- **P24 schema 20 (2026-12-18).**
  - The dialect accepts schema 20; `emissionSchema` admits explicit 20
    (default unchanged). Unknown-schema tests now use 21.
  - Module attributes `sec.layout_plan`, `sec.layout_plan_id` (P + 16 hex of
    SHA-256(plan), recomputed by the dialect) and `sec.layouts`; result
    attribute `sec.layout = #sec.layout<id, plan>` (LayoutRefAttr,
    mlir/lib/Dialect/Sec/LayoutTable.cpp). The emitter adds the refs in one
    pass at the end of emitModule (internal/lowering/secmlir/layout_emit.go,
    `noteLayoutSite` in the emitFunction loop); per-op printers are untouched.
  - `--sec-verify-resolved-layouts` runs after
    `--sec-verify-string-materialization` in secVerificationPasses;
    TestVerifySecUsesSecAwareDriver is updated.
  - P24-38 (2026-12-18): twelve schema-20 ops `sec.layout.*` / `sec.repr.*`
    (SecLayoutOps.td, mlir/lib/Dialect/Sec/LayoutOps.cpp); each repeats the
    recorded fact of its `layout` record.
  - P24-40: `--sec-verify-representation-lowering` and
    `--sec-verify-layout-obligations` (VerifyRepresentationLowering.cpp)
    follow `--sec-verify-resolved-layouts` in secVerificationPasses.
  - P24-39/43 (2026-12-18): `--sec-resolve-layouts` and
    `--sec-lower-value-representations` (mlir/lib/Analysis/
    LowerValueRepresentations.cpp; not in the native pipeline or the
    verification chain) attach Place/storage refs and turn Place
    projections/reads/writes into `sec.repr.*` with discharge records;
    the rest keeps `sec.repr_deferred`. The active-variant rule
    (RepresentationFacts.h) now also accepts `place.value` and
    never-replaced `place.storage` roots. layout_emit.go no longer fails on
    a region op with a layout (the resolve pass attaches it).
  - P24-44/45 (2026-12-18): ScalarContainers.cpp `convertLayoutTableTypes`
    is called after the conversions in resolve-scalar-layout, integer enums,
    decimals, strings and unit dimensions; sec-lower-tagged-values refuses a
    native struct/array/tagged/scalar representation that does not realize
    its sec.layouts record (no-op without a table, i.e. default schema 14).
  - P24-46 partial (2026-12-18): `--sec-lower-to-llvm` now runs
    `sec-lower-value-representations` right after `sec-check-lowering-support`
    (no-op below schema 20); the support gate admits storage-rooted Place
    ops from schema 20; SecToCore, integer-enum and decimal conversions
    carry the typed `sec.repr.*` ops; sec-lower-tagged-values lowers them
    to byte GEPs/loads/stores.
  - P24-46 done (2026-12-18): Semantic IR admits MD-019 modifier structs
    (`StructDefinition.ExplicitLayout`, the old UnsupportedFeature boundary
    is gone); their records carry `placement = "explicit"` (LayoutTable.cpp
    accepts it only on complete struct records), and layout_emit.go refuses
    them below schema 20 or without a plan. TaggedValues.cpp places structs
    from their records (`structPlacement`/`placeFields`): packed literal
    struct with explicit padding when the target's natural struct does not
    realize the record, ordinal-to-element positions in all struct ops,
    record alignment on storage allocas.
  - P24-41/42/57 done (2026-12-18): `sema.ResolvedLayoutFact.FieldSizes`
    (internal/sema/resolved_layout_facts.go) feeds `LayoutRecord.FieldSizes`
    and the emitted `field_sizes`; LayoutTable.cpp checks it and the
    descriptor policy keys; VerifyResolvedLayouts.cpp now also rejects
    overlapping fields, unaligned or non-ordinary safe borrows and llvm.*
    call-ABI attributes in schema-20 modules.
  - P24-47/48 are next for Claude.
- **P23 schema 19 (2026-12-18).**
  - The dialect accepts `sec.dialect_version = 19`; `emissionSchema` admits
    explicit 19 (default and CLI schemas unchanged). The unknown-schema
    tests now use 20. No operation is schema-19-only: the phase-A
    `sec.string.*` family stays admitted early (package23.md § 34).
  - New `--sec-verify-string-materialization`
    (mlir/lib/Analysis/VerifyStringMaterialization.cpp) runs in
    internal/mlir/toolchain.go secVerificationPasses right after
    `--sec-verify-strings`; TestVerifySecUsesSecAwareDriver is updated.
  - Sema fix: `exactUserToStringReplacement` (internal/sema/analyzer.go)
    never treats core's builtin `string.ToString()` as a user replacement,
    so native string_values/string_aggregates run again.
  - P23 open remainders are tracked in package23-todo.md: MD-109 in
    core.yaml, native arrays and core string members under P24-48,
    hosted materialization in P27.
- **P22 (2026-12-17/18).**
  - P22-19: `try p = NamedType(x)` uses ConversionError, `try p += n` /
    `try p = q` keep ContractError; Semantic IR Operation.AssignmentCommit
    (internal/ir/semantic/checked_named_assignment.go).
  - P22-25: variable-scale decimal membership; fixed-scale decimal checks
    emit contract.check + named.construct-validated.
  - Schema 18: `sec.contract.check`, `sec.contract.validated_named`,
    `sec.named_contracts` (ContractOps.cpp); `--sec-verify-named-contracts`
    in the verification chain; `--sec-lower-named-contract-predicates`
    first in `--sec-lower-to-llvm`; cmd/compiler test-only
    `explicitDialectSchema` via `SEC_TEST_DIALECT_SCHEMA`.
  - Pre-existing, not from this work: internal/ir/semantic/nominal
    TestCoreRepresentationAudit and TestQuantityBoundaryAppliesToRawAndAnalyzedAPIs.
- All of P22 and P23 named here are free.

### Claude release — MD-049 MLIR scale fidelity (2026-12-17)
Done. New module attribute sec.decimal_fixed_scales {identity = S : i32};
--sec-verify-decimal-values checks fixed-scale constants/statics/operands and
rejects unproved sec.named.convert into fixed-scale types. NOTE for Codex:
internal/mlir/toolchain.go secVerificationPasses now also runs
--sec-verify-decimal-values/guards/conversions (TestVerifySecUsesSecAwareDriver
updated). Compiler subset: string_values/string_aggregates fail in the
Semantic IR builder (instance method call), not in the new verifiers; looks
tied to the in-progress named-string-contract files.

### Codex release — P22-03/04 (2026-12-17)
Complete current-rulebook/decision reconciliation; P22 unchecked21->19.
Updated P22 main proposal/manifest/decision index, named-contract IR amendment,
P20/P21 compatibility note, two canonical MLIR current-version headers (16->17)
and language-rulebook-status inventory. Compatibility now includes InvalidDomain
(MD-048), resolved valid UTF-8 (MD-050), MD-131 ordinary checks, MD-101 one track
and settled MD-066/067/068. MD-010/169 stay with their existing owners; no new MD.
Historical October prerequisite table is explicitly a snapshot, not a live gate.
No paragraph renumbering, default-emission/schema18 activation or Go/C++ edits.

Durable authority matrix, complete changed-file list and tests are in the P22
report and frontend.type-contracts-v2. PASS schema/default-preservation0.007s,
rulebook publication1.170s, traceability (cached), changed Markdown targets,
manifest YAML/source paths, decision registry and numbered-heading consistency.
Ledger0 problems/47 fragments,195 owner paths,fmt/diff pass. Owner80/1/12 and
types374/17/18 unchanged; P22 still partial. No compiler/native/LSP/lit rerun,
sec/manual/baseline/MD edit, commit or manual /tmp files. Other work preserved.
