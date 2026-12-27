# MD administration commands

The complete V2-07 namespace uses the shared independent schema-1 decision
register engine. Authority: `governance/governance-schema-v2.md` §7 and the
[reviewed register contract](../../governance/yamlstatus-v2-register-audit.md).
The canonical governance ledger may still be v1; no production migration is
performed by these commands.

```bash
yamlstatus md list -json
yamlstatus md list -archive -json
yamlstatus md show -json MD-NNN
yamlstatus md show -archive MD-NNN
yamlstatus md refs -json MD-NNN
yamlstatus md refs -archive MD-NNN
yamlstatus md check -json
yamlstatus md add -record new-decision.yaml
yamlstatus md add -record new-decision.yaml -write
yamlstatus md edit -record replacement.yaml MD-NNN
yamlstatus md edit -record replacement.yaml -write MD-NNN
```

Flags follow the operation and precede positional IDs. `-dir` selects the
ledger directory; register paths stay below its parent. `-json` supplies
structured output. `help md` shows all commands, including the separately
documented [archive initialization](V2_DECISION_REGISTERS.md) and
[transactional closure](V2_DECISION_CLOSURE.md). `MD-NNN` is an ID placeholder.

## Reads and explicit history

`list` retains authored order and defaults to active records. `show` defaults
to an exact active ID; a known archived ID tells the caller to use `-archive`.
An explicit archive view never silently returns active data. Missing archive
history fails an archive query instead of presenting a fabricated empty list.
Both registers are schema-validated and checked for duplicate IDs before any
view is returned, even if a duplicate lies outside the requested view.

`check` validates the paired register schema and identity contract. It reports
numeric active/archive counts, archive presence and `complete`; missing archive
history produces `complete: false` and a nonzero exit. Malformed, unreadable or
duplicate data fails with source diagnostics and no success report. This is
`decision-registers-only` coverage, not compiler or full-workspace validation.

`refs` combines a validated exact identity lookup with the shared text scanner
used by the existing `-md` audit. Known archived records require `-archive`.
A well-formed unknown ID remains searchable and is explicitly `unknown`, never
active or closed by absence. Its view is `unknown` and no record is fabricated.
An explicitly requested but unavailable archive still fails.

The scanner searches the existing source universe: selected governance, rules,
rulebook status and Go/Sec source text, with generated/dependency directories,
symlinks and binary content excluded as before. Paths and Unicode positions
are deterministic and portable. It does not interpret prose as canonical
blockers or a normative decision. The new report labels reference coverage
`textual-occurrences-only`; `check -decisions` is the canonical blocker audit.
Text scanning is not a coherent whole-repository transaction certificate.

The old `-md ID` / `-md closed` output and advisory semantics stay unchanged.
Its active-ID projection still accepts legacy minimal records. Text occurrence
positioning and MD scanning now live in `internal/governance`; CLI aliases and
wrappers preserve existing JSON shapes and diagnostic-audit callers.

## Complete authored records and monotonic identity

`-record FILE` is one full record, not a whole register or an arbitrary patch:

```yaml
id: MD-901
area: example-area
rulebooks:
  - rules/example.md
description: >-
  Describe the unresolved normative choice without deciding it here.
classification: localized
status: open
```

Use a real new ID selected after reviewing the actual register; the example ID
is illustrative, not the next ID for this project. The parser rejects missing,
malformed or unknown fields. Classification and status retain the reviewed
text vocabulary; they are not guessed enums or automatic closure instructions.

`add` requires an existing reviewed active `last_id`, and an explicit ID whose
unbounded numeric suffix advances every stored high-water marker and known
identity across both registers. Gaps and numeric padding cannot recycle an
issued serial. Missing high-water metadata is never inferred from present IDs;
no automatic repair, renumbering or unseen-history guarantee is promised.
The real authored event appends the record and advances only active `last_id`
to that exact ID. Other headers/dates and archived data retain their values.
Separate checkouts still require identity coordination and merge validation.

`edit` requires an existing active ID identical to the record's ID. It changes
only deliberately changed fields. Unchanged nodes/comments/styles and matching
reference nodes are retained. Other records, ordering, root metadata and the
archive stay unchanged. Identical input is a no-op. Editing a status word does
not move a record or resolve a blocker; use reviewed `md close` for closure.
Archived history cannot be rewritten through `edit`.

## Preview, transaction and output

`add/edit` preview per-file unified diffs by default. `-write` takes an exclusive
shared-engine lease, re-reads both inputs, revalidates the intended typed delta
and publishes through the same staging/journal/rollback/recovery engine as
closure. Only active data belongs to their write set; the archive remains a
guarded input, including its absence. It is never needlessly rewritten.
Source identity, mode, time, bytes and late destinations are conflict-checked.
Installed failure rolls back; foreign edits are preserved. Commit/cleanup
uncertainty retains existing `lock status/recover` semantics.

Read JSON schema 1 identifies coverage, view, archive presence and detached full
records with membership/source context; refs adds its textual report. Mutation
JSON identifies operation, exact record/ID, preview mode, unchanged flag and
portable unified diffs. Empty arrays remain arrays. Output errors propagate,
without undoing an already committed mutation merely because printing fails.
No command invents normative resolution, bug lifecycle or compiler completion.

Shared APIs: `DecisionRegisters.List/Show`, `ParseDecisionRecord`,
`PreviewDecisionChange`, `WorkspaceLease.StageDecisionChange`, paired staging,
`FindDecisionTextReferences` and `TextIDOccurrences`. Tests are in
`decision_admin_test.go`, CLI `md_admin_test.go`, and the retained register,
closure, blocker, bug-reference, legacy-MD and diagnostic-audit suites.
