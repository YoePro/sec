# V2 readiness and local work reservations

These commands implement `governance/governance-schema-v2.md` §§6.3 and 8
through the shared `internal/governance` engine. They require a registered,
complete schema-v2 workspace. They do not migrate legacy data. For eligible
selection and atomic select-and-claim, use the companion [select command](V2_SELECTION.md). Legacy
selection modes retain their documented, narrower coverage.

## Readiness

```sh
yamlstatus ready -json
yamlstatus ready -scope all -through 0.2.0 -json
yamlstatus ready -scope library -target 0.1.1
```

All commands accept `-dir governance`; flags precede positional IDs. The
default readiness scope is compiler, with all effective target versions.
`-scope library|all` is explicit. `-target` selects an exact SemVer identity;
`-through` selects cumulative SemVer precedence. These filters are mutually
exclusive and use the existing version resolver and complete global validation.

A selected point is ready when it is partial or remaining, every hard point
dependency is implemented, every explicit `blocked_by_decisions` entry is in
the full-record MD archive, and no active local claim reserves it. Reports
include every selected point, including implemented points with an explicit
`implemented` reason. Accordingly the `blocked` count includes these completed
points; it is not a new backlog count.

Dependencies are inspected in the **unfiltered** workspace, including library
and future-version targets. Unsatisfied dependencies include their current
state, effective version and a future-target flag. Future-target dependencies
remain visible separately even if already implemented; an implemented
prerequisite is satisfied. Reopening it makes unfinished dependants blocked
without erasing any historical implementation state.

Active and unknown MD IDs block readiness. Archive membership, rather than a
record's prose `status`, establishes closure. Historical `design_decisions`
metadata is not an implicit blocker. An absent archive leaves unknown IDs
unresolved; an invalid existing archive, missing active register, invalid claim
file, incomplete workspace, unknown dependency, duplicate ID or cycle fails
with no readiness result. No validation failure becomes an empty reservation
set or ready fallback.

JSON has numeric `schema_version: 1`, coverage `workspace-readiness-only`,
UTC `observed_at`, selected scope/filter, archive presence, numeric ready/blocked
totals and deterministic `points` in registered fragment/integration/list order.
Each point includes canonical ID, file, integration, compiler/library scope,
state, effective target, priority, readiness boolean, structured reasons and
future dependencies. Claim reasons include the full reservation. Reports do
not mutate ledger state, and returned engine snapshots are detached.

## Reservation commands

```sh
yamlstatus claims list -json
yamlstatus claims list -active
yamlstatus claims claim -by Codex EXAMPLE-000001
yamlstatus claims claim -by Codex -write EXAMPLE-000001
yamlstatus claims renew -by Codex -lease 3h -write EXAMPLE-000001
yamlstatus claims release -by Codex -write EXAMPLE-000001
yamlstatus claims recover-expired -write
```

Mutations preview unified diffs by default. `-json` includes numeric schema
version 1, preview/unchanged booleans, the actual UTC observation timestamp,
full before/after records, and textual diffs. `-write` recomputes the operation
under the exclusive shared-engine workspace lock; previews do not allocate a
reservation or promise it will still be available. The write timestamp is
sampled after acquiring that lock. An empty recovery is an explicit no-op.

Claims are stored separately from point metadata at
`governance/.yamlstatus/claims.yaml`. The default path is gitignored, excluded
from v1/v2 ledger discovery and statistics, and never registered as a fragment.
For a custom ledger directory, its local `.yamlstatus/` and `yamlstatus.lock/`
directories must likewise be excluded from commits. Do not manually remove
the durable lock guard; use the existing `yamlstatus lock` recovery protocol
when it reports interrupted publication.

The tool-owned claim serialization is a closed schema-1 envelope:

```yaml
schema_version: 1
claims:
  - point_id: EXAMPLE-000001
    claimant: Codex
    claimed_at: "2026-12-28T10:00:00Z"
    expires_at: "2026-12-28T12:00:00Z"
```

One record per canonical point ID is allowed. Claimant is an explicit nonempty
operator identity, not authentication. Timestamps must be UTC RFC3339 with `Z`
or `+00:00`; expiry must follow the actual creation event. An absent store is
valid empty state. A malformed existing store is an error. Symlinks and special
files are refused. Reads/previews do not create the claim directory.

The default lease lasts two hours. `-lease` accepts a positive Go duration;
zero uses the default. Expiry is time-based, independent of agent tokens or
credits: the lease is inactive exactly at `expires_at`. Listing never refreshes
it or rewrites timestamps. `list -active` includes only time-live records.
A clock before `claimed_at` is reported explicitly and still protects the
unexpired lease.

Explicit claim applies only to an existing, nonimplemented point. It does not
require that point to be ready: operators may reserve blocked preparatory work.
Use `yamlstatus select` for eligible selection and `select -claim -write` for
atomic select-and-claim; see [V2_SELECTION.md](V2_SELECTION.md).
A live record, including the same owner's, cannot be silently replaced: renew
it, release it or use an explicit `claim -force -by NAME` override. An expired
record can be replaced with a new actual creation timestamp.

Renew requires the existing claimant, an unexpired lease and a still-existing
nonimplemented target. It preserves `claimed_at`, sets expiry from the actual
renewal clock, and refuses shortening or a backwards event clock. After expiry,
create a new claim instead. Release requires the original claimant or explicit
`-force`; it also works for records whose point was completed or removed.
`recover-expired` removes only expired records, preserving live reservations
and their timestamps, even when their targets have disappeared. Listing shows
each record's current target state (`implemented`, `partial`, `remaining` or
`missing`); stale records do not become new point identities.

All readers use one compatible lease for workspace, MD pair and operational
state. All mutations reuse the existing staged candidate, fingerprints,
journal, rollback and recovery protocol. The only write target is claims.yaml;
workspace inputs and both MD registers remain guarded unchanged. Added or
removed unregistered fragment files invalidate publication. Interrupted writes
require ordinary lock recovery; an agent that disappears after a committed
claim leaves a lease that can expire and be explicitly recovered. No database,
network service, point history entry or independent lock is introduced.

Reservations coordinate **one checkout only**. Another checkout is not reserved.
