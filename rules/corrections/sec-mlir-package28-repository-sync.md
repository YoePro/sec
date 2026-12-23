# P28 Repository Sync Inventory — 2026-12-14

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

## § 1 Verified public repository snapshot

GitHub default branch `main` was read through the GitHub connector, pinned to `80c609d81bc9f8cba2970ad9786e0e4038dfff7b`. The latest commit is dated 2026-12-13, with message `feat: expand string lowering, decimal statics, and bounded-memory analysis`. No local checkout, staged changes or toolchain execution were available; this is a repository content audit, not a successful build claim.

## § 2 Current version and route facts

| Dimension | Evidence at HEAD | P28 implication |
|---|---|---|
| Consolidated normative Sec dialect | `rules/mlir/sec_mlir_dialect.md`: specification version 16 | Do not assume next numeric package increments schema |
| Consolidated normative lowering | `rules/mlir/sec_mlir_lowering.md`: specification version 16 | Treat v17+ versioned docs as planned until implementation verified |
| Native route | `cmd/compiler/native_pipeline.go`: `nativeTrackMaxPackage = 14` | Native support gates remain intentionally narrower |
| Inspection route | `inspectionMaxPackage = 18`; `inspectionSchemaVersion = 14` | High-level emission does not imply native execution |
| Native Result/union values | `mlir/lib/Conversion/SecToLLVM/TaggedValues.cpp` | Reuse existing patterns; do not create an alternate tagged representation |
| Native structs/fixed arrays | same file; `aggregates.mlir` | Credit existing trivial/nested eligible coverage |
| String-in-aggregate | 2026-12-13 commit + `Strings.cpp` | Preserve profile-dependent layout/capability boundaries |
| Generic finalizer | `FinalizeForLLVMPass` removes `sec.*` attrs | P27-06 proof/discharge gate is still open |
| P24 layout TODO | 11 of 61 checked | Full canonical aggregate layout not implemented just because some native types work |
| P25 ABI TODO | 5 of 55 checked | Do not claim stable aggregate/cross-module/foreign ABI |
| P27 TODO | 8 of 31 checked | P27 remains an integration dependency |

## § 3 Readiness caveat

Counts come from **checked task markers**, which are not a verified execution audit; recent native improvements may be ahead of the TODO text. The implementer must run tests, check dirty state, inspect changed files and update actual evidence before deciding task status.

## § 4 Specific inspected implementation anchors

- `mlir/lib/Conversion/SecToLLVM/TaggedValues.cpp` — `ResultOk`, `ResultErr`, `ResultIsErr`, result unwrap, union variants, struct and array conversions.
- `mlir/lib/Conversion/SecToLLVM/SecToLLVM.cpp` — `isScalarTaggedPayload`, `sec-check-lowering-support`, `FinalizeForLLVMPass`, registered pass order.
- `mlir/test/Conversion/SecToLLVM/tagged-values.mlir` — existing Result/union native path and tagged-storage fixtures.
- `mlir/test/Conversion/SecToLLVM/tagged-values-unsupported.mlir` — unsupported unqualified string payload profile.
- `mlir/test/Conversion/SecToLLVM/aggregates.mlir` — native structs, fixed arrays and hosted string storage.
- `mlir/test/Conversion/SecToLLVM/aggregates-unsupported.mlir` — unlowered array.default and missing string descriptor profile.
- `mlir/test/Conversion/SecToLLVM/finalize-rejects-unlowered.mlir` — final gate negatives.
- `rules/compiler/semantic_ir.md` §§ 71–73 — `try`, error propagation, return/cleanup.
- `rules/memory/layout.md` §§ 13–16 — structs, tagged values and result/option representations.
- `rules/memory/destruction.md` § 16 — owned Result/Option/union payload lifecycle.

## § 5 Decisions registry

At HEAD, `missing-decisions.yaml` states `updated: 2026-12-13`, `last_id: MD-164`. MD-101 and MD-154 remain open. No P28-D# introduced. The user may hold uncommitted newer decisions, so re-check local before writing new decision IDs.

## § 6 Diff context

The 2026-12-13 commit explicitly reports native string comparison and materialization, source-to-native nested string aggregates, exact decimal static initializers and bounded-memory planning. This invalidates an October plan treating those as absent; P28's purpose is verified error/aggregate control flow and obligation discharge, not rewriting already completed primitive construction.

## § 7 Links

- [package24-todo.md](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/package24-todo.md)
- [package25-todo.md](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/package25-todo.md)
- [package27-todo.md](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/package27-todo.md)
- [cmd/compiler/native_pipeline.go](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/cmd/compiler/native_pipeline.go)
- [mlir/lib/Conversion/SecToLLVM/SecToLLVM.cpp](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/mlir/lib/Conversion/SecToLLVM/SecToLLVM.cpp)
- [mlir/lib/Conversion/SecToLLVM/TaggedValues.cpp](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/mlir/lib/Conversion/SecToLLVM/TaggedValues.cpp)
- [mlir/test/Conversion/SecToLLVM/tagged-values.mlir](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/mlir/test/Conversion/SecToLLVM/tagged-values.mlir)
- [mlir/test/Conversion/SecToLLVM/aggregates.mlir](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/mlir/test/Conversion/SecToLLVM/aggregates.mlir)
- [missing-decisions.yaml](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/missing-decisions.yaml)
