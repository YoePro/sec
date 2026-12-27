# Independent bug-reference validation

V2-07 treats `bugs` exclusively as references to the independent tracker.
The canonical authority is `bug-reports/index.yaml`; its lifecycle remains
owned by [the bug tracker](../../bug-reports/README.md).

```bash
yamlstatus check -dir V2_LEDGER -bugs
yamlstatus check -dir V2_LEDGER -bugs -json
```

This explicit audit requires a registered schema-v2 workspace. It validates
complete workspace integrity first, then reads the tracker below the ledger
directory's parent (the repository root). Ordinary `check` and all existing v1
read commands retain their behavior. The live v1 ledger is not migrated.
`check -json` requires `-bugs`; `help check` shows these options.

## Authority and reference states

| Authority | Meaning | Reference result |
| --- | --- | --- |
| available | Stable readable schema-1 registry with a reports list and unique canonical bug IDs | `verified` if the exact ID exists; otherwise `broken` |
| unavailable | Missing root/file, unreadable or nonregular file, unsafe symlink path, or unstable read | `unverifiable` |
| invalid | Malformed/multiple YAML documents, ambiguous keys/aliases, unsupported/wrongly typed schema, malformed report/ID, duplicate ID | `unverifiable` |

A malformed registry exposes no partial set of verified identities. An unknown
ID is confirmed broken only against available, valid authoritative identity
data. A missing registry never means that referenced bugs are fixed, nonexistent
or valid. The command prints its complete reference report and exits nonzero
unless the authority is available and every reference is verified, including
when an invalid/unavailable authority accompanies an empty reference set.
Cancellation and invalid governance abort without a reference report.

This adapter deliberately validates the existing **identity projection**:
integer `schema_version: 1`, a `reports` sequence of mappings, and each required
`id` matching `BUG-[0-9]{6}`, unique across all reports. Other tracker metadata,
including open/fixed state, severity, report paths, reproduction and fix evidence,
remains tracker-owned and is neither reclassified nor certified here. Both open
and fixed bug IDs remain valid references. Unknown tracker metadata is retained
by its owner; this adapter never rewrites it or applies the governance point
schema to bug records.

## Coverage and output

Only the canonical `bugs` lists of integrations and points are checked. Every
point state and both compiler/library scopes participate. Narrative notes,
correction links, historical findings and audit IDs never become bugs through
text matching. Bug references do not imply hard dependencies, readiness,
missing decisions or implementation completion.

JSON report schema 1 identifies governance schema 2 and coverage
`workspace-bug-references-only`. It contains:

- `verified`: true only for available authority and no broken references;
- `authority`: registry-relative file, explicit state, sorted known IDs and
  an optional source-located diagnostic;
- `references`: deterministic source-order occurrences with string bug ID,
  ledger-relative file, original YAML line/field, integration, optional point ID,
  actual implementation scope and verification state;
- numeric `verified_references`, `broken_references` and
  `unverifiable_references` totals.

Repeated references at different source locations are distinct occurrences.
Plain output presents the same states, locations and counts. Writer errors
propagate. Filesystem failures are summarized without expanding private root
paths into shareable reports.

## Shared engine and safety

`internal/governance.ReadBugRegistry(ctx, repositoryRoot)` produces an immutable
identity registry from one stable regular-file snapshot, rejecting symlink
components and retaining explicit invalid/unavailable states. `Snapshot()`
returns a detached view. No report Markdown or correction file is read.

`CheckWorkspaceBugReferences(ctx, discovery, registry)` reuses complete shared
workspace validation before collecting canonical references. Its report is
detached; nil/zero authority remains explicitly unavailable. Invalid/mixed
workspace data cannot yield a partial reference certificate. Reports describe
the captured workspace and external-authority snapshots; they do not promise
coordination with noncooperating tracker editors after the read.

No API creates, edits, closes, prioritizes or moves bug records. Ledger and
tracker bytes remain unchanged. The shared workspace read protocol may create
operational lock guards, excluded from ledger discovery. Decision administration,
archive transfer, readiness/claims, v2 editing and production migration retain
their separate owners.

Regression evidence: `internal/governance/bug_references_test.go` and
`cmd/yamlstatus/bug_references_test.go`, together with shared integrity and
existing v1/Y01/Y14 compatibility suites.
