# V2-03 — prose, scalar and metadata disposition review

Follow-up 2026-12-29: the owner approved the consolidated v1 preparation, which
was applied and validated. See the [completed reconciliation](yamlstatus-v2-reconciliation.md).
This document retains its original review-time snapshot and dispositions.


Read-only review on 2026-12-29 for `governance.yamlstatus-v2-03-inventory`.
This closes review and preparation of narrow corrections. It approves no
source edit and applies none. Production cutover and owner approval remain open.

Authority: [schema §§2.1, 11.2–11.8 and 12](governance-schema-v2.md) and
[implementation plan V2-03](yamlstatus-v2-implementation-plan.md).

## Snapshot and complete type inventory

Current Git reference: `666435d7a80d2d578c3e1816d67bc035960e072f`.
Index SHA-256: `29201e982726517e8a9a1a299a2f8b1ebfb55bdcb69a71e69f70e9bbb603c934`.
The [machine review](yamlstatus-v2-metadata-review.json) stores all 46 registered
source hashes, source/report provenance, every reviewed special case, typed
date and revision facts, and exact before/after correction proposals. Its
snapshot precedes this review bookkeeping. Changes after capture require fresh
hashes and review rather than silently reusing these proposals.

The shared-reader report covers 360 integrations and all 95 mapped integration
field names. Independently walking every tagged field value, including nested
records and point-list content, found:

| Scalar tag | Occurrences |
|---|---:|
| `!!bool` | 3 |
| `!!int` | 1 |
| `!!null` | 3 |
| `!!str` | 31,490 |

Every nontext scalar is reviewed below; there are no additional floating-point,
timestamp or unclassified scalar tags. This does not reinterpret arbitrary prose
as a date, number, version or reference. Mandatory numeric index/header schema
versions remain numeric under their own closed document contract.

All 546 observed text values in the canonical integration date-field families
were checked as real Gregorian YYYY-MM-DD values. Unknown dates remain unknown,
and boolean confirmations do not become dates. Textual document revisions remain
document revisions, not Sec versions. Git abbreviations and tool descriptions
remain exact text. Index provenance and fragment shapes were independently
inventoried in the [workspace audit](yamlstatus-v2-workspace-inventory.md).

## Three prose mappings — exact quote-only proposals

All three fields are sequences of prose under the explicit canonical map.
Each offending member is exactly one textual key and one textual value, split
at an unquoted colon-space. It is not a designed metadata record: these fields
define no such key, ID or object shape. The narrow candidate is the exact
decoded key, colon-space and decoded value as one quoted string. It preserves
every character of both sides and their order; no field is discarded.

The JSON has source file/owner/field/position, original tagged node and digest,
quote-only replacement, destination and unchanged work-point list digest.
Positions there are zero-based; the descriptions below use one-based positions.
No source YAML is rewritten, and a quote-only proposal is not approval of any
broader semantic reading of historical prose.

### 1. `control_flow.yaml` — `frontend.match-termination-consistency`

Field `governance_reconciliation`, list position 5.
Canonical destination: `reconciliations[kind=governance].description`.

Proposed quoted scalar (JSON string syntax is also valid YAML):

```yaml
"The earlier partial reconciliation is superseded on 2026-12-10: canonical statement/arm flow and verified CFG now agree across return, reachability, cleanup, Semantic IR and lowering consumers. General match feature and ownership/physical-cleanup extensions retain their existing owners."
```

Historical 2026-12-10 reconciliation prose, preserving its original date and explicit retained ownership boundaries; no new native/conformance verification is claimed.

### 2. `lowering.yaml` — `lowering.sec-mlir-match-cfg`

Field `excluded`, list position 1.
Canonical destination: `specification.excluded`.

Proposed quoted scalar (JSON string syntax is also valid YAML):

```yaml
"general literal and range patterns are not match lowering: canonical match revision 2.0 assigns them to switch (confirmed 2026-11-16)"
```

rules/control-flow/flowcontrol_match.md section31(1),(3),(5): ordinary literal/range value selection belongs to switch/if, distinct from enum variant patterns.

### 3. `types.yaml` — `frontend.temporal-duration`

Field `normative`, list position 3.
Canonical destination: `specification.normative`.

Proposed quoted scalar (JSON string syntax is also valid YAML):

```yaml
"Time quantities convert to duration only through temporal.md § 5 (MD-015): explicitly with duration(q) or duration(q, RoundingMode), or contextually at a duration declaration or argument when proved exact and in the signed 64-bit nanosecond range."
```

**Wording caution:** temporal.md section5.5(1)-(2) restricts contextual materialization to optionally signed quantity literals; already-typed values require a written conversion. Original shorthand can be overread. Quote-only repair preserves it but does not approve that overbroad interpretation.

In particular, temporal.md §5.5(1) includes initialization, assignment and
call/initializer arguments; §5.5(2) permits only optionally signed quantity
literals contextually. Already-typed bindings, parameters and call results
need a written conversion even when representability is proven. This audit
does not preserve an accidental permission for them.

The JSON also supplies an optional canonical wording for separate owner
review. That is explicitly a semantic wording proposal, not silently merged
into the lossless quote-only candidate and not applied to source.

## Seven nontext scalar cases

| Fragment / integration | Field | Source | Disposition |
|---|---|---|---|
| `analysis.yaml` / `analysis.arena-reset-release-dependency-legality` | `/bug_reference` | `!!null null` | Omit the unknown canonical optional field with explicit report accounting. Do not invent false, a date, empty evidence, an ID or a historical assertion. |
| `concurrency_model.yaml` / `concurrency.model-v2` | `/correction_dependency/required` | `!!bool false` | Preserve required=false in corrections.dependency.required; false is a real historical fact, not omission or unknown. |
| `errors_diagnostics.yaml` / `errors.diagnostics` | `/integrated` | `!!bool true` | Preserve explicit boolean confirmation; never invent an audit/integration date or point verification. |
| `errors_diagnostics.yaml` / `errors.diagnostics` | `/audited` | `!!bool true` | Preserve explicit boolean confirmation; never invent an audit/integration date or point verification. |
| `lowering.yaml` / `lowering.interface-views` | `/repository_baseline` | `!!int 7111032` | Propose only quoting exact scalar lexeme 7111032 as text; keep the abbreviation, do not replace it with a new revision or a numeric value. Git resolution corroborates provenance. Owner approval still required. |
| `memory.yaml` / `frontend.arena-value-traits-and-domain-identity` | `/explicit_document_revision` | `!!null null` | Omit the unknown canonical optional field with explicit report accounting. Do not invent false, a date, empty evidence, an ID or a historical assertion. |
| `testing.yaml` / `testing.compiler-verification-v1` | `/integrated` | `!!null null` | Omit the unknown canonical optional field with explicit report accounting. Do not invent false, a date, empty evidence, an ID or a historical assertion. |

The null cases are omission-with-accounting decisions already required by the
canonical contract. Omit an unknown canonical optional field instead of creating
false, an empty evidence object, an ID or a date. The original source null is
still visible in the report. An explicit false is a real fact and is retained.
`audited: true` and `integrated: true` retain boolean confirmation at their
named destinations, without converting them into dated events.

### Numeric-looking Git provenance

`lowering.interface-views` stores `repository_baseline: 7111032` as a YAML
integer, but schema §11.7 requires a textual repository reference. The exact
prefix was verified against local Git:

```text
git rev-parse --verify '7111032^{commit}'
7111032587b9388a1886d52132f26d0ba380bf3a
```

The narrow proposal is `repository_baseline: "7111032"`. It keeps the original
abbreviation, changes only the tag, and does not update the baseline to a new
commit or substitute the full hash into source. Git resolution corroborates
provenance; it is not permission to repair arbitrary numeric metadata. This
fourth quote-only proposal remains pending owner approval.

## Other structured metadata and aliases

All 95 field names reconcile with the explicit §11.2–11.7 table; observed
field-presence counts and revision/provenance values are included in JSON.
Only the three known prose mappings and integer provenance have non-status
conversion diagnostics in this snapshot. No new catch-all/legacy metadata bag
or record-flattening rule is introduced.

Deliberate mappings retain their declared shapes: structured rule/test
requirements, toolchain facts, audit findings, obligations, foundations,
decision references, dependency descriptions, traceability, evidence sections
and reconciliation records. They are not work points or new hard blockers.
Historical audit IDs and correction-document mentions stay separate from
verified BUG identities; the [register audit](yamlstatus-v2-register-audit.md)
owns those authority distinctions. Recorded decision statuses remain context,
not a newly invented archive or decision closure.

Potential scalar aliases were inspected for co-presence: primary document/rule
names; document/primary created, updated and revision fields; the two later-sync
date spellings; and scalar baseline/repository_baseline. None of the eight
inspected pairs co-occurs in an actual owner, so no alias merge is required
or approved. Future conflicting aliases remain a review error. Separate root
`repository_head` and nested baseline provenance are not aliases merely because
their values resemble one another. Lists and duplicate historical evidence
retain order/multiplicity; no deduplication is proposed.

Integration verifications remain command/result history at their original
scope. No command is executed by this review and no missing date, author,
point evidence, expectation or implementation version is fabricated.

## Validation and remaining gate

Independent in-memory checks reverse each three-part prose reconstruction,
check all nontext tag families, validate real text dates, require every field
to have an explicit mapping, check the Git object, and limit each draft delta
to one metadata member/tag. Every point list, identity, state and unrelated
field remains unchanged in each draft. Full source hashes are checked around
the snapshot; artifacts are scanned for private checkout/home roots.

Existing targeted converter tests exercise all 95 field destinations, alternate
nested shapes, true/false/null distinctions, omission accounting, exact scalar
values, conflicting aliases and rejection of the unresolved source forms.
Their actual command/result is recorded in governance verification.

The four drafts are not applied, approved-correction records remain absent,
and the converter still reports 31 blockers (27 status discrepancies plus these
four source cases). Status review is recorded separately in
[its review](yamlstatus-v2-status-review.md). Owner-approved dispositions and the
final reconciliation log remain the last V2-03 requirement. Production write
and installed semantic acceptance remain V2-10. No rulebook semantics, Sec/manual
sources, compiler code or bug/decision lifecycle changed in this audit.
