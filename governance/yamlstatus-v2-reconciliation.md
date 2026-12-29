# V2-03 — approved and applied reconciliation

**State: owner approved; all 31 v1 metadata corrections applied and validated.**

Prepared on 2026-12-29 for `governance.yamlstatus-v2-03-inventory`.
This is the concrete final preparation log, kept separate from mechanical
migration. It reconciles current additions and consolidates the exact source
corrections proposed by the completed status, comment and metadata reviews.

Authority: [implementation plan V2-03 and V2-10](yamlstatus-v2-implementation-plan.md)
and [schema §§3.2, 6.2, 11–12](governance-schema-v2.md).

## Approved scope

The owner approved these **31 metadata corrections** with “ok - godkänd” on
2026-12-29. They have been applied as specified below and in the
[machine-readable log](yamlstatus-v2-reconciliation.json):

1. Reconcile 27 manual status labels with their recorded checklist states,
   preserving each original label and existing status note as contextual notes.
2. Quote two accidental one-pair prose mappings without text loss.
3. Quote and clarify the duration prose to the existing temporal.md §5.5(1)–(2)
   rule: only optionally signed quantity literals materialize contextually;
   already-typed quantities need a written conversion.
4. Quote the existing Git abbreviation `7111032` as text, preserving its value.

Approval applies to v1 source preparation and its fresh validation. It does
not authorize the live v1-to-v2 cutover: V2-10 separately requires a coordinated
window, recoverable agreed baseline and an explicit write approval.

No work point is added, removed, moved between states or marked verified by
any proposed correction. No historical verification, author, date, scope
boundary or implementation version is fabricated. In particular, accepting a
checklist-derived status does not certify native support or erase limitations
which the original summaries still record.

The label proposals for `frontend.default-values` and
`frontend.temporal-builtin-types` need explicit attention: their summaries retain
incomplete-looking IR/lowering scope while local checklists are all implemented.
The approved changes retain the recorded checklist classification and every
original limitation. Any later discovery of an unrecorded local obligation needs
its own evidence and governance update; this reconciliation creates no missing
obligation and makes no claim that such work no longer exists.

## Original reviewed snapshot and changes since the historical audit

Current Git reference: `666435d7a80d2d578c3e1816d67bc035960e072f`.
Historical reference: `e78af899d84b3bd95bde4e305f029421f5007bef`.
Index SHA-256: `29201e982726517e8a9a1a299a2f8b1ebfb55bdcb69a71e69f70e9bbb603c934`.
The JSON records exact current hashes of all 46 registered sources and the
independent bug authority, including uncommitted bytes. This snapshot precedes
its own bookkeeping. Before any real edit, refresh the snapshot and reject
stale or semantically changed proposal preconditions.

| Metric | Historical baseline | Current source snapshot |
|---|---:|---:|
| Integrations | 337 | 360 |
| Implemented points | 5,286 | 5,768 |
| Partial points | 131 | 62 |
| Remaining points | 1,621 | 1,362 |
| All points | 7,038 | 7,192 |
| Integration verifications | 3,487 | 3,542 |

Registration order, paths, ownership and compiler/library scopes are unchanged.
No fragment or field name was added/removed; all 95 integration field names
are mapped. No integration was removed or moved. Consequently **no new prefix
registration needs approval**. The one newly observed metadata type, integer
repository provenance, is covered by the explicit quote proposal.

There are 23 added integrations relative to the historical audit:

| Integration | Fragment |
|---|---|
| `analysis.embedded-mlir-effects` | `analysis.yaml` |
| `compiler.embedded-mlir-plan` | `compiler.yaml` |
| `compiler.embedded-mlir-specialization` | `generics.yaml` |
| `core.string-concat` | `core.yaml` |
| `diagnostics.embedded-mlir` | `errors_diagnostics.yaml` |
| `frontend.embedded-mlir-boundary` | `sema.yaml` |
| `frontend.embedded-mlir-syntax` | `parser.yaml` |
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
| `lowering.embedded-mlir-bodies` | `lowering.yaml` |
| `lowering.interface-views` | `lowering.yaml` |
| `platform.llvm-ir-in-asm-specification` | `platform.yaml` |
| `tooling.formatter-embedded-mlir` | `formatting.yaml` |
| `tooling.lsp-embedded-mlir` | `tooling_lsp.yaml` |

The new embedded-MLIR records are implementation planning/obligations in their
actual fragments; their presence neither implements those stages nor changes
language behavior in this review. Their ordinary metadata fits the same
closed field map. The original source and normalization have no new canonical
point identities; those are tentative only within migration planning.

## 27 status metadata corrections

Every row keeps its actual point lists and all existing metadata. Set `status`
from before to after, and append the neutral source-label context to
`status_note`, keeping any previous note verbatim. Full exact before/after note
values, raw source hashes and unchanged list digests are in JSON. The shared
note template is:

> Pre-v2 manual integration status was BEFORE. The recorded work-point lists derive AFTER under governance/governance-schema-v2.md section 6.2. This classification does not add, complete, reopen or verify any work point; all recorded scope boundaries and evidence are retained.

| Fragment | Integration | Before → after |
|---|---|---|
| `analysis.yaml` | `analysis.interprocedural-coordination` | partial → planned |
| `analysis.yaml` | `analysis.memory-model` | partial → planned |
| `analysis.yaml` | `analysis.reference-model` | partial → planned |
| `analysis.yaml` | `analysis.storage` | partial → planned |
| `compiler.yaml` | `compiler.platform-resolution` | planned → partial |
| `collections.yaml` | `frontend.collection-member-migration` | partial → implemented |
| `lifetime.yaml` | `frontend.copy-move` | partial → implemented |
| `types.yaml` | `frontend.default-values` | partial → implemented |
| `sema.yaml` | `frontend.dynamic-array-membership` | partial → implemented |
| `declarations.yaml` | `frontend.enums` | partial → implemented |
| `declarations.yaml` | `frontend.impl-core-privilege` | implemented → partial |
| `declarations.yaml` | `frontend.impl-lifecycle-construction` | partial → implemented |
| `declarations.yaml` | `frontend.properties` | partial → implemented |
| `memory.yaml` | `frontend.raw-pointers` | partial → implemented |
| `types.yaml` | `frontend.temporal-builtin-types` | partial → implemented |
| `declarations.yaml` | `frontend.unions` | partial → implemented |
| `governance.yaml` | `governance.arena-root-status-synchronization` | implemented → planned |
| `governance.yaml` | `governance.lexical-shaped-parser-status` | implemented → planned |
| `platform.yaml` | `platform.hardware-register-access` | planned → partial |
| `memory.yaml` | `platform.references` | planned → partial |
| `memory.yaml` | `platform.storage` | partial → planned |
| `memory.yaml` | `platform.unsafe` | partial → planned |
| `governance.yaml` | `rulebook.arena-backing-kind-summary` | implemented → planned |
| `memory.yaml` | `semantic-ir.raw-pointers` | partial → implemented |
| `memory.yaml` | `semantic-ir.unsafe` | partial → implemented |
| `memory.yaml` | `tooling.memory-model` | partial → implemented |
| `memory.yaml` | `tooling.reference-model` | partial → implemented |

The three empty historical integrations remain empty metadata/history records.
Their prior notes, summaries, reconciliation/correction instructions, baseline
and references survive. Empty planned status is distinguished from unfinished
work; no task is manufactured to justify their old implemented labels.
See the [full status review](yamlstatus-v2-status-review.md) for all 19 historical
and 15 additional current cases, scope cautions and individual dispositions.

## Four prose/provenance corrections

### 1. `control_flow.yaml` — `frontend.match-termination-consistency`

Field: `governance_reconciliation`; one-based list position 5.

Before (decoded tagged source):

```json
{
  "fields": [
    {
      "key": "The earlier partial reconciliation is superseded on 2026-12-10",
      "key_kind": "!!str",
      "value": {
        "kind": "!!str",
        "text": "canonical statement/arm flow and verified CFG now agree across return, reachability, cleanup, Semantic IR and lowering consumers. General match feature and ownership/physical-cleanup extensions retain their existing owners."
      }
    }
  ],
  "kind": "!!map"
}
```

After (quoted scalar):

```yaml
"The earlier partial reconciliation is superseded on 2026-12-10: canonical statement/arm flow and verified CFG now agree across return, reachability, cleanup, Semantic IR and lowering consumers. General match feature and ownership/physical-cleanup extensions retain their existing owners."
```

### 2. `lowering.yaml` — `lowering.sec-mlir-match-cfg`

Field: `excluded`; one-based list position 1.

Before (decoded tagged source):

```json
{
  "fields": [
    {
      "key": "general literal and range patterns are not match lowering",
      "key_kind": "!!str",
      "value": {
        "kind": "!!str",
        "text": "canonical match revision 2.0 assigns them to switch (confirmed 2026-11-16)"
      }
    }
  ],
  "kind": "!!map"
}
```

After (quoted scalar):

```yaml
"general literal and range patterns are not match lowering: canonical match revision 2.0 assigns them to switch (confirmed 2026-11-16)"
```

### 3. `types.yaml` — `frontend.temporal-duration`

Field: `normative`; one-based list position 3.

Before (decoded tagged source):

```json
{
  "fields": [
    {
      "key": "Time quantities convert to duration only through temporal.md § 5 (MD-015)",
      "key_kind": "!!str",
      "value": {
        "kind": "!!str",
        "text": "explicitly with duration(q) or duration(q, RoundingMode), or contextually at a duration declaration or argument when proved exact and in the signed 64-bit nanosecond range."
      }
    }
  ],
  "kind": "!!map"
}
```

After (quoted scalar):

```yaml
"Time quantities convert to duration through temporal.md section 5: use an explicit duration(q) or duration(q, RoundingMode) conversion; contextual materialization is limited to optionally signed quantity literals at a declared duration initialization, assignment or duration parameter argument, when exact and in the signed 64-bit nanosecond range. Already-typed quantities require a written conversion."
```

This deliberately selects the separately reviewed canonical wording, rather
than merely quoting the older broad shorthand. It includes assignment and
call/initializer argument contexts, and explicitly excludes already-typed
quantities from contextual conversion. The owning rulebook is unchanged.

### 4. `lowering.yaml` — `lowering.interface-views`

Field: `repository_baseline`.

Before (decoded tagged source):

```json
{
  "kind": "!!int",
  "text": "7111032"
}
```

After (quoted scalar):

```yaml
"7111032"
```

Local Git resolves that exact prefix to
`7111032587b9388a1886d52132f26d0ba380bf3a`.
Keep the abbreviation in source; do not change to a later baseline.

The [metadata review](yamlstatus-v2-metadata-review.md) accounts for all seven
nontext scalars, unknown/null omissions, explicit true/false facts, typed dates,
alias checks and deliberate metadata maps. None needs an extra source fix.
The [comment review](yamlstatus-v2-comment-review.md) found no unique substantive
comment information requiring transfer. Two existing scope explanations remain
fully represented by registration/default policy; no note, author or date is
invented and no live comment is deleted.

## Completed isolated rehearsal

All writes below targeted a disposable copy outside the checkout. The real
index, every registered source and the actual bug authority were hash/byte
checked unchanged around the rehearsal. No live correction or schema migration
was issued by this work.

1. Copy the exact registered snapshot and bug authority, then apply only the
   31 proposed corrections through the ordinary YAML editor. Formatting the
   copy must preserve decoded values. Compare every normalized document against
   an independently constructed expected delta; all unrelated fields and
   work-point lists must match exactly.
2. Run `yamlstatus check` on normalized v1: passes, zero problems.
3. Run `yamlstatus --update -json` against the copy: ready-for-review, zero
   diagnostics, complete physical inventory and closed/global candidate checks.
   Source and candidate totals agree in compiler, library and all scopes.
4. Run `--update --write --keep-bak` on the copy: common transaction commits;
   installed validation and a separate v2 `check` pass. All 47 documents are v2.
5. Independently compare every installed record against normalized v1 backups:
   360 owners/order/identities; all 7,192 exact point texts, state membership,
   canonical IDs/order; 125 exact legacy IDs; all 3,542 historical verification
   records/order/duplicates; all 46 counters and registry scope omissions.
   No point-level history is invented.
6. Repeat `--update --write` against that v2 copy: validated no-op, no new commit.

The JSON records all these actual outcomes, per-scope before/after totals,
origin ID ranges/counters and hashes of the complete preview/write artifacts.
Expanded private roots are excluded from shareable artifacts. The complete
39 MiB preview/results remain local; the compact log contains their SHA-256
identities and verified structured outcomes. This rehearsal is not owner
acceptance of the actual live data or permission to write production.

## Owner approval and completed v1 preparation

The owner explicitly approved the reviewed31 metadata corrections, including
the duration clarification, on 2026-12-29: **“ok - godkänd”**. This fulfills the
V2-03 requirement “Owner approves meaningful edits”. Approval is recorded with
its actual conversation provenance in JSON; no fictional author or approval
of a later production cutover is inferred.

Fresh preconditions were checked for every approved field and its status meaning.
The declarations/governance files had unrelated updates since the proposal;
the exact approved field values and meanings were unchanged. Their source hashes
were refreshed and the rebases recorded. The31 corrections were then applied
through the ordinary YAML editor in12 fragments. A full raw-YAML comparison of
every original index/registered document against an independently constructed
expected delta passed. Every original point/list/state/identity, historical
verification and unrelated field was retained. Index and bug authority bytes
were unchanged. Canonical formatting preserved decoded values.

The correction-boundary counts were360 owners,7193 points and3544 historical
verifications. No point state/count changed from metadata preparation itself.
The actual current-source `--update -json` preview then passed with
`ready-for-review`, zero diagnostics and complete source/inventory/candidate
schema/global/field accounting coverage. Source and candidate totals agree
separately for compiler, library and all scopes.

An independent comparison checked the later fresh preview against each source
point:7194 exact point texts/states/canonical IDs/order,125 exact legacy IDs,
3544 exact historical verification records,360 owners and46 counters. Claude's
parallel declaration work accounts for the separately observed extra point;
it is not credited to these metadata corrections. The JSON distinguishes
original review, initial preparation and fresh-preview snapshots and records
all before/after hashes and actual validation results.

`yamlstatus check` and canonical formatting validation pass. The actual checkout
still uses schema1; only its ordinary v1 metadata preparation was written.
`installed_check` is false in the live preview, and no live `--update --write`
was run. The earlier installed migration/no-op evidence above belongs solely
to the disposable rehearsal copy. The CLI preview describes the already
prepared v1 source; this separate reconciliation log records its31 approved
manual changes and before/after source identities.

V2-03 is now complete. Its own final bookkeeping moves exactly one actually
completed review requirement to implemented and appends the actual verification
record; that expected bookkeeping delta is separate from the31 metadata edits.
Older audit documents retain their original proposal snapshots, with a follow-up
link here so pending-at-review statements are not mistaken for current status.

## Next boundary: V2-10

Live migration still requires the separate V2-10 coordinated cutover window,
recoverable agreed baseline and explicit write authorization. This approval
covered v1 preparation only. The JSON therefore retains
`production_cutover_authorized: false`. Refresh the inventory/report at that
cutover, preserving the approved dispositions and any separately reviewed later
work. No commit, native compiler change or independent MD/BUG lifecycle mutation
was performed as part of this metadata preparation.
