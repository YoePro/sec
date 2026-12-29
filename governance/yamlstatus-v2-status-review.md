# V2-03 — manual/derived integration status review

Follow-up 2026-12-29: the owner approved the consolidated v1 preparation, which
was applied and validated. See the [completed reconciliation](yamlstatus-v2-reconciliation.md).
This document retains its original review-time snapshot and dispositions.


Read-only review on 2026-12-29 for `governance.yamlstatus-v2-03-inventory`.
This closes the status-review requirement. It does **not** approve or apply any
source correction, complete a task, certify compiler behavior or authorize cutover.

Authority: [schema §6.2 and §11.8](governance-schema-v2.md) and
[implementation plan V2-03/V2-10](yamlstatus-v2-implementation-plan.md).

## Sources and evidence boundary

Current Git reference: `666435d7a80d2d578c3e1816d67bc035960e072f`.
Historical reference: `e78af899d84b3bd95bde4e305f029421f5007bef`.
Index and every registered current source hash, source locations, exact local
counts, per-field/list/metadata digests, existing summaries/status notes and
recorded verification counts are in the [review data](yamlstatus-v2-status-review.json).
File/index hashes identify raw source bytes; other digests use canonical tagged
values from the privacy-masked report as specified by `digest_policy`.

The historical selection is checked against the exact 19-ID list in §11.8.
Each historical owner was located in the fresh registered snapshot; every
current disagreement was also included. There are 34 distinct reviewed owners:
19 historical and 15 additional current cases. Seven historical disagreements
no longer occur, leaving 27 current mismatches. Missing/renamed IDs were not
silently substituted. The three historical empty records were also compared
directly with their Git baseline: summaries, status notes, correction/reconciliation
instructions, audit dates, repository baselines and references are unchanged.

This is a governance-record review. Existing commands/results are read as
historical evidence, including absent evidence; they were not executed as a
compiler conformance campaign. A summary, required test or manual label is not
point-level proof. The all-implemented local checklist does not certify behavior
explicitly outside that integration, missing from the checklist, or contradicted
by its summary. Such boundaries remain visible and require owner reconciliation.

## Disposition rules

- Keep every current work point in its original list with exact text, identity
  and evidence. Do not invent completed points to justify an old status.
- For a resolved historical mismatch, propose no new status edit and do not
  recreate the historical outstanding item.
- For all-remaining lists with an old `partial` label, preserve that historical
  context as metadata. The derived `planned` classification describes only the
  recorded checklist; it is not proof that no implementation exists.
- For mixed progress or partial points, retain both represented progress and
  unfinished scope. A manual `planned` or `implemented` label must not hide it.
- For all-implemented lists, retain all recorded limitations and history; obtain
  approval before normalizing the source label. Do not silently erase prose
  that may record missing work or interpret frontend completion as native support.
- For empty historical records, preserve the complete record and explicitly
  distinguish an empty checklist from unfinished or newly completed work.

## All 19 historical cases

I/P/R denotes actual implemented/partial/remaining list counts. Stored → derived
is an observation under §6.2, not an instruction to rewrite a label blindly.

| Integration | Baseline stored → derived (I/P/R) | Current stored → derived (I/P/R) | Disposition |
|---|---|---|---|
| `analysis.interprocedural-coordination` | partial → planned (0/0/5) | partial → planned (0/0/5) | Preserve old partial context; no task completion |
| `analysis.memory-model` | partial → planned (0/0/5) | partial → planned (0/0/5) | Preserve old partial context; no task completion |
| `analysis.reference-model` | partial → planned (0/0/6) | partial → planned (0/0/6) | Preserve old partial context; no task completion |
| `analysis.storage` | partial → planned (0/0/5) | partial → planned (0/0/5) | Preserve old partial context; no task completion |
| `compiler.platform-resolution` | planned → partial (3/0/5) | planned → partial (3/0/5) | Retain completed and unfinished scope |
| `frontend.dynamic-array-public-api` | implemented → partial (15/1/0) | implemented → implemented (16/0/0) | No status edit |
| `frontend.dynamic-array-semantic-identity` | implemented → partial (12/0/1) | implemented → implemented (13/0/0) | No status edit |
| `frontend.impl-core-privilege` | implemented → partial (11/0/1) | implemented → partial (11/0/1) | Retain completed and unfinished scope |
| `frontend.target-sized-integer-semantics` | implemented → partial (31/1/0) | implemented → implemented (32/0/0) | No status edit |
| `governance.arena-root-status-synchronization` | implemented → planned (0/0/0) | implemented → planned (0/0/0) | Preserve historical metadata; empty planned |
| `governance.lexical-shaped-parser-status` | implemented → planned (0/0/0) | implemented → planned (0/0/0) | Preserve historical metadata; empty planned |
| `lowering.sec-mlir-package18` | implemented → partial (53/1/0) | implemented → implemented (54/0/0) | No status edit |
| `platform.arena` | partial → planned (0/0/7) | partial → partial (3/0/4) | No status edit |
| `platform.hardware-register-access` | planned → partial (1/4/28) | planned → partial (1/4/28) | Retain completed and unfinished scope |
| `platform.memory-model` | partial → planned (0/0/4) | partial → partial (1/0/3) | No status edit |
| `platform.storage` | partial → planned (0/0/4) | partial → planned (0/0/4) | Preserve old partial context; no task completion |
| `platform.unsafe` | partial → planned (0/0/4) | partial → planned (0/0/4) | Preserve old partial context; no task completion |
| `rulebook.arena-backing-kind-summary` | implemented → planned (0/0/0) | implemented → planned (0/0/0) | Preserve historical metadata; empty planned |
| `semantic-ir.allocation` | implemented → partial (5/1/0) | implemented → implemented (6/0/0) | No status edit |

## Additional current cases

| Integration | Current stored → derived | I/P/R | Disposition |
|---|---|---:|---|
| `frontend.collection-member-migration` | partial → implemented | 14/0/0 | Local lists complete; retain boundaries; approval pending |
| `frontend.copy-move` | partial → implemented | 23/0/0 | Local lists complete; retain boundaries; approval pending |
| `frontend.default-values` | partial → implemented | 57/0/0 | Local lists complete; retain boundaries; approval pending |
| `frontend.dynamic-array-membership` | partial → implemented | 8/0/0 | Local lists complete; retain boundaries; approval pending |
| `frontend.enums` | partial → implemented | 47/0/0 | Local lists complete; retain boundaries; approval pending |
| `frontend.impl-lifecycle-construction` | partial → implemented | 27/0/0 | Local lists complete; retain boundaries; approval pending |
| `frontend.properties` | partial → implemented | 29/0/0 | Local lists complete; retain boundaries; approval pending |
| `frontend.raw-pointers` | partial → implemented | 17/0/0 | Local lists complete; retain boundaries; approval pending |
| `frontend.temporal-builtin-types` | partial → implemented | 21/0/0 | Local lists complete; retain boundaries; approval pending |
| `frontend.unions` | partial → implemented | 40/0/0 | Local lists complete; retain boundaries; approval pending |
| `platform.references` | planned → partial | 3/0/4 | Retain completed and unfinished scope |
| `semantic-ir.raw-pointers` | partial → implemented | 9/0/0 | Local lists complete; retain boundaries; approval pending |
| `semantic-ir.unsafe` | partial → implemented | 4/0/0 | Local lists complete; retain boundaries; approval pending |
| `tooling.memory-model` | partial → implemented | 4/0/0 | Local lists complete; retain boundaries; approval pending |
| `tooling.reference-model` | partial → implemented | 4/0/0 | Local lists complete; retain boundaries; approval pending |

## The three empty historical records

All three are stored `implemented`, have no points, and already contain the
existing status note:

> Normalized from audit supplement status correction-needed; canonical governance uses planned.

The apparent contradiction must not erase the historical implementation prose.
§6.2 requires empty planned status in v2, but also distinguishes empty records
from integrations with unfinished work. Existing notes map to `notes` with
`kind: status`, without inventing an author, date or verification (§4.4).
Concrete dispositions:

### `governance.arena-root-status-synchronization`

Historical root-governance synchronization. Preserve the summary, prior status_note, audit date, repository baseline and correction29.md reference; broader Arena analysis remains tracked by its actual owners. Do not manufacture a completed synchronization task or reopen Arena work here.

### `governance.lexical-shaped-parser-status`

Historical parser-governance reconciliation. Preserve the existing summary, reconciliation instructions and prior status_note; lexical/tooling boundaries remain in their owning entries. Empty lists describe no outstanding or completed work points here, not a new parser obligation.

### `rulebook.arena-backing-kind-summary`

Historical rulebook consistency statement. Preserve both correction instructions separating ownership from capacity, the summary, audit/baseline, correction29.md reference and prior status_note. Empty lists must not be filled with invented implementation obligations.

No new implemented/remaining item, canonical point ID, completion date or
point evidence is proposed for these records. Preserve all existing fields
and references under the explicit v2 mapping. The old manual `implemented`
label is retained in the draft metadata note; Git preserves original history.

## Scope and summary cautions

These observed statements require particular care. None is deleted or
reinterpreted as newly verified compiler support:

- `frontend.default-values`: The summary says list defaults, Semantic IR, cleanup and end-to-end coverage remain incomplete, while the local lists contain only implemented points. Hold meaningful source normalization pending owner review of stale summary versus missing local obligations; do not silently erase the summary or invent tasks.
- `frontend.dynamic-array-membership`: The summary retains temporary/opaque-reference, element equality and native execution boundaries. Keep them; all-implemented list status only covers the current local checklist.
- `frontend.enums`: The summary still states integer-enum-only IR/backend representation. Frontend completion is not backend completion; owner must confirm that this is a retained scope boundary rather than a missing local work item.
- `frontend.properties`: The summary explicitly excludes property lowering. Keep that boundary and do not infer native property support from frontend list completion.
- `frontend.raw-pointers`: The summary says raw/reference source conversion spellings remain unresolved. Preserve that boundary and require the owning decision/governance to establish whether it remains current; no new source form is inferred.
- `frontend.temporal-builtin-types`: The summary retains capability/IR/lowering work while all local points are implemented. Hold meaningful normalization pending owner confirmation of local versus separately owned scope; keep the exact historical statement.
- `lowering.sec-mlir-package18`: The stored label now agrees with all54 implemented points, but the summary still mentions partial package-report refinements and open full-Go acceptance. No status edit is needed; preserve the historical boundary and refer package acceptance reconciliation to its owner.

In particular, the `frontend.default-values` and `frontend.temporal-builtin-types`
proposals remain held for owner review of stale prose versus missing local
obligations. The JSON is a reviewable draft, not an automatically applicable
bulk correction or a decision that those obligations no longer exist.

## Concrete correction proposals and approval gate

The JSON has 27 draft metadata-only proposals. Each names its exact file/owner,
raw file hash, integration projection hash, old/new status and old/new
`status_note`. Every existing status note is retained verbatim as a prefix;
a neutral appended note preserves the original manual label and states that
classification changes no work-point state or verification. Unchanged list
hashes and source field digests make the intended boundary reviewable.

Independent in-memory checks confirmed that only `status` and `status_note`
differ in each proposal. All other fields, every point list/member and existing
notes remain intact. Missing state lists are not fabricated by this review.
No proposal was applied to a fragment, no migration-report correction approval
was supplied, and the converter still blocks the original discrepancies.

Before any meaningful source correction: obtain owner review, resolve the scope
cautions, refresh the source snapshot and reject stale proposal preconditions.
Apply only approved edits through the ordinary editor in a separate preparation
change, then rerun the report and compare every preserved field. Actual approval
and the final reconciliation log remain separate open V2-03 work. Mechanical
migration and production acceptance remain V2-10.

Existing targeted tests exercise the exact derived-state matrix (including
empty planned with no unfinished work), metadata notes that do not override
list membership, retained compiler/library scopes and comment reporting. The
actual envelope rehearsal validates scopes/defaults without publishing bodies.
Full-run results are recorded in the owning governance verification.
