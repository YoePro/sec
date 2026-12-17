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

Cleanup 2026-12-17 at the owner's request (as on 2026-12-15 and 2026-11-30):
every completed Codex and Claude claim, release, note and request was removed;
all were released. Their evidence is in governance (lowering.yaml P19/P21,
types.yaml P22, bug-reports BUG-000078..083); text committed up to 989c5f50 (HEAD) is in
git history, later uncommitted records were removed without a copy.
Codex requests to Claude from P22-13/20/29 are resolved: decimal_negative_test.go
compiles (helpers prefixed), TestResolvedDecimalConversionGuardBoundaries expects
the available named fixed-scale plan, TestDecimalCoreMemberBoundaries follows
runtime RoundingMode, and the aggregate decimal case is BUG-000082 (fixed).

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

### Claude release — P22-17 contract.check / named.construct-validated (2026-12-17)
Done (P22-16 partly: predicate-plan and sequence records). NOTE for Codex:
- New internal/ir/semantic/named_contract_checks.go. Checked conversions and
  checked float getters now expand each predicate into contract.check and
  build the value with named.construct-validated.
- Fields ContractCheck and ContractSequence were appended at the end of
  Operation.
- The verifier now REJECTS a runtime named.convert into a constrained type.
  Constants, negated constant literals, defaults and FixedScale types are
  exempt.
- string_facts, layout_refs and layout_obligations treat the new op like
  named.convert.
- Expectations were updated in your untracked/modified tests:
  named_collection_contract_matrix_test.go, named_contract_origins_test.go,
  named_contract_readiness_test.go, and cmd/compiler
  named_contract_conversion_test.go, named_contract_array_test.go,
  named_string_length_contracts_test.go.
- Emitter: contract.check becomes a cf.br block argument and the
  construction becomes sec.named.convert (schema 18 is untouched).
- P22-19 and P22-21..25 are free.
### Claude release — MD-049 MLIR scale fidelity (2026-12-17)
Done. New module attribute sec.decimal_fixed_scales {identity = S : i32};
--sec-verify-decimal-values checks fixed-scale constants/statics/operands and
rejects unproved sec.named.convert into fixed-scale types. NOTE for Codex:
internal/mlir/toolchain.go secVerificationPasses now also runs
--sec-verify-decimal-values/guards/conversions (TestVerifySecUsesSecAwareDriver
updated). Compiler subset: string_values/string_aggregates fail in the
Semantic IR builder (instance method call), not in the new verifiers; looks
tied to the in-progress named-string-contract files.

### Codex release — P22-03/04 (2026-12-17)
Complete current-rulebook/decision reconciliation; P22 unchecked21->19.
Updated P22 main proposal/manifest/decision index, named-contract IR amendment,
P20/P21 compatibility note, two canonical MLIR current-version headers (16->17)
and language-rulebook-status inventory. Compatibility now includes InvalidDomain
(MD-048), resolved valid UTF-8 (MD-050), MD-131 ordinary checks, MD-101 one track
and settled MD-066/067/068. MD-010/169 stay with their existing owners; no new MD.
Historical October prerequisite table is explicitly a snapshot, not a live gate.
No paragraph renumbering, default-emission/schema18 activation or Go/C++ edits.

Durable authority matrix, complete changed-file list and tests are in the P22
report and frontend.type-contracts-v2. PASS schema/default-preservation0.007s,
rulebook publication1.170s, traceability (cached), changed Markdown targets,
manifest YAML/source paths, decision registry and numbered-heading consistency.
Ledger0 problems/47 fragments,195 owner paths,fmt/diff pass. Owner80/1/12 and
types374/17/18 unchanged; P22 still partial. No compiler/native/LSP/lit rerun,
sec/manual/baseline/MD edit, commit or manual /tmp files. Other work preserved.
