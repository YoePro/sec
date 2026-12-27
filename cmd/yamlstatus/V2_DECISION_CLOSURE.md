# Transactional full-record decision closure

```bash
# Flags precede the actual decision ID. These confirmations require real review.
yamlstatus md close -resolved -synchronized MD-NNN
yamlstatus md close -resolved -synchronized -json MD-NNN
yamlstatus md close -resolved -synchronized -write MD-NNN
```

This implements normative decision archival from
`governance/governance-schema-v2.md` §7. It does not mark compiler work complete.
`MD-NNN` is a placeholder for an actual reviewed active decision.

## Required review and preview

Both explicit operator confirmations are required:

- `-resolved`: the owning normative decision has actually been reviewed as resolved;
- `-synchronized`: the owning rulebooks and affected governance are synchronized.

They are human/operator attestations, not an automated proof. The tool does not
establish normative correctness by searching prose, interpreting a status word,
or assuming implementation tests settled a language decision. Review and update
the actual authoritative documentation before confirming. The flags never cause
rulebook or compiler changes, invent evidence, or settle an open decision.

The default is read-only preview. It shows unified diffs of both complete
candidate registers and the full moved record in JSON. No register data changes
until `-write`; that operation re-reads and validates under exclusive ownership.
Flags `-dir governance` and `-json` have their existing meanings. `help md` shows
syntax and review requirements.

## Full-record preservation

An exact active ID is removed from `missing-decisions.yaml` and the identical
full source record appended to `implemented-decisions.yaml`. All reviewed fields,
multiline text, references, classification and original stored status are retained.
Attached comments travel with the source node. Every unrelated record and its
ordering, root metadata, authored dates and `last_id` high-water mark retain
their values. No historical dates, authors or implementation versions are added.
YAML layout may change when the two edited documents are encoded; staged typed
validation independently proves the exact intended semantic delta.

Archive membership is normative closure. The original stored status remains a
historical field and is not rewritten into an invented status vocabulary.
Compiler point state/evidence is separate: an archived decision can resolve a
point's decision blocker while that point stays remaining or partial. No point
is completed, reopened, selected or claimed by this command.

If the archive is missing, it is created transactionally with this one known
reviewed record; previously removed history is not reconstructed. Unknown IDs
fail. A known already-archived ID is an idempotent no-op, preserving the existing
record and files; it still requires the explicit review confirmations. Duplicate
identities, malformed registers and unknown metadata fail instead of choosing
an owner or dropping fields.

## Shared engine and failure semantics

`PreviewDecisionClosure(request)` on validated `DecisionRegisters` returns the
detached full record, original source and candidate changes. The request carries
both review confirmations. No mutation occurs in this method.

`WorkspaceLease.StageDecisionClosure(ctx, request)` requires an unused exclusive
lease affecting exactly both registers. Both source files participate in input
fingerprints and candidate validation. The shared YAML encoder is also used by
point allocation; no second serializer/transaction protocol is introduced.

The shared staging/publication engine rechecks source identity, mode, time,
bytes and destination absence, validates actual closed candidates and installed
data, and enforces the full-record semantic preservation check. Cooperating
readers retain one compatible lease and cannot observe a record absent from both
files or duplicated across half-published files.

Precommit failures roll back both files. Conflicting external edits and foreign
archive destinations are preserved and reported. Postcommit cleanup or uncertain
commit errors retain existing journal/recovery semantics: use `lock status` and
`lock recover`; do not reinterpret a committed cleanup error as failed closure.
A lost acknowledgement can be retried after safe recovery without duplicating
an archived record. Existing platform durability limits of the shared transaction
engine apply; noncooperating editors and other checkouts are not coordinated.

## Output and acceptance

JSON schema 1 identifies preview/write mode, exact ID, `already_archived`, the
full record and portable per-file unified `diffs`. Internal byte snapshots are
not independently persisted as history. Plain output presents the same diff and
states explicitly that compiler completion is not asserted. Writer errors
propagate; successful mutation is not rolled back merely because output fails.

V2-07 regression acceptance now covers:

| Requirement | Evidence |
| --- | --- |
| Existing `-md` compatibility | `md_references_test.go`, `md_archive_test.go`, isolated old/new CLI comparisons |
| Active/archive/unknown identities, duplicate source IDs | `decision_register_test.go`, `decision_blockers_test.go` |
| Complete payload and comments, preview/abort/commit/retry | `decision_close_test.go`, `md_close_test.go` |
| Between-file/installed validation rollback and reader exclusion | `decision_close_test.go`, shared transaction/recovery suites |
| Blocker resolution versus unchanged compiler completion/history | `decision_blockers_test.go`, closure-to-blocker integration test |
| Missing/invalid independent bug authority | `bug_references_test.go` in engine and CLI |

This matrix completes the intact combined regression point. [The MD administration namespace](V2_MD_COMMANDS.md) completes the other
V2-07 requirement for list/show/add/edit/refs/check. Production
migration and the ready-work scheduler retain their separate owners.
