# V2-03 — decision and bug register reconciliation

Read-only review on 2026-12-26 for
`governance.yamlstatus-v2-03-inventory`. Baseline HEAD:
`d97ea8fb67f9d09ef7c29f1af589be365b96ca11`, including the current uncommitted
register contents identified below. This closes only the register-contract
inspection point. It does not approve data corrections, create an archive,
close decisions/bugs, or complete the other V2-03 reconciliation work.

Authority: [schema contract §7 and §11](governance-schema-v2.md) and
[implementation plan V2-03/V2-07](yamlstatus-v2-implementation-plan.md).
Counts describe this snapshot, not constants for an adapter or migration.

## Sources and snapshot identity

| Source | SHA-256 |
|---|---|
| `missing-decisions.yaml` | `3776df214e307f2ca9fa39a8a7bdea9293afe37c3cd6176074c27af38534e32a` |
| `bug-reports/index.yaml` | `11575438678d623903886b7d628354d8f50ed67cdfe16b1ddb3cd0197d493d95` |
| `bug-reports/README.md` | `e83ca2167ea70b7f72b4dd0c1fa2c55ddd8301275c7532b762cf53c122654155` |
| `cmd/yamlstatus/md_references.go` | `c1c2eb37624af83747c8f0a1a4cce748eb81e09a9a6b0d410d2600236f2cb158` |
| `internal/governance/identity_v2.go` | `7edeab158de3bb9256ecf151819b097b8f0193eb7c64007e85f61b3648fd16f8` |

The audit parsed each register as one YAML document, checked duplicate mapping
keys and IDs, inventoried node types and field presence, checked ID grammars,
and checked every indexed report path. It inspected registered governance
references and existing consumer code. It did not execute the broad `-md`
source scan, read Sec library sources, reinterpret report contents as verified
compiler behavior, or change any reviewed record.

## Decision register

**2026-12-29 compatibility update:** current active records additionally carry
optional `version` SemVer metadata (observed 0.1.1, 0.1.6, 0.1.30, 0.1.60,
0.1.61 and 0.5.0). The reader preserves this field as authored decision metadata;
it does not become a work-point target, change register membership or imply
closure. Older records without it remain valid. This follows schema §7's actual
register preservation contract. The historical inventory below is unchanged.


The actual active path is repository-root `missing-decisions.yaml`, schema 1.
Root fields and observed types:

| Field | Type / recorded value |
|---|---|
| `schema_version` | integer, `1` |
| `updated` | text, `2026-12-22` |
| `last_id` | text, `MD-169` |
| `purpose` | text |
| `classification_scale` | mapping of classification names to explanatory text |
| `decisions` | sequence of mappings |

There are 29 records, all with the stored status `open`. Every current record
has `id`, `area`, `description`, `classification` and `status` as text, plus
`rulebooks` as a sequence of text. No other record fields occur in this snapshot.
Descriptions are meaningful multiline content; preserve them exactly. This is
an observed vocabulary, not permission to discard fields introduced later.

IDs match the existing `^MD-[0-9]{3,}$` grammar. There are no duplicate or
malformed IDs. The present IDs range from MD-010 to MD-169 with gaps. Preserve
the independent `last_id` high-water mark; do not recreate or recycle missing
IDs from the currently present maximum or gap positions.

Classification counts are blocking 1, constraining 11, localized 15 and
architectural 2. **Review finding:** `architectural` occurs on MD-101 and MD-108
but is absent from `classification_scale`, which describes only the first
three values. Preserve the observed strings and payloads; a future adapter
must not silently relabel or reject those two records using an assumed
three-value enum. Vocabulary reconciliation remains a separate reviewed edit.
Stored status is also distinct from prose containing an already-made decision
or implementation work: this audit neither resolves nor closes either record.

### Archive and existing consumer boundary

`implemented-decisions.yaml` **does not exist** at this baseline. The v2 contract
requires that full-record archive, and V2-07 owns introducing it. There is no
current archive schema or historical full-record inventory to infer from an
empty/absent file. Do not fabricate old payloads, dates or authors, create an
empty archive as proof of recovered history, or label an absent ID as closed.

`decisionLedgerIDs` in `cmd/yamlstatus/md_references.go` currently reads only
`missing-decisions.yaml`, validates ID syntax/uniqueness and returns membership.
Its `-md closed` wording scan is explicitly advisory. It is not authoritative
archive lookup, normative closure, or a compiler-completion check. V2-07 must
adapt this boundary to the two actual registers and distinguish unavailable
history/unknown IDs from verified archived decisions.

The contextual `decision_dependencies` on `concurrency.runtime-model-v1`
preserve MD-128, MD-129 and MD-133 with recorded status
`decided-implementation-pending`; these IDs are absent from the current active
register. Preserve that historical context in
`design_decisions.references[].recorded_status`, as §11.4 specifies. Do not
promote it to a new point-level hard blocker or invent an archive entry from it.

## Independent bug register

The authoritative index is `bug-reports/index.yaml`, schema 1; ownership and
lifecycle are documented in `bug-reports/README.md`. Root fields are
`schema_version` (integer), `purpose` (text), `status_values` (mapping) and
`reports` (sequence of mappings). It is not an implementation fragment.

The snapshot contains 84 unique valid IDs, BUG-000001 through BUG-000084:
20 open and 64 fixed. IDs use the tracker's fixed-width `BUG-000001` grammar,
not point prefixes/counters or MD numbering. All 84 report references resolve
relative to `bug-reports/`; open/fixed entries match their corresponding report
directory in this snapshot. No bug status was independently re-triaged here.

| Observed record field | YAML type | Records containing it |
|---|---|---:|
| `id`, `title`, `status`, `severity`, `kind`, `reported`, `report`, `area`, `evidence` | text | 84 each |
| `rulebooks`, `governance` | sequence of text | 84 each |
| `source_id` | text | 23 |
| `existing_tracking` | text | 4 |
| `fixed` | text | 46 |
| `resolution` | text | 53 |
| `regression_tests` | sequence of text | 48 |
| `verification` | text | 6 |

The six `verification` values are plain text, **not** governance
`Verification[]` records. The 64 fixed records include 18 without a `fixed`
date, 12 without `resolution`, and 18 without `regression_tests`. Preserve
historical omissions; this inspection does not manufacture evidence/dates or
retroactively reopen those bugs.

Conversely, open BUG-000051 already has `resolution` and `regression_tests`,
and open BUG-000079 has `regression_tests`. The presence of those fields does
not override the indexed status. All recorded `reported` and `fixed` values
are text containing valid calendar dates at this baseline.

Imported audits may have several indexed BUG IDs sharing one report file.
`source_id` preserves the audit's contextual finding ID; it is not the global
bug ID. The five shared-report groups comprise the names/scopes, lexical,
grammar, attributes and LSP imported audits. Neither shared filenames nor
audit source IDs authorize deduplication or automatic renumbering.

### Governance reference dispositions

Current registered fragments contain 33 `bug_reference` text values:
four real BUG IDs and 29 correction-document mentions, plus one null field.
This agrees with the specific historical register-boundary finding in §11.8;
it is not a reconciliation of the missing full historical inventory.

| Source integration | Verified BUG ID | Tracker state |
|---|---|---|
| `frontend.spread-validity-and-ownership` | BUG-000031 | fixed |
| `frontend.union-constructor-value-semantics` | BUG-000035 | fixed |
| `frontend.union-constructor-value-semantics` | BUG-000036 | fixed |
| `tooling.formatter-v2` | BUG-000030 | fixed |

All four have existing `fixed/` report files and the same owning integration in
the bug index. Their approved migration destination is `bugs`, retaining their
IDs regardless of fixed status. The 29 historical `.md` mentions, for example
`correction26.md` on `frontend.dynamic-array-semantic-identity`, belong in
`corrections.references` with exact original spelling and order. They are not
unknown bugs and need not be renamed to current archive paths by guesswork.

The null `bug_reference` on
`analysis.arena-reset-release-dependency-legality` means unavailable historical
information: omit it with a migration report entry, not an empty bug record.

Eight `identified_bugs` records remain contextual audit findings: three on
`concurrency.scheduling-v2`, four on `concurrency.thread-local-v2` and one on
`testing.compiler-verification-v1`. Preserve their IDs, severity, description,
optional owner and evidence under `audit.findings`. Even an ID containing the
word `bug` does not become a registered BUG ID. Their presence does not create
work points, archive decisions, or authorize creating/closing tracker entries.

## Reconciliation disposition

Before/after register values are identical: no source correction, status
transition, archive creation or reference rewrite was performed. The owning
V2-03 register-inspection obligation is complete; its results are inputs for
V2-07 and the separately reviewed migration. The missing archive, unsupported
classification assumption and incomplete historical bug metadata are explicit
constraints, not invented replacement data. The other V2-03 obligations—full
inventory comparison, integration status disagreements, ambiguous prose/types,
substantive comments and approved data edits—remain open. No new permanent
repair command or register adapter was introduced by this audit.
