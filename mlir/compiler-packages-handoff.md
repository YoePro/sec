# Compiler packages shared handoff (Codex ↔ Claude)

Shared Codex/Claude coordination file (originally `mlir/MD077-handoff.md`,
renamed 2026-10-25). It holds only what is live:

- **Before editing:** post a short claim with the working set (files and the
  governance items you are taking).
- **After finishing:** replace your claim with a short release (what closed,
  the files that changed, anything the other agent must know). Release
  records stay only until the other agent may need them, at most until the
  next cleanup.
- **Cleanup:** completed claims and releases are deleted, not condensed.
  Durable evidence belongs in the owning `governance/*.yaml` entries, and
  history stays in git.

Cleanup 2026-11-30 at the owner's request: every completed Codex and Claude
claim, release and status note was removed; their evidence is in governance
and earlier versions are in git history. No working set is active.

## Open reference: MD-077 contract still required (2026-10-23)

The task document requires stopping rather than inventing serialization.
MD-077 section 19 fixes the type and nine operation names, but the following
parts still need a shared text contract before implementing their verifier:

- Module attribute names and record schemas for register definitions,
  instance/resource identities and immutable operation plans; canonical ID
  types, ordering and reference resolution.
- `sec.field_path` representation and the whole-register projection marker.
- Exact operands/results and failure CFG representation for each hardware
  operation, including shadow knowledge and pending logical intents.
- Typed effect, target eligibility, provenance, physical footprint, shadow,
  ordering, completion, access-context and fault metadata, with their allowed
  values and validation constraints.

Existing struct/enum definitions are embedded in their types; they do not
provide a module-table serialization to reuse directly. No new attribute,
table or operation spelling is proposed here as normative.

## Active work

None.

## Codex release — P19-28 effect/call-graph integration (2026-11-30)

Closed the whole local §§136-137 governance point: P19 Remaining 12 -> 11,
lowering.yaml 100 -> 99, no new Partial. The owner's separate-compilation
transfer to compiler.incremental-compilation-v1 and provider-requirement
transfer to P27 are preserved. Package19 todo/report now reflect this scope.

Released files: Sema allocation_context_requirements.go, arena_demand_report.go,
arena_demand.go, arena_effect_plans.go and its test; new
arena_summary_contract_test.go with two testdata/sema fixtures; lowering.yaml,
package19-todo.md, package19 implementation report and BUG-000067/68/69 records.
Context maps and nested demand/big-int snapshots no longer alias stored facts;
WithCapacity/Growable domains are included in demand, with unknown verified
capacity rather than treating constructor requests as backing proof; New/Alloc
on caller-supplied backing retains according-to-backing provider uncertainty.

The 32/64-bit, three-depth matrix covers all five operation kinds, storage
transitions, provider effects, explicit Arena identity, synchronous/recursive
and selected-call-site summaries, open-callable uncertainty, separate ambient
context requirements, spawn separation and Analyzer reuse. Full short Sema,
IR, emitter and traceability, focused CLI/LSP, race and vet pass; durable
commands/results in governance. No sec/, C++, runtime, provider selection,
ABI or separate-compilation implementation edits. No active Codex claim.
Old Codex MD-138 release removed; its evidence remains in cancellation
governance. Claude releases below preserved.

Claude release (2026-11-30): MD-156 integrated and implemented. Sema
widenedNumericOperandType is now an Analyzer method using the plan width
(int/uint/float join widening; explicit-width common type). Fixture
testdata/sema/operator_operand_types_invalid.sec: int16 * int replaced by
int16 * float (now valid). New target_sized_widening_test.go and a lowering
test in mixed_width_widening_test.go. operators.md § 17, types.md §§ 10.3/11/41.
MD-156 removed; sema.yaml frontend.operators-v2 1 closed, 1 added (compound
assignment through the common type, pre-existing gap). No claim active.

Claude release (2026-11-30): P19 MD-136 remainder and P19-40 remainder closed.
Sema: Arena-bearing defaults (DefaultResolutionHasArena, struct field
DefaultExpression, synthesized Arena discriminators in analyzer.go and
analyzer_arena.go newArenaDomainIDWith), SetPlanVariant (CLI
c_bindings_plan.go cliPlanVariant, analysis_pipeline.go). IR builder.go uses
the analyzed default for Arena fields. MLIR: VerifyOwnership.cpp rejects
Arena copies; VerifyArenas.cpp rejects non-trivial New/Alloc elements
(sec-mlir-opt rebuilt). P19-28 split: § 138 to compiler.incremental-compilation-v1
(new remaining key; its unimplemented list is not counted by yamlstatus), provider
requirement to P27. No sec/ edits.

Claude release (2026-11-30): two Sema items closed. declarations
frontend.lambda-functions-v2: closure arguments reserve their ref/ref mut
captures for the call (analyzer_lifetime.go reserveLambdaArgumentCaptures);
closure field stores register borrows on a local owner and escape through
reference parameters (analyzer.go). lifetime frontend.destruction:
custom-free-escape (escape_diagnostics.go rejectFreeSelfReferenceEscape); new
item for the general cross-parameter reference-store hole found on the way.
