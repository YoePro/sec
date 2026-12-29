# Explicit v1-to-v2 migration

> Historical implementation record. The owner accepted the installed migration;
> the one-time converter and its executable interfaces are retired. The examples
> below describe the completed operation, not current commands. See
> [accepted cleanup](../../governance/yamlstatus-v2-cleanup.md) and its manifest.


`yamlstatus --update` plans the complete registry; `--update --write` applies
that plan through the permanent workspace transaction/recovery engine. It does
not implement a second writer, repair source anomalies, or authorize a live
cutover. The contract is governance/governance-schema-v2.md §§9–12 and plan V2-09.
The production cutover and owner acceptance remain V2-10.

```sh
bin/yamlstatus --update -json > "$MIGRATION_PREVIEW"
# Only in an authorized cutover window after reviewing the fresh preview:
bin/yamlstatus --update --write --keep-bak -json > "$MIGRATION_RESULT"
```

`-dir` accepts a ledger directory or checkout root. `-repo-ref REF` supplies a
portable repository reference for non-Git fixtures; otherwise current Git HEAD
is recorded. Source hashes also identify uncommitted data. Flags may use one or
two dashes. Migration rejects selection/statistics/repair options, including
scoped fragments: index and every compiler/library registration are one update.
`--write` and `--keep-bak` have no standalone root-command meaning; keep-bak
requires write. Ordinary readers/editors never migrate implicitly.

## Preview and publication

Preview holds a shared lease, snapshots exact index/registered sources and bug
reference authority, composes the existing point/envelope/body converter and
semantic report, checks actual physical inventory, and rechecks source identity,
permissions, times and bytes. Absent authority is guarded too, including a
missing tracker directory. It creates no candidate siblings or backups. The
semantic report masks known checkout/home prefixes as documented in
[MIGRATION_REPORT.md](MIGRATION_REPORT.md); raw YAML source/diffs are not printed.

The write path reacquires exclusive ownership and replans. The source fingerprint
must match the just-reviewed preview. All changed paths must exactly match the
writer's affected set. Staging guards the full inputs, actual inventory and exact
reviewed output. Closed local/global validation runs on staged and installed
bytes. A valid schema with a changed task or metadata value is still rejected.
All replacements participate in one journaled logical transaction, including
library fragments and index counters. Existing backup collisions fail safely.

Before commit, errors restore originals or leave explicit recovery evidence if
rollback cannot finish. After durable commit, cleanup errors retain committed
outputs and recovery evidence; they do not authorize a retry/rollback. Use the
existing `yamlstatus lock status` / `lock recover` commands to inspect and recover,
never delete lock artifacts manually. `--keep-bak` retains exact original bytes;
backups are excluded from fragment discovery.

A complete, explicit, valid schema-v2 workspace is a no-op, including with write.
It is fully checked before that result: mixed schemas, inherited-only fragment
versions, unknown/missing files and global identity errors cannot hide behind an
"already migrated" response. No IDs, history or counters are allocated again.

## Retained backups and subsequent edits

Ordinary publication requires its protocol backup destination to be absent.
A retained `fragment.yaml.bak` from cutover therefore blocks another write to
that fragment. Preserve the exact data in the owner's Git-ignored backup folder:
with writers stopped and no unresolved transaction, verify retained bytes
against the backup manifest and relocate the extra protocol siblings there
under exclusive filesystem coordination. Do not delete the originals to bypass
recovery. The installed cutover report records the actual retained location.

This relocation changes no canonical ledger bytes and does not authorize
converter removal or stand in for final migration acceptance.

## JSON result and errors

`-json` writes one structured result with numeric `schema_version: 1`, kind
`governance-migration-update`, `preview` and `publication`.

- Preview: `unchanged`, source/authority `snapshot_id`, and full semantic `report`
  for v1. Candidate/original source byte arrays are deliberately not serialized.
- Publication uses the shared `committed`, `rolled_back`, `commit_uncertain`,
  `cleanup_pending` and `recovery_required` flags.
- Blocked source conversion prints its diagnostic report and exits nonzero;
  it never returns replacement documents or guesses a source correction.
- `report.coverage.installed_check` becomes true only after acknowledged durable
  commit. A successful dry-run does not claim installed validation.
- A valid v2 no-op has no migration report and no committed publication.

Text prints the reconciliation summary before any write, then the commit result.
JSON prints one final result. An output failure is an error; if it occurs after
commit, inspect the lock/workspace before retrying rather than assuming no write.
Neither an automatic preview nor a command flag grants owner cutover approval.

## Verification and removal boundary

The temporary `migration_*` files contain conversion policy, orchestration,
semantic reporting and tests. The permanent version readers, global checker,
lock, journal, staging, rollback and recovery are reused unchanged. Remove the
one-time layer only after V2-10 owner acceptance and the V2-11 cleanup gate.

Tests exercise all 95 field destinations and observed nested alternatives,
independently compare every original task/state/legacy identity and historical
verification in installed fixtures, reject malformed/ambiguous inputs, prove
repeat previews and second-run no-op, and validate actual installed bytes through
`yamlstatus check`. Negative cases include authority changes/creation, unrelated
source changes, inventory changes, stale previews, backup collisions, edited
candidate values and installed validation failure. Linux subprocess tests kill
publication after each index/compiler/library backup and install and after
commit, then exercise the common recovery engine. The broader permanent engine
suite covers staging/cleanup failures and interrupted rollback.

Explicit read-only rehearsal against current registered governance:

```sh
SEC_GOVERNANCE_REHEARSAL="$SEC_CHECKOUT/governance" \
  go test ./internal/governance -run TestMigrationAcceptanceCurrentWorkspaceReadOnly -count=1 -v
```

It independently counts each actual owner/state/verification and matches every
source location to the report's identity map. Existing source discrepancies stay
blocked, with unknown after-values and no installed claim. Passing this diagnostic
rehearsal and synthetic acceptance tests is V2-09 tooling verification; it is not
successful production conversion or the owner's V2-10 semantic acceptance.
