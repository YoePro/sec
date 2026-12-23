# SEC-MLIR Package 28 — Implementation TODO (proposal)

- **Status:** Proposed implementation package; not an implementation report
- **Created:** 2026-12-14
- **Last updated:** 2026-12-14
- **Document revision:** 1
- **Sec language version:** 0.1 / current normative amendments
- **Package identity:** SEC-MLIR-P28
- **Repository:** https://github.com/YoePro/sec
- **Audited `main` HEAD:** `80c609d81bc9f8cba2970ad9786e0e4038dfff7b` (2026-12-13)
- **Repository status limitation:** GitHub committed `main` was inspected; an uncommitted local working tree and installed toolchain were not accessible.
- **Authority:** canonical rulebooks and applied decisions supersede retained package drafts.

This is an inventory-backed **proposal**, not a checked completion report. All task IDs are stable and start unchecked, even when existing files provide a partial foundation. On first execution, inspect the live source and mark already-complete tasks with evidence; do not assume public checklist freshness. Each task is one integration/test checkpoint.

## A. Repository inventory and proof gates

- [ ] **P28-01** — Capture exact live HEAD, dirty/untracked tree and toolchain paths/versions.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-02** — Reconcile canonical rules, recently applied corrections and local missing-decisions against P28; avoid older package overwrite.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-03** — Run existing source/IR/MLIR/native Result, union, struct, array, string and checked-error tests; store exact failures.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-04** — Publish actual per-feature/per-profile readiness matrix (Sema, Semantic IR, Sec MLIR, LLVM, object, execution).

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-05** — Audit current `TaggedValues.cpp`, `Strings.cpp`, `SecToLLVM.cpp` and `native_pipeline.go`; credit working vertical slices.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-06** — Define typed requirement/discharge ledger for tag, payload, cleanup, layout, ABI and error-path obligations (reuse existing facts).

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-07** — Prove/reject every P28 obligation before `FinalizeForLLVMPass` removes `sec.*` metadata; coordinate P27-06 ownership.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-08** — Add negative lit tests for undischarged metadata, unsupported Sec ops and incompatible physical/ABI plan.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

## B. Typed Result, Option and try

- [ ] **P28-09** — Reconcile canonical `Result`, `Option`, error root, MD-029/042/102 pattern plans with currently emitted IR.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-10** — Verify Result Ok/Err/tag/unwrap native paths for precisely eligible scalar and nested trivial payloads; avoid duplicate patterns.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-11** — Implement/verify active-tag dominance for Result unwrap and union payload/field access across CFG joins.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-12** — Add source-to-native Result[int,E] Ok/Err helper calls with exact typed error identity.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-13** — Add source-to-native expression try and bodyless try for exactly supported error channels.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-14** — Add source-to-native local handlers with source order, guard-false continuation, recovery values and unmatched propagation.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-15** — Add `return try` native case ensuring returned owner is protected from cleanup.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-16** — Classify Option Some/None native eligibility from existing resolved plans; implement supported cases or explicit negative gate.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-17** — Add tests for enum error payloads, union error identities, guard narrowing, arm reachability and no implicit error union.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

## C. Struct, array and union aggregates

- [ ] **P28-18** — Credit/extend existing native `StructConstruct/Extract/Replace/Spread` only under verified trivial layout/actions.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-19** — Credit/extend existing native `ArrayConstruct/Fill/Index/Len` and guarded runtime bounds, including exact lengths.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-20** — Test nested supported Result-of-struct, struct-of-Result, array-of-Result and multi-field tagged union.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-21** — Preserve declaration order, source evaluation once, and active-slot-only union construction.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-22** — Confirm source variant identity, field identity, tag proof and layout before each native projection.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-23** — Prove eligible 32- and 64-bit target/profile carrier behavior or keep named unsupported capability.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-24** — Test array default/incomplete layout and profile-missing string descriptor as negative cases until exact readiness.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-25** — Require P24-compatible layout before claiming physical conformance; mark interim literal-struct carrier provisional.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-26** — Require P25 `CallABIPlan` before cross-module/indirect/foreign aggregate calls and stable exported ABI.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

## D. Ownership and cleanup

- [ ] **P28-27** — Map P17 `ResolvedTransferPlan` and cleanup registrations to each proposed native construction/move/return/Err path.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-28** — Implement one positive nontrivial/partial payload case only if all native destructor actions are provably realized.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-29** — Keep unsupported nontrivial payload, conditional cleanup, partially initialized owner cases as negative tests otherwise.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-30** — Protect fallible RHS before replacement commit, preserve old owner on failure and test exact destructor order.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-31** — Handle active-case-only destruction and return-transfer cleanup cancellation; require per-path proof.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-32** — Check MD-154 conditional bookkeeping dependency without inventing target/project configuration.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

## E. LLVM validation, tests and reporting

- [ ] **P28-33** — Run positive/negative Sec MLIR lit suites and verify no unlowered Sec dialect ops enter LLVM conversion.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-34** — Run native O0/O2 source-to-binary tests for supported tagged/aggregate/try paths; verify stable results.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-35** — Run LLVM dialect and LLVM IR verification, `llc` and link-only toolchain identity, object publication failure tests.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-36** — Run full `go test ./...`, project-prescribed MLIR check/lit and target-profile matrix; record unavailable tools.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-37** — Add cross-target compatibility tests for 32-bit/64-bit internal tagged representations with explicit unsupported gating where toolchain is unavailable.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-38** — Add negative stale-layout/stale-ABI/finalizer discharge tests against incompatible CompilationPlan or metadata.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-39** — Update existing governance lowering/errors/layout ABI entries and add canonical P28 fragment only if governance structure requires.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

- [ ] **P28-40** — Publish implementation report with exact evidence, blocked dependencies, reused/modified files and P29 handoff.

  Evidence required: changed/inspected file paths, focused positive and negative test command, result, precise supported/blocked status and repository HEAD.

## Execution discipline

Tasks are sequential **where they depend on each other**; parallel work is allowed only with proven disjoint ownership and the same immutable snapshot. Do not check an item solely for landing a specification. Do not silently promote native CLI package ceiling, inspected schema or dialect acceptance. On a missing prerequisite, record `blocked` and the owning item (P17/P24/P25/P26/P27/MD-101/MD-154).

## First implementation snapshot

At authored snapshot `80c609d`: P24 11/61, P25 5/55 and P27 8/31 checkbox items complete. `TaggedValues.cpp` already lowers trivial eligible payloads; P28 must credit rather than duplicate. No P28 tests have yet run.
