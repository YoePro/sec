# P28 Normative Synchronization — Typed Error Paths and Aggregates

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

## § 1 Scope

This amendment is a **compatibility/discharge specification**, not a new language rule. The owners are `rules/errors/errorhandling.md`, `rules/control-flow/flowcontrol_match.md`, `rules/memory/destruction.md`, `rules/memory/layout.md`, `rules/compiler/semantic_ir.md` and `rules/platform/abi.md`.

## § 2 Current authority

P28 consumes the corrected canonical contracts, including 2026-11 additions. Do not apply a historical package's versioned text over current numbered sections. Append crosswalks/notes only; never renumber referenced paragraphs.

## § 3 Typed failure

A Result/Option/try failure remains a typed flow; panic is a separate endpoint. Sema-resolved handler order, concrete error identity, guard-false continuation, recovery values, ownership actions and propagation must survive to runtime or be proven redundant. No anonymous inferred public error union.

## § 4 Tagged active-case proof

A backend representation of a tag and slots is legal only for a verified case and target. No inactive payload read, representation-based source typing, arbitrary tag numbering or unproved unwrap. The active case controls destruction.

## § 5 Aggregate lifetime

P17 owns copy/move/discard and cleanup; P24 owns selected layout and P25 owns calling convention. P28 does not decide any of them independently. No bitwise cloning of move-only owners, no premature destruction of fallible replacement's old value, and no lost cleanup on `return try`.

## § 6 LLVM discharge

Before `sec.*` attrs are erased or an operation is rewritten, verified proof records must discharge the semantic requirement or the compilation fails. P27's `sec-finalize-for-llvm` gate remains the canonical owner of final rejection; P28 adds aggregate/error-specific evidence, not a second finalizer.

## § 7 Partial rollout

An ordinary scalar Result may run natively while a nontrivial Result or Option does not. Mark capabilities at the exact source/type/profile/ABI boundary; negative fixtures remain mandatory. A temporary internal native struct does not create permanent Sec ABI.

## § 8 Existing decisions

Reuse applied decisions MD-019, MD-029, MD-031, MD-042, MD-070, MD-102, MD-125 and current rulebook text where relevant. MD-101 and MD-154 remain open in the 2026-12-13 public registry; P28 does not attempt to decide them.

## § 9 Sync instructions

Amend the canonical compiler/lowering crosswalk only where text is factually obsolete. Synchronize existing governance integrations after tests. Keep all existing section identifiers and correction provenance stable. This document may remain an installed amendment without automatically changing `rules/mlir/sec_mlir_dialect.md` version.
