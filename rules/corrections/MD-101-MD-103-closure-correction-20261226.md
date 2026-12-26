# MD-101 and MD-103 — Closure correction

- Date: 2026-12-26
- Revision: 1.0
- Status: Owner-approved decisions; repository synchronization required
- Repository baseline: `YoePro/sec` `main` at `d97ea8fb67f9d09ef7c29f1af589be365b96ca11`
- Scope: Sec 0.1.x; no new source syntax or backend compatibility path

## § 1. MD-101 — Approved decisions

### § 1.1 D01 — Minimal panic endpoint

The existing hosted `llvm.intr.trap` followed by `llvm.unreachable` is approved as a minimal realization of a selected hard-termination panic policy. It is not the universal or permanent Sec panic implementation. It must not be used as a fallback where the resolved policy requires reporting, containment, or cleanup that the trap cannot provide.

Preserve the canonical failure reason and available source-location provenance through Semantic IR and lowering until the selected panic policy is materialized. A proven unreachable path remains distinct from a reachable checked failure. No failure may silently become LLVM poison or undefined behavior. No general mandatory runtime is introduced.

**Owning anchors:** `rules/errors/panic.md` §§ 2, 8, 12–13; `rules/compiler/compiler_pipeline.md` § 45(6); `rules/mlir/packages/sec-mlir-dialect_package27.md` (failure endpoints); `rules/mlir/sec_mlir_lowering.md`.

### § 1.2 D02 — Internal failure encoding

The existing `i8` arithmetic reason encoding (`0` none, `1` overflow, `2` division by zero, `3` invalid shift) is an internal implementation choice, not a normative public ABI. Internal representations and numeric codes may change provided their canonical semantic reason is preserved. When panic information is exposed, map it to the existing registered, target-independent `PanicID` (`uint32`); never expose an internal code as a public ID. No new public reason identifiers or changes to existing registered IDs are authorized.

**Owning anchors:** `rules/errors/panic.md` § 13; relevant Semantic IR and MLIR failure-reason definitions.

## § 2. MD-101 — Reconciliation with existing rules

The following are not new design decisions. Integrate the existing rules, correcting implementation discrepancies where necessary.

1. **Entry and exit status:** `rules/compiler/initialization.md` §§ 21–23, 28–29 and 31 already define the source entry, logical status, platform adapter and shutdown. Physical mapping belongs to the resolved execution environment; zero must remain success and nonzero must not become success through narrowing or OS encoding. Preserve directly representable statuses and use the platform-defined failure mapping otherwise. Do not prescribe a C startup adapter where another valid platform adapter is selected. If required platform mapping is absent, do not invent it silently. Regress the zero/nonzero case, including a nonzero value that would narrow to zero.
2. **Entry identity:** the designated entry module and non-generic `main` are governed by initialization § 22 and the existing module/project model. Internal symbol spelling is not a new source-language rule.
3. **Calls and symbols:** `rules/platform/abi.md`, `rules/compiler/linking.md`, P25 and P27 govern physical classification and symbol identity. Keep temporary scalar calling conventions strictly within their already permitted scope; do not extend them to unclassified ABI calls. Do not freeze `sec_fn_N` as a language contract.
4. **Single track:** `compiler_pipeline.md` § 45(6) and P27 already govern Semantic IR → Sec/standard MLIR → LLVM dialect → LLVM IR → matching-build `llc` → object → system C driver for linking only. Do not restore legacy backend paths. The old Semantic IR package-level-14 limit is historical; admission follows verified feature/representation capability, not a permanent package-number ceiling.
5. **Gates and tools:** P27 already governs `sec-check-lowering-support`, `sec-finalize-for-llvm`, verified `emit-mlir`, `emit-llvm`, and compatible toolchain resolution (`--mlir-bin`, `SEC_MLIR_BIN`, known build directory, PATH). Preserve the single-track fail-closed checks and existing tool selection policy. Do not publish partial artifacts as successful output.

## § 3. MD-103 — No outstanding normative decision

Reconcile the historical implementation notes against the existing rules:

| Item | Canonical authority / required behavior |
|---|---|
| `for` loop kinds and CFG | `rules/compiler/semantic_ir.md` § 65; preserve resolved iteration kinds and binding/ownership facts. |
| Range progression, termination and overflow | `rules/control-flow/flowcontrol_for.md` §§ 23–29; evaluate start, end and explicit step once in source order; never require an overflowing increment after the final yielded value. |
| `continue` | `flowcontrol_for.md` § 31; preserve the next-iteration edge and required cleanup. |
| Switch representation | `semantic_ir.md` § 68 allows a semantic switch operation or explicit comparisons/branches. |
| Switch evaluation | `rules/control-flow/flowcontrol_switch.md` §§ 4–9, 14 and `rules/foundations/operators.md` §§ 11.1, 65; evaluate subject once, cases lazily in source order, reached range bounds left to right, and stop evaluating later alternatives after a match. |
| Unmatched control flow | `flowcontrol_switch.md` §§ 14 and the complete-coverage rules; synthesize unreachable only with the required semantic proof, otherwise retain the unmatched continuation. |
| Internal cursor names, checked-add placement and operation spellings | Implementation choices only. Retain them only where equivalent to canonical semantics, with any required proof; no source-level guarantee or additional language feature follows. |

The original list of unsupported lowering cases is historical, not a list of unresolved language semantics. Check the current implementation rather than assume that the October 2026 limitations still exist. Keep any genuine implementation gaps and regressions in their owning governance items; the compound-assignment contextual-typing fix likewise remains ordinary regression coverage.

## § 4. Synchronization and closure

1. Rebase this correction on the current `main` if the baseline changed. Inspect the owning rulebooks and existing governance fragments. Integrate only the missing normative text in § 1 and necessary cross-references; retain established paragraph numbers and avoid duplicate or contradictory rules.
2. For §§ 2–3, reconcile implementations and tests with existing normative rules. Amend obsolete references in package specifications, decision indexes, and governance without declaring unsupported capabilities implemented. Keep incomplete implementation work under the existing owners/IDs; do not introduce a parallel tracker or renumber unrelated entries.
3. Add or retain focused tests for selected panic policy, reason preservation, entry status mapping, range termination at numeric limits, evaluation order, `continue`, and switch unmatched behavior. Use existing test/verification infrastructure; report tests actually run and any remaining gaps.
4. Move this correction to the repository's applied-corrections location according to the existing convention after synchronization. Remove **only** `MD-101` and `MD-103` from `missing-decisions.yaml` once their owning normative text and affected governance are synchronized. Preserve `last_id`, all unrelated entries and their statuses; update the registry date. Any surviving lowering or platform-implementation work remains explicitly tracked in governance, not as a fabricated missing design decision.

**Closure criterion:** no missing *normative* decision remains under MD-101 or MD-103. This is not a claim that every associated feature is fully implemented or that the current test suite passes.
