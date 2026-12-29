# yamlstatus

Run from the repository root with `go run ./cmd/yamlstatus`. Use `-help` for
all options. See [IDEAS.md](IDEAS.md) for the other governance commands and
[RULEBOOK_PUBLICATION.md](RULEBOOK_PUBLICATION.md) for rulebook HTML publishing.

## Input directories and status HTML

Read-only report modes accept either the governance directory or a checkout
root containing `governance/index.yaml`, including positional paths and `-dir`.
An index directly in the requested directory takes precedence. An invalid
registry is an error, never a reason to recursively scan unrelated project YAML.
Standalone inputs without a child registry retain their existing behavior.

```sh
bin/yamlstatus --html "$SEC_CHECKOUT" > status.html
```

Shell `>` truncates its target **before** the program runs. A failed invocation
can therefore leave an empty file even though diagnostics were printed to stderr.
For a live report, generate beside the destination and replace only on success:

```sh
report_tmp=$(mktemp "${SEC_STATUS_OUTPUT}.XXXXXX") || exit 1
if bin/yamlstatus --html "$SEC_CHECKOUT" > "$report_tmp" &&
   chmod 644 "$report_tmp" && mv -- "$report_tmp" "$SEC_STATUS_OUTPUT"; then
    :
else
    rm -f -- "$report_tmp"
    exit 1
fi
```

`--html` generates implementation statistics; `books` separately publishes
rulebook pages. Neither operation deploys or reloads a web server.

## Current governance workflow (schema v2)

The production index and all registered fragments use **schema 2** after the
owner-authorized 2026-12-29 cutover. The default target version is **0.1.1**.
See the [installed migration report](../../governance/yamlstatus-v2-cutover-result.md)
and [schema contract](../../governance/governance-schema-v2.md).

```sh
bin/yamlstatus check
bin/yamlstatus --listfiles -json
bin/yamlstatus -detailed -target 0.1.1 -scope all -json
bin/yamlstatus -file governance.yaml
bin/yamlstatus point show GOV-000108
bin/yamlstatus point mark-done -result "PASS: actual point-specific checks" -success -write POINT-ID
```

Use persistent point IDs when completing work; integration status is derived
from its state lists. Read-only commands never migrate data. Compatible
integration/reference edits still use the shared engine; see
[V2_LEGACY_EDITING.md](V2_LEGACY_EDITING.md). V1 standalone compatibility remains
available without weakening validation of the registered v2 workspace.

The temporary converter and full semantic report remain available until final
owner acceptance. A repeat `--update` validates the complete v2 workspace and
returns a no-op. Conversion phase documents describe the completed preparation;
they do not imply that production is still v1 or authorize another migration.

The following sections document individual engine/API boundaries and their
verification history. Narrow model readers still certify only their declared
coverage; CLI commands compose the required workspace/global checks.

V2-03's [register-contract review](../../governance/yamlstatus-v2-register-audit.md)
records the current decision/bug schemas, the absent decision archive, historical
metadata omissions and the distinction between BUG IDs, corrections and audit
findings. It is a read-only reconciliation snapshot, not an adapter or migration.

`internal/governance` now supplies the single-document syntax parser reused by
the CLI's existing document editor/checker, plus a version-aware loader for
typed domain consumers. The loader recognizes explicit schema 1 or 2; only a
fragment may inherit a supplied supported index version. Missing standalone
versions, malformed context, unsupported versions and non-mapping versioned
documents are errors. Its explicit coverage is **syntax-and-version-only**:
it does not itself validate the closed v2 field models, global IDs, dependencies,
readiness or workspace completeness. The syntax loader alone does not authorize v2 mutations; complete-model and
workspace validation remain required.

The model readers build on that loader. `ParseV2Index` validates the closed
index, status descriptions, legacy-migration record and registrations, including
unique paths/prefixes, positive counters and compiler/library scopes. Counters
retain exact values beyond machine integer widths. The path validator is shared
with the v1/Y01 adapter; v2 additionally excludes host-dependent spellings and
the operational-state directory. Index snapshots detach optional records and
registration lists from the defaults used by other consumers.

`ParseV2FragmentHeader` validates the closed fragment root and distinguishes
declared schema/target versions from inherited values. A standalone header
without a target keeps that target unknown. SemVer includes prereleases/build
metadata; historical migration dates must be real calendar dates. Header success
does not validate integration bodies. The coverage labels `index-local-only`
and `fragment-header-only` explicitly exclude workspace discovery, registered
scope resolution for a file, issued-ID checks, dependencies and readiness.
Neither reader migrates data or enables v2 in the CLI.

`ParseV2Fragment` validates the complete local fragment: integrations, all three
mandatory work-point lists and every named metadata object/record in the v2
contract. It rejects unknown fields, wrong scalar and nested sequence types,
nulls, empty placeholder records, invalid IDs and locally ambiguous identities.
Canonical point IDs, legacy IDs and contextual metadata IDs remain distinct;
metadata records never become work points. Dates, SemVer versions, priorities,
notes, comments and verification records have explicit types. Historical missing
dates, authors, expectations, implementation versions and evidence stay absent.
Explicit false facts and meaningful empty lists survive, and returned snapshots
are detached from the validated model.

Its coverage is **fragment-local-only**. Cross-file uniqueness, registered ID
origins and counters, dependency graphs, current decision/bug lookup, readiness
and mutation-time evidence checks require later stages. Successful local reading
does not certify those facts. The complete synthetic example and closed-boundary
tests run alongside the v1 compatibility suite and the production v2 readers.

Existing v1 standalone statistics, legacy input shapes, Y01 index checking and
Y14 listfiles JSON keep their current contracts. Single-document loading now
also rejects a malformed trailing YAML document; a decoder error is never a
successful EOF. The legacy statistics stream reader retains its existing
multiple-document behavior during this stage of the transition.

```sh
go test -race ./internal/governance ./cmd/yamlstatus -count=1
go vet ./internal/governance ./cmd/yamlstatus
```

### V2-02 workspace ownership API

`AcquireWorkspaceRead` and `AcquireWorkspaceWrite` now provide the first
transaction-layer primitive in `internal/governance`, independently of document
schemas. Hold a shared lease through the entire read, or an exclusive lease
through the entire write. Waiting accepts a context for cancellation. Readers
can coexist; writers exclude every other reader or writer, including those in
other cooperating processes. This API is tested on disposable workspaces and is
**not yet wired into the v1 CLI**.

The operational lock path `governance/yamlstatus.lock` is a persistent directory.
Its `guard` file has a stable inode and uses the existing `gofrs/flock` dependency
for OS locks. Neither the directory nor guard is removed on release. Checking
whether the directory exists is never a substitute for acquiring a lease.
Writers publish `owner.json` through an exclusive temporary sibling, file sync,
atomic rename and directory sync. The record includes actual operation, process
ID, unique acquisition token, UTC timestamp, repository-relative affected paths
and initial phase `owned`. Returned owner snapshots are detached. Readers may
create these operational lock artifacts, but never modify ledger documents.

After a killed writer the OS releases its lock, but its persistent owner record
still blocks new reads and writes with `ErrRecoveryRequired`. Torn updates and
unrecognized lock artifacts are preserved and also block access. `Close` releases
only an unchanged ownership record belonging to that lease; a changed phase or
foreign owner requires recovery. A killed shared reader needs no owner recovery.

The ownership API supplies reader/writer coordination. The publication API below
adds multi-file transactions; explicit status/recovery/release commands are
documented below. Do not delete an abandoned lock directory to bypass recovery.
Durability is verified here on Linux with a local filesystem supporting file
and directory sync and same-directory atomic rename; sync/locking errors fail
closed. No guarantee is made for unsupported/network filesystems, uncooperative
editors, separate checkouts or hardware failure. Tests cover live contention,
overlapping reads/writes, process death and preserved operational evidence;
fault and process-death acceptance coverage is summarized below.

### V2-02 candidate staging API

An exclusive lease can now `StageWorkspace` with the full repository-relative
validation input list, explicit replacement/create/delete changes and a required
whole-candidate validator. The repository root is the parent of the locked
ledger directory. Source discovery and schema/cross-file rules belong to the
caller; this schema-independent API does not claim that a caller supplied every
registered source. Include unchanged validation inputs as well as changed paths.
The changed paths must exactly match the lease's affected-file declaration.

Preparation snapshots input existence, bytes, identity, permissions and times;
records input digests and planned sibling/backup paths durably under the lock;
then writes, syncs and closes new temporary siblings with exclusive creation.
Originals stay at their paths. Existing backup/staging artifacts, colliding
destinations, symlinks, special files and escaping paths are refused. New files
require existing parent directories. Replacements retain permission bits; new
files use `0600`.

The validator receives a detached `CandidateWorkspace` containing unchanged
inputs and actual staged bytes, with creations/deletions applied. `Files` is
sorted and `ReadFile` returns copies. Input conflicts and altered temporary
output are checked around validation. Successful preparation records phase
`prepared`; it is not permission to publish indefinitely. `Publish` rechecks
inputs and validation immediately before its first original rename.
`CheckUnchanged` and `Validate` can rerun prepublication checks. Validators use the supplied
candidate and must not reenter staging methods or modify the live workspace.

`Abort` removes only identifiable, unchanged owned temporaries, syncs their
directories and clears the preparation record before allowing lease release.
A failed candidate validation automatically attempts this cleanup. Modified
or foreign output and cleanup errors preserve recovery evidence and block
release. A killed preparation retains a manifest of inputs and prospective
temporaries, allowing later recovery to inspect them without guessing paths.
Neither preparation nor abort renames or restores any original. The APIs remain
disconnected from the v1 CLI and production migration.

### V2-02 publication and commit API

`StagedWorkspace.Publish(ctx, PublishOptions{KeepBackups: false})` revalidates the
candidate, persists a transaction journal inside `owner.json`, syncs originals,
moves originals to `.bak` and installs the staged siblings. Per-file intents,
original/new fingerprints, modes, paths and the keep-backups policy are durable
before their actions. New files and deletions participate in the same journal.
On Linux, same-directory `renameat2(RENAME_NOREPLACE)` prevents overwriting a
backup or destination that appears after preflight. Publication currently fails
closed on other OSes or filesystems lacking this primitive.

The same validator receives the actual installed workspace after all file
changes, with inputs and backups checked around it. Before commit, ordinary
publication/validation failures trigger journaled reverse-order rollback.
Only verified new outputs are removed and original backup inodes are restored;
failed rollback retains the lock, journal and remaining backups for recovery.
The publication API releases ownership after successful rollback.
If the initial prepublication recheck rejects the candidate, no transaction has
started and originals remain untouched; the caller can still `Abort` its staging
lease normally.

After installed validation succeeds, the commit decision is written and synced
before backup deletion. `KeepBackups: true` retains original `.bak` files (the
engine option for the planned `--keep-bak` CLI flag); default cleanup removes
only verified owned backups. No CLI flag or live migration is enabled here.
Cleanup finishes directory syncs and ownership release before reporting full
success. A later transaction refuses retained backups rather than overwriting
them.

Check `PublicationResult` as well as the error:

- `Committed` with no error means the new workspace is durable and cleanup
  finished. Repeated `FinishCleanup` is harmless.
- `RolledBack` means affected originals were restored; the publication error is
  still returned. `RecoveryRequired` indicates unfinished cleanup/rollback.
- `Committed` with `CleanupPending` and `ErrCleanupPending` preserves the new
  data. `FinishCleanup` retries removal/sync/release without any rollback.
- `CommitUncertain` with `RecoveryRequired` means commit acknowledgement was
  interrupted. Neither rollback nor success is guessed; inspect the durable
  journal through `lock recover` instead.

After process death, even a committed journal blocks new readers/writers until
recovery inspects it. Ordinary unlock/abort never discards an active transaction.
Tests inject journal/rename/validation/rollback/cleanup/release failures and kill
publishers after backup, first/last installation, durable commit and backup
removal. These verify logical atomicity for cooperating tools, not power-loss
certification, synchronization of separate checkouts or protection from editors
that ignore the lock.

### V2-02 lock status and recovery commands

```sh
go run ./cmd/yamlstatus lock status -dir governance -json
go run ./cmd/yamlstatus lock recover -dir governance        # preview
go run ./cmd/yamlstatus lock recover -dir governance -write
go run ./cmd/yamlstatus lock release -dir governance        # preview
go run ./cmd/yamlstatus lock release -dir governance -write
go run ./cmd/yamlstatus help lock
```

These commands inspect or recover operational receipts; they do not enable v2
ledger mutation, migrate source data, or retrofit locking onto the v1 editors.
`status` is read-only, creates no missing lock directory/guard, and rejects
`-write`. `recover` and `release` preview by default; `-write` acquires the
existing exclusive guard and repeats every check before acting. All support
`-json`; reports use `schema_version: 1`, numeric process IDs and boolean flags.
Status shows `unlocked`, `active`, `interrupted` or `blocked`, the owner/phase/
affected files when available, and a proposed action or blocking diagnostics.

The kernel lease determines whether a cooperating owner is active. Recorded PID
liveness alone is neither permission to remove a lock nor proof that it is held:
PIDs can be reused. Active readers or writers are never displaced. Status may
show an atomic diagnostic owner snapshot while active; it does not certify the
changing workspace. Preview and actual execution are separate safety checks.

On an interrupted inactive owner, recovery strictly validates the receipt and
reconciles all declared originals, backups and temporaries before mutation:

- An initial untouched `owned` receipt can be released.
- A verified preparation is aborted without changing original data.
- An uncommitted transaction is rolled back, including interrupted rollback.
- A committed transaction finishes its stored cleanup/keep-backups policy;
  committed data is never rolled back, even after an uncertain acknowledgement.

`release` accepts only an untouched initial owner or an already clean lock.
Preparations and transactions require `recover`. The persistent guard inode is
retained after either operation. The shared engine APIs are
`InspectWorkspaceLock`, `RecoverWorkspace` and `ReleaseWorkspaceLock`.

Receipts now persist device/inode identities alongside content, mode and time
fingerprints, including staged outputs. This distinguishes identical-byte
originals and replacements on Linux. Missing identity/provenance, changed or
foreign files, duplicate/unknown receipt fields, invalid paths/versions, missing
commit policy, torn owner updates and unverified partial temporary writes block
automatic recovery. Their evidence stays intact for diagnosis; no paths, dates
or owners are guessed. Older incomplete receipts may therefore be blocked.
The V2-02 acceptance boundary below describes the verified fault coverage;
Linux filesystem/durability limits above still apply.

### V2-02 acceptance boundary

The schema-independent local transaction engine and operational lock commands
are covered by the normal and race-enabled engine/CLI suites. Failure hooks are
private, per-instance test controls; ordinary calls do not enable them.

| Boundary | Evidence in `internal/governance` |
|---|---|
| Shared readers, exclusive writers, contention/cancellation and independent processes | `workspace_lock_test.go`, `workspace_lock_process_test.go` |
| Complete candidate, unchanged inputs, invalid output and conflicting input changes | `workspace_staging_test.go` |
| Staged create/write/mode/sync/close/directory-sync errors, including partial bytes | `TestWorkspaceStagingIOAcceptance` |
| Owner-journal create/write/sync/close/rename/directory-sync errors after partial publication | `TestWorkspaceJournalIOAcceptance` |
| Backup/install failures at every applicable replacement/create/delete path | `TestWorkspaceEveryReplacementFailure` |
| Validation failure and ordinary multi-file rollback | `workspace_transaction_test.go` |
| Interrupted rollback intents, output removal, restore, sync and temporary cleanup, followed by recovery | `TestWorkspaceRollbackFailureRecoveryMatrix` |
| Durable commit, both backup policies, uncertain acknowledgement and retryable backup/owner/root/guard cleanup | `workspace_commit_test.go` |
| Killed publisher after first backup, first/last installation, partial rollback, commit, backup removal and release | `TestWorkspacePublicationProcessDeath` |
| Killed preparation, safe recovery, corrupt/torn/foreign evidence and identical-byte identities | `workspace_staging_process_test.go`, `workspace_recovery_test.go` |
| Public help, status, preview/no-write, JSON, explicit recovery and refusal to steal a live lease | `cmd/yamlstatus/lock_test.go` |

The assertions require restored originals, a durable committed new state, or an
explicit recovery-required result with originals/recovery evidence retained.
An ambiguous torn owner update is deliberately blocked rather than deleted.
Readers cannot observe an in-progress cooperating writer's publication. An
owner marker removed only after durable data/cleanup is not recreated after
process death merely to perform a fictitious recovery.

This closes local V2-02 acceptance. It is not power-loss/storage certification,
cross-checkout coordination, protection against uncooperative editors, v2 global
identity/schema validation, rewiring of ordinary v1 mutations, or approval of
any separately authorized production migration.

### V2-04 registry discovery API

`internal/governance.DiscoverV2Workspace(ctx, ledgerDir)` now reads a required
v2 index and its registered sources under a V2-02 shared lease. It reuses the
closed index model for canonical paths, compiler/library scopes, unique permanent
origin prefixes and exact counters. Missing/malformed/v1 indexes are errors for
this v2-only API; they never fall back to guessed standalone scope. Existing v1
CLI/statistics adapters retain their current behavior.

Discovery compares the regular ledger tree with the registry. Missing registered
files and unregistered YAML candidates produce deterministically ordered file/
field diagnostics and no partial success. Licensing, bug-report directories,
the named decision registers, `.yamlstatus`, `yamlstatus.lock` and protocol
backup/temporary siblings are excluded. Explicit registrations of excluded
roles are also rejected. Arbitrary YAML is not hidden merely because its name
looks temporary or its contents resemble metadata. Registered/candidate YAML
symlinks are refused; directory symlinks are not followed outside the regular
tree. File access is anchored under the ledger root.

Detached snapshots preserve authored index order, exact registered scopes/origin
prefixes and source bytes. Fragment output and warnings follow lexical file
order. Supported explicit v1 fragments under a v2 index are labeled mixed, with
warnings and their actual version; unversioned fragments inherit the index.
Unknown versions fail closed. No scope or prefix is inferred from filenames.

Coverage is **registry-discovery-only**. The result certifies registration
completeness and source syntax/version selection, not local fragment bodies,
global ID/legacy uniqueness, issued-ID counters, origin history, dependencies,
readiness or complete mixed-schema v2 conformance. Those checks remain separate
V2-04 work. Discovery neither allocates IDs nor changes source data; shared-lease
acquisition may create operational lock artifacts. It is tested with actual
half-publication and retained backups. Registered CLI readers compose it with
the later identity, integrity and query layers; discovery alone never migrates data.

### V2-04 global identity validation API

`ValidateWorkspaceIdentities(ctx, discovery)` consumes an immutable complete
`DiscoverV2Workspace` snapshot. It validates each v2 fragment with the existing
closed reader, then checks integration IDs, canonical point IDs and legacy IDs
across every registered fragment, including libraries and all three state lists.
Local and global checks share the same identity accumulator and source-location
collector. No parallel point model or persisted state field is introduced.

A collision returns no partial index. Diagnostics identify the offending file,
line and field and the earlier definition's location. Legacy/canonical alias
conflicts are checked after all files have been collected, so discovery order
cannot hide a later canonical definition. A point may use its own canonical
spelling as a legacy alias; aliases identifying a different point are rejected.
Contextual requirements, audit findings, decisions, bugs and verification
metadata never become work-point identities.

The immutable result offers detached snapshots and separate `Integration`,
`Point` and explicit `Legacy` location queries. There is no implicit fallback
between namespaces. IDs and source spelling remain unchanged; moved origin IDs
and arbitrarily wide canonical suffixes are not renumbered or truncated.
Results describe the discovered snapshot, not subsequent disk/branch changes.

Coverage is **workspace-identities-only**: closed local v2 records and global
identity uniqueness are checked, but origin registration/issued-counter bounds,
dependency graphs, decision/bug lookup, readiness, allocation and historical ID
reuse remain separate validation stages. Mixed-schema discovery is refused with
`ErrIdentityCoverage` rather than treating v1 records as globally checked v2.
Standalone `ParseV2Fragment` keeps its existing **fragment-local-only** coverage;
nil/zero discovery cannot certify global IDs. Existing v1 CLI paths and the live
ledger are unchanged; no v2 CLI query or migration is enabled by this API.

### V2-04 hard dependency graph API

`ValidateWorkspaceDependencies(ctx, discovery)` composes complete local/global
identity validation with hard dependency checks over every registered compiler
and library fragment and all three state lists. It rejects missing canonical
targets, self edges, duplicate edges and cycles, including cycles between files.
Historical integration relationships and contextual requirement, audit, decision
and bug IDs do not become graph edges or targets. Legacy aliases must first be
resolved explicitly by a future mutation command; persisted `depends_on` refers
to canonical point IDs only.

Diagnostics identify the exact dependency member's file, line and field. A cycle
also lists its canonical point IDs and declaration locations. Checks use stable
source order and an iterative traversal for long chains. Failures return no
partial graph. The immutable result offers detached point/edge snapshots and
outgoing `Dependencies(id)` in authored order, distinguishing an isolated point
from an unknown ID. Moved points retain their origin ID; target-version and
state filters never hide an invalid edge or cycle.

Coverage is **workspace-dependencies-only**: local records, global identities
and dependency integrity within the discovered snapshot. Origin/counter bounds,
allocation, decision/bug existence, version conflicts, claims and readiness
remain separate stages. Acyclic graphs, implemented prerequisites or unknown
decision blockers do not certify readiness. Mixed/standalone data is refused
through the identity validator's `ErrIdentityCoverage`. This internal API does
not migrate the live ledger or enable v2 validation in the existing v1 CLI.

### V2-04 origin counter and transition APIs

`ValidateWorkspaceOrigins(ctx, discovery)` composes complete local/global
identity validation with registered-prefix and counter checks. Every canonical
point in every scope/state contributes to its permanent origin's maximum,
including points currently in a different fragment. A counter must be strictly
above that maximum. Decimal comparisons have no machine-word limit, including
numbers beyond six digits or uint64. Unknown prefixes are diagnosed at the point;
counter defects identify the index field and maximum point's source location.
Legacy IDs and contextual metadata do not contribute to issued-ID bounds.

The immutable result provides detached registration/maximum snapshots and
`Origin(id)` for existing canonical points. Registrations retain authored index
order; an empty origin retains its counter and has no invented maximum. Coverage
is **workspace-origins-only**: local records, global identity uniqueness,
registered origins and present-ID counter bounds. Dependency graphs, allocation,
readiness and external registers have separate validation stages. As with other
global v2 APIs, mixed and standalone contexts are refused.

`ValidateOriginTransition(ctx, before, after)` compares two such validated
snapshots. Permanent prefixes identify origins across file renames; canonical
IDs identify surviving points across moves/reopening. Counters cannot decrease,
even after all points disappear, and registrations cannot be removed/retired by
automatic cleanup. Newly appearing IDs below the previous counter are rejected
as reissue of removed IDs or gaps. Surviving points retain permanent legacy IDs,
and a former alias cannot be reassigned to another point in the transition.
The comparison writes nothing and never infers point identity from descriptions.

This comparison proves only the supplied transition, not unseen Git/branch
history or mutation intent. Future mutation commands must compose it with their
operation-specific preservation checks and the shared transaction lock. It does
not itself move/delete/rename points, allocate IDs, enable v2 CLI commands or
migrate the live ledger. An unchanged high counter is preserved, never repaired
downward to the highest remaining point.

### V2-04 transactional canonical ID allocation API

`lease.StagePointAllocation(ctx, PointAllocationRequest{Fragment, IntegrationID,
Description})` requires an unused exclusive `WorkspaceLease`. Its affected files
must be exactly the repository-relative index and destination fragment. It
reuses complete registered discovery under that writer, rather than acquiring
a second read lock. A standalone, mixed, malformed or incomplete workspace is
refused. Existing local/global identities, origin counter bounds and hard
dependencies must validate before preparation.

The allocator takes the destination registration's permanent prefix and exact
`next_point_id`, generates at least six digits without truncation, and increments
the unbounded decimal counter. It appends a minimal point to the named owning
integration's `remaining` list: generated ID, exact description and actual UTC
creation date as a quoted calendar string. Caller-supplied IDs, guessed prefixes,
backfilled historical dates, fabricated evidence and automatic counter/alias
collision repairs are not used. Complete point authoring is separate V2-06 work.

The result is the existing `StagedWorkspace` and a detached preview containing
the tentative ID, creation date, old/new counter and replacement documents.
Originals remain unchanged during preparation. Preview IDs are not issued until
the shared `Publish` protocol commits. Use `Abort` to abandon preparation;
precommit rollback preserves both originals and the old counter. Postcommit
cleanup errors mean the ID is already issued: use `FinishCleanup` or explicit
transaction recovery, never retry allocation as if commit failed. Errors leave
the caller responsible for the existing lease/recovery lifecycle.

Index and point are published in one journaled transaction. All registered
sources participate in conflict detection. Candidate/installed validation checks
complete identity, origin-transition and dependency integrity plus the exact
intended semantic delta (one counter and one appended point). Existing optional
metadata, aliases, defaults, evidence, dates and list order retain their values;
other fragment bytes remain unchanged. Actual candidate filenames are rescanned
with the shared discovery policy, without reading old source contents for
semantic validation. Stale backups, changed inputs or newly unregistered files
fail closed. Readers cannot observe half-publication; cooperating writers use
successive counters. Separate Git checkouts still need manual coordination.

This engine API is tested on synthetic ledgers and reused by registered v2
operations. V1 compatibility remains separate. It does not perform migration,
claims/readiness checks, decision/bug lookup or the complete V2-06 command set.

### V2-04 composed integrity API and acceptance

`ValidateWorkspaceIntegrity(ctx, discovery)` composes closed local validation,
global integration/canonical/legacy identities, registered origins/counter bounds
and hard dependency integrity. All stages share one validated identity index;
the origin-only, dependency-only and identity-only APIs keep their narrower
coverage. The allocator uses this common composition before preparation and for
staged/installed candidates. `CheckV2Workspace(ctx, ledgerDir)` adds the existing
read-lease protected discovery step. Neither API falls back to standalone or v1
inspection when a required registry is absent, malformed, unsupported or mixed.

Coverage is **workspace-integrity-only**, the V2-04 present-snapshot boundary.
The immutable result supplies detached index/identity/origin/dependency views.
It does not certify external decision/bug registers, readiness, scheduling,
version-filtered queries, migration acceptance or unseen branch/history facts.
A previously obtained narrower certificate is not upgraded by a failed composed
check. Errors return no partial integrity result. Explicit standalone inspection
and existing v1 CLI read paths remain available with their original scope.

V2-04 acceptance evidence is executable under `internal/governance`:

| Requirement | Test coverage |
|---|---|
| Global IDs and all state/scope combinations | `workspace_identities_test.go` |
| Missing/unregistered sources, prefixes, schemas, scoped discovery | `workspace_discovery_test.go`, `workspace_integrity_test.go` |
| Moved origins, counter bounds/regressions, wide numbers, permanent aliases | `workspace_origins_test.go`, `workspace_origin_transition_test.go` |
| Canonical dependency targets, cycles, namespace separation | `workspace_dependencies_test.go` |
| Start at one, 999999/1000000, large counters, concurrent writers | `point_allocation_test.go` |
| Abort, rollback, cleanup/recovery outcomes, stale inputs, reader exclusion | `point_allocation_failure_test.go` and shared V2-02 transaction tests |
| Actual independent-checkout allocations and simulated merge collision | `workspace_merge_acceptance_test.go` |
| Composed scope, no partial success, detached concurrent snapshots | `workspace_integrity_test.go` |

The merge acceptance test commits allocations using different lock roots, then
combines their records without changing issued IDs. Each checkout is valid on
its own; all global identity-dependent APIs and the allocator reject the merged
collision without writes or automatic renumbering. A manually changed ID with
an unchanged counter is also rejected rather than silently repairing that
counter. This intentionally does not promise coordination across unseen Git
checkouts. Existing v1/Y01/Y14 regression suites remain part of the full
`go test ./internal/governance ./cmd/yamlstatus` gate.

These engine APIs and tests complete the V2-04 boundary. The live ledger is now v2 after the authorized cutover. Registered v2
read commands now use these APIs (see V2_READ_COMMANDS.md); external-register,
readiness and mutation features retain their own owners.

### V2-05 effective target inheritance API

`ResolveEffectiveTarget(point, integration, fragment, index)` uses the existing
closed models and resolves authored targets in this order: point, integration,
fragment, then the validated index's `default_target_version`. It returns a
copied version and the winning `TargetSource`. Fragment header reading uses
this same resolver; the header's cached `EffectiveTargetVersion` is derived
output, never an additional default or a substitute for the supplied context.

`implemented_in` remains a separate historical field on the point. Resolution
never reads it as a target, fills it from a target, or changes any authored
version, evidence or optional absence. Exact version spelling, including build
metadata, prereleases and arbitrarily wide numeric components, is retained.
Explicit invalid/zero versions and invalid supplied index contexts fail even
when a more specific target overrides them. This helper resolves targets only;
it does not certify local records, workspace integrity or query/filter scope.

For explicit standalone contexts an available point/integration/fragment target
can resolve locally. If no target is available and the index is absent, the
result is `ErrTargetUnavailable`; no toolchain or migration default is guessed.
The migration-only `ResolveMigrationTarget(point, integration, fragment)` uses
the same precedence with the approved `InitialMigrationTargetVersion` (`0.1.1`)
as its lowest default and reports `migration-default` provenance. It does not
materialize that default or invent historical implementation versions. This
policy is deliberately separate from ordinary configured index defaults.

The converter and production migration belong to V2-09/V2-10. SemVer
exact/cumulative filtering, derived status, reporting, additive references and
controlled move/default-change version pinning are composed by the corresponding
V2-05/V2-06 services, rather than inferred by this target resolver. No existing v1 CLI output or live fragment is converted by these
read-only helpers.

### V2-05 SemVer version selection API

`CompareVersionPrecedence(a, b)` compares validated SemVer 2.0.0 values without
machine-word limits. It compares numeric major/minor/patch components, release
versus prerelease, numeric versus nonnumeric prerelease identifiers, ASCII
lexical order and equal-prefix identifier counts. Build metadata never affects
precedence. Invalid/zero values fail; stored version spelling is preserved.
Exact decimal comparison is shared with origin counters, avoiding float or
machine-integer conversion for either purpose.

`VersionFilter` has `all`, `exact` and `cumulative` modes. A zero filter means
`all`; this mode accepts no version parameter. The other modes require a valid
version. `exact` matches the complete version identity, including build metadata.
`cumulative` includes effective targets whose SemVer precedence is less than or
equal to the boundary, including prereleases and equal-precedence builds. It
does not apply package-manager range/prerelease suppression rules. Public
`Matches(target)` validates the filter and target before matching.

`FilterWorkspaceVersions(ctx, discovery, filter)` validates complete V2-04
workspace integrity before any filtering, then uses the shared effective-target
resolver. Out-of-filter data cannot hide duplicate IDs, bad counters, cycles or
mixed/unsupported inputs. Historical `implemented_in` never controls selection.
Source file, integration and point order remain deterministic; compiler/library
scope stays in the actual registration and both scopes participate in validation.

Coverage is **workspace-version-selection-only**. The immutable snapshot records
the normalized filter and, for each registered fragment, the existing typed
`Unfiltered` and `Selected` fragment views. Only the three point lists differ;
metadata and all integrations, including empty and entirely filtered-out ones,
remain available. Subsequent status/progress derivation must consume `Selected`,
while `Unfiltered` retains baseline counts and distinguishes originally empty
integrations. No status or progress is calculated before applying the filter.
`EffectiveTargetOf(id)` describes any source point, including excluded ones, for
later explanations; it is not a membership/readiness or historical-release test.
All returned data and filter values are detached; failures return no partial query.

This completes the version-selection requirement. Status derivation consumes
this selection through `IntegrationStatuses`; aggregation, detailed/JSON
reporting, CLI adaptation and readiness have separate requirements. This engine API does not migrate sources; CLI read adapters are documented in
V2_READ_COMMANDS.md. Existing v1 outputs remain unchanged.

### V2-05 derived integration status API

`query.IntegrationStatuses(ctx)` consumes an existing validated version query
and returns a detached `IntegrationStatusView` with its normalized filter and
ordered per-integration results. Status is computed solely from the three
selected point lists: all implemented means `implemented`; any partial point or
a mixture of implemented/remaining points means `partial`; only remaining
points means `planned`. Historical metadata, implementation versions, priorities
and decision blockers never override list membership. No status is persisted.

Each result retains the file, integration ID, actual implementation scope and
unfiltered status. `Empty` means the original integration had no points;
`HasInScopePoints` describes the selected lists. An originally empty integration
retains `planned` with `Empty=true`. A nonempty integration with no points in the
selected version instead gets `out-of-scope`, preserving its baseline status.
`CountsInStatusTotals()` excludes out-of-scope results. Empty planned records
retain their descriptive status; `HasUnfinishedWork()` is false for both empty
and out-of-scope integrations, so neither becomes work remaining. Partial points
are not moved into or counted as members of the remaining list.

The method uses filtered data before deriving status, includes compiler/library
provenance without applying an implicit filename-based scope filter, retains
empty integrations and respects original file/integration order. Nil/zero or
uncertified queries are refused with `ErrVersionQueryRequired`; cancellation
returns no partial view. Results/filter values can be changed by callers without
altering the query or source. Computing these derived values does not broaden
the query's existing validation coverage or imply scheduling readiness.

Detailed aggregation and CLI adapters consume this API; see
V2_DETAILED_STATISTICS.md and V2_READ_COMMANDS.md. Existing v1 status/report behavior and
the live schema-v1 ledger are unchanged by this engine API.

### V2-05 detailed statistics API

`query.DetailedStatistics(ctx, scope)` collects detailed per-file and
per-integration statistics from the validated version selection and shared
status derivation. Scope defaults to compiler; library/all views are explicit,
with separate compiler/library/selected totals. Filtered and unfiltered metrics,
empty/out-of-scope facts, active IDs and effective/historical versions remain
distinct. Only canonical work-point lists contribute to counts.

The immutable result provides a detached snapshot and `WritePlain`/`WriteJSON`
from the same collected statistics. Its JSON envelope identifies report schema,
ledger schema, scope, version filter and validation coverage; metric values are
numeric and empty arrays are explicit. Existing v1 output is unchanged.

See [the detailed statistics API and output contract](V2_DETAILED_STATISTICS.md)
for scope boundaries, percentage/status definitions, active-point semantics,
JSON fields and writer errors. See [v2 read commands](V2_READ_COMMANDS.md) for
CLI adaptation and the production migration boundary.

### V2-05 additive references and context preservation APIs

`ResolveEffectiveReferences(point, integration)` combines canonical rules/code/
tests additively without rewriting their source lists or resolving files.
`query.EffectiveReferencesOf(id)` returns detached values even for excluded
source points. Exact duplicate reference identities are coalesced only in the
derived view; distinct spelling and all authored data remain intact.

`PreservePointContext(point, before, after)` prepares a deep copy that keeps its
old effective target and references when defaults or location change. It pins
only what would otherwise change or be lost, permits destination-added context
and preserves identity/history/evidence/dependencies. The companion
`ValidatePointContextPreservation` checks before/after effective values and
unchanged non-context fields using the existing shared resolver.

See [the context preservation contract](V2_CONTEXT_PRESERVATION.md) for precise
pinning, absence/reference semantics, errors and the V2-06 transactional mutation
boundary. These are shared pure helpers, not source-writing or reschedule APIs.

## Per-file checklist statistics

```sh
go run ./cmd/yamlstatus -listfiles
go run ./cmd/yamlstatus -listfiles -json
go run ./cmd/yamlstatus -listfiles -json -dir governance
```

A positional directory also works: `-listfiles -json governance`. The report
includes every YAML input, including empty and metadata-only files, in filename
order. The default output remains the existing table with Implemented,
Remaining and Partial columns and a library marker.

JSON schema version 1 has this shape:

```json
{
  "schema_version": 1,
  "library_files_excluded_from_compiler_totals": true,
  "files": [
    {
      "file": "example.yaml",
      "implementation_scope": "compiler",
      "implemented": {"count": 2, "percentage": 50},
      "remaining": {"count": 1, "percentage": 25},
      "partial": {"count": 1, "percentage": 25}
    }
  ]
}
```

- `file` is relative to the selected directory; nested paths use `/`.
- `implementation_scope` is `compiler` or `library`. Library files are included
  in this report and remain excluded from compiler implementation totals, as
  stated by `library_files_excluded_from_compiler_totals`.
- Counts are integer checklist-item counts, not integration-status counts.
- Percentages are numeric values from 0 to 100, calculated as
  `count / (implemented + remaining + partial) * 100`. JSON retains unrounded
  precision; the text table keeps its existing one-decimal formatting. All
  percentages are zero when the per-file total is zero.
- No YAML inputs produces `"files": []`, not text or `null`.

This mode is read-only. Malformed input or a missing directory fails before
writing a report. Output errors are returned to the caller. `-json` and `-dir`
are supported alongside `-listfiles`; selection, search, HTML and other report
modes cannot be combined with it.

## Index validation

`index.yaml` is the fragment registry of a governance directory. When it exists
it is validated before it is used; a malformed index is never treated as if it
were absent. Without `index.yaml` (a directory without a registry, or `-file`
naming a single fragment) analysis runs standalone as before, and registry
rules are not claimed as checked.

Schema version 1 (the only supported version; contracts are selected by the
declared `schema_version` in `cmd/yamlstatus/index.go`):

| Field | Requirement |
| --- | --- |
| `schema_version` | required integer, a supported version |
| `fragments` | required non-empty list of mappings |
| `fragments[n].path` | required; relative, canonical (`core.yaml`, not `./core.yaml`), `.yaml`/`.yml`, inside the governance directory, not `index.yaml` and not in a non-ledger register such as `licensing/`; registered once |
| `fragments[n].owns` | required non-empty text |
| `fragments[n].implementation_scope` | optional, `compiler` (default) or `library` |
| `purpose` | optional non-empty text |
| `status_values` | optional non-empty mapping from status to non-empty meaning; when present, integration statuses are checked against it |
| `legacy_migration` | optional mapping |

Any other key, at the top level or in a fragments entry, is rejected so a
misspelling cannot be ignored silently. Fragment headers use the same
supported-version rule for their `schema_version`.

Diagnostics name the file, line, field and reason, for example:

```text
governance/index.yaml:101: fragments[30].implementation_scope: the text "libary" is not a valid implementation scope; use compiler or library
governance/index.yaml: fragments: listed fragment gone.yaml does not exist
governance/extra.yaml: (fragment): fragment is not listed in index.yaml
```

- `check` reports every index problem plus registry agreement: unregistered
  YAML fragments (also ones that do not load) and registered fragments that do
  not exist.
- Statistics, selection, search, snapshots, `-listfiles` and path queries stop
  with `invalid governance index (run yamlstatus check)` when the index itself
  is invalid, because an untrusted index would misclassify fragments such as
  library scope. Registry agreement is left to `check`.
- `new` and `set ID status VALUE` refuse to validate a status against an invalid index
  instead of skipping the check.

### V2-05 read command adapters

Registered schema-v2 workspaces now use the shared validated query for listfiles,
statistics/detailed output, search, selection, references and count snapshots/diff
(including HEAD). `-target`, `-through` and `-scope` make the query explicit.
V1 output contracts stay unchanged; the live ledger is not migrated. See
[V2_READ_COMMANDS.md](V2_READ_COMMANDS.md) for scope defaults, JSON envelopes,
validation coverage and limitations.

### V2-07 independent bug-reference audit

`yamlstatus check -bugs [-json]` checks canonical v2 integration/point `bugs`
references against `bug-reports/index.yaml`, including completed and library
owners. Exact known IDs are verified; unknown IDs in a valid authority are
broken; missing/unreadable/invalid authority is explicitly unverifiable.
The command fails unless all references are verified against available authority.
Ordinary `check`, v1 output and the independent bug lifecycle are unchanged.
See [V2_BUG_REFERENCES.md](V2_BUG_REFERENCES.md) for identity-projection scope,
JSON output, diagnostics and the shared read-only engine APIs.

### V2-07 decision registers and empty archive

The shared engine models the actual schema-1 active decision register and its
full-record archive independently of governance points. Records, classification
vocabulary, stored statuses, source bytes and the active high-water mark are
preserved. Duplicate IDs across both registers fail; missing history is explicit.

`yamlstatus md init-archive [-dir governance] [-json] [-write]` previews or
transactionally creates only a missing empty `implemented-decisions.yaml`.
Existing archives are preserved, and no active decision is closed or moved.
The existing `-md` wording audit retains its active-membership/advisory behavior
through a shared identity projection. See
[V2_DECISION_REGISTERS.md](V2_DECISION_REGISTERS.md) for APIs, schema and limits.

### V2-07 explicit decision blocker resolution

`yamlstatus check -decisions [-json]` resolves canonical point blockers against
both MD registers while keeping historical design-decision references separate.
Known active IDs remain unresolved; archived IDs resolve; unknown IDs fail the
reference check and never imply closure. The shared engine captures workspace
and registers under one reader lease. No point readiness or status is inferred.
See [V2_DECISION_BLOCKERS.md](V2_DECISION_BLOCKERS.md) for APIs, report fields,
coherence guarantees and reference-validity versus blocker-resolution semantics.

### V2-07 transactional decision closure

`yamlstatus md close -resolved -synchronized [-dir governance] [-json] [-write]
MD-NNN` previews a complete-record active-to-archive transfer. The confirmations
require actual review of normative resolution and synchronized documentation;
they are not inferred by the tool. `-write` uses the shared pair transaction,
with exact payload preservation, conflict checks, rollback and idempotent retry.
No compiler point is marked complete. See
[V2_DECISION_CLOSURE.md](V2_DECISION_CLOSURE.md) for safety and acceptance details.

### V2-07 complete MD administration namespace

`md list/show/add/edit/refs/check` now share the independent register engine.
List/show default to active records; `-archive` explicitly accesses history.
`refs` shares the legacy scanner with explicit textual-only coverage. Add/edit
consume one complete `-record FILE`, preview unified diffs and require `-write`.
New IDs must advance the reviewed high-water mark; editing cannot rename an ID,
rewrite archive history or implicitly close a decision. See
[V2_MD_COMMANDS.md](V2_MD_COMMANDS.md) for all operations and safety boundaries.

### V2-08 readiness and local reservations

`yamlstatus ready` reports selected points and explicit blocked reasons from
complete workspace dependencies, paired MD membership and local reservations.
It defaults to compiler scope and accepts `-scope`, `-target`/`-through`, `-dir`
and `-json`. `claims list|claim|renew|release|recover-expired` manages gitignored
UTC leases with the existing lock and transaction engine; mutations preview
until `-write`. The default lease is two hours; live reservations cannot be
silently stolen. See [V2_CLAIMS.md](V2_CLAIMS.md) for examples, JSON fields,
expiry/override rules, stale-target cleanup and coverage boundaries. These
commands require complete v2 input and do not migrate the live v1 ledger.
`yamlstatus select` chooses uniformly from ready work by default; `-sequential`
uses version/priority/numeric-ID order. Add `-claim -by NAME` to preview a
reservation, and `-write` to choose and reserve atomically under one writer
lease. Scope/version/file/integration filters never weaken readiness checks.
See [V2_SELECTION.md](V2_SELECTION.md) for examples, empty results and JSON.

### V2-06 point state and verification

`yamlstatus point verify|mark-done|mark-partial|reopen` previews controlled v2
mutations and requires `-write` to publish. New plural point/integration evidence
uses actual UTC dates; completion requires fresh point-specific evidence and an
explicit success attestation. Moves preserve identity, historical metadata and
annotations without storing a parallel status or changing counters. See
[V2_POINT_STATE.md](V2_POINT_STATE.md) for flags, scope, reopening and safety.

### V2-06 authoring and annotations

`yamlstatus point show|new|edit|comment|note|remove` adds canonical/explicit-legacy
lookup, persistent ID creation, closed authorable fields, optional authored
annotations and safe dependency/reference editing/removal. Every write is an
explicit `-write` transaction; new dates are actual UTC events. MD and bug
references use unchanged guarded authorities, and removals cannot leave hard
references dangling or recycle IDs. See [V2_POINT_AUTHORING.md](V2_POINT_AUTHORING.md).

### V2-06 planning and point moves

`yamlstatus point reschedule|default|move` previews explicit planning changes.
Default changes preserve existing effective targets with point-level pins;
moves preserve canonical/legacy identity, state, history, target and old inherited
references across owners/fragments/scopes. Multi-file writes use the same staged
transaction, with unchanged origin counters and guarded readers/inputs. See
[V2_POINT_PLANNING.md](V2_POINT_PLANNING.md) for flags and the regression matrix.

### Shared engine and future adapters

The reusable validation, query, decision and mutation APIs are reviewed in
[ADAPTER_BOUNDARY.md](../../internal/governance/ADAPTER_BOUNDARY.md), including
local lock/claim limits, Git history and the future MCP boundary. The external
adapter contract test uses the engine directly, without CLI parsing or another
persistence path. Live schema migration and converter removal retain their
separate V2-10/V2-11 acceptance gates.

### Explicit schema migration

`yamlstatus --update [-dir governance] [-repo-ref REF] [-json]` previews the full
v1-to-v2 conversion. Add `--write` to apply the complete reviewed workspace
through the common journal/recovery engine; `--keep-bak` retains originals.
A complete valid v2 workspace is checked and left unchanged. Mixed/invalid data,
source-review discrepancies, stale inputs and backup collisions fail closed.
These flags cannot be combined with selection, statistics or repair options.
The JSON envelope includes the full semantic report, source fingerprint and
explicit publication/recovery outcome. Raw source bytes are not serialized;
private-root masking follows the migration report policy. A blocked report
still produces JSON and exits nonzero. See
[the migration update contract](../../internal/governance/MIGRATION_UPDATE.md)
for coverage, result schema, failure handling and read-only rehearsal.
Production V2-10 cutover still requires explicit owner review and authorization.
