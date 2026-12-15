# SEC-MLIR-P19 Implementation Report — Allocation Context and Arena Semantic Lowering

> Current canonical responsibilities: [semantic_ir.md §§ 50–51](../../compiler/semantic_ir.md),
> [arena.md](../../memory/arena.md), [sec_mlir_dialect_v15.md](../dialect-versions/sec_mlir_dialect_v15.md).
> Live implementation ledger: [governance/lowering.yaml](../../../governance/lowering.yaml).

- Status: report for package 19 (§ 164), written 2026-11-26 (P19-44)
- Package specification: `rules/mlir/packages/sec-mlir-dialect_package19.md`
- Work list and acceptance evidence: `package19-todo.md` (P19-42 matrix)
- Governance owner: `lowering.sec-mlir-package19` in `governance/lowering.yaml`

Package 19 is **not complete**. The acceptance matrix in `package19-todo.md`
has 46 criteria met, 6 partial, 1 open and 1 not run. Sections A, C and E–H
are closed; B and D keep plan and integration remainders whose owners are
named below.

## 1. Repository HEAD

The work is built on `1a693eec` plus the uncommitted working tree. The P19
sections A–B were started on 2026-11-16 (P19-01).

## 2. Local/merged P13–P18 status

- P13–P17 are closed.
- P18 is partial (40 met, 4 partial, 1 open); its schema 14 is admitted.
- All predecessors are local in this working tree.

## 3. Previous package status

Regressions stay green on 2026-11-26:

- **Go:** `internal/ir/semantic` and `internal/lowering/...` pass in full
  (with `SEC_MLIR_BIN`); `internal/sema` passes the Arena, allocation,
  atomic, panic and effect subsets.
- **Lit:** 269/269, covering schema 1–15 inputs.
- **Emission:** schemas 11–14 still emit; schema 15 is admitted after 14.

## 4. Arena/allocation normative synchronization

- **Sync document:** `sec_arena_allocation_sync_v1.md` was audited in P19-02.
- **Semantic IR:** `semantic_ir.md` §§ 50–51 and
  `rules/mlir/semantic-ir/sec_semantic_ir_arena_v19.md`; § 51(6)–(8) added
  for MD-140.
- **Corrections integrated during P19:** MD-136 (default construction),
  MD-140 (epoch exhaustion), MD-151 (`sec.system-heap.v1`), MD-095 (atomic
  storage layout touches the shared resolver).
- **Open decisions:** MD-152 (strict bounded-memory policy; decided 2026-12-13, integrated in arena.md § 114A and target_profiles.md § 41B, implementation open), MD-135
  (non-trivial `T[]` Append ownership), MD-053 (constraint-effect contracts),
  MD-153 (Reset headroom query).

## 5. Files added

- **C++ dialect:** `SecArenaOps.td`, `ArenaOps.cpp`.
- **C++ analysis passes:** `VerifyArenas.cpp`, `VerifyAllocationContexts.cpp`.
- **Go Semantic IR:** `allocation_context.go`, `allocation_context_lowering.go`,
  `arena_allocation.go`, `arena_demand.go`, `arena_lowering.go`,
  `arena_nested.go`, `arena_operations.go`, `arena_types.go`,
  `arena_verification.go`.
- **Go emitter:** `arena_emit.go`, `arena_demand_emit.go`.
- **Go Sema:** `allocation_context_requirements.go`, `arena_allocation_layout.go`,
  `arena_capacity_plans.go`, `arena_default.go`, `arena_default_plans.go`,
  `arena_demand.go`, `arena_effect_plans.go`, `arena_failure_plans.go`,
  `arena_operation_plans.go`, `arena_parent_plans.go`, `defer_arena_effects.go`.
- **Go tests:** the `package19_*_test.go` matrices in `internal/lowering/secmlir`
  (allocation, atomicity, context, integration, physical, release, reset,
  source), `arena_schema15_test.go`, `arena_types_test.go`, the Sema
  `arena_*_test.go` plan tests, `package19_surface_test.go`,
  `arena_epoch_exhaustion_test.go`, `loop_arena_generation_test.go`,
  `defer_arena_effects_test.go`, and the IR `arena_*_test.go` and
  `allocation_context_test.go`.
- **Lit:** `schema15-arena{,-default,-effects,-reset-epoch,-roundtrip}.mlir`,
  `invalid-schema15-arena{,-default,-verifier}.mlir`,
  `invalid-arena-{demand,publication,reset-epoch}.mlir`.
- **Rulebooks:** `sec_mlir_dialect_v15.md`, `sec_mlir_lowering_v15.md`,
  this report.

## 6. Files modified

- **Sema:** `analyzer.go`, `analyzer_arena.go`, `call_graph.go` (Arena
  effects), `semantic_facts.go`, `layout_requirements.go`.
- **Semantic IR:** `builder.go`, `verifier.go`, `model.go`, `printer.go`,
  `place_reference.go`, `ownership_ops.go`, `ownership_state.go`,
  `slice_source_try.go` and `reference_use.go` (handled-try Arena results).
- **Layout/platform:** `reference_policy.go` and `scalar_plan.go` (epoch
  policy), `target.go`.
- **Emitter:** `emitter.go`, `emitter_options.go`.
- **Rulebooks:** `arena.md`, `allocation.md`, `semantic_ir.md`,
  `reference_model.md`, `target_profiles.md`, `panic.md`.

## 7. Arena builtin normalization

`Arena` is one compiler-known builtin with canonical identity (P19-03,
TestArenaFrontendConformance).

## 8. Lowercase arena keyword status

`arena` is an ordinary identifier; no reserved keyword remains (P19-03).

## 9. MoveOnly integration

Arena is MoveOnly with a non-trivial destruction plan through P17
(TestOwningDynamicArrayAndArenaTraits, TestPackage19ReleaseMatrix).

## 10. ArenaDomain implementation

Domains are canonical identities independent of backing address and survive
owner moves (TestArenaDomainIdentitySurvivesOwnerMove,
TestArenaCreationDomainFreshness).

## 11. Arena state-version implementation

State versions are numbered by the Semantic IR builder in mutation order and
checked per block by both verifiers (v15 § 9, TestArenaEffectSiteOrdering).

## 12. Backing/growth/provider facts

Borrowed, owned and none backing with fixed and growable-nonrelocating growth
are planned and verified. **Partial:** provider-backed facts need the
`sec.system-heap.v1` implementation (MD-151; P19-04).

## 13. FromBuffer implementation

Source to schema 15 end to end (TestPackage19ArenaSourceLowering).

## 14. WithCapacity implementation

**Partial:** Sema plan, IR op and `sec.arena.create_owned_fixed` exist;
source lowering is a named boundary until `sec.system-heap.v1` (P19-20).

## 15. Growable semantic model

**Partial:** growth policy is planned and verified; growable allocation
lowering waits for the provider (P19-33 remainder).

## 16. New[T] validation/lowering

Canonical layout, default and capacity plans; lowered with
dynamic-epoch reference facts (TestPackage19ArenaAllocationLowering).

## 17. Alloc[T] validation/lowering

As § 16, with checked count and slice facts; locally handled `try` lowers
since P19-33.

New, Alloc and Reset on an Arena reached through a `ref mut Arena` parameter
lower with caller-supplied backing since P19-20 (2026-11-30;
TestPackage19ParameterArenaLowering on armv7 and amd64).

## 18. AllocationError mapping

ArenaFailurePlan maps to the core AllocationError (P19-06).

## 19. Zero-element allocation

Zero-storage capacity plan; no backing or epoch change.

## 20. Allocation atomicity

Branch on the failed flag before publication, enforced in IR and
`--sec-verify-arenas` (TestPackage19AllocationAtomicityMatrix,
invalid-arena-publication.mlir).

## 21. Reset dependency/epoch implementation

AdvanceEpoch with a state step, retained backing and cursor reset
(TestPackage19ResetMatrix). MD-140: checked epoch advance with width and
`panic.arena-epoch-exhaustion` through Sema, IR and schema 15 (stages 2–4a).
**Partial:** defer interaction (P19-21), elimination proofs and physical
exhaustion lowering (MD-140 stage 2 remainder, 4b).

## 22. Release/backing-kind implementation

Borrowed and default Release end the domain without reclamation
(TestPackage19ArenaReleaseLowering). **Partial:** owned Release needs the
provider.

## 23. Implicit destruction integration

P17 cleanup performs Release at scope exit; explicit Release cancels it
(TestPackage19ReleaseMatrix).

## 24. Nested Arena dependency

Parent dependencies through Sema, IR and verifiers (P19-09, P19-16). Since
P19-20 (2026-11-30), a nested FromBuffer over a whole reborrow of a parent
allocation lowers end to end with its transferred parent dependency.

Update 2026-12-13: the caller-supplied reference-parameter checklist point is
complete, including moved mutable holders and copied shared holders. Sema records
the backing classification from canonical parameter referent origins; headroom
lowering consumes that fact and emits the canonical bool result type, including
when returned directly. New/Alloc/Reset/HasResetHeadroom keep caller domains and
never create or destroy Arena ownership. TestArenaParameterHolderPlans covers
32/64-bit layouts, three depths, source unavailability and illegal mutable-ref
copies; TestPackage19ArenaParameterHolders verifies IR serialization and actual
schema-15 dialect checking on both targets. Broader P19-20/context/provider work
keeps its existing owners; no physical Arena execution is claimed.

## 25. Allocation-context summary

RequiresAllocationContext distinct from MayAllocate
(TestAllocationContextRequirements).

## 26. Context selection/propagation

Hidden context forwarding and target-provided roots lower
(TestPackage19AllocationContextPropagation). **Partial:** explicit selection
and compiler-local context (P19-10 remainder).

## 27. Hidden Sec MLIR context parameter

`!sec.alloc_context` with `sec.hidden_allocation_context`
(TestSchema15HiddenContextForwarding).

## 28. Foreign ABI context guard

The IR verifier rejects hidden contexts on foreign signatures; Arena never
crosses the C ABI (TestPackage19NoArenaSurface).

## 29. noalloc behavior

Missing context is a compile-time error under noalloc and freestanding
(TestPackage19AllocationContextMatrix).

## 30. Ordered Arena effect implementation

Source-ordered direct Arena effects with stable domains (P19-11).

## 31. ArenaResource interface

MemoryEffects on the Arena resource (schema15-arena-effects.mlir).

## 32. Capacity-demand summary

`sec.arena_demand_summary` with constant, unknown and unbounded demand and
the § 81 call boundary (P19-37).

Update 2026-12-13: P19-13 consumes closed non-generic direct/static helper
bodies to bound demand on Arena-reference parameters. Existing allocation plans
supply count/layout, branches take maxima and bounded loops multiply; forwarding
composes by canonical parameter domain. Callee Reset windows are charged together
as a conservative bound without caller storage-reuse assumptions. Query-local
memoization avoids repeated DAG expansion; open/generic/unavailable targets and
allocating recursion retain conservative unknown/unbounded results. Tests:
TestArenaClosedCalleeDemand (both scalar widths, all depths, reversed declaration
order, aliasing, independent domains, snapshots and Analyzer reuse) and
TestPackage19ClosedCalleeDemand (verified IR round-trip and schema-15 emission).
No physical Arena lowering, provider or strict-profile validation is claimed.
P19-13 remains partial. MD-152 policy selection is implemented in the shared project and target resolvers. The frozen policy and provenance contribute to profile and plan fingerprints and travel through Sema and Semantic IR. Sec MLIR emission now verifies the zero-demand case for closed allocation-free modules. The verifier consumes canonical callable effects and checks local call targets. Modules requiring an Arena or allocation-context proof retain the named capability boundary. Sema reports S1305 for represented strict proof failures, A2014 for permissive unknown demand at Deep depth and A2015 for permissive unbounded demand with limited backing. A reservation upper bound above that backing remains unproven fit. The full capacity verifier and proven-exceedance diagnostics remain open. For an individual operation, S1306 applies when try unwraps a provably impossible allocation. Direct Result handling remains available and retains a checked schema-15 operation; strict demand obligations remain independent.

## 33. Strict profile validation

**Partial:** MD-152 demand diagnostics cover represented proof failures. The full strict verifier still needs guaranteed backing, overhead, shared pools and all plan contexts.

## 34. Schema-v15 types/ops

`!sec.arena`, `!sec.alloc_context` and all Arena/context ops (P19-22..25).

## 35. Arena verifier

`--sec-verify-arenas`: domain freshness, state/epoch chains, owner
consumption, stale use, demand summaries and failure-atomic publication.

Since P19-40 (2026-11-30) the dialect verifiers also reject a copy of an Arena
owner and New/Alloc of an element that needs destruction
(`sec_mlir_dialect_v15.md` § 14).

2026-12-14: section 158's complete Arena-negative contract is covered. The
intrinsic Arena destruction fact now propagates through owning wrappers even
when destruction metadata is missing or says trivial. The ownership verifier
checks named/distinct types, fixed arrays (including zero-length move-only
arrays), structs, Result and unions for all three copy paths. Non-owning
references/slices do not acquire owner destruction; a zero-length Arena array
has no element destruction, despite remaining move-only. Regression evidence:
`invalid-schema15-arena-wrapped-copy.mlir` (24 independent inputs),
`invalid-schema15-arena-wrapped-element.mlir` (18 negatives: New and Alloc, eight shapes, forged trivial plans),
`schema15-arena-borrowed-elements.mlir`, and `TestArenaWrappedElements`
(32/64-bit, both operations). The previously built optimizer accepted the
24 wrapped-copy inputs; the rebuilt optimizer rejects each independently.

| Required section 158 row | Dialect regression in `mlir/test/` |
| --- | --- |
| Copy Arena | `Analysis/invalid-schema15-arena-copy.mlir`, `Analysis/invalid-schema15-arena-wrapped-copy.mlir` |
| Borrow shared slice | `Dialect/Sec/invalid-schema15-arena-verifier.mlir` |
| Borrow wrong element | `Dialect/Sec/invalid-schema15-arena-verifier.mlir` |
| New non-trivial element | `Analysis/invalid-schema15-arena-nontrivial-element.mlir`, `Analysis/invalid-schema15-arena-wrapped-element.mlir` |
| Alloc wrong count type | `Dialect/Sec/invalid-schema15-arena-verifier.mlir` |
| Alloc wrong result slice | `Dialect/Sec/invalid-schema15-arena-verifier.mlir` |
| Ordinary allocation changes epoch | `Dialect/Sec/invalid-schema15-arena-verifier.mlir` |
| Reset without epoch transition | `Dialect/Sec/invalid-schema15-arena.mlir` |
| Release without EndDomain | `Dialect/Sec/invalid-schema15-arena-verifier.mlir` |
| Use after Release | `Analysis/invalid-schema15-arena-terminal-lifecycle.mlir` |
| Double Release | `Dialect/Sec/invalid-schema15-arena.mlir` |
| Reuse terminal domain | `Analysis/invalid-schema15-arena-terminal-lifecycle.mlir` |
| Missing child dependency | `Dialect/Sec/invalid-schema15-arena-verifier.mlir` |

Semantic IR derives the same intrinsic restrictions from stored aggregate
structure, so forged copy/destruction flags cannot enable a copy or allocation.
`invalid-schema15-arena-terminal-lifecycle.mlir` independently exercises use
after terminal Release and reuse of a domain after terminal Release (the old
fixtures tested Reset and reuse of a still-live domain).

The existing section 158 partial moves to implemented. No new checklist slice
is added. P19 still has five remaining points; partial decreases from six to
five, implemented increases from 61 to 62. The section 159 context negatives
remain under their existing point, together with the P19-10 producer work;
this is not closure of the complete P19-40 or P19 package.


## 36. Allocation-context verifier

`--sec-verify-allocation-contexts`.

## 37. P15/P16 verifier extensions

Dynamic-epoch reference and slice facts of Arena results verified
(TestPackage19IntegrationMatrix).

## 38. P17 cleanup integration

See § 23.

## 39. P18 allocation-context integration

`T[]` grows through the resolved context with Arena reclamation authority
(TestPackage19IntegrationMatrix).

## 40. Wide-type Arena tests

Layouts come from the canonical resolver on 32- and 64-bit plans
(TestPackage19ArenaAllocationLowering on amd64 and armv7).

## 41. Borrowed/owned/growable tests

Borrowed and default rows run end to end; owned and growable rows are the
provider remainders.

## 42. Reset/Release tests

TestPackage19ResetMatrix, TestPackage19ReleaseMatrix,
TestArenaResetEpochAdvance*.

## 43. Demand/profile tests

TestArenaDemandSummaries, TestArenaDemandInterproceduralBoundary; strict rows
for Arena capacity still wait for the full MD-152 verifier. The zero-demand case is verified by TestStrictBoundedMemoryEmission and TestBoundedMemoryCLI.

## 44. Unsupported concurrency/FFI/uninitialized tests

TestPackage19NoArenaSurface, TestPackage19NoPhysicalLowering; spawn
boundaries in TestAllocationContextRequirements.

## 45. CMake commands

```sh
cmake -G Ninja -S mlir -B build/sec-mlir \
  -DMLIR_DIR=$LLVM_BUILD/lib/cmake/mlir -DLLVM_DIR=$LLVM_BUILD/lib/cmake/llvm
ninja -C build/sec-mlir -j 4 sec-mlir-opt
ninja -C build/sec-mlir -j 4 check-sec-mlir
```

## 46. Exact LLVM/MLIR version

LLVM/MLIR 24.0.0git, llvm-project `252f31a6893b`, assertions enabled; Go
1.26.8.

## 47. check-sec-mlir result

269/269 passed (2026-11-26).

## 48. go test ./... result

Not run: the full suite needs owner authorization. Package suites are green.

## 49. End-to-end source -> schema-v15 results

FromBuffer creation, New/Alloc (propagated and locally handled `try`),
Reset, explicit Release, implicit destruction, the MD-136 default and hidden
context forwarding emit verified schema-15 Sec MLIR on linux amd64 and armv7.

## 50. Deviations

- Owned and growable rows stop at the provider boundary instead of
  inventing a provider ABI.
- The implemented strict emission proof covers closed modules with zero allocation demand (MD-152). Finite nonzero demand and guaranteed backing remain open. Represented Sema proof failures have their own diagnostics.
- The Reset exhaustion check is represented, but its physical test and panic
  edge wait for physical Arena lowering (MD-140 stage 4b).

## 51. Recommendations for Package 20

Package 20 (floating-point semantics, § 165) is already in progress with its
own report. For Package 19, the next steps are the `sec.system-heap.v1`
provider (unblocking §§ 12, 14, 15, 22), the P19-10 context-selection
remainder, P19-21 defer interaction and the MD-152 strict verifier (decided 2026-12-13).


## P19-28 effect and call-graph acceptance (2026-11-30)

The local §§ 136–137 integration is complete. `TestArenaSummaryContract`
correlates the existing Sema operation, effect, allocation-context, demand and
canonical call-graph queries on linux armv7/amd64 at all analysis depths.
It checks synchronous and recursive propagation, selected call-site targets,
unknown open-callable allocation, spawn separation, resource identity and
ordered storage transitions. Explicit Arena New/Alloc may allocate without
requiring an ambient allocation context. Provider effects for caller-supplied
backing remain unknown and according to backing, rather than claiming none.

Demand reports include represented FromBuffer, WithCapacity and Growable
constructor domains; constructor byte requests never become verified backing
capacity. Public requirement maps, nested demand slices and arbitrary-precision
bounds are detached, and Analyzer reuse clears prior identities and reports.
BUG-000067/68/69 retain the reproduction and fix evidence. Validation results
are recorded under `lowering.sec-mlir-package19` in `governance/lowering.yaml`.

The owner's 2026-11-30 split retains § 138 separate-compilation metadata in
`compiler.incremental-compilation-v1` and per-callable provider requirements in
P27. This acceptance adds no runtime/provider implementation or physical
lowering and does not close Package 19 as a whole.

## P19-27 profile integration — 2026-12-14

The P19 profile point is closed at its semantic/schema-15 boundary. The
96-case `TestPackage19Profiles` matrix covers four allocation-mode contracts,
both pointer widths, both independent bounded-memory policies, explicit and
implicit borrowed-Arena cleanup, @noAlloc, explicit allocation, ambient growth
and the owned-provider boundary. Serialized IR retains policy provenance and
actual dialect verification checks admitted modules. The separate
`TestPackage19ProfileProviderGates` uses real hosted/RTOS/baremetal catalogs:
no family/policy manufactures a provider, and noalloc cannot select one.

The matrix exposed a compiler defect: Arena cleanup was treated as unknown
allocation despite its compiler-known terminal Release contract. Sema now
classifies this cleanup as allocation-free while retaining nontrivial
destruction. A lambda accepting an Arena has the same known cleanup effect;
user-defined resources remain unproven. Restoring the previous classifier
with a temporary Go overlay reproduces the borrowed noalloc failure.

Provider-backed execution remains with P27, as transferred on 2026-11-30;
nonzero strict capacity proofs remain P19-26. Tests exercise those boundaries;
they do not establish physical Arena support. The historical acceptance
snapshot above is retained; P19 is still partial with six remaining points.

## P19-04 canonical backing facts — 2026-12-14

Sema now publishes StorageOrigin, AddressStability and MemorySpace using the
existing storage vocabulary. These describe the allocation domain, not the
Arena owner's own stack slot. All later operations retain a borrowed Arena's
original backing Place. Its external owner's reclamation authority is distinct
from the Arena's authority over its allocations. An unresolved owned provider
has unknown reclamation authority and no represented memory space; the active
ambient context is not evidence of that provider contract. Empty defaults have
no backing reclamation authority.

Semantic IR consumes the published operation/default facts rather than
manufacturing borrowed ordinary storage. Missing origin, stability or memory
space fails existing storage-classification verification. Tests exercise that
boundary and reject an unresolved provider. Restoring the previous IR builder
through a temporary overlay reproduces four regression failures, including
three cases where missing storage facts previously verified successfully.

Changed implementation/test files:

- internal/sema/arena_backing_facts.go
- internal/sema/arena_operation_plans.go
- internal/sema/arena_default.go
- internal/sema/arena_capacity_plans_test.go
- internal/ir/semantic/arena_lowering.go
- internal/ir/semantic/arena_allocation.go
- internal/ir/semantic/arena_headroom.go
- internal/ir/semantic/arena_backing_facts_test.go

P19-04 remains open: owned/provider execution and delivered capacity still
require P27/MD-151 implementation. Explicit/compiler-local context producers
and nonzero strict capacity proofs are implementation prerequisites, not new
unanswered owner decisions. No new MD was needed for this work. P19 remains
60 implemented, 6 remaining and 6 partial; no whole-point completion is claimed.

Validation: full Sema 45.696s and Semantic IR 13.537s pass; focused race
Arena/P19 runs pass in Sema 17.855s, IR 1.918s and secmlir 12.827s with the
real optimizer enabled. Vet passes. Governance has zero problems in 47
fragments and zero missing paths among 141 P19 references. Traceability
separately reports the concurrent defaults.go helper typeContainsArenaVisiting
without rule references; this was reported to Claude in the shared handoff.
No baseline entry was added and that working set was preserved. Full compiler,
LSP and repository suites were not rerun.


## Correction: no forward package dependencies — 2026-12-14

The owner reaffirmed that a package may depend only on earlier packages.
The preceding P19-04 update incorrectly treated P27 provider execution and
delivered physical capacity as prerequisites for closing P19. Those executable
concerns were already transferred out of P19 on 2026-11-30 specifically to
avoid forward dependencies. They are outside P19 acceptance, not blockers.

P19-04 must instead be audited against its own complete logical backing/storage
contract. An actually required prerequisite belongs in P19 or an earlier
package. This correction does not itself establish that the logical audit is
complete, so no checklist point is marked implemented and counts are unchanged.
The prior implementation and test results remain valid; the blocker attribution
is withdrawn. No new owner decision or MD is required to correct that mistake.

## P19-04 logical backing acceptance completed — 2026-12-14

The complete P19-04 point is now implemented at its logical boundary. The audit
identified a real verifier gap: nonempty strings could assert a non-Arena
origin, Movable/Unknown backing, unknown/invented reclamation authority or an
invented memory space. Both Go and the schema-15 operation verifier now require
the canonical, nonrelocating Arena storage contract. Fixed addresses remain a
valid stronger stability class; memory space and reclamation stay independent.
Empty defaults grant no backing reclamation. Go headroom observations use the
same checks. Existing owned/growable MLIR fixtures incorrectly said Allocator
origin; they now use the Arena origin required by §10.

| P19-04 obligation | Implementation and evidence |
| --- | --- |
| §9 independent backing and growth kinds | Existing FromBuffer/WithCapacity/Growable Sema plans and schema-15 owned/growable round trips; TestArenaCapacityPlans |
| §10 canonical storage, authority, memory space and domain/epoch facts | arena_backing_facts.go, ArenaOperationPlan snapshots, Arena parent plans, both storage classifiers and TestArenaCanonicalBackingClassification |
| §§11–13 borrowed source and complete retained lifetime | TestArenaFromBufferBorrowsBackingForArenaLifetime, TestArenaBackingBorrowEndsOnEveryPathAndCannotEscape, TestArenaParentOperationPlans, retained backing Place snapshots |
| §14 empty borrowed Arena | TestPackage19LogicalBacking: zero-element allocation, Reset/Release and explicitly handled positive-allocation failure stay ordinary Result operations |
| §§15–17 owned fixed and growable logical plans | Constructor requests are detached exact/runtime bytes, never fabricated provider extent; missing provider authority/memory space is explicitly unresolved; owned/growable schema operations round-trip with represented plans |
| §18 stable live allocations | All eight Go operations reject Movable and Unknown backing; MLIR template applies the same contract; allocations retain their epoch; Fixed remains permitted |
| §19 byte capacities versus element counts | Exact/large/runtime capacity snapshots, source counts and checked canonical borrowed allocation plans |
| §20 canonical layout source | Existing element-layout resolver, TestArenaTypeRestrictionMatrix and 32/64-bit TestPackage19LogicalBacking |

New files: internal/ir/semantic/arena_storage_classification.go and its test;
internal/lowering/secmlir/package19_backing_test.go;
testdata/lowering/package19_backing/logical.sec;
mlir/test/Dialect/Sec/invalid-schema15-arena-storage.mlir.
Updated production files: arena_operations.go and ArenaOps.cpp. Updated existing
tests: arena_reset_headroom_test.go and the three schema15-arena fixture files
(schema15-arena.mlir, schema15-arena-roundtrip.mlir,
invalid-schema15-arena-verifier.mlir).

An overlay restoring the old Arena Go verifier reproduces all 64 negative
classification failures. P19-04 is moved from remaining to implemented as one
whole existing point, with no new checklist subdivision. P19 remaining 6→5,
implemented 60→61, partial stays 6; lowering remaining 88→87. Provider-backed
execution is outside this package's acceptance, not a forward dependency.

Validation for this closure: rebuilt Sec MLIR and full lit 317/317 pass. Focused
race suites pass: Sema 20.129s, IR 2.234s and final secmlir 14.946s. The final
32/64-bit backing source test separately passes race (1.972s). Full Sema passes
69.510s. Vet passes IR/secmlir. Governance: zero problems/47 fragments,
146 P19 paths valid, canonical formatting and git diff --check pass.

Broader acceptance is not claimed: full IR fails the shared-tree
TestRoundedConversionLowering decimal-boundary expectation, reproduced with
the old Arena verifier overlay as well; full secmlir fails
TestRoundedDecimalConversionNative with a call argument type mismatch.
Traceability reports the concurrent defaults helper typeContainsArenaVisiting
without references and one stale baseline entry. Those working files were
preserved and both issues are reported in the shared handoff. An intermediate
P19 run overlapped optimizer linking and could not execute the temporary
non-executable binary; the final focused race rerun above was after the build
finished and passes. No compiler/LSP/full-repository acceptance run is claimed.

## P19-13 sequential capacity-exceedance diagnostic — 2026-12-14

MD-152's proven-exceedance diagnostic step is implemented for known sequential
success continuations over fixed borrowed backing. A new small Sema proof
module consumes recorded operation plans, exact counts and canonical element
layouts. It sums payload bytes within a Reset window, retaining source
witnesses. Padding or metadata can increase demand, never reduce the proven
payload floor. Unknown control flow/calls, local handlers, runtime counts and
unresolved providers do not become proof. A single individually impossible
allocation retains §89's existing direct-Result/try distinction.

S1307/arena.capacity-exceeded is mandatory Error under strict policy;
A2016/arena.capacity-exceeded-advisory is a configurable permissive Warning.
Both carry Invalid proof state. S1305 remains Unproven when a reservation upper
bound only leaves fit unproven. For example, two int32[3] allocations need at
least 24 payload bytes in a 16-byte backing, even though the conservative
reservation upper bound is 30. Two int64 allocations in a 16-byte backing have
only a pessimistic padding excess and do not receive the new diagnostic.

Reports detach payload integers and contributing allocation tokens. CLI text
and JSON distinguish proven_payload_bytes from the reservation bound; LSP
preserves error/warning severity, proof state, related allocation locations and
help. Registered diagnostic documentation and the rulebook identity catalog
are synchronized. The matrix checks both target widths, three analysis depths,
both policies and advisory disabling/mandatory-error preservation, plus Reset,
branches, handlers, directly handled exhaustion, runtime counts, callee Reset,
known prefixes and unknown owned backing.

Changed implementation and tests:

- internal/sema/arena_capacity_exceedance.go and its test
- internal/sema/arena_demand.go, arena_demand_report.go, arena_demand_policy.go
- internal/sema/arena_demand_policy_test.go
- internal/diagnostics/diagnostics.go
- internal/diagnostics/explanationdata/arena_capacity.json
- testdata/sema/arena_capacity_exceedance.sec
- cmd/compiler/analyse_arena_demand.go and its test
- cmd/lsp/target_plan_test.go
- rules/tooling/diagnostics.md (§31C)

P19-13 remains partial: broader control-flow/callee proofs, guaranteed capacity,
overhead/shared pools, ambient backing and successful strict verification are
still open. No new checklist point was added and no full P19-13 completion is
claimed. P19 stays 61 implemented/5 remaining/6 partial; lowering remaining 87.
No new owner decision or forward package dependency was introduced.


Validation: full Sema 50.491s and diagnostics 0.023s pass. Focused race passes
Sema 4.973s, diagnostics 1.067s, compiler 36.504s and LSP 18.389s. The expanded
LSP strict/permissive span test also passes separately (3.697s). Final IR
Arena/allocation-context tests pass (0.176s), secmlir demand subset passes
(0.479s), and vet passes Sema/diagnostics/compiler/LSP. An earlier IR invocation
overlapped a concurrent rounded-conversion signature change and failed; the
final subset pass is after that update settled. Traceability separately still
reports typeContainsArenaVisiting without rule references and one stale baseline
entry in the concurrent working set; no baseline or defaults edits were made.
No full compiler/LSP/repository suite success is claimed. Governance checks
report zero problems/47 fragments and 151 P19 paths valid; formatting and
git diff --check pass. No manually created /tmp files were needed.


## P19-13 exact bounded-loop payload witnesses (2026-12-14)

Exact default-step literal-range loops now contribute independently proven
payload requirements, including nested loops, without enumerating iterations.
The immutable epoch summary retains the first window, final window and peak.
Reset-free repetition multiplies payload with arbitrary precision. Repetition
with Reset joins only adjacent suffix/prefix windows; no bytes cross a Reset.
An empty loop contributes no executed allocation. Source witnesses are unique
locations, so a billion-by-billion nested loop retains one allocation site.
This remains a lower-bound violation proof, not successful strict acceptance.

Early exits (break, continue, return), conditionals, local handlers, unknown
calls/counts and runtime loop bounds remain conservative proof boundaries.
Individual impossible allocations retain their independent S1306 contract.
CLI JSON retains exact proven_payload_bytes; LSP retains policy severity,
Invalid proof state and nonduplicated related spans for repeated sites.

Changed files for this step:

- internal/sema/arena_capacity_exceedance.go
- internal/sema/arena_capacity_epochs.go (new immutable epoch composition)
- internal/sema/arena_capacity_epochs_test.go (new exhaustive execution oracle)
- internal/sema/arena_capacity_loops_test.go (new source/policy matrix)
- internal/sema/arena_demand_policy.go (message wording covers loops)
- internal/diagnostics/explanationdata/arena_capacity.json
- testdata/sema/arena_capacity_loops.sec (new 16-domain fixture)
- cmd/compiler/analyse_arena_demand_test.go
- cmd/lsp/target_plan_test.go
- governance/lowering.yaml, package19-todo.md and this report
- mlir/compiler-packages-handoff.md

P19-13 remains partial for the previously recorded broader proofs, guaranteed
capacity/overhead/shared pools, ambient contexts and strict executable gate.
No extra implemented checklist slice, new MD or forward dependency. Counts
remain 61 implemented, 5 remaining, 6 partial; lowering has 87 remaining.

Validation: focused race tests pass (Sema 7.938s, diagnostics 1.080s,
compiler 50.572s, LSP 38.306s); full Sema passes 62.156s and diagnostics
0.022s. Vet and traceability pass. Ledger has zero problems/47 fragments,
155 P19 path references are valid; canonical formatting and diff checks pass.
No native or repository-wide acceptance run is claimed. No manual /tmp
scratch was created; temporary project tests clean their TempDir files.


## P19-13 exact closed-helper payload witnesses (2026-12-14)

Exact capacity-exceedance witnesses now follow closed non-generic direct/static
helpers over one Arena-reference parameter. Canonical selected declarations,
parameter bindings and domain identities supply the mapping; no argument
substitution, new inference or source-name matching reconstructs semantics.
Forwarding, helper loops and Reset windows compose with the existing immutable
epoch algebra. A callee Reset separates caller allocations; suffix/prefix
windows across two calls may still share an epoch. Repeated helper allocation
sites remain unique source witnesses. Result helpers require bodyless try and
a final empty Ok(); void helpers may complete normally or return void.

Open/foreign/generic/specialized/unavailable/recursive targets, multiple
parameters, effectful argument/receiver expressions, local handlers, early
exits and unknown control flow stay proof boundaries. Query-local caching
never survives body removal or changed dispatch facts. This is a payload-floor
violation proof, not successful strict admission or a guarantee of available
provider capacity. The existing upper-bound summaries remain separate.

New files: internal/sema/arena_capacity_callees.go and its test;
testdata/sema/arena_capacity_callees.sec (13 domains). Updated
internal/sema/arena_capacity_exceedance.go,
internal/diagnostics/explanationdata/arena_capacity.json,
cmd/compiler/analyse_arena_demand_test.go, cmd/lsp/target_plan_test.go,
governance/lowering.yaml, package19-todo.md and the shared handoff.

No new MD, source semantics or forward dependency. P19-13 stays partial and
no additional implemented checklist slice is claimed. P19 has 61 implemented,
5 remaining, 6 partial; lowering has 87 remaining.

Validation: focused race PASS (Sema 11.128s, diagnostics 1.090s, compiler
62.924s, LSP 54.808s); full Sema PASS 60.042s and diagnostics PASS 0.025s.
Vet and traceability pass. Both scalar widths, all depths/policies, reversed
source order, explicit borrowing, static calls, helper loops and Reset windows
are covered. Counterexamples include recursion, handled Results, conditional
work and multiple Arena parameters. Removing source bodies or changing dispatch
to open/foreign/generic revokes the proof; re-querying restores detached facts
without allocating identities. Governance has zero problems/47 fragments and
158 valid P19 paths; formatting and diff checks pass. No native/repository-wide
suite is claimed. No manual /tmp files were created.


## P19 capacity-witness transport and verification (2026-12-14)

Independent Sema payload floors and distinct allocation locations now survive
Semantic IR serialization and schema-15 `sec.arena_demand_summary` metadata.
The optional `proven_payload_bytes` and `allocation_sites` carry negative
capacity evidence separately from reservation upper-bound `bytes`. Unknown or
unbounded total demand may retain a proven overflowing prefix. The IR and
dialect verify known nonnegative capacity, strict exceedance, consistency with
any finite upper bound, nonempty distinct positive source positions, and
well-formed arbitrary-precision byte counts. The dialect also rejects malformed
bytes on unknown/unbounded summaries rather than treating them as absent.

Checks validate carried evidence; they do not reconstruct source reachability
or turn a payload floor into sufficient capacity. No strict emission boundary
is widened, and no provider implementation or forward dependency is introduced.
The v15 section 10 representation contract and rulebook status are synchronized.

Changed files:

- internal/ir/semantic/arena_demand.go
- internal/ir/semantic/arena_demand_witness_test.go (new)
- internal/lowering/secmlir/arena_demand_emit.go
- internal/lowering/secmlir/package19_capacity_witness_test.go (new)
- mlir/lib/Analysis/ArenaDemandWitness.h (new focused verifier helper)
- mlir/lib/Analysis/VerifyArenas.cpp
- mlir/test/Analysis/invalid-arena-capacity-witness.mlir (new)
- rules/mlir/dialect-versions/sec_mlir_dialect_v15.md
- language-rulebook-status.md
- governance/lowering.yaml, package19-todo.md, this report and shared handoff

The existing P19-13 partial is advanced without adding an implemented slice.
P19 remains 61 implemented/5 remaining/6 partial; lowering remains 87 remaining.
No new MD was required. Successful strict nonzero-capacity proofs remain open.

Validation: rebuilt optimizer and 322/322 lit tests pass. Focused race IR
2.127s/emitter 15.051s pass; final expanded transport rerun 1.697s passes.
Full Semantic IR 13.356s/emitter 4.135s pass, as do vet and traceability.
The real optimizer verifies two text roundtrips for both widths; eight split
native negatives and Go mutation cases cover malformed/contradictory evidence.
The initial direct lit invocation lacked generated site configuration and the
new fixture initially lacked module schema metadata; both test harness issues
were corrected before the complete native suite passed. Ledger has zero
problems/47 fragments, 165 P19 paths valid; formatting/diff checks pass.
No physical allocator/capacity acceptance or repository-wide run is claimed.
No manual /tmp files were created; test TempDir projects are cleaned.

## MD-136 compact aggregate-default closure — 2026-12-15

Closed the existing MD-136 remainder at P19's logical boundary. The source
fixture `testdata/lowering/package19_defaults/large.sec` covers Arena[5000],
nested Arena[65][65], named arrays, structs with an Arena, range-derived integer
default and empty owning-array field, and omitted struct/union fields. Source
construction, verified Semantic IR serialization and schema-15 emission agree
on the canonical defaults, creation-site domains and ownership/destruction.

The finite Sema recipe contains one constructor site per structural position,
not per repeated runtime index. A private internal element function executes
that canonical constructor anew for each element of `array.default-each` /
`sec.array.default_each` (v15 §20A). Its static Arena IDs identify creation
sites; execution establishes fresh runtime domains as for a loop. The verifier
requires a closed acyclic graph of infallible allocation-free default operations,
no parameters/context, no callbacks and no foreign/unsafe execution. No physical
Arena representation or ABI is selected. P17 destruction remains per element.

The frontend counts products of nested extents symbolically and removes bounded
syntax-preview Elements copies from compact facts before detaching them, so
nested defaults do not expand quadratically. Reanalysis of a synthesized AST
rebuilds the plans. NamedBase is detached and preserved in semantic snapshots;
nominal fixed-array destruction follows the array carrier without erasing the
owner's declared type. Default plans use the existing complete detached snapshot
helper; builder queries allocate no frontend identities.

The former large-array rejection is replaced by acceptance, transport, actual
optimizer and cleanup/destruction/ownership checks on both target widths. CSE
and canonicalization preserve repeated constructors; symbol DCE retains their
private callees. Mutation tests reject forged markers, recursion, callbacks,
allocating effects, foreign/unsafe execution, context, parameters, export names,
template operands and wrong ownership. The native dialect matrix independently
checks ten invalid factory forms plus successful roundtrip/ownership/effects.

P19 moves 62 implemented/5 remaining/5 partial to 63/5/4. The lowering fragment's
remaining stays 87; partial decreases 10 to 9. This closes the original MD-136
partial; no implemented slice is added. Remaining context producers, strict
nonzero-capacity proofs and mutation-plan work retain their existing owners.
No new decision, source API or forward package dependency is introduced.

Final acceptance for this closure: 331/331 lit; full Sema 53.904s, Semantic IR
19.167s and native-enabled emitter 36.946s; focused race 1.664s/2.313s/16.494s;
vet and traceability pass. The expanded source fixture retains 12 constructor
functions and 15 independent creation sites, including direct defaults and
small/large repetitions of single-payload and named-field default union
variants. Earlier test harness errors were corrected before the final passes.
All final module/ownership/cleanup/destruction/optimization checks pass. Shared
P24/MD-019 changes were preserved; no full repository/compiler/LSP or physical
Arena execution acceptance is claimed. No manual temporary files were created.


## P19-12 logical plan/query completion — 2026-12-15

The complete existing P19-12 item (§§70–76) is closed at the Sema/Semantic IR
planning boundary. The clause-by-clause matrix is in package19-todo.md.
`arena_allocation_checks.go` records establish/advance-on-success/end-domain
state semantics and checked allocation arithmetic/publication order. Numeric
state IDs belong to emitted control flow, never `1 + epoch`: allocations alter
state without advancing an epoch, and branches, loops, failures and cleanup
execution cannot be numbered as source visits. The builder now consumes the
saved transition and dependency proof, and validates arithmetic completeness
and agreement with the emitted target width before New/Alloc.

Canonical owner type, copy class and P17 destruction identity are recorded with
every plan. Existing layout/default, failure, growth/provider, storage authority,
retained loans, dependency, cleanup and MD-140/153 contracts are reused. Unknown
provider qualification/reclamation stays explicit and blocks its affected
lowering; no guessed provider, ABI, runtime representation or strict fit proof
is introduced. Default capacity inheritance and the universal Reset backing
retention contract are corrected. Deep snapshots include reference-origin
Places and exact payload/check facts. Read-only queries infer nothing and
allocate no frontend identities.

The new source matrix covers all depths, two analysis runs, exact/dynamic/zero
counts, branch/loop bodies, deferred Reset and explicit Release, with real
armv7/amd64 layouts. Thirteen malformed check plans are rejected; arbitrary-
precision products are retained beyond machine widths without eliminating
runtime checks. Source-built IR roundtrips through transport and the actual
schema-15 Arena/context/place/reference/cleanup/destruction/ownership verifiers.
No dialect spelling, serialized IR schema or rulebook semantics changed.

One implementation is counted: P19 63/5/4 -> 64/5/2; the second partial reduction
consolidates the old duplicate P19-04/05/07/08/P19-12 row instead of reporting
another implementation. Lowering becomes 713 implemented/87 remaining/7 partial.
Context producers and complete strict successful-capacity proofs remain open.


Final verification for P19-12: full Sema 65.507s, Semantic IR 19.695s,
native-enabled emitter 42.474s; focused P19/plan race tests 3.926s/2.442s/17.334s;
vet and traceability pass. The ledger has zero problems across 47 fragments and
193 P19 path references are valid; canonical formatting and diff checks pass.
No C++ dialect changes required an optimizer rebuild or a new lit run. No full
repository/compiler CLI/LSP or physical Arena execution acceptance is claimed.
No manual temporary files were created.

A separate source-use defect is recorded as BUG-000078: replacing the fixture's
four `discard slice.Len` uses with direct slice-holder discards makes IR
construction fail with `discarded slice holder has no reference facts` on both
target widths. The temporary source transformation was restored; this is not
claimed fixed and is not hidden in the P19-12 completion.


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

## P19-10A complete allocation guarantee — 2026-12-15

One division of P19-10 closes effective `@noAlloc` transport/enforcement while
retaining context producers/profile selection/indirect calls together as
P19-10B. Function.NoAlloc is an optional transported boolean; schema 15 records
sec.no_alloc=true with the saved allocation-free effect. Verification checks
reachable synchronous bodies, recursive call graphs, deferred regions and the
canonical field/element/variant destruction-plan closure. Missing/unknown
contracts and represented allocation effects fail, independently of whether
backing already exists or an ambient context is required. Foreign/imported
positive contracts remain their existing trust boundary. No new runtime or ABI
is introduced. Source diagnostics retain their existing IDs/help on both widths,
both hosted/noalloc profiles and all analysis depths; the IR transport and native
verifier reject independently forged contracts. See dialect v15 §36A and
allocation_effects.go / VerifyAllocationContexts.cpp.

Counts: P19 64/6/2 -> 65 implemented/6 remaining/2 partial; lowering 714/88/7.
There is no net Remaining decrease from this one division. P19-10B remains one
point; no further subdivision is planned. BUG-000079/MD-167 remain open.

Validation: full Sema 52.829s, Semantic IR 15.567s and native-enabled emitter
34.099s pass; final focused race Sema 2.015s / IR 1.126s / emitter 1.554s,
traceability 0.386s and vet pass. Rebuilt optimizer and 333/333 lit pass.
Ledger: 0 problems/47 fragments; 214 P19 paths valid; formatting/diff clean.
Full repository/CLI/LSP suites and physical execution were not run.
