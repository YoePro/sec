# SEC-MLIR Package 26 — implementation TODO

Package: `SEC-MLIR-P26` — Validated Physical Reference and Descriptor Lowering  
Primary rulebook: `rules/mlir/packages/sec-mlir-dialect_package26.md`  
Package contract: `rules/mlir/packages/sec-mlir-dialect_package26.yaml`

Normative inputs:

- `rules/mlir/normative-sync/sec_reference_physical_sync_package26.md`
- `rules/mlir/semantic-ir/sec_semantic_ir_reference_physical_package26.md`
- `rules/mlir/dialect-versions/sec_mlir_dialect_v22.md`
- `rules/mlir/lowering-versions/sec_mlir_lowering_v22.md`
- `rules/mlir/packages/sec-mlir-dialect_package26_decision-index.md`
- `rules/memory/reference_model.md` (§§ 30–39 epochs and generations, §§ 70–79
  Semantic IR, lowering, check elimination, panic, diagnostics, tooling)

This is an implementation plan, not a completion report. It was installed
2026-10-20 from `rules/package26-todo-proposal.md` and validated against the
live checkout: item IDs P26-01..P26-27 are the proposal's and stay stable;
P26-28 onward were added during validation. Execute one item at a time, run
its focused positive and negative test immediately and record commands and
output before continuing.

## Inventory snapshot — 2026-10-20

The proposal's basis (`831f6e1`, 145 dirty entries, 2026-10-18) is stale: the
working tree now also contains the P16 schema-12 work of 2026-10-19 and the
P20 float subset. Record the live HEAD and dirty state again before P26-01 is
checked.

| Area | Current implementation | P26 consequence |
|---|---|---|
| Schema | Default emission is schema 11; since 2026-10-19 `sec-mlir-opt` also accepts schema 12 (P16 slices) and the emitter can select it explicitly. Schemas 13–21 (P17–P25) are not installed. | v22 stays planned; P26 work that needs schema-level operations waits for the chain 13–21. |
| Reference semantics | P15 Sema publishes Place, direct-reference, borrow, origin and validation facts; Semantic IR has place/reference operations including `ref.is-valid` and `fail.reference-generation`. | Consume these facts; never add a second borrow checker. |
| Stale-reference failure | Sema records the `InvalidReferenceGeneration` panic effect (`recordReferenceValidationEffect`); the dialect has `sec.ref.is_valid` and `sec.fail.reference_generation`; `sec-lower-failure-endpoints` already turns failure terminators into a trap. | P26-11 reuses this path; `sec-check-lowering-support` does not yet admit `sec.ref.is_valid` / `sec.fail.reference_generation`, so the native track rejects them today. |
| Reference policy | `layout.ResolvedReferencePolicy` defaults to a 64-bit logical epoch on 32- and 64-bit targets and rejects a shorter width without a retirement proof. | Credit for P26-09's width rule; non-wrap/exhaustion lowering remains. |
| Physical layout | P24 `ResolvedLayout`, `LayoutID` and `sec.repr.*` do not exist yet. | Every item that names a LayoutID or `sec.repr.*` op is blocked on P24, not merely on schema numbers. |
| Call ABI | P25 `CallABIPlan` does not exist; extern calls are rejected by the native track. | P26-22/23 stay blocked on P25. |
| Storage transitions | P18/P19 `StorageEstablishDomain`/`AdvanceEpoch`/`EndDomain`/`Reclaim` operations are not implemented. | P26-10, P26-15 and P26-16 are blocked on P18/P19. |

Primary implementation anchors (verified to exist 2026-10-20):

```text
internal/layout/reference_policy.go
internal/layout/scalar_plan.go
internal/platform/target/target.go
internal/sema/place.go
internal/sema/reference_plans.go
internal/ir/semantic/place_reference.go
internal/ir/semantic/model.go
internal/ir/semantic/verifier.go
internal/lowering/secmlir/emitter.go
mlir/include/sec/Dialect/Sec/SecOps.td
mlir/lib/Conversion/SecToLLVM/SecToLLVM.cpp
governance/memory.yaml
```

## Authority and dependency constraints

1. **Decisions:** MD-070 (`RawPtr` ↔ safe reference spelling), MD-019
   (explicit layout spelling), MD-109 (string materialization)
   and MD-108 (borrowed interface view representation, book § 27) are open
   gates. MD-061, MD-050, MD-071, MD-072 and MD-004 are applied and not
   reopened.
2. **New decisions follow the project practice:** a simple choice is asked of
   the owner directly; a substantial fork is recorded as a new `MD-###` entry
   in `missing-decisions.yaml` (book § 4's standalone `P26-D#.md` files are
   replaced by this practice; no duplicate IDs).
3. **Panic identity:** a stale ordinary direct reference is
   `panic.invalid-reference-generation` / `InvalidReferenceGeneration`
   (`reference_model.md` § 76(2)) — never a `Result`, never caught by `try`.
4. **Epoch width:** 64-bit logical epoch on 32-bit general-purpose targets
   (`reference_model.md` § 33); no truncation, tearing or wrap.
5. **One track only:** Sema → Semantic IR → Sec dialect MLIR → standard MLIR →
   LLVM dialect → LLVM IR → `llc` object (same LLVM build) → clang link. P26
   lowers to standard MLIR; LLVM-dialect convergence is P27.
6. **Governance:** progress is recorded in the existing IDs
   `semantic-ir.reference-model`, `lowering.reference-model`,
   `platform.reference-model`, `tooling.reference-model` and
   `lowering.references` in `governance/memory.yaml`; no new parallel ID.

## Completion boundary

As defined by the package book § 58 (acceptance checklist) and § 10 of the
lowering-v22 book. P26 does not define public stable/weak handle APIs,
MD-070 syntax, a runtime borrow checker, a mandatory generation manager, GC,
a general heap allocator, final LLVM/ABI encoding or interface-view layout.

## A. Baseline and dependencies

- [x] P26-01 — Record live `git rev-parse HEAD`, `git status --short`, toolchain
  versions and current generated schema (default 11; 12 selectable).

  Done 2026-12-22: HEAD `7a6fdcff` with an uncommitted tree; every CLI route emits schema 21
  (`dialectSchemaVersion`), and the dialect accepts schemas 1–21.

- [x] P26-02 — Inventory P15–P25 implementation truth; read corrected local
  package plans and `package25-todo.md`. Note: P24 and P25 have no executable
  core yet.

  Done 2026-12-22: P16–P25 are executable. Their implementation reports in `rules/mlir/packages`
  replace the 2026-10-20 inventory table above, including its "blocked" notes.

- [x] P26-03 — Compare current `missing-decisions.yaml` and corrections; reuse
  existing governance IDs (constraint 6).

  Done 2026-12-22: MD-070, MD-084 and MD-109 are applied. MD-167 (Arena-backed slice
  descriptor) and MD-108 (interface view) are the open gates. Work is tracked
  under `lowering.reference-model` in governance/memory.yaml.

- [x] P26-04 — Run and record existing focused reference/layout/ABI and full
  Go/MLIR baseline tests.

  Done 2026-12-22: baseline and final results are in the implementation report
  under Verification.

## B. Canonical reference physical plans

- [x] P26-05 — Reuse P24 LayoutID/reference policy and define immutable
  read-only reference physical plan references (book § 8). **Blocked on P24**
  for LayoutID; the reference-policy half can start from
  `layout.ResolvedReferencePolicy`.

  Done 2026-12-22: every reference producer names the layout record its facts select, and
  `Module.ReferencePhysicalPlanOf` derives the read-only plan from it
  (reference_physical_plan.go).

- [x] P26-06 — Construct guarantee-specific proof/check/target discharge facts
  and a complete cache key (book §§ 7, 12, 37).

  Done 2026-12-22: eight guarantees each have one named static, check or target discharge, and
  `CacheKey` covers target, layout, policy, origins, domain, epoch and proof
  (reference_physical_plan_test.go).

- [x] P26-07 — Implement fully proven address-only direct-ref vertical slice
  with positive and negative tests (book § 13).

  Partial credit (owner decision 2026-12-21, taken before the rest of P24):
  whole `ref Arena`/`ref mut Arena` parameters and proven borrows of Arena
  locals lower natively as the slot address (Reset and HasResetHeadroom
  through them; memory.yaml `lowering.reference-model`). Other referents,
  projections, returned references and receivers remain.

  Done 2026-12-22: `sec-lower-references` lowers proven references of every referent it
  represents: locals, statics, fields, elements, payloads, receivers, parameters
  and results (reference_places.sec, place_assignment.sec, raw_references.sec).

- [ ] P26-08 — Implement target-selected checked-epoch direct-ref vertical
  slice with checked failure and tests (book §§ 17–18).

  Partial credit (owner decision 2026-12-21: Arena.New now, Alloc waits for
  MD-167): the `ref mut T` of a native Arena.New[T] of a scalar T on a fixed
  owned, default, received or caller-supplied Arena lowers as {address, domain, epoch:u64} (layout.md § 22(6)),
  each use validated by `sec.ref.is_valid` against the domain record
  (memory.yaml `lowering.reference-model`).

  Partial credit (2026-12-22): every referent Arena.New admits lowers, also on a
  32-bit plan (arena_new_values.sec, reference_profiles_test.go). A mutable
  local may be bound to another reference of the same Arena
  (arena_reference_rebinding.sec).

  Partial credit (owner decision 2026-12-22, reference_model.md § 45(6)): an
  Arena reference is passed as an argument or receiver. One validation at the
  call covers it (arena_reference_arguments.sec, call_references_test.go,
  invalid-reference-discharges.mlir).

  Partial credit (owner decision 2026-12-22, reference_model.md § 45(7)): a call
  that may reset the Arena of another argument is S1126; one that only allocates
  lowers (arena_preserving_calls.sec). Returned and derived references lower
  (arena_returned_references.sec, arena_returned_arguments.sec,
  arena_derived_references.sec). Open: references held in aggregates or beside
  an ordinary one (MD-167), and a received reference returned inside a Result.

## C. Validity and invalidation

- [x] P26-09 — Preserve 64-bit logical epoch on 32-bit plans; add
  non-wrap/retirement controls (book §§ 11, 19).

  Partial credit: `layout.ResolvedReferencePolicy` already defaults to 64 bits
  and requires a proof for a shorter width; non-wrap and exhaustion lowering
  remain.

  Done 2026-12-22: the epoch is 64 bits on 32-bit and 64-bit plans, and Reset at the maximum
  traps before its first write (arena_epoch_limit_native_test.go).

- [x] P26-10 — Reuse P18/P19 storage transitions to invalidate checked
  dependencies (book § 20). **Blocked on P18/P19.**

  Done 2026-12-22: Reset advances the domain record; Release and destruction end the domain. A use
  after either is refused by Sema (S1222) and by
  `--sec-verify-reference-discharges`. Array relocation ends the old domain (P18).

- [x] P26-11 — Implement stale ordinary reference panic
  `InvalidReferenceGeneration` and bounds distinction (book §§ 18, 47).

  Existing path to reuse, not to reimplement: Sema effect
  (`recordReferenceValidationEffect`), Semantic IR `ref.is-valid` /
  `fail.reference-generation`, dialect `sec.ref.is_valid` /
  `sec.fail.reference_generation`, and the trap endpoint in
  `sec-lower-failure-endpoints`. Missing: admission to
  `sec-check-lowering-support` and lowering of `sec.ref.is_valid` (P26-28).

  Partial credit (2026-12-21): both are admitted and lowered for the
  dynamic-epoch Arena.New references of the P26-08 slice (the stale edge is
  the native panic endpoint); the bounds distinction remains.

  Done 2026-12-22: the stale edge is `panic.invalid-reference-generation` and a failed bound is
  `sec.fail.bounds`; both trap natively (arena-new fixture, slice_range_trap.sec).

- [x] P26-12 — Ensure check success dominates access and invalidating
  operations prevent unsound hoisting (book §§ 32, 46).

  Done 2026-12-22: `--sec-verify-reference-discharges` follows every path and drops a test at
  Reset, Release, a storage transition or a call that receives the Arena
  (invalid-reference-discharges.mlir).

- [x] P26-13 — Validate concurrency protocol/non-tearing only when supported
  by selected plan (book § 31).

  Done 2026-12-22: no plan supports a concurrent epoch read. A task or thread stops at
  a capability boundary (TestConcurrentUseOfReferencesIsRefused). A plan that
  adds one owns its protocol (memory.yaml `platform.reference-model`).

## D. Physical views and descriptors

- [x] P26-14 — Lower selected P16 shared/mutable slice descriptor with
  owner/epoch/range facts (book § 22). Depends on P16 completion and P24.

  Done 2026-12-22: a proven slice is `{data, len}`; ranges, bounds and element Places lower
  in `sec-lower-references`. The dynamic-epoch slice is P26-16.

- [x] P26-15 — Preserve P18 owned array backing and P17 cleanup without
  descriptor ownership duplication (book §§ 23–24). **Blocked on P17/P18.**

  Moved from P24-47 (2026-12-20): Result/union/Option payloads holding an
  Owner or other owned backing lower, with P17 destruction of the active
  variant, together with that descriptor.

  Done 2026-12-22: Result, Option and union payloads that own an Arena or a
  `T[]` lower since P24-48. A value whose type has a custom `free` now lowers
  too: as a local, field, element, payload, argument and result, also generic
  and imported. Its `free` runs once, before the owned fields
  (custom_free.sec, custom_free_owners.sec, construction_failures.sec,
  TestImportedCustomFreeRuns, custom-free.mlir). `Owner[T]` has no Semantic IR
  yet; it is tracked in memory.yaml `semantic-ir.arena`.
- [ ] P26-16 — Lower P19 Arena-backed refs/slices and reset/release boundary
  only on ready substrate (book § 26). **Blocked on P19.**

  Moved from P24-25 (2026-12-20, under the owner decision of 2026-12-19 that
  Arena-backed refs/slices are P26): the dynamic-epoch Arena-backed slice
  descriptor. MD-167 (open decision) must fix where its domain and expected
  epoch live before layout.md § 21(6) {data, len} can be extended; until
  then the resolver and `--sec-verify-resolved-layouts` reject a complete
  dynamic-epoch slice.

  Partial credit (2026-12-21): Arena.New[T] of a scalar T on a fixed owned
  Arena lowers natively (bump allocation inside the backing, OutOfMemory on
  exhaustion; allocation.yaml `lowering.allocation`), also on a Growable
  Arena with fresh nonrelocating chunks reused after Reset, on the growable
  default (its first backing), on a received Arena and through `ref mut
  Arena` (the creator's growth policy, read from the chunk header at run
  time), and for integer enums, fixed arrays and structs of them with any
  canonical default (fields and bounds-checked elements projected below the
  validated referent).

  Partial credit (2026-12-22): strings, decimals, unions and generic instances
  too, so every valid Arena.New lowers. Alloc waits for MD-167.

- [x] P26-17 — Lower selected P23 string materialization/view descriptor
  without inventing materialization API (book § 25). Blocked on P23; MD-109
  stays a separate gate.

  Moved from P24-48 (owner decision 2026-12-19, originally P23-22): native
  calls of the core string members `Trim`, `TrimStart`, `TrimEnd`, `Split`,
  `SplitToArray`, `SplitOnce` and `SplitLines`. Their Semantic IR exists; they
  stop at the package-14 native ceiling ("instance method call") until
  references, slices and string views lower physically (P26-07/08/14).
  MD-109 was decided 2026-10-25 and is no longer a gate.

  Done 2026-12-22: materialization and views run natively, with `Trim*`, `Split`,
  `SplitToArray`, `SplitOnce` and `SplitLines`, also as the subject of `for`
  (string_trim.sec, string_split.sec, iterator_temporaries.sec).

- [x] P26-18 — Validate zero-sized elements, zero-length slices and wrong
  address-space rejection (book §§ 15–16, 30).

  Done 2026-12-22: zero-sized elements and empty slices run natively (slice_zero_sizes.sec); a
  reversed range panics (slice_range_trap.sec); a borrow or slice of another
  address space is refused (invalid-resolved-layouts.mlir).

## E. Schema v22 and ABI integration

- [x] P26-19 — Install typed schema-v22 plan/proof attrs/ops only after
  executable predecessor checks (schemas 13–21).

  Done 2026-12-22: no schema 22 is needed; the schema-21 operations carry the contracts (book § 40).

- [x] P26-20 — Register physical reference, descriptor and discharge verifiers
  with malformed IR tests (book §§ 42–45).

  Done 2026-12-22: the three verifiers run in `build` and `emit-sec-mlir`; malformed IR tests:
  invalid-physical-references, invalid-physical-descriptors and
  invalid-reference-discharges.mlir.

- [x] P26-21 — Register representation/validity/selected-descriptor lowering
  passes and standard-MLIR tests (book § 41).

  Done 2026-12-22: the boundaries are the passes named in book § 41, tested under
  mlir/test/Conversion/SecToLLVM.

- [x] P26-22 — Consume P25 exact CallABIPlan at native call boundaries only if
  ABI substrate is executable (book § 35). **Blocked on P25.**

  Done 2026-12-22: reference parameters and results take their transport from the P25 call
  plan (`sec.abi.call_plan`; foreign_references.sec, raw_references.sec).

- [x] P26-23 — Test verified foreign call-bounded ref adapter; reject public
  MD-070 conversions until decided (book §§ 29, 36). **Blocked on P25.**
  Note 2026-10-22: MD-070 was decided and applied on 2026-10-21. The public spellings are the unsafe compiler-known `RawPtr[T].AsRef()` / `AsRefMut()` (`raw_pointers.md` § 18A), and their Semantic IR operation is still a capability boundary. The "reject public conversions" part of this item therefore becomes: lower them only once that operation exists with its proof facts (MD-070 § 6).

  Done 2026-12-22: foreign `ref` parameters adapt call-bounded (foreign_references.sec), and
  `RawPtr[T].AsRef`/`AsRefMut` lower through `ref.from-raw` /
  `sec.ref.from_raw`, whose proof is the unsafe caller's contract
  (raw_references.sec, invalid-raw-pointer-references.mlir).


## MD-061 acceptance ownership — clarified 2026-10-30

P15 establishes and preserves high-level reference/borrow/guard facts and rejects
unsupported physical lowering. It can close its own acceptance without waiting
for this package. P26 owns proof and differential/negative-IR tests of every
physical reference transformation it introduces (book §§13,32,46,53; MD-061
§§6/7(5)): guards, invalidation/relocation, cleanup, retention and justified alias/
lifetime promises. LLVM consumers inherit the same obligations at their own
boundary; they are not prerequisites for P26's high-level-to-standard-MLIR
boundary. Unavailable operations remain rejected, not counted as tested.
The cross-stage physical matrix has one existing governance owner:
`lowering.reference-model` in governance/memory.yaml. No requirement is dropped
and no earlier package is held open solely for a later representation.

## F. Regression and handoff

- [x] P26-24 — Test 32/64-bit, hosted/hardened/bare-metal/unsupported
  profiles, and no-mandatory-runtime cases (book § 49).

  Done 2026-12-22: amd64, arm64 and armv7 plans, no runtime support for proven references, and
  refusal of a plan without object emission (reference_profiles_test.go).

- [x] P26-25 — Mutate cached layout/plan/epoch/ABI metadata and compare
  independently verified cold results (book §§ 37, 46).

  Done 2026-12-22: a changed target, domain, epoch, origin or proof changes the cache key, and a
  record of another representation is refused in the Semantic IR and in MLIR
  (reference_physical_plan_test.go, invalid-physical-references.mlir). No physical
  plan is cached between runs.

- [x] P26-26 — Run full Go/vet/CMake/sec-mlir-opt/llvm-lit checks where
  installed; record not-run honestly.

  Done 2026-12-22: results, one explained timeout and what was not run are in the
  implementation report.

- [x] P26-27 — Update existing governance fragments (constraint 6) and create
  the implementation report of book § 59 with exact evidence.

  Done 2026-12-22: rules/mlir/packages/sec-mlir-dialect_package26-implementation-report.md.
  It names P26-08 and 16 as open and does not claim acceptance.

## G. Added during validation (2026-10-20)

- [x] P26-28 — Admit `sec.ref.is_valid` and `sec.fail.reference_generation`
  to `sec-check-lowering-support` once a selected reference representation can
  lower the validity test; until then keep the explicit unsupported-lowering
  diagnostic. Test the trap endpoint for a stale Arena-backed reference.

  Done 2026-12-22: both are admitted exactly for a lowered dynamic-epoch reference, and the
  stale edge is the native panic endpoint (arena-new fixture).

- [x] P26-29 — Register the reference diagnostics of book § 48 /
  `reference_model.md` § 77 (missing guarantee, origin, invalidating event,
  selected plan) through the diagnostics registry; separate malformed source
  from unsupported target representation and imported-IR invariant failures.

  Done 2026-12-22: S1222 for source, `unsupported-lowering` for a missing
  representation, and verifier errors that name the missing test, the origin and each
  operation that may end the epoch (invalid-reference-discharges.mlir).

- [x] P26-30 — Keep LSP/`sec analyse` presentation of validation checks and
  elided checks consistent with the same facts (`reference_model.md` § 79).

  Done 2026-12-22: hover and `sec analyse` print the same guarantee and
  representation lines. The reported validity tests match the build line by line
  (TestReferenceChecksMatchAnalysis).

- [x] P26-31 — Keep MD-108 (interface view representation) as an explicit
  capability gap for interface/closure descriptors (book § 27); do not choose a
  data-plus-table layout in P26.

  Done 2026-12-22: a borrowed interface view stops at a named capability boundary
  (TestInterfaceViewKeepsItsBoundary); no layout is chosen.

## Recommended execution order

1. A: capture the live baseline and the real P15–P25 capability matrix.
2. B/C: plan records, static proof taxonomy, the 64-bit epoch rule and the
   existing stale-reference path (P26-05 policy half, P26-06, P26-09, P26-11,
   P26-28) — these do not need P24.
3. D/E: only as P16–P19, P23, P24 and P25 become executable; each blocked item
   keeps an explicit diagnostic.
4. F/G: verifier negatives, profiles, caches, diagnostics, tooling and
   governance with recorded commands.
