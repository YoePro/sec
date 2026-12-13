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
