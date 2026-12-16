# SEC-MLIR Package 19 — implementation TODO

Package: `SEC-MLIR-P19` — Allocation Context and Arena Semantic Lowering

Primary rulebook: `rules/mlir/packages/sec-mlir-dialect_package19.md`

Package contract: `rules/mlir/packages/sec-mlir-dialect_package19.yaml`

Normative inputs:

- `rules/mlir/normative-sync/sec_arena_allocation_sync_v1.md`
- `rules/mlir/semantic-ir/sec_semantic_ir_arena_v19.md`
- `rules/mlir/dialect-versions/sec_mlir_dialect_v15.md`
- `rules/mlir/lowering-versions/sec_mlir_lowering_v15.md`
- `rules/memory/arena.md`, `rules/memory/allocation.md`,
  `rules/memory/storage.md`, `rules/memory/reference_model.md`,
  `rules/analysis/effect_analysis.md`, `rules/compiler/semantic_ir.md`

This is an implementation plan, not a completion report or a language
correction. It continues `package15-todo.md` through `package18-todo.md`; it
does not declare those predecessors complete. The package's `152c772`
baseline is historical context, not today's execution snapshot.

## Whole-package closure checkpoint — 2026-12-16

P19 is **not closed**. Canonical ownership remains
`lowering.sec-mlir-package19`: 68 implemented, 3 remaining, 2 partial.
The recent payload-floor improvements do not establish sufficient guaranteed
capacity and do not implement missing source context producers. Historical
checkpoints below do not override the live governance or this checkpoint.

Closing P19 requires the entire existing P19-10B source context-selection chain
(compiler-local backing/lifetime, explicit shaped init, profile selection and
indirect call propagation), plus the complete positive strict-capacity contract
shared by P19-13/P19-26/P19-37. The current emission verifier accepts only the
closed allocation-free case; a borrowed Arena with no payload is still rejected.
Controlled explicit/compiler-local IR fixtures do not implement source producers.
BUG-000079 also remains: mixed local/Arena recovery stops at an explicitly
located unsupported validity join rather than accepting valid source through IR.

MD-167 is still open; a newer owner decision has been requested. It must not be
used to defer the independently implementable logical selected-policy IR contract.
MD-168's physical Arena descriptor and P24/P27 execution are not P19 acceptance
prerequisites. No new missing decision, checklist division or completion is
created by this audit. Evidence: the dated closure audit in the P19 report and
`mlir/compiler-packages-handoff.md`.

## Inventory snapshot — 2026-10-16

Audited HEAD:

```text
9903247 (with uncommitted P15 and Codex work in the checkout)
```

| Area | Observed implementation | P19 consequence |
|---|---|---|
| Arena frontend | Substantial Sema support: `analyzer_arena.go`, `analyzer_arena_flow.go`, `Arena.FromBuffer`, owned/growable constructors, ArenaDomain identities (`ArenaDomainID`), per-domain generations through branches/loops/matches, Reset/Release invalidation and stale-use diagnostics, callee Arena-reset summaries (`ArenaParameterResets`), generic Arena requirements. | Evolve these facts into the immutable P19 state and operation plans (§§ 70–76); do not add a second Arena model. |
| Allocation context | `allocation_context_facts.go`, `allocation_facts.go`, `allocation_cause_paths.go`, `allocation_target_policy.go`, `analyzer_noalloc.go`, `interrupt_allocation.go`, MD-004 context selection, `MayAllocate` effect facts and Codex's `allocation_lowering_readiness.go` gate. | Map them onto `MayAllocate` vs `RequiresAllocationContext`, the selection order and the callable demand summary (§§ 51–64, 77–83); the readiness gate stays the rejection point until each operation lowers. |
| P15 references | Source-backed Arena.New references reach canonical dynamic-epoch validity CFG, verified serialization and schema 15 on linux-amd64/linux-armv7 (P19-18, 2026-11-27). | Physical reference/epoch representation remains a separate lowering boundary. |
| Semantic IR | No Arena type, allocation-context type, Arena operations or plans (`ResolvedArena*`, `alloc_context` absent). | Add §§ 84–99. |
| Predecessors | P15 partial; P16, P17 and P18 have TODOs only (`package16/17/18-todo.md`). | Integration items (§§ 100–104, 139) are blocked until those exist. |
| Schema | Go emission is schema 11 and C++ accepts 1–11 since P15-50/51 (2026-10-16). | Schema 15 needs schemas 11–14 first (§ 105). |

Primary implementation anchors:

```text
internal/sema/analyzer_arena*.go, arena_*.go, allocation_*.go, analyzer_noalloc.go
internal/sema/reference_plans.go (dynamic-epoch facts)
internal/ir/semantic/ (model, builder, verifier, printer, reference_use.go)
internal/lowering/secmlir/emitter.go
mlir/include, mlir/lib/Dialect/Sec
```

## Current execution checkpoint — 2026-11-16

This checkpoint supersedes the historical inventory where they differ:
HEAD `7520210ab62ff36024a796f3076c1df4250460be`, shared dirty working tree
with Claude's P17 work and Codex's P20/P19 changes; Go 1.26.8 linux/amd64.
Canonical lowering governance records P13–P16 implemented and P17/P18 partial.
The allocation readiness gate remains closed for Arena IR. No schema-15 or
native Arena execution is claimed. P19-01/02 remain open: this checkpoint is
not the complete predecessor/synchronization acceptance audit.

`internal/sema/arena_operation_plans.go` now publishes detached constructor,
allocation, Reset and Release snapshots, reusing the existing generated Arena
identity and P15 domain/epoch allocator. Missing layout/default/provider,
state-version, epoch-exhaustion and destruction facts remain explicitly named;
the snapshots are not a lowering-readiness certificate. MD-136 blocks only
unresolved `Arena {}`/implicit-default semantics; defined constructors can
progress independently. Do not infer a backing/provider from the old internal
empty-struct representation.

## Historical authority, decisions and predecessor checkpoint

Rulebooks remain authoritative. Open decisions that constrain P19 (do not
invent their semantics):

| MD | Subject | P19 handling |
|---|---|---|
| MD-034 | Allocation profile of freestanding targets. | Freestanding targets provide no positive allocation context; the bare-metal bounded profile (§ 134) and strict profile validation (§ 82) must not assume one. |
| MD-053 | Constraint/effect contracts. | Effect summaries (§§ 65–66, 136) follow current effect rules; no new contract surface. |
| MD-065 | Borrow-end marker placement. | Applies to Arena references once ordinary borrow ends are emitted. |
| MD-074 | Decided 2026-10-17: `len(...)` is `uint` like `.Len`. | Arena `Alloc[T](count)` element counts and slices follow the same no-narrowing rule. |

Predecessor gates: P15 (dynamic-epoch references), P16 (slices for
`Arena.Alloc`), P17 (ownership, destruction, cleanup), P18 (owning
dynamic-array backing). A stage needing a missing predecessor is **blocked**
with the exact missing ID, never marked done.

## Completion boundary

P19 is complete only when Arena values (borrowed, owned fixed, growable),
`New`/`Alloc`, Reset, Release, implicit destruction and nested Arenas, and the
allocation context (selection, propagation, demand summaries, profiles) are
represented in Semantic IR and schema-15 Sec MLIR, checked by the Arena,
allocation-context, dependency, effect and strict-profile verifiers, and
lowered with no universal physical Arena representation, ABI or mandatory
runtime (§§ 143–148, 162–163).

## A. Establish the execution baseline and synchronized authority

- [x] P19-01 — Record the exact execution snapshot and predecessor matrix
  (P13–P18 actual state) (§§ 2, 164).

  Done 2026-11-18 (Claude): HEAD `c907b00c` plus the shared working tree;
  Go 1.26.8 linux/amd64; LLVM/MLIR 24.0.0git at llvm-project `252f31a6893b`.
  Predecessors: P13–P16 closed, P17 closed 2026-11-17, P18 44/47 (P18-17
  MD-135, P18-18 MD-072 and P18-22 blocked; schema 14 with dynamic arrays and
  storage transitions implemented, report
  `sec-mlir-dialect_package18-implementation-report.md`). Emission schemas
  11–14, C++ accepts 1–14; schema 15 does not exist. Lit 238/238. The
  allocation readiness gate preserves only P18 Append growth, so Arena
  New/Alloc/WithCapacity/Growable from source still stop at "allocation
  lowering is unsupported".
- [x] P19-02 — Audit `sec_arena_allocation_sync_v1.md` paragraph by
  paragraph against `arena.md`, `allocation.md`, `storage.md`,
  `reference_model.md` and effect analysis; merge missing amendments without
  renumbering; record conflicts as MD entries (§ 1).

  Done 2026-11-18 (Claude): sync §§ 1–17 are present in `arena.md` (single
  builtin type, § 7 move-only, FromBuffer/WithCapacity/Growable, the safe
  typed restriction, Result contracts, § 22 zero-element allocation, atomicity,
  epoch preservation, Reset/Release, implicit destruction, nesting); §§ 18–25
  in `arena.md` §§ 67–76 (MayAllocate vs RequiresAllocationContext, § 71
  selection order, § 70 no lexical candidates, hidden context, § 75 foreign
  ABI guard, spawn boundary) and `allocation.md` §§ 5–6, 22; § 26 is
  `arena.md` § 76; §§ 27–29 (demand summary, panic boundary, storage reuse via
  `reference_model.md`/`storage.md`) are present; `AllocationError` is
  `core-library.md`. § 30 lists implementation work tracked by P19 items.
  No missing amendment and no conflict; no new MD. Editorial only: the sync
  status names `rules/memory/allocation.txt` for `allocation.md`.
- [x] P19-03 — Confirm against current Sema: Arena is a semantic builtin,
  lowercase `arena` is not a keyword, move-only ownership, ArenaDomain
  identity and the owner-state versus validity-epoch distinction (§§ 4–8).

  Completed 2026-11-16: source-backed tests use builtin Arena without a
  declaration and ordinary lowercase arena bindings, confirm MoveOnly and
  nontrivial destruction, preserve constructor provenance through owner moves,
  and keep repeated allocation in one epoch while Reset advances and Release
  ends it. Canonical P15 identities match source dynamic-epoch reference uses.
  The matrix runs at three analysis depths and no/32/64-bit scalar plans.
  This frontend conformance does not complete Arena IR/destruction lowering.

## B. Publish immutable Arena and allocation-context plans in Sema

- [x] P19-04 — Backing kinds mapped to canonical storage facts: borrowed
  fixed (`FromBuffer`, borrowed-backing lifetime, empty borrowed Arena),
  owned fixed (`WithCapacity`), growable (no relocation of live
  allocations); capacity units and layout source (§§ 9–20).

  Partial 2026-11-16: `ArenaCapacityFacts` retains initial byte-capacity sources
  independently of allocation element counts. Borrowed fixed arrays and static
  slices reuse canonical exact extents; dynamic byte backing and unknown Arena
  parameter backing stay distinct. Owned/growable requests preserve exact or
  runtime requested bytes without guessing provider-delivered extent. Moves
  and Reset retain the creation source and backing/growth policy. Queries detach
  arbitrary-precision counts. Update 2026-12-14: Sema publishes canonical
  StorageOrigin, AddressStability and MemorySpace; later operations retain the
  original borrowed backing Place. Its external reclamation authority is
  distinct from Arena authority over allocations. Semantic IR consumes those
  facts and refuses missing classification rather than inventing borrowed
  ordinary storage. Empty defaults have no backing reclamation; unresolved
  owned providers have unknown authority and memory space. Canonical element
  layout and borrowed fixed-byte allocation checks are implemented (P19-05).
  Correction 2026-12-14: owned/provider execution and delivered physical
  capacity are outside P19 acceptance, not forward prerequisites from P27.
  Completed 2026-12-14 after the complete logical-contract audit: canonical
  classifications are enforced in both verifiers (including nonrelocation and
  resolved authority/space); source, immutable-plan, lifetime, parent-domain,
  canonical-layout, serialization and dialect tests cover §§9–20. Tests:
  TestArenaCapacityPlans, TestArenaFromBufferBorrowsBackingForArenaLifetime,
  TestArenaParentOperationPlans, TestArenaCanonicalBackingClassification,
  TestPackage19LogicalBacking and invalid-schema15-arena-storage.mlir.
  The old verifier accepts all 64 malformed classifications in the new Go
  regression matrix. The corrected verifier rejects them; lit passes 317/317.
- [x] P19-05 — Safe typed allocation restrictions: trivially destructible
  `T` only, `New[T]` and `Alloc[T](count)` semantics, temporary mutable
  Arena borrow, repeated allocation not invalidating prior allocations,
  zero-element and zero-sized `T`, full default initialization (§§ 21–31,
  143–145). Done 2026-11-30 (TestPackage19SafeTypedAllocation).
- [x] P19-06 — `AllocationError` mapping, stable `Result` contract and
  allocation atomicity (§§ 32–35).

  Completed 2026-11-16 at the Sema-plan boundary: `ArenaFailurePlan` records
  all four canonical failure-condition mappings to the existing AllocationError,
  the unchanged source Result type and either no established domain (failed
  creation) or unchanged owner/allocations (failed allocation). Unknown failure
  conditions have no implicit fallback mapping. The existing ErrorCauses view
  now derives from this one contract. FromBuffer/Reset/Release remain without
  a fallible plan; zero capacity/count and dynamic counts retain Result.
  Public queries detach mapping and nested result/error-type data. Source
  tests cover all constructors and New/Alloc at three analysis depths and
  no/32/64-bit scalar plans. Full Sema/IR/emitter suites pass. Provider execution,
  initialization, source IR producers and native lowering remain separate open
  points; this contract does not open allocation readiness.

- [x] P19-07 — Reset: dependency rule with non-lexical liveness, transition,
  no zeroing, atomicity, epoch exhaustion (§§ 36–42); reuse the existing
  generation/invalidation facts. Epoch exhaustion decided by MD-140
  (2026-11-25): one panic policy (panic.arena-epoch-exhaustion before
  commit); stages tracked in frontend.panic, analysis.arena and
  lowering.sec-mlir-package19.

  MD-140 stage 1b completed 2026-11-25: the canonical reference policy
  supplies the full logical width (64 bits by default even on 32-bit targets)
  and permits only panic on Arena exhaustion. Shorter widths require explicit
  checked-advance safety and producer justification; target projection and
  scalar-plan validation enforce them. This plan selection is no proof of
  nonexhaustion or metadata elimination. Reset effects, Semantic IR and
  executable checked advancement remain open in their owning stage items.
  Done 2026-11-30 at P19 scope (TestPackage19ResetMatrix); executable
  checked advance moved to P26, dependency precision stays in
  analysis.arena-reset-release-dependency-legality.
- [x] P19-08 — Release: dependency rule, transition, per-backing-kind
  behavior, implicit destruction, panic cleanup boundary (§§ 43–48).
  Done 2026-11-30 at P19 scope (TestPackage19ReleaseMatrix); owned and
  target-provided Release moved to P27 (needs the qualified provider).
- [x] P19-09 — Nested Arena facts (§§ 49–50).

  Completed 2026-11-16: `arena_parent_plans.go` publishes the already checked
  parent origins, canonical invalidation domains and retained epochs in child
  Arena operation plans. Borrowed backing and the parent's reclamation authority
  remain distinct: child Release ends its loan and domain, without individually
  reclaiming parent allocations. Child operations inherit creation dependencies
  by stable child domain, preserving parent facts across owner moves and child
  Reset. Joined backing preserves every possible parent in deterministic order.
  Public queries detach the parent snapshots and reanalysis clears them.
  Source tests cover named/temporary backing, moved owners, grandchildren,
  branches/loops/scope cleanup, zero-length backing, parent Reset epochs and
  joined origins, including three analysis depths and no/32/64-bit scalar plans.
  Existing nested dependency diagnostics remain the source liveness authority.
  Full Sema, Semantic IR and emitter tests pass. Source IR production still
  requires the other incomplete P19 plans; allocation readiness is unchanged.

- [~] P19-10 — Allocation context: `MayAllocate` vs
  `RequiresAllocationContext`, selection order, lexical Arenas are not
  ambient candidates, compiler-managed local context, synchronous
  propagation, internal context parameter and direct-call propagation,
  explicit Arena context, target-provided context, no-allocation profile,
  `@noAlloc` vs missing ambient context, spawn/task/thread and foreign
  entrypoint boundaries (§§ 51–64).
  Update 2026-11-23 (Claude): requirement summary, hidden context,
  direct-call forwarding, entry-root target context, spawn and foreign-ABI
  boundaries. Open: compiler-local and explicit-Arena contexts, exported
  wrappers, indirect calls.

  One division, 2026-12-15: **P19-10A is complete** — effective `@noAlloc`
  transport and enforcement for represented operations/calls, independently of
  ambient context availability (§§61–62). **P19-10B remains open** — compiler-local
  and explicit-Arena producers, profile-aware selection and indirect calls, kept
  together without further subdivision. The parent P19-10 remains partial.
- [x] P19-11 — Ordered effects and per-operation effect summaries; Arena
  resource identity; allocation not CSE-safe and not movable across
  Reset/Release (§§ 65–69).

  Completed 2026-11-16 at the Sema-plan boundary: each successful operation
  retains its existing ordered call-graph event, callable/direct-effect index,
  canonical domain resource and storage transition. Ordering barriers and
  CSE-unsafety are explicit; equal-looking allocations keep distinct events.
  Provider acquire/grow/reclaim effects remain explicitly unknown until the
  provider is resolved. Borrowed Release ends the loan without reclaiming
  backing; zero-count allocation requires no growth while keeping source
  MayAllocate and Result. Source tests cover moved owners, separate resources,
  Reset ordering and parameter backing across three depths and no/32/64-bit
  plans. This is the Sema effect contract; IR production, schema and physical
  optimization/provider implementation remain separate open points.
- [x] P19-12 — Plans and read-only queries: Arena state and operation
  plans (create, allocation, reset, release) (§§70–76). Closed 2026-12-15 at
  P19's logical Sema/Semantic IR boundary. See the clause-by-clause evidence
  below. Existing context producers and strict successful-capacity proofs
  remain P19-10/P19-26/P19-37; physical provider execution is outside P19's
  acceptance boundary and is not a forward dependency.

- [~] P19-13 — Allocation-context callable summary, context origin, basic
  Arena demand summary, demand semantics, interprocedural demand boundary,
  strict profile validation, statically impossible allocation (§§ 77–83).
  Partial 2026-11-23 (Claude): basic Arena demand summary and demand
  semantics (§§ 79–80) for domains a callable creates. Open: the
  interprocedural boundary for Arenas passed as parameters (§ 81), strict
  profile validation (§ 82 per MD-152, decided 2026-12-13). Statically impossible
  allocation (§ 83) uses the resolved count and layout. S1306 reports a
  proven impossible success continuation when try unwraps the allocation,
  including a protected Result in a member chain. Explicit Result handling
  retains the checked allocation, subject to independent strict obligations.
  Update 2026-12-13 (Codex): closed non-generic direct/static helpers now
  contribute bounds for Arena-reference parameters to caller summaries, using
  final analyzed bodies, binding/domain identities and existing operation plans.
  Forwarding, branch maxima and bounded loops compose; distinct Arena parameters
  stay separate. Callee Reset windows are conservatively charged together, so
  this grants no caller-side reuse proof. Open/generic/unavailable bodies stay
  unknown and allocating recursive components stay unbounded. Source order,
  32/64-bit layouts, three depths, detached queries and Analyzer reuse are tested;
  verified IR serialization and schema-15 emission preserve the bounds.
  The MD-152 policy resolves from the selected manifest scope. Sema now
  reports unproven strict demand or backing for represented Arena domains
  (S1305), permissive unknown demand during deep analysis (A2014) and
  permissive unbounded demand with limited backing (A2015). The capacity
  proof for successful plans remains open. Update 2026-12-14: known sequential
  allocation success continuations now supply an independent payload floor.
  Payload exceeding fixed borrowed backing yields S1307 (strict mandatory
  Error) or A2016 (permissive configurable Warning), with Invalid proof state,
  policy provenance, help and contributing allocation sites. Reset windows
  stay separate. Exact literal-range loops, including nested loops, now
  compose payload and cross-iteration Reset windows without unrolling. Empty
  loops add nothing and repeated allocation sites remain unique witnesses.
  Break/continue/return, effectful branch conditions, local handlers, runtime bounds/counts,
  unknown calls and owned providers do not invent proofs.
  Closed non-generic direct/static single-Arena-reference helpers now compose
  exact payload and Reset windows through forwarding and loops, using resolved
  declaration/binding/domain identities. Open/foreign/generic, recursive and
  unavailable bodies and effectful arguments remain proof boundaries. Individual
  impossible-allocation Result handling remains unchanged. Reports detach evidence, CLI JSON publishes
  proven_payload_bytes separately from the reservation upper bound, and LSP
  preserves both policies and source spans.
  Independent payload floors and allocation sites also survive verified
  Semantic IR serialization and schema-15 emission/optimizer roundtrips.
  Both verifiers reject contradictory or incomplete carried witness metadata;
  this negative evidence never authorizes successful strict admission. A reservation upper bound alone
  above backing still means unproven fit. Broader proofs, overhead/shared pools,
  ambient backing and successful strict verification remain partial (P19-26).

  P19-13 conditional evidence update 2026-12-16: structured side-effect-free
  boolean if/else joins now preserve payload lower bounds, may-Reset windows,
  nested/fixed-loop composition and closed-helper evidence. Ordinary reservation
  demand still uses branch maxima; optional/unknown paths do not become proven
  failures. Source/transport/native coverage includes 17 cases, both widths and
  all analysis depths/policies. Immediate Arena try-result discard also retains
  original unwrap facts (BUG-000078 follow-up). No point was subdivided or
  counted complete; P19-13 remains partial and P19-37 remains open.
  Condition-call update 2026-12-16: closed single-Arena helpers returning
  literal bool or Result[bool, E] now contribute their payload/Reset effects in
  predicates. Left-to-right eager comparisons and lazy AND/OR preserve skipped
  and optional execution. Unknown returns, recursion and local failure handlers
  remain proof boundaries. The additional 21-case matrix supplies 13 proven
  floors and eight counterexamples; concrete effect traces check both boolean
  inputs. Existing source/IR/native boundaries and status counts are unchanged.
  Terminal-expression update 2026-12-16: return expressions are evaluated inside
  the callee recursion guard; cached effects and truth stay together. This
  includes nested helper calls, return-time Reset and skipped recursive operands.
  Canonical reference-parameter bindings recover absent nominal argument-domain
  facts for both upper bounds and payload floors, without guessing local aliases.
  The matrix now contains 30 cases (19 proven floors, 11 counterexamples), with
  independent concrete condition traces for 25 represented cases. P19-13 remains
  partial; no new checklist subdivision or completed point is added.
  Result-forwarding update 2026-12-16: terminal direct Result and bodyless
  return-try calls compose callee success effects and boolean truth for bool/void
  helpers, including nested forwarding and Reset. A separate 12-case source
  matrix checks eight proven floors and four counterexamples through the same
  width/depth/policy and public/native boundaries. Recursion and locally handled
  failure remain proof boundaries. P19-13 remains partial, counts unchanged.
  Bound-predicate update 2026-12-16: bool-local initializers retain their evaluated
  payload/Reset effects before later reads, helper returns, branches and fixed
  loops. Reads keep unknown truth; assignments/static/address/contract/handled
  effects remain proof boundaries. Nine source cases cover five proven floors
  and four counterexamples; no new checklist subdivision or point closure.

## C. Add the Semantic IR representation

- [x] P19-14 — Semantic IR Arena type and allocation-context type (§§ 84–85).

  Completed 2026-11-16: `internal/ir/semantic/arena_types.go` interns one
  canonical Arena owner type independent of backing/profile/target width,
  and a distinct internal allocation-context type. The source type mapper
  admits Arena from package 19 and rejects it by name in older packages;
  references retain the same Arena identity and authority. Ownership checks
  retain MoveOnly and nontrivial destruction. The verifier rejects physical
  or nominal specialization of either semantic type and context storage in
  arrays, Results, named wrappers, references/Places, aggregate payloads,
  local/static storage or ordinary results. No source AllocationContext type
  is registered; foreign context parameters are rejected. Tests cover source
  parameter modes and both scalar plans plus planless analysis, canonical
  interning, malformed type/storage forms and the unsupported emitter gate.
  This is the type milestone only: operation producers, implicit Arena
  destruction, context propagation, schema 15 and physical lowering remain
  owned by their unchecked points.
- [x] P19-15 — Arena operations with Place-based mutation; creation returns
  an owned value: `ArenaCreateBorrowedOp`, `ArenaCreateOwnedFixedOp`,
  `ArenaCreateGrowableOp`, `ArenaNewOp`, `ArenaAllocOp`, `ArenaResetOp`,
  `ArenaReleaseOp`, `ArenaDestroyOp` (§§ 86–96).

  Completed 2026-11-16: the eight operations have explicit Semantic IR
  contracts in `arena_operations.go`, with canonical storage transitions,
  separate state versions/validity epochs, borrowed/owned/growth facts and
  resolved provider/capacity/layout/default/dependency plan references.
  Creation produces an owned Arena; New/Alloc/Reset require writable Places;
  Release/Destroy consume an owner and terminate its domain. Destroy retains
  its P17 Arena resource destruction plan and cause. Borrowed creation retains
  the transferred byte-slice borrow; owned creation/allocation use the checked
  candidate/failed/AllocationError shape. Verification rejects failed-candidate
  publication, reused creation domains, malformed transitions and use after
  transfer across blocks. Deterministic printing preserves these semantic
  facts. Tests exercise all operations with no/32/64-bit scalar plans and
  integrate a New candidate with the P15 dynamic-validity CFG. This closes
  the operation representation only: source plan completion/production,
  context propagation, schema 15 emission and native lowering remain separate
  open points (P19-12/17/18/20/22–29). No allocation-readiness gate is opened.

- [x] P19-16 — Nested Arena IR (§ 97).

  Completed 2026-11-16: `ArenaParentDependency` on borrowed creation retains
  canonical parent storage identity, existing P15 reference/domain/epoch facts
  and P16 static or symbolic borrow bounds. Verification requires this record
  for an Arena-derived backing slice, checks it against the transferred borrow
  and any represented source bounds, and rejects parent/child domain identity
  conflation or individual reclamation of parent bytes. A CFG fixed-point
  analysis blocks parent Reset/Release/Destroy while a child may remain live;
  child terminal release removes that dependency, while child Reset retains
  it, including zero-length backing. Deterministic printing includes parent
  storage/reference/range facts. Tests cover scalar plans, malformed metadata,
  terminal causes, branch joins, loops and retained bounds. This is nested
  Semantic IR support: source plan production/builders, context propagation,
  schema 15 and physical lowering remain separate open milestones.

- [x] P19-17 — Explicit allocation-context propagation and selection in
  Semantic IR (§§ 98–99).

  Completed 2026-11-16: functions retain RequiresAllocationContext separately
  from other effects and receive one marked compiler-hidden context input,
  deterministically first. Internal calls explicitly forward that SSA
  capability with its own argument action; ordinary calls receive none.
  AllocationContextFacts preserves the selected propagated, explicit-Arena,
  target-provided or compiler-local origin and resolved origin-plan reference.
  Context-producing operations retain resolved authority/provider/proof
  selection; owned Arena creation requires an explicit selected capability.
  Verification checks requirement/signature agreement, SSA dominance, origin
  consistency, writable explicit Arena authority and ordinary foreign ABI/data
  escape boundaries. Printing exposes hidden arguments and context selection.
  Tests cover all origins, invalid signatures/forwarding/origins/ABI/escapes,
  missing owned-creation context and rejection at the pre-schema-15 emitter.
  This closes the Semantic IR representation and verification milestone;
  source summary/origin-proof production and builder integration remain
  P19-13/20, with schema/physical work still open. Source readiness is unchanged.

- [x] P19-18 — P15 integration: Arena references built from source carry
  dynamic-epoch facts and reach the existing validity CFG; P19 retires the
  white-box-only status of `TestPackage15DynamicReferenceUseValidatesOnce`
  (§ 102). Completed 2026-11-27: source New[byte] writes/reads and repeated
  allocations on a borrowed fixed Arena reach the P15 dynamic-epoch CFG on
  32/64-bit plans. Canonical dereference fallback now keeps the referent type
  instead of the holder's ref mut type. The verifier rejects a missing guard
  or a use whose borrow/epoch facts differ from its validity guard. Source
  references preserve allocation domain/epoch; another allocation does not
  invalidate them. A Reset/use negative remains rejected by Sema. Source-backed
  Sema/IR/schema-15 tests: arena_reference_source_test.go in internal/sema,
  internal/ir/semantic and internal/lowering/secmlir; fixture directory
  testdata/semantic_ir/arena_references. No physical reference lowering claimed.
- [x] P19-19 — P16 slice, P17 ownership and P18 dynamic-array/owning
  container integration (§§ 100–101, 103–104; blocked on P16–P18).
  Done 2026-11-30 (TestPackage19IntegrationMatrix, TestPackage19ReleaseMatrix);
  a T[] on an explicit Arena follows the P19-10 remainder.

## D. Connect source lowering through resolved plans only

- [~] P19-20 — Builder lowers Arena creation, `New`, `Alloc`, Reset,
  Release, implicit destruction and context selection solely from the P19
  plans; anything unplanned is a package-19 unsupported error with no
  partial module; the allocation readiness gate is narrowed per operation as
  it lowers.

  Update 2026-11-18 (Claude): dependencies found. `New`/`Alloc` need the
  CompilationPlan resolved layout of `T` (P19 § 20 forbids inventing it), and
  no layout service exists before P24-10..16, not even for scalars
  (`ResolvedScalarPlan` has no size/alignment facts). `WithCapacity`/
  `Growable` need a provider/reclamation contract, the MD-034 configuration
  gap. Lowerable without them: `FromBuffer` creation, Reset (once Sema
  publishes the state-version and epoch-exhaustion plans) and Release/implicit
  destruction of borrowed Arenas.
  Update 2026-11-23 (Claude): FromBuffer creation, Reset and implicit
  destruction of borrowed Arenas lower end to end to schema 15
  (TestPackage19ArenaSourceLowering). Open: owned creation (MD-034),
  New/Alloc (P24 layout), explicit Release (P17-29/33), nested children,
  parameter Arenas, per-operation readiness narrowing.
  Correction 2026-11-23 (Claude): the 2026-11-18 note is outdated. MD-141/
  MD-142 have been implemented in `internal/layout` since 2026-11-20 (scalar
  sizes/alignments per verified triple, field placement, arrays, decimal
  carriers), so New/Alloc on a borrowed Arena is not blocked by any decision;
  it only needs to consume that layout service. Owned creation
  (WithCapacity/Growable) needs the sec.system-heap.v1 implementation (MD-151 decided 2026-11-24), not
  MD-034's former configuration gap, which MD-139 closed.
  Done 2026-11-23 (Claude): New/Alloc on a FromBuffer Arena created in the
  same function lower to checked `sec.arena.new` and `sec.arena.alloc` with
  the resolved layout, default and capacity plans, and builder-numbered state
  versions (sec_mlir_dialect_v15.md § 9; TestPackage19ArenaAllocationLowering).
  Open: owned creation (needs the sec.system-heap.v1 implementation (MD-151 decided 2026-11-24)), Arena parameters, nested children.
  Explicit Release of a FromBuffer or default Arena done 2026-11-24 (Claude;
  TestPackage19ArenaReleaseLowering).
  MD-136 decided 2026-11-23 (arena.md § 131, P19 § 166): `Arena {}` and
  an omitted Arena initialization are the infallible, allocation-free default
  creation (fresh domain, zero capacity, no backing, frozen growth policy).
  Its Sema plan, Semantic IR/schema-15 representation, readiness diagnostics
  and tests T01-T11 are governance remaining items of P19.
  Update 2026-12-13 (Codex): the existing caller-supplied reference-parameter
  checklist point is complete, including mutable-reference holder moves and
  shared-holder copies. Sema derives caller-supplied backing from canonical
  parameter referent origins, not the current holder's local/parameter spelling.
  New/Alloc/Reset and HasResetHeadroom retain the same domain and borrow authority;
  the observation consumes Sema's origin fact and uses the canonical bool type.
  Source, readiness, IR round-trip and schema-15 tests cover armv7/amd64, three
  analysis depths, repeated moves, mutable holders, separate parameter domains,
  moved-source and illegal-copy negatives, with actual dialect verification.
  Only this existing reference-parameter partial is closed. P19-20 as a whole
  stays partial: explicit/compiler-local context selection remains P19-10,
  and owned creation/by-value Arena parameters retain their recorded owners.
- [x] P19-21 — P17 cleanup and defer interaction; task/thread boundary
  scope; FFI retention boundary (§§ 139–142).
  Partial 2026-12-07 (Claude): Arena-backed holders read by a defer lower
  (TestPackage19DeferReadsArenaAllocation). Split in governance: P19-21a Arena
  operations inside a defer region, P19-21b task/thread and FFI facts.
  2026-12-07: Reset/New/Alloc inside defers lower with cleanup-time epochs
  (TestPackage19ArenaOperationsInsideDefer); Release in a defer moves the
  owner out of its capture and cancels its DestroyArena (P19-21a-release,
  closed with lifetime defer-consumed-owner-cleanup). P19-21b closed
  2026-12-07: spawned tasks/threads retain Arena-backed inputs until a
  definite await/join (TestArenaDependencyRetainedBySpawnedExecution); FFI
  retention boundary tested (TestArenaForeignRetentionBoundary).

## E. Schema 15 and the verifiers

- [x] P19-22 — Schema 15 version gates (after 11–14), registration,
  parser/printer; why `!sec.arena` has no backing-kind parameter (§§ 105–106).
  Done 2026-11-23 (Claude): schema 15 gate and types (sec_mlir_dialect_v15.md).
- [x] P19-23 — `!sec.alloc_context`, the hidden allocation-context function
  argument and the foreign ABI restriction (§§ 107–109).
  Done 2026-11-23 (Claude): hidden context marking/position/forwarding.
- [x] P19-24 — Operations `sec.arena.create_borrowed`, `.create_owned_fixed`,
  `.create_growable`, `.new`, `.alloc`, `.reset`, `.release`, `.destroy`,
  `sec.alloc_context.from_arena`, `.target`, `.compiler_local` (§§ 110–120).
  Done 2026-11-23 (Claude): all eleven operations with local verifiers.
- [x] P19-25 — Arena state-version and ArenaDomain metadata; Arena MLIR
  effects (§§ 121–123).
  Done 2026-11-23 (Claude): state/epoch/domain properties and the <SecArena>
  MemoryEffect resource (schema15-arena-effects.mlir).
- [~] P19-26 — Verifiers: Arena, allocation-context, dependency extension,
  Arena effect, demand-summary representation, strict profile (§§ 124–131).
  Update 2026-11-23 (Claude): Arena and allocation-context verifiers, Arena
  effects, sec.may_allocate / sec.requires_allocation_context. Byte demand
  summary done 2026-11-23 (Claude): `sec.arena_demand_summary` from Sema's
  ArenaDemandSummariesOf, verified by --sec-verify-arenas
  (sec_mlir_dialect_v15.md § 10). The strict emission gate now accepts closed
  modules with canonical allocation-free callable effects and no Arena or
  allocation-context state. It checks call targets, including in deferred
  bodies, and rejects open effects and foreign or separate-module calls in
  this zero-demand case. Remaining under MD-152 are proofs for nonzero
  demand, guaranteed backing including overhead and shared pools.
- [x] P19-27 — Profiles: hosted, embedded fixed, bare-metal bounded (with
  MD-034), no-allocation (§§ 132–135). Completed 2026-12-14: source-mode
  contracts and independent policy are tested on 32/64-bit plans through
  Sema, serialized IR and verified schema-15 emission (96 cases).
  Borrowed FromBuffer/Reset/Release, including implicit cleanup and @noAlloc,
  no longer get a spurious unknown allocation effect. New/Alloc remain
  allocation effects; a lexical Arena never becomes the ambient context.
  Actual hosted/RTOS/baremetal catalogs reject unqualified providers and do
  not infer strictness from the family. Strict nonzero capacity proof stays
  P19-26. Provider-backed hosted/embedded execution stays P27 under the
  owner's 2026-11-30 transfer; this is no native provider claim.

- [x] P19-28 — Effect-analysis and call-graph integration (§§ 136–137).
  Completed 2026-11-30: canonical operation/domain/provider/transition facts,
  synchronous and recursive callable/call-site summaries, separate allocation
  and ambient-context facts, open-target uncertainty, demand and detached
  snapshots. TestArenaSummaryContract covers 32/64-bit plans, all analysis
  depths and Analyzer reuse. BUG-000067/68/69 fixed. The owner transferred
  § 138 separate-compilation metadata to compiler.incremental-compilation-v1
  and per-callable provider requirements to P27 on 2026-11-30; those stay open
  under their live governance owners.
- [x] P19-29 — Go emitter from verified Semantic IR to schema 15.
  Done 2026-11-23 (Claude): Go emitter to schema 15 (TestSchema15*).

## F. Lowering without physical choices

- [x] P19-30 — No individual Arena allocation free, no uninitialized safe
  allocation, no universal physical Arena representation or ABI, no
  mandatory runtime (§§ 143–148). Done 2026-11-26 (Claude):
  TestPackage19NoArenaSurface (Free, AllocUninit, Capacity, Used, Trim,
  Arena and ref mut Arena over the C ABI, AllocationContext as a source
  type all rejected) and TestPackage19NoPhysicalLowering (no physical
  representation, allocator, runtime or LLVM form in schema 15; the LLVM
  track rejects sec.arena.* as unsupported-lowering). § 145 is
  TestArenaTypeRestrictionMatrix.

## G. Tests (package-required matrices)

- [x] P19-31 — Source/frontend tests (§ 149).

  Completed 2026-11-16: dedicated valid/invalid source fixtures cover the full
  frontend matrix using defined constructors, including owner move/return,
  rejected copying and local-reference escape, zero count/backing, Reset after
  final use versus retained reference/slice/nested child, and consuming Release
  with use-after-release/double-release rejection. Tests run at three analysis
  depths and no/32/64-bit scalar plans, require correctly located diagnostics
  and no operation plans for rejected invalidations. Valid cases must cover
  all five operation kinds and three constructors. Full Sema/Semantic IR/emitter
  suites and Sema vet pass. This is frontend conformance, not source IR/native
  Arena acceptance; MD-136 empty/default construction remains separate.
- [x] P19-32 — Type-restriction tests (§ 150).
  Done 2026-11-24 (Claude): TestArenaTypeRestrictionMatrix plus the existing
  TestArenaTypedAllocationRequirementsUseDistinctDiagnostics; § 83 statically
  impossible try success is now a compile-time error. Direct Result handling remains valid. The alignment-invalid
  provider row needs the system-heap qualified alignment, the sec.system-heap.v1 implementation (MD-151 decided 2026-11-24)
  (governance remaining item).
- [x] P19-33 — Allocation atomicity tests (§ 151).
  Done 2026-11-24 (Claude): TestPackage19AllocationAtomicityMatrix (fixed
  success, fixed capacity failure with a local handler that continues,
  failure edge carries only AllocationError and mutates nothing, epoch and
  state step only on success, old slice valid after the failure, candidate
  across the failure edge rejected). A locally handled try of New/Alloc now
  lowers; the Semantic IR verifier and --sec-verify-arenas enforce success-
  edge-only publication (lit invalid-arena-publication.mlir). Growable rows
  need the sec.system-heap.v1 implementation (MD-151 decided 2026-11-24)
  (governance remaining item).
- [x] P19-34 — Reset tests (§ 152).
  Done 2026-11-24 (Claude): TestPackage19ResetMatrix (fixed/borrowed and
  growable Reset, epoch/state advance, retained capacity and loan, cursor
  reset as demand window peak, no zeroing write, no runtime epoch value);
  diagnostic rows by TestArenaInvalidationDiagnostics,
  TestArenaResetInvalidatesAllocatedSlice, TestNestedArenaDependencies and
  TestDeferredArenaInvalidationPlans. Physical epoch-metadata elimination
  (arena.md § 105) is a governance remaining item for physical lowering.
- [x] P19-35 — Release/destruction tests (§ 153).
  Done 2026-11-24 (Claude): TestPackage19ReleaseMatrix (borrowed local and
  static backing, implicit destruction, explicit Release cancels cleanup,
  moved source not released, returned Arena transfers cleanup). Owned and
  target-provided Release rows need the sec.system-heap.v1 implementation (MD-151 decided 2026-11-24)
  (governance remaining item).
- [x] P19-36 — Allocation-context tests (§ 154).
  Done 2026-11-24 (Claude): TestPackage19AllocationContextMatrix (explicit
  Arena, A->B->C, none for pure, lexical Arena not guessed, target-provided
  context, missing context under noalloc/unresolved profile). Spawn boundary
  in TestAllocationContextRequirements, foreign-ABI rejection in the IR
  verifier matrix.
  Completed 2026-12-16: TestPackage19SelectedContextMatrix covers the resolved
  explicit/compiler-local selection rows through non-trivial array growth and
  automatic cleanup on both widths. These allocating callables need no ambient
  input. IR serialization/emission and independent native verification retain
  the selected capability/proof identity and reject a missing local proof.
  TestPackage19MissingContextDiagnostics runs without a native-tool prerequisite,
  checking both widths, S1108 causal paths and targeted S1293 spans/severity/help
  for unresolved capabilities. The old diagnostic deferral was stale.
  Source selection/proof producers remain the one unsplit P19-10B; provider
  qualification stays with platform.target-profiles. Foreign/export hidden-input
  rejection is a P19 boundary test, not a forward prerequisite on P25.
  This closes the whole §154 test point, without another checklist subdivision
  or a claim of source producer, provider, physical ABI or allocation execution.
- [x] P19-37 — Demand-summary tests (§ 155).
  Done 2026-11-24 (Claude): TestArenaDemandSummaries plus
  TestArenaDemandInterproceduralBoundary; implemented the § 81 caller
  boundary (closed non-allocating callee 0, allocating recursive callee
  unbounded, other allocating or open callee unknown; new kind "unbounded"
  through Sema, IR, MLIR verifier and v15 § 10). Strict-profile rows wait for
  the MD-152 strict verifier (decided 2026-12-13; governance remaining item).
- [x] P19-38 — Semantic IR tests (§ 156).
  Done 2026-11-24 (Claude): existing IR operation/context/nested tests map
  every row; added the per-block Arena effect-site chain check to the
  Semantic IR verifier (mirrors --sec-verify-arenas, v15 § 9) with
  TestArenaEffectSiteOrdering.
- [x] P19-39 — Sec MLIR dialect tests (§ 157). Done 2026-11-23 (Claude).
- [x] P19-40 — Arena verifier and allocation-context verifier negative
  tests (§§ 158–159).
  2026-12-14 (Codex): section 158 is complete, including owning wrappers,
  all three copy paths, both typed allocations, absent destruction metadata
  and borrowed/empty counterexamples.
  2026-12-16 (Codex): the entire section159 remainder is complete. Native
  and public IR/transport/emission tests reject lexical Arena operands on
  target/compiler-local producers, explicit selection without a proof/domain,
  and an escaping local Arena reborrow despite a compiler-local no-escape
  plan. Positive controls accept all three producer forms, an internal reborrow
  and a returned caller reference on armv7/amd64. These are represented-IR
  verifier inputs: source producers remain P19-10B, and are not prerequisites
  for the negative verifier contracts. No point was subdivided.
- [x] P19-41 — Integration tests (§ 160).
  2026-11-24 (Claude): TestPackage19IntegrationMatrix covers the P15, P16 and
  P18 context/storage rows; P17 move/destruction/Release rows are
  TestPackage19ReleaseMatrix. Open: defer ordering with Arena operations or
  Arena-backed holders (P19-21) and a T[] backed by an explicit Arena
  (P19-10 §§ 55, 59; MD-135 for non-trivial elements).
  2026-12-07: the P17 defer-ordering row is covered by
  TestPackage19DeferReadsArenaAllocation and TestPackage19ArenaOperationsInsideDefer.
  Completed 2026-12-16: TestPackage19ArrayArenaDestruction connects a source-built
  non-trivial int[][] owner to explicitly resolved local Arena authority in
  logical IR, roundtrips it and runs the actual schema-15 context/Arena/P18/
  cleanup/destruction/ownership verifiers on armv7 and amd64. Reset and Release
  must follow array destruction, including after Clear; malformed ordering or
  missing context fails independently in Go and native verification. The new
  context transport and dependency verifier preserve existing P18/P17 models,
  moves, failure atomicity, joins, loops and cleanup cancellation/order.
  This closes the whole integration-test point. Explicit source init/context
  selection remains the unsplit P19-10B; physical allocation/execution is not
  claimed. No new checklist subdivision.
  Follow-up 2026-12-16 (BUG-000080/BUG-000081): all represented explicit
  context consumers and reselection reject authority after Release, destruction,
  replacement or eligible cleanup, including CFG joins/backedges and calls
  without any owning arrays. Reset remains valid and successful fresh creation
  reestablishes authority. Declaration-only context signatures no longer crash
  native verification. These are corrections to the completed contract, not
  subdivisions or completion of P19-10B. Counts remain 68/3/2.

## H. Final acceptance, governance and handoff

- [x] P19-42 — Record the explicitly deferred items (§ 161); architecture
  rules check (§ 162) and acceptance criteria matrix (§ 163). Done
  2026-11-26 (Claude): see "P19-42 deferred, architecture and acceptance
  evidence" below: 14 deferred items confirmed absent; 31 rules hold or hold
  in the model, 1 partial; 46 criteria met, 6 partial, 1 open (MD-152), 1 not
  run; Package 19 stays partial.
- [x] P19-43 — Governance: reuse the existing Arena, allocation and lowering
  entries; record implemented/partial/remaining and known holes; keep MD
  links (MD-034, MD-053, MD-065, MD-074). Done 2026-11-26 (Claude): the
  lowering.sec-mlir-package19 summary states the partial state and every
  known hole with its owner; MD links kept; P19 test files listed.
- [x] P19-44 — Implementation report (§ 164) and the Package 20 boundary
  (§ 165). Done 2026-11-26 (Claude):
  rules/mlir/packages/sec-mlir-dialect_package19-implementation-report.md,
  all 51 topics in order; P19 stays partial (46/54 met); Package 20 is
  already in progress with its own report.

## P19-42 deferred, architecture and acceptance evidence — 2026-11-26

Snapshot: HEAD `1a693eec` plus the uncommitted working tree. Evidence names a
test, verifier, lit file or rulebook; `Partial` and `Open` name the owner of
what remains. Nothing here declares Package 19 complete.

### § 161 explicitly deferred (confirmed not implemented)

| Deferred item | State in the tree |
|---|---|
| physical Arena descriptor | none; `!sec.arena` is opaque, no LLVM conversion accepts Arena ops |
| physical provider ABI | none; owned creation is a named boundary until `sec.system-heap.v1` (MD-151) |
| malloc/free selection | none in P19; MD-151 decides the catalog, implementation is platform.target-profiles |
| general uninitialized Arena allocation | none; only canonical-default New/Alloc (TestArenaTypeRestrictionMatrix) |
| individual Arena allocation Free | none; no source member, no reclaim op (P19-30 open as a test point) |
| full task/thread spawn/await/join lowering | none; spawn IR is a named boundary (concurrency packages) |
| concurrent Arena | none |
| stable/weak handles | none |
| full FFI retention lowering | none; foreign ABI never receives hidden context (IR verifier) |
| full physical panic cleanup/unwinder | none; MD-140 stage 4b keeps the Reset panic edge physical |
| public capacity properties | none |
| public arbitrary Arena trimming | none |
| general collection types | none beyond P18 `T[]` |
| LLVM Arena lowering | none; schema 15 stops at Sec MLIR |

### § 162 architecture rules

| Rule | Status | Evidence |
|---|---|---|
| Arena is one move-only builtin source type | Holds | TestArenaFrontendConformance, TestOwningDynamicArrayAndArenaTraits |
| ArenaDomain identity independent of backing address | Holds | TestArenaDomainIdentitySurvivesOwnerMove, TestArenaCreationDomainFreshness |
| State version is not the validity epoch | Holds | TestArenaEffectSiteOrdering; v15 § 9 |
| Ordinary allocation changes state, not epoch | Holds | IR verifier (New/Alloc preserve epoch); TestPackage19AllocationAtomicityMatrix |
| Reset preserves ArenaDomain and advances epoch | Holds | TestPackage19ResetMatrix |
| Release consumes Arena and ends ArenaDomain | Holds | TestPackage19ReleaseMatrix, TestPackage19ArenaReleaseLowering |
| FromBuffer is infallible borrowed fixed construction | Holds | TestPackage19ArenaSourceLowering |
| WithCapacity is fallible owned fixed construction | Holds (Sema/IR) | TestArenaOperationPlans, TestArenaOperationContracts; lowering waits for MD-151 |
| Growable adds stable backing, never relocates | Holds (model) | growth kind growable-nonrelocating in plans/verifiers; no lowering yet (MD-151) |
| New/Alloc publish only fully initialized T | Holds | default_plan canonical-default; TestArenaElementDefaultPlans |
| New/Alloc require trivially destructible T | Holds | TestArenaTypeRestrictionMatrix |
| Allocation failure uses AllocationError and is atomic | Holds | TestPackage19AllocationAtomicityMatrix; lit invalid-arena-publication.mlir |
| Zero-element Alloc succeeds without change | Holds | zero-storage capacity plan; TestArenaDefaultConstruction |
| Repeated allocation keeps prior allocations | Holds | TestPackage19AllocationAtomicityMatrix (old slice after handled failure) |
| Arena allocations not individually freed | Holds | no Free surface; reclaim requires OwningValue |
| Arena object vs backing ownership distinct | Holds | backing relation/authority facts; TestBorrowedArenaRetainsBackingBorrowUntilRelease |
| Nested Arena has own domain, depends on parent | Holds | TestNestedArenaDependencies, TestNestedArenaIR, TestNestedArenaBlocksParentInvalidation |
| Allocation context compiler-visible, not global | Holds | TestArenaContextIsNotSourceVisible |
| MayAllocate and RequiresAllocationContext distinct | Holds | TestAllocationContextRequirements |
| Explicit Arena selection beats ambient context | Partial | explicit selection from source is the P19-10 remainder (§§ 55, 59) |
| Lexical Arena never guessed as ambient | Holds | TestPackage19AllocationContextMatrix |
| Synchronous internal calls propagate only when required | Holds | TestPackage19AllocationContextPropagation, TestSchema15HiddenContextForwarding |
| Foreign ABI never receives hidden context | Holds | IR verifier matrix (TestAllocationContextContracts) |
| No-allocation profiles never fall back to heap | Holds | TestPackage19AllocationContextMatrix (noalloc, freestanding) |
| Arena effects ordered and domain-aware | Holds | TestCallGraphRecordsOrderedDirectArenaEffects, TestArenaEffectSitesCarryStableDomains |
| CSE/reordering may not erase Arena semantics | Holds | MemoryEffects on Arena ops (schema15-arena-effects.mlir) |
| P17 cleanup owns implicit Arena destruction | Holds | TestPackage19ReleaseMatrix |
| P18 storage transitions reused, no second epoch model | Holds | TestPackage19IntegrationMatrix |
| No mandatory runtime | Holds | no runtime dependency in schema 15 |
| No physical representation or allocator ABI | Holds | § 161 table |
| No LLVM dialect generated by P19 | Holds | no conversion accepts Arena ops |

### § 163 acceptance criteria

| Criterion | Status | Evidence / owner |
|---|---|---|
| baseline documented | Met | P19-01; this snapshot |
| previous package regressions green | Met | sema subsets, ir/semantic, lowering/... full; lit 269/269 (2026-11-26) |
| Arena/allocation synchronization applied | Met | P19-02 |
| Semantic IR Arena amendment applied | Met | semantic_ir.md §§ 50–51; rules/mlir/semantic-ir/sec_semantic_ir_arena_v19.md |
| schema-v15 dialect rulebook installed | Met | rules/mlir/dialect-versions/sec_mlir_dialect_v15.md |
| lowering-v15 rulebook installed | Met | rules/mlir/lowering-versions/sec_mlir_lowering_v15.md |
| Arena builtin normalized | Met | P19-03 |
| lowercase arena keyword removed | Met | P19-03 (ordinary lowercase identifiers) |
| MoveOnly classification integrated with P17 | Met | P19-03, TestOwningDynamicArrayAndArenaTraits |
| ArenaDomainID implemented | Met | P19-03, P19-14 |
| ArenaStateVersionID implemented | Met | builder-numbered state versions (v15 § 9) |
| backing/growth facts implemented | Met | P19-04 logical contract completed 2026-12-14; provider execution is outside P19 acceptance |
| FromBuffer implemented | Met | TestPackage19ArenaSourceLowering |
| WithCapacity implemented | Partial | Sema/IR/MLIR op; source lowering waits for `sec.system-heap.v1` (P19-20 remainder) |
| growable semantic model implemented | Partial | plans and verifiers; growable allocation lowering waits for MD-151 (P19-33 remainder) |
| safe New[T] implemented | Met | TestPackage19ArenaAllocationLowering |
| safe Alloc[T] implemented | Met | TestPackage19ArenaAllocationLowering |
| safe type restrictions enforced | Met | P19-32 |
| AllocationError mapping implemented | Met | P19-06 |
| zero-element allocation implemented | Met | zero-storage plan |
| atomic failure semantics implemented | Met | P19-33 |
| ordinary allocation preserves epoch | Met | IR and MLIR verifiers |
| Reset implements AdvanceEpoch | Met | P19-34; MD-140 stages 2–4a (checked advance) |
| Reset dependency validation integrated | Partial | P19-07 open: defer/Arena interaction (P19-21) and MD-140 stage 2 proof remainder |
| Release implements EndDomain | Met | P19-35 |
| release-by-backing-kind implemented | Partial | borrowed and default rows; owned/target-provided need MD-151 implementation |
| implicit destruction integrated with P17 | Met | TestPackage19ReleaseMatrix |
| nested Arena dependency implemented | Met | P19-09, P19-16 |
| allocation-context requirement summary | Met | P19-10 implemented part, TestAllocationContextRequirements |
| MayAllocate kept distinct | Met | P19-10 |
| context selection order implemented | Partial | explicit selection and compiler-local context are the P19-10 remainder |
| hidden !sec.alloc_context propagation | Met | P19-23, TestSchema15HiddenContextForwarding |
| lexical Arena never auto-selected | Met | TestPackage19AllocationContextMatrix |
| foreign ABI hidden-context guard | Met | IR verifier |
| noalloc profile behavior implemented | Met | P19-36 |
| ordered Arena effects represented | Met | P19-11 |
| basic Arena demand summary implemented | Met | P19-26 demand part, P19-37 |
| strict profile capacity checks implemented | Open | MD-152 strict verifier (closed zero-demand case implemented, Arena capacity proofs open) |
| ArenaResource/effect interface implemented | Met | schema15-arena-effects.mlir |
| !sec.arena implemented | Met | P19-22..25 |
| !sec.alloc_context implemented | Met | P19-23 |
| schema-v15 Arena/context ops implemented | Met | P19-24; lit schema15-arena*.mlir |
| --sec-verify-arenas registered | Met | Passes.td SecVerifyArenas; lit invalid-arena-*.mlir |
| --sec-verify-allocation-contexts registered | Met | Passes.td SecVerifyAllocationContexts |
| P15/P16 dependency verifiers extended | Met | P19-26 verifier part; TestPackage19IntegrationMatrix |
| P18 allocation-context integration | Met | TestPackage19IntegrationMatrix (T[] growth through the context) |
| no public uninitialized allocation | Met | § 161 |
| no arbitrary non-trivial Arena.Alloc | Met | TestArenaTypeRestrictionMatrix |
| no physical Arena descriptor | Met | § 161 |
| no allocator ABI | Met | § 161 |
| no mandatory runtime | Met | § 162 |
| check-sec-mlir passes | Met | lit 269/269 |
| go test ./... passes | Not run | full suite needs owner authorization; package suites green |
| legacy paths remain operational | Met | schema 11–14 emission and lit regressions |

Result: 46 Met, 6 Partial, 1 Open, 1 Not run. Package 19 stays partial.

## Recommended execution order

1. A (baseline, sync audit) — independent of predecessors.
2. B Sema plans (P19-04..13) — the existing Arena/allocation frontend makes
   this the most implementable part today; publish plans over current facts.
3. C/D for Arena values, `New`, Reset/Release and P15 dynamic-epoch
   references (P19-14..18, 20) — needs P15 (available) and P17 for
   destruction; `Alloc[T]` slices need P16.
4. E/F schema 15 — after schemas 11–14 exist.
5. G/H throughout, with blocked items marked as such.

## MD-136 aggregate-default remainder closed — 2026-12-15

The existing MD-136 partial is complete at P19's Sema/Semantic IR/schema-15
boundary, including large and nested arrays (also individually small extents
whose product crosses the old preview limit), named fixed arrays, omitted
struct/union fields, mixed range defaults and empty owning-array fields.
`sec.array.default_each` invokes an internal element constructor separately
for every index, preserving fresh runtime Arena domains without template copies
or O(N) AST/IR expansion. Constructors are private, context/parameter-free,
allocation-free canonical defaults with an acyclic call graph; effects retain
fresh creation through CSE/canonicalization and symbol DCE retains callees.
P17 owns the resulting aggregate's destruction and transfers.

Source snapshots preserve named carriers and detach defaults/capacities/sites;
reanalyzing the synthesized AST builds fresh facts. The old large-array
failure test is replaced by source acceptance and actual dialect/ownership/
cleanup/destruction verification on armv7 and amd64. Native Arena execution,
physical descriptor/provider ABI and provider-backed growth remain outside
P19 acceptance. No later-package dependency or new MD is introduced.

P19: 62 implemented/5 remaining/5 partial -> 63 implemented/5 remaining/4 partial.
No new checklist subdivision. The five remaining points retain their existing
context/capacity/integration owners. Full P19 is not yet closed.


## P19-12 plan/query completion — 2026-12-15

| Contract | Implementation and evidence |
| --- | --- |
| §70 state/owner facts | Recorded owner type, move-only class, canonical P17 destruction ID, backing/storage/authority/capacity and epoch facts. State transition is establish, advance-on-success or terminal domain end; representation numbering is independent of epochs. |
| §71 decisions before builder | Sema records the transition, checked arithmetic and dependency proof. The builder checks these saved facts; it does not rerun dependency checking or decide arithmetic requirements. |
| §72 creation | Existing domain/epoch, backing/growth, failure/default and storage plans are retained. Empty default capacity survives subsequent queries with its frozen growth policy; requested provider bytes never become delivered backing evidence. |
| §73 allocation | Canonical layout/default, count/range and Result/reference/effect plans plus target-width checked multiply, align-up, end-offset, capacity and initialization-before-commit. An arbitrary-precision exact payload is not a fit/representability certificate. Zero count bypasses storage/growth at execution. |
| §74 Reset | Successful dependency-check provenance, retained backing contract, independent state advance, MD-140 checked exhaustion or MD-153 consumed-guard proof. No rekey policy is invented. |
| §75 Release | Terminal state/domain, consuming owner, P17 destruction identity and cleanup cancellation, retained backing loan and parent dependencies; existing storage authority distinguishes borrowed/empty backing from unresolved provider reclamation. |
| §76 immutable queries | Saved successful operations only. Owner/type/Place/reference-origin/check/capacity snapshots are detached; queries allocate no identities and infer nothing. Invalid or unavailable plans remain absent/unresolved. |

Tests cover exact/dynamic/zero element counts, all analysis depths, repeated
analysis, actual armv7/amd64 layouts, branch/loop/deferred execution, Reset and
explicit Release. Thirteen malformed arithmetic plans fail readiness; a 104-bit
payload remains exact on a 32-bit target. The source fixture reaches serialized
IR and actual schema-15 Arena/context/place/reference/cleanup/destruction/ownership
verification on both widths. Existing P19 integration tests retain their coverage.
The high-level checked Arena operations retain their established text/schema;
this completes producer plans, not physical Arena execution.

P19: 63 implemented/5 remaining/4 partial -> 64/5/2. One actual P19-12 point is
closed; the other partial removed was the older duplicate combined
P19-04/05/07/08/P19-12 bookkeeping row. It is consolidated into P19-12, not
counted as a second implementation. Lowering: 713 implemented/87 remaining/7
partial. P19 stays partial for context producers and strict capacity proofs.


## Arena slice holder discard — BUG-000078 fixed, 2026-12-15

`discard` of a slice returned through Arena Result/try joins now materializes
Sema's canonical holder-read facts through the existing P15 path before ending
the borrow. No element is read, no backing is released, and ordinary Result
unwraps and reference/validity checks are unchanged. Repeated unavailable
`discard` remains a no-op. The original source fixture permanently uses direct
slice discards; source/transport/native tests on armv7 and amd64 check matching
holder-read/end metadata for empty/dynamic counts, branches, loops, bodyless try,
terminating local handlers and same-Arena recovery/reborrow.

Full Sema 66.218s, Semantic IR 21.539s and native-enabled emitter 42.811s pass;
focused IR/emitter race 1.666s/19.167s, vet and traceability pass. No dialect/C++
change or physical Arena execution is claimed. No manual /tmp files were created.

A different mixed-policy recovery case also fails for an ordinary `.Len` read:
Arena.Alloc's success is dynamic-epoch Arena storage and its recovery is a proven
local-buffer slice. The current IR holder-coverage contract cannot represent
both under one read policy. BUG-000079 and the explicit P19 remaining point
track this source/IR/dialect gap; the verifier remains strict. Fixture:
`testdata/lowering/package19_discard_mixed_origin.sec` (valid source, incomplete
IR lowering). This is not a missing language decision or a later-package
prerequisite.

No new implemented checklist slice is counted for the bug fix. P19 is now
64 implemented/6 remaining/2 partial; lowering is 713/88/7. The remaining
increase is the newly exposed mixed-policy recovery defect, explicitly recorded.


## Result recovery origin safety — BUG-000079 progress, 2026-12-15

Source-side origin propagation is corrected: the Result carrier's successful
reference origin is joined with every continuing expression or block recovery
value. Terminating handlers do not contribute a recovered origin. Handler
backing loans transfer to the receiving holder; local fallback mutation and
escape through an otherwise caller-backed Arena result are rejected using the
existing borrow/escape diagnostics. Try queries detach their new origin lists.
Reborrows preserve the Arena referent's domain/epoch storage instead of the
local holder's storage. Equal-domain/equal-epoch Arena joins retain one dynamic
policy; different domains, generations, mixed storage and unknown domains do
not acquire that certificate. The borrow-binding dispatcher was extracted
from analyzer.go into borrow_holder_bindings.go with rule references; its old
traceability exemption was removed, with no new baseline entries.

Mixed Arena/local joins are now explicitly uncheckable and stop at a located
UnsupportedFeatureError before malformed IR can reach serialization. Source
analysis still accepts safe mixed-origin source. Same-Arena recovery continues
through actual armv7/amd64 dialect verification. No generic Result unwrap,
reference guard, holder coverage rule or physical representation was weakened.

MD-167 records the representation question raised by layout.md §§21(6),22(6):
where Arena-slice epoch metadata is associated and how proven/dynamic reference
representations are selected after a join. It is distinct from Claude's MD-168
for the physical Arena owner value. Physical P24/P27 execution is not a P19
prerequisite. Selected-policy high-level IR/dialect support remains explicit
implementation work; BUG-000079 and its existing remaining point stay OPEN.
P19 counts stay 64 implemented/6 remaining/2 partial; no completed slice added.

Validation: full Sema 56.840s, Semantic IR 17.422s and native-enabled emitter
37.871s pass. Focused race: Sema 2.154s, actual Arena/holder/slice IR tests
3.248s, emitter 15.032s; vet and traceability pass. Expression and prefixed block
recoveries run at three depths, two analysis runs and both target widths;
negative mutation/escape fixtures retain source-located IDs/help. An initial
one-line block test had invalid parser layout and was corrected to a multiline
block with an explicit recovered binding before the final focused/race passes.
No C++/schema changes, new lit run, full repository/compiler CLI/LSP acceptance
or physical Arena execution is claimed. No manual /tmp files were created;
the temporary source-inspection probe was removed.

## P19-10A allocation guarantee closed — 2026-12-15

The existing large P19-10 remainder was divided once: the complete allocation
contract is P19-10A; context producers and indirect calls stay together as
P19-10B. Effective source guarantees are retained in optional `Function.NoAlloc`
and schema-15 `sec.no_alloc = true`, with canonical `MayAllocate` knowledge.
IR/transport and dialect verification require positive allocation freedom and
no hidden context, check reachable synchronous call closures (including cycles),
defer regions and custom free bodies through the existing destruction graph.
Missing/unknown effects cannot certify a guarantee. New/Alloc still allocate
with pre-acquired backing; borrowed FromBuffer, Reset/Release and empty defaults
are not classified as allocation merely because they use an Arena. Foreign and
imported declarations retain their positive-contract trust boundary.

Source positives and four diagnostic negatives run on armv7/amd64, hosted/noalloc
and all three analysis depths. Verified IR roundtrips and actual native emission
retain the guarantee; forged summaries/bodies, unknown foreign effects and custom
cleanup contracts are rejected. Unsupported callable producers retain their
existing readiness gates. No physical ABI/provider work or mixed-policy recovery
completion is claimed; BUG-000079 and MD-167 remain open.

P19: 64 implemented/6 remaining/2 partial -> **65/6/2**. Lowering: **714/88/7**.
Remaining does not decrease: one large point was divided once, and one of its two
parts was completed. P19-10B will not be divided again.

Validation: full Sema 52.829s, Semantic IR 15.567s and native-enabled emitter
34.099s pass; final focused race Sema 2.015s / IR 1.126s / emitter 1.554s,
traceability 0.386s and vet pass. Rebuilt optimizer and 333/333 lit pass.
Ledger: 0 problems/47 fragments; 214 P19 paths valid; formatting/diff clean.
Full repository/CLI/LSP suites and physical execution were not run.

## P19-40 complete verifier-negative contract — 2026-12-16

Closed the existing section159 remainder, completing P19-40 together with its
previous section158 closure. TestPackage19LexicalArenaContextContract uses
already represented target/compiler-local/explicit-Arena producers: positive
controls pass transport and native verification, while implicit lexical operands
and missing explicit proof/domain fail public Verify, Serialize and Emit.
TestPackage19LocalContextNoEscapeContract combines a compiler-local plan with a
stack-backed Arena. A real mutable reborrow first passes with an internal end
marker; returning it instead under a forged caller-origin summary is rejected.
Returning the actual caller reference remains valid. The negative reaches the
native verifier through a test-only emitter invocation, independently of the
Go admission gate. --sec-verify-borrow-semantics owns returned-origin checking;
--sec-verify-reference-guards alone is not that check.

This completes negative IR contracts, not source context selection or physical
backing execution. P19-10B/P19-36/P19-41 retain their existing source/integration
work. No new subsection, MD, runtime protocol or weakened verifier was added.
No production code changed. BUG-000079/MD-167 remain open.

P19: **65 implemented/6 remaining/2 partial -> 66/5/2**.
Lowering fragment: **714/88/7 -> 715 implemented/87 remaining/7 partial**.

Validation: full Semantic IR and native-enabled emitter suites pass (emitter
35.545s); final focused race 1.620s, traceability 0.414s and vet pass. Native
positive/negative cases run on both widths. Ledger: 0 problems/47 fragments,
216 P19 paths valid, formatting/diff clean. No full repository/CLI/LSP/Sema
suite, C++ rebuild or lit run for this test-only change; legacy-tool-specific
tests retain their skips when that tool environment is absent. No manual /tmp
files were created.

### P19-13 structured helper returns — 2026-12-16

The existing partial now keeps completed helper returns separate from continuing
paths through nested if/else. Prefix effects charge both reachable exit kinds;
later statements charge only continuing paths. Success return windows join by
lower-bound minima, bool truth remains known only when returns agree, and plain
void fallthrough joins explicit void returns. Reset barriers remain attached to
the paths that execute them. Loops with exits, handlers and unavailable effects
remain unproven. No checklist subdivision or completion is added.
