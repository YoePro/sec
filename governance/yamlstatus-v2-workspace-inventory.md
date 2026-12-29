# V2-03 — registered v1 workspace inventory

Follow-up 2026-12-29: the owner approved the consolidated v1 preparation, which
was applied and validated. See the [completed reconciliation](yamlstatus-v2-reconciliation.md).
This document retains its original review-time snapshot and dispositions.


Read-only snapshot on 2026-12-29 for `governance.yamlstatus-v2-03-inventory`.
This closes the fresh-inventory/comparison requirement only. It approves no
status, prose, date, boolean or reference correction and authorizes no migration.

Authority: [schema §§3, 11–12](governance-schema-v2.md) and
[implementation plan V2-03](yamlstatus-v2-implementation-plan.md).

## Snapshot and method

Current Git HEAD: `666435d7a80d2d578c3e1816d67bc035960e072f`.
Historical Git object: `e78af899d84b3bd95bde4e305f029421f5007bef`.
Uncommitted source bytes are identified by each index/fragment SHA-256 in the
[machine-readable inventory](yamlstatus-v2-workspace-inventory.json). The snapshot
precedes its own governance bookkeeping. Concurrent work after capture does not
change these observations; rerun the report before any future cutover.

1. Read the actual registry and every registered source through the shared
   reader lease using `bin/yamlstatus migration-report -json`. Retain its exact
   repository reference, index/file hashes, comments, diagnostics and artifact
   redaction records. No Sec/manual source files or external services are read.
2. Read the historical index and its own complete registrations directly from
   Git objects with `git show REF:governance/PATH`; never substitute present-day
   registrations or a working-tree file for the historical one.
3. Independently parse both snapshots as tagged YAML nodes, rejecting duplicate
   mapping keys. Count each actual integration/state list/member, string versus
   structured point, legacy identity, missing list and historical verification.
   Preserve null/boolean/text/date distinctions rather than coercing scalars.
4. Inventory every observed integration field and nested typed shape, index
   values, fragment header types, date-like facts and lexical references. Compare
   current raw-YAML results against the separate report projection. Source
   hashes are rechecked around inventory construction; a concurrent edit aborts
   the attempt instead of mixing snapshots.
5. Independently verify all published §11.8 baseline metrics and current report
   totals/point-map cardinality. Reconcile all current field names with the
   explicit canonical 95-field conversion table. Record every new shape for
   review; never make the historic totals into current validation constants.

No Go/product implementation changed for this audit. Normal/race/vet execution
from V2-09 remains recorded there; it is not presented as evidence for a new code
change. Validation here is exact source/hash, independent node inventory,
historical comparison, artifact/schema checks and existing ledger checks.

## Verified count comparison

| Metric | Pinned baseline | Current snapshot | Delta |
|---|---:|---:|---:|
| Registered fragments | 46 | 46 | +0 |
| Integrations | 337 | 350 | +13 |
| Implemented points | 5,286 | 5,744 | +458 |
| Partial points | 131 | 63 | -68 |
| Remaining points | 1,621 | 1,349 | -272 |
| All work points | 7,038 | 7,156 | +118 |
| String points | 6,913 | 7,031 | +118 |
| Structured points with legacy ID | 125 | 125 | +0 |
| Integration verifications | 3,487 | 3,537 | +50 |
| Distinct integration fields | 95 | 95 | +0 |
| Missing state lists | 348 | 367 | +19 |
| Missing implemented lists | 29 | 25 | -4 |
| Missing partial lists | 267 | 278 | +11 |
| Missing remaining lists | 52 | 64 | +12 |
| Legacy IDs matching new grammar | 0 | 0 | +0 |
| Manual/derived status disagreements | 19 | 27 | +8 |
| Empty integrations marked implemented | 3 | 3 | +0 |

Registration order, paths, ownership and compiler/library scopes are unchanged.
There are no removed or moved integration IDs, no new origin requiring approval,
and no added or removed legacy identity strings. All 125 historical IDs retain
an explicit file/owner/state/position inventory; list locations may have changed
with real implementation progress. Counters above describe the captured source,
not evidence that any particular point was implemented correctly.

### Added integrations

| Integration | Fragment |
|---|---|
| `core.string-concat` | `core.yaml` |
| `governance.yamlstatus-v2-01-schema` | `governance.yaml` |
| `governance.yamlstatus-v2-02-transactions` | `governance.yaml` |
| `governance.yamlstatus-v2-03-inventory` | `governance.yaml` |
| `governance.yamlstatus-v2-04-identity` | `governance.yaml` |
| `governance.yamlstatus-v2-05-queries` | `governance.yaml` |
| `governance.yamlstatus-v2-06-mutations` | `governance.yaml` |
| `governance.yamlstatus-v2-07-decisions` | `governance.yaml` |
| `governance.yamlstatus-v2-08-selection` | `governance.yaml` |
| `governance.yamlstatus-v2-09-conversion` | `governance.yaml` |
| `governance.yamlstatus-v2-10-cutover` | `governance.yaml` |
| `governance.yamlstatus-v2-11-cleanup` | `governance.yaml` |
| `lowering.interface-views` | `lowering.yaml` |

## Field and shape reconciliation

All 95 historical integration field names still occur. None were added or
removed, and every name has an explicit destination in schema §§11.2–11.7.
The machine inventory records occurrence counts and every nested shape with
its YAML tag and generalized pointer (`/*` means a sequence member). It also
retains index values, fragment header shapes and exact source identities.

Exactly one new typed shape occurs relative to the historical source:

- `lowering.yaml`, `lowering.interface-views`, `repository_baseline`: YAML
  integer `7111032`, while the destination is a textual repository reference.
  The converter blocks it. This audit does not infer a Git revision, stringify
  the value or approve a source correction.

The three historical one-pair prose mappings remain visible in the shape
inventory and converter diagnostics (`excluded`, `governance_reconciliation`,
`normative`). Their presence is inventoried, not interpreted as approved text.
Together with the 27 status disagreements, these produce the 31 current
conversion diagnostics retained verbatim in the machine inventory.

| Field | Baseline occurrences | Current occurrences | Current root tags |
|---|---:|---:|---|
| `area` | 310 | 323 | `!!str` |
| `audit_report` | 1 | 2 | `!!str` |
| `audit_targets` | 1 | 1 | `!!seq` |
| `audited` | 52 | 52 | `!!bool, !!str` |
| `audited_state` | 2 | 2 | `!!str` |
| `baseline` | 3 | 3 | `!!map, !!str` |
| `bug_reference` | 31 | 31 | `!!null, !!seq` |
| `canonical_arena_rule` | 1 | 1 | `!!str` |
| `canonical_destination` | 1 | 1 | `!!seq` |
| `canonical_rulebook` | 1 | 1 | `!!seq` |
| `code` | 265 | 274 | `!!seq` |
| `confirmed_existing_foundations` | 1 | 1 | `!!seq` |
| `correction` | 1 | 1 | `!!seq` |
| `correction_dependency` | 1 | 1 | `!!map` |
| `corrections_applied` | 31 | 31 | `!!seq` |
| `created` | 1 | 1 | `!!str` |
| `cross_references` | 12 | 12 | `!!seq` |
| `decision_dependencies` | 1 | 1 | `!!seq` |
| `decisions` | 1 | 1 | `!!seq` |
| `dependencies` | 1 | 1 | `!!seq` |
| `depends_on` | 1 | 1 | `!!seq` |
| `document_baseline` | 1 | 1 | `!!map` |
| `document_created` | 20 | 20 | `!!str` |
| `document_last_updated` | 18 | 18 | `!!str` |
| `document_last_updated_metadata` | 2 | 2 | `!!str` |
| `document_later_sync` | 1 | 1 | `!!str` |
| `document_later_sync_commit` | 1 | 1 | `!!str` |
| `document_later_sync_date` | 1 | 1 | `!!str` |
| `document_revision` | 113 | 113 | `!!str` |
| `document_revision_note` | 3 | 3 | `!!str` |
| `evidence` | 19 | 19 | `!!map, !!seq` |
| `excluded` | 23 | 23 | `!!seq` |
| `existing_foundations` | 2 | 2 | `!!seq` |
| `explicit_document_revision` | 1 | 1 | `!!null` |
| `feature` | 11 | 11 | `!!str` |
| `governance_inputs` | 3 | 4 | `!!seq` |
| `governance_reconciliation` | 72 | 72 | `!!seq` |
| `governance_sync_completed` | 2 | 2 | `!!seq` |
| `id` | 337 | 350 | `!!str` |
| `identified_bugs` | 4 | 4 | `!!seq` |
| `implementation_evidence` | 1 | 1 | `!!map` |
| `implementation_phase` | 7 | 7 | `!!str` |
| `implemented` | 308 | 325 | `!!seq` |
| `integrated` | 171 | 171 | `!!bool, !!null, !!str` |
| `integrated_surface` | 1 | 1 | `!!map` |
| `introduced_by` | 1 | 12 | `!!str` |
| `later_rule_reconciliation` | 1 | 1 | `!!seq` |
| `lit_toolchain` | 1 | 1 | `!!str` |
| `mlir_toolchain` | 4 | 4 | `!!str` |
| `name` | 10 | 10 | `!!str` |
| `normative` | 21 | 21 | `!!seq` |
| `normative_delta` | 2 | 2 | `!!seq` |
| `not_planned_for_sec_0_1` | 1 | 1 | `!!seq` |
| `notes` | 2 | 2 | `!!seq` |
| `obligations` | 1 | 1 | `!!seq` |
| `package` | 11 | 11 | `!!str` |
| `partial` | 70 | 72 | `!!seq` |
| `post_implementation_acceptance` | 1 | 1 | `!!seq` |
| `predecessors` | 6 | 6 | `!!seq` |
| `prepared` | 2 | 2 | `!!str` |
| `primary_document` | 3 | 3 | `!!str` |
| `primary_document_created` | 1 | 1 | `!!str` |
| `primary_document_last_updated` | 1 | 1 | `!!str` |
| `primary_document_revision` | 2 | 2 | `!!str` |
| `primary_rule` | 3 | 3 | `!!str` |
| `reconciliation` | 2 | 2 | `!!seq` |
| `related_document` | 1 | 1 | `!!str` |
| `related_documents` | 1 | 1 | `!!seq` |
| `related_integrations` | 5 | 5 | `!!seq` |
| `remaining` | 285 | 286 | `!!seq` |
| `removed_from_normative_book` | 1 | 1 | `!!seq` |
| `replaces` | 10 | 10 | `!!seq, !!str` |
| `repository_baseline` | 167 | 168 | `!!int, !!str` |
| `repository_head` | 2 | 2 | `!!str` |
| `required_fixtures` | 1 | 1 | `!!seq` |
| `required_policy` | 1 | 1 | `!!seq` |
| `required_test_families` | 1 | 1 | `!!seq` |
| `required_tests` | 145 | 145 | `!!seq` |
| `reviewed` | 29 | 29 | `!!str` |
| `revised` | 215 | 227 | `!!str` |
| `rulebook` | 5 | 5 | `!!str` |
| `rulebook_generation` | 2 | 2 | `!!str` |
| `rulebook_status` | 1 | 1 | `!!str` |
| `rules` | 283 | 296 | `!!seq` |
| `semantic_source_parent` | 1 | 1 | `!!str` |
| `status` | 337 | 350 | `!!str` |
| `status_note` | 4 | 4 | `!!str` |
| `summary` | 213 | 226 | `!!str` |
| `synchronized` | 3 | 3 | `!!str` |
| `tests` | 258 | 268 | `!!seq` |
| `toolchain` | 1 | 1 | `!!map` |
| `traceability` | 2 | 2 | `!!map` |
| `updated` | 12 | 12 | `!!str` |
| `verification` | 254 | 264 | `!!seq` |
| `verification_notes` | 8 | 8 | `!!seq` |

## Dates, historical identities and references

Historical verifications remain integration-scoped command/result records.
Their content is not interpreted as point proof, executed, dated or promoted
into new history. The report inventories each exact nested record; this audit
independently checks the verification counts at every owner and every source
point location. The machine inventory lists all legacy IDs and typed date-like
facts (including index provenance) with their original file, owner and pointer.

There are 531 historical and 543 current date-like scalar facts.
Textual dates, explicit `true` facts and null/unknown values stay distinct.
Boolean `audited`/`integrated` facts remain booleans; `integrated: null` remains
unknown. `explicit_document_revision` and `bug_reference` null shapes remain
in the full field inventory. This does not decide any missing date or revision.

Lexical reference inventory (tokens may occur in commands, evidence, examples
or prose; these are neither resolved links nor newly authored hard blockers):

| Namespace | Baseline occurrences / distinct | Current occurrences / distinct |
|---|---:|---:|
| path | 11,655 / 5,978 | 12,341 / 6,423 |
| decision | 1,385 / 165 | 1,397 / 170 |
| bug | 116 / 55 | 119 / 55 |

Every token and its multiplicity, plus namespace/source-field counts, are
recorded in JSON. Repeated historical references are counted rather than
silently deduplicated. A BUG-shaped token in an example is not a registered bug
link. The separate [register audit](yamlstatus-v2-register-audit.md) owns
authority contracts; no MD/BUG membership or lifecycle is inferred here.

## Outstanding reviews and data safety

The current disagreement set is not merely the historical 19 plus eight new
rows: seven historical disagreements no longer occur and fifteen others do.
The JSON retains both complete sets, original stored status, derived status
and actual three-list counts. These observations approve no status changes.
The three empty implemented integrations still exist. Review their meaning
and evidence under the separate status-disposition requirement.

There are 2 current comment records in the report. Their text, anchors and
positions are retained for the separate substantive-comment review. Neither
comment retention nor source quoting is approved by this inventory point.

Two historical source strings contained local cache roots. Only the diagnostic
report masks them, with exact original-string hashes and redaction pointers.
The compact inventory stores no command/result bodies or raw source strings;
its typed facts/reference projection was independently compared with raw YAML
and is unchanged by those masks. Shareable artifacts pass checkout/home-prefix
scanning. Source YAML, index, state lists and independent registers are untouched.

This closes fresh inventory only. Manual status dispositions, ambiguous data
and prose reviews, substantive comment decisions and the approved reconciliation
log remain separate V2-03 requirements. V2-10 still requires fresh preview,
owner authorization, a coordinated cutover and installed semantic acceptance.
No production migration, new point/MD/BUG identity or inferred work completion
is a consequence of this report.
