# Explicit decision blockers and historical context

```bash
yamlstatus check -dir V2_LEDGER -decisions
yamlstatus check -dir V2_LEDGER -decisions -json
```

This opt-in v2 audit resolves only point `blocked_by_decisions` references
against the actual active and archived decision registers. It checks every
canonical state and compiler/library scope after complete workspace integrity
validation. The live v1 ledger is not migrated. Ordinary `check`, the separate
`check -bugs` mode and existing v1 reports retain their behavior. The two optional
audit modes cannot be combined. `check -json` requires one of them.

## Exact membership and blocker resolution

| Lookup | Source | Explicit blocker |
| --- | --- | --- |
| active | Exact ID in `missing-decisions.yaml` | Unresolved; remains blocked on that decision |
| archived | Exact ID in `implemented-decisions.yaml` | Resolved |
| unknown | Exact ID absent from both available sources, or absent from active with missing archive history | Unresolved; absence never implies closure |

Register membership determines resolution. Stored `status` and prose remain
historical source facts: even a status word saying “closed” in the active file
does not archive a record, and the original status in an archived record does
not move it back. Lookup returns the full detached record and its source location
when known. Invalid IDs and unavailable/invalid active authority fail explicitly.
Duplicate IDs within or across registers fail rather than choosing an owner.

A missing archive is reported as `archive_present: false`; it never becomes an
empty authoritative history. IDs absent from active stay unknown in that case.
An existing malformed/unreadable archive aborts the audit. Missing historical
payloads are never manufactured.

Known active IDs are valid references, so `check -decisions` succeeds while
reporting their unresolved blockers. Unknown IDs produce a complete reference
report and a nonzero exit. These are separate facts:

- `references_valid`: every explicit reference has a known active/archive ID;
- `all_blockers_resolved`: every explicit reference resolves to the archive;
- `readiness_evaluated`: always false in this audit.

An empty explicit reference set is vacuously resolved. None of these facts
says a point is ready: hard dependencies, versions, claims and state eligibility
belong to V2-08. Implemented points retain their state and evidence even if they
still carry unresolved references; the audit does not reopen or edit them.

## Historical references stay separate

`design_decisions.references` is contextual metadata. The report retains its
verbatim `id`, optional `subject` and `recorded_status` with source location in
`historical_references`. Those IDs may be historical labels outside current MD
syntax; they are not promoted to canonical blockers or checked for existence.
No historical status overrides current register membership. Descriptive notes,
source records and all point lists remain unchanged.

## Shared engine and coherent snapshots

`DecisionRegisters.Lookup(id)` uses the validated independent register pair.
It returns exact `active`, `archived` or `unknown` membership, preserving the
full record as a detached copy. Nil/unvalidated contexts and malformed lookup
IDs are errors, never guessed unknown/closed states.

`CheckWorkspaceDecisionBlockers(ctx, discovery, registers)` operates on complete
immutable inputs, reusing workspace integrity and the same lookup method.
Mutation/readiness consumers must supply coherent snapshots themselves.

`CheckV2WorkspaceDecisionBlockers(ctx, ledgerDir)` is the CLI entry: it captures
the registered workspace and both registers under **one compatible reader
lease**. Cooperating multi-file writers cannot publish between the workspace
and decision reads. Cancellation, malformed/mixed workspace data, missing active
authority and corrupt/duplicate register data return no partial report. As with
the shared transaction protocol, this does not promise coordination with editors
that ignore the lock or with other checkouts.

No register, fragment, historical metadata or compiler state is rewritten.
Operational read guards may be created; they are excluded from ledger inputs.

## Output contract

JSON schema 1 identifies governance schema 2 and coverage
`workspace-decision-blockers-only`. It includes the three explicit facts above,
archive presence, numeric active/archived/unknown/unresolved reference counts,
unique point count with unresolved references, `blockers` and the separate
`historical_references` array. Empty arrays remain arrays.

Each blocker includes point identity, canonical state, implementation scope,
original YAML file/line/field, integration, decision lookup and unresolved flag.
Counts describe reference occurrences across every point state; repeated
references do not multiply the unique point count. Source order is deterministic.
Plain output presents the same membership, status, history and counts, labeling
history as context only and readiness as unevaluated. Writer errors propagate.

Tests: `internal/governance/decision_blockers_test.go` and
`cmd/yamlstatus/decision_blockers_test.go`, together with the existing paired
register, workspace integrity and v1/legacy-MD compatibility suites.
