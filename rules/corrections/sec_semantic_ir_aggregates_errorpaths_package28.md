# P28 Semantic IR Amendment — Verified Tagged and Aggregate Paths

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

## § 1 Ownership

`rules/compiler/semantic_ir.md` remains authoritative. This amendment specifies what P28 must **consume**, not a new Sema or variant model.

## § 2 Required read-only facts

Reuse stable IDs and plans for concrete Result/Option/error type, active variant/case, payload type and stored field order, match/handler plan, source branch origin, static guard/coverage facts, Place identity, action (`copy`, `move`, `borrow`, construct), cleanup registration/discharge, canonical layout requirement and ABI requirement. No builder re-analysis of AST tokens, strings or source names.

## § 3 Explicit control flow

A protected operation is evaluated once. Success, typed failure, guard-false continuation, handler recovery and unmatched propagation are represented as distinct edges. Carry every error identity and result type through joins. A `try` success branch is implicit, not a manually inserted `Ok` arm.

## § 4 Payload access

Only verified active payload, field and index Places are read. A payload projection must carry the correct prior variant test or reachability proof with dominance; a later backend may not reconstruct that proof from physical representation or one source identifier.

## § 5 Ownership

P17 plans own transfer, destruction, partial construction and cleanup. An error/early return must resolve cleanup before leaving. Protect returned owners from cleanup; failed constructors destroy only live subobjects; conditional destruction requires a valid profile policy or explicit unsupported boundary.

## § 6 Layout and ABI

Semantic values retain source identity and plan dependencies. Do not embed `LLVMStructType`, literal-slot layout or ad-hoc calling convention in Semantic IR. Physical classification remains P24/P25. P28 may record dependency and emission capability state but must not turn it into a new language rule.

## § 7 Supported and blocked cases

Report each `Result`, `Option`, enum/union error, struct and array case by precise stage. Ref/borrow/owning payloads require P26/P17 physical evidence; foreign or cross-module aggregates require P25 plan; absent evidence must be an explicit implementation limitation.

## § 8 Verifier obligations

Check: exact type identity, no payload overread, guard dominance, source order, success/failure SSA types, no unproved normal/err elision, no double cleanup, no finalization without discharge, no untracked ABI exposure.

## § 9 Determinism

Printers, snapshots and serialized plans preserve stable semantic IDs and source locations. No source-specific type is reconstructed by decompiling native tags or matching textual names.
