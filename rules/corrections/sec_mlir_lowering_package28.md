# P28 LLVM/Standard-MLIR Lowering Amendment — Typed Values and Failure Edges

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

## § 1 Version and installation

This is a **version-neutral proposed amendment** to current lowering v16, incorporating P27's planned handoff work where actually implemented. It does not claim lowering v24 is accepted, emitted or native-complete. A later owner may assign a new version only after a real normative change and predecessor compatibility audit.

## § 2 Existing track

Use `sec-lower-to-llvm` as registered in `mlir/lib/Conversion/SecToLLVM/SecToLLVM.cpp`; reuse `sec-check-lowering-support`, tagged-value lowering, standard dialect conversions and P27 finalizer. No second compiler or foreign runtime path.

## § 3 Tagged value representation

Only eligible values may use the current private literal LLVM struct carrier. For each eligible Result/union: materialize tag, insert only active payload positions, verify active-case test and guarded extraction, then lower to the already supported LLVM value operations. The exact carrier is not a public layout contract or FFI ABI.

## § 4 Nested aggregates

Nested eligible structs and fixed arrays use recursively verified physical leaves. Element count, source declaration order, tag identity and field actions are immutable facts. A leaf without chosen representation fails readiness; no lossy default substitution.

## § 5 Option

Map `Option` through the canonical resolved alternative/case model only when already representable; otherwise emit an explicit unsupported feature. Do not encode `None` as pointer zero for arbitrary T or synthesize missing `Option` runtime semantics.

## § 6 Typed try CFG

Preserve precise Ok/Err or Some/None control flow and Sema-resolved local handlers. A handler guard-false path proceeds to the next handler; `return try` transfers the success owner and runs cleanup on both outcomes. Do not materialize unnecessary temporary Result values where the canonical failure edge is already explicit.

## § 7 Guard and dominance

An extraction requires proof that the matching tag test dominates the use along all incoming paths; nested Result/union forms require separate inner and outer proofs. A check on another tag, another SSA value or an earlier invalidated Place is insufficient.

## § 8 Cleanup

P17 cleanup/discard/ownership ops must be executed in source-defined order. Compile-time proof may eliminate a trivial action. A nontrivial unlowered action is a hard capability failure, not a noop. Cleanup-aware panic remains profile-dependent and is outside ordinary Result flow.

## § 9 P24/P25 integration

Use P24 `ResolvedLayout` and P25 `CallABIPlan` when actually available. Until then tag the tested private carrier as provisional and restrict it to verified internal cases. Do not expose it as foreign, indirect, cross-module or stable ABI. Reevaluate existing literal layout on first P24 integration.

## § 10 LLVM obligation discharge

Before generic Sec metadata stripping, prove semantic error identity, active variant, ownership, cleanup, layout, ABI and valid access guards were discharged. If a necessary fact cannot be represented or checked, fail before emitting LLVM IR/object. The current broad `sec.*` stripping in `FinalizeForLLVMPass` is a P27-06 open dependency.

## § 11 Failure endpoints

Keep ordinary typed errors separate from `panic` and `unreachable`. Preserve exact error return and local recovery. MD-101's temporary LLVM trap choices are not a permanent source-level rule.

## § 12 Native/profile tests

Verify existing positive/negative tagged and aggregate `.mlir` fixtures; add source-to-native Result/try/aggregate matrices and ABI/profile negatives. Run independent semantic oracle and O0/O2 consistency; record exact toolchain/plan and any unsupported target. No LLVM verifier failure or stray Sec op may be published as a successful module.

## § 13 Done boundary

P28 lowering is accepted only for its explicitly verified native subset; all other cases remain named unsupported-lowering. It is not completed by converting every `sec.result` to an opaque struct or by deleting unimplemented `sec.cleanup` operations.
