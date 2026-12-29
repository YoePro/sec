# Temporary v1 point-list conversion

> Historical implementation record. The owner accepted the installed migration;
> the one-time converter and its executable interfaces are retired. The examples
> below describe the completed operation, not current commands. See
> [accepted cleanup](../../governance/yamlstatus-v2-cleanup.md) and its manifest.


`PlanMigrationPointLists` is the point-list phase of V2-09. It implements
[governance-schema-v2.md §§3.2, 4.2–4.3, 11.1–11.2](../../governance/governance-schema-v2.md)
and returns an immutable `MigrationPointPlan`. It performs no filesystem IO,
changes no live IDs/counters, and does not expose a CLI migration command.

The caller supplies the actual explicit schema-1 registry and its complete
immutable registered source snapshot from locked discovery. Missing, duplicate
and unregistered inputs fail. Processing follows registration order even if the
caller supplies the source slice in a different order. Each fragment must use
schema 1 explicitly or inherit it from that registry, and have an exact fragment
name in the approved initial prefix table. The
converter never guesses an abbreviation for a new file. The temporary prefix
policy is checked against the canonical rulebook by a test.

For each fragment, numbering starts at one, traversing integration order and then
implemented, partial, remaining, each in original list order. YAML mapping-key
order does not change this traversal. Numbers have a six-digit minimum and exact
integer arithmetic, including larger suffixes. The reported next counter is one
above the last tentative number; empty fragments report one. It is not persisted.

Accepted v1 point forms:

| Source | Converted shared WorkPoint |
| --- | --- |
| Text scalar | Exact decoded text as description; generated canonical ID. |
| `{id, description}` | Exact description and original ID as legacy_id. |
| `{id, expectation}` | The original explicit task text as description; its explicit expectation retained as expectation; original ID as legacy_id. |

A description never creates an expectation. Absent state lists become explicit
empty lists, with source locations recorded in `InsertedLists`. Empty integrations
remain present. Missing historical dates, implementation/target versions,
priorities, references, blockers, comments, notes and evidence stay absent.
Historical integration verification is not assigned to a point. Requirements,
audit findings and other nested IDs are not work points.

Each generated point passes the existing closed WorkPoint decoder. The existing
identity accumulator checks global integration/canonical/legacy uniqueness and
ambiguous aliases across the supplied fragments. An old canonical-looking ID is
still an explicit legacy identity; it is not reused as the new ID. A spelling
that aliases its own newly assigned point is valid; collision with a different
point fails. Duplicate scalar tasks within an integration, conflicting structured
forms, null/type errors, unreviewed swallowed list markers, duplicate YAML keys,
aliases and trailing documents fail with source diagnostics and no partial plan.

`Snapshot()` returns detached typed points, per-fragment/integration membership,
state totals, index/source SHA-256 identities, inserted-list locations, tentative
counters and a source file/line/integration/state/position to canonical/legacy ID
map. Unchanged bytes and policy produce identical results. Caller mutation of a
returned snapshot cannot change the stored plan.

## Coverage and remaining integration

The coverage is **migration-point-lists-only**, even when every current registered
file is supplied. These are point projections, not complete converted fragment
YAML. Other fields remain in the original source for the separate 95-field
converter. This phase neither validates nor discards arbitrary integration
metadata, reconciles manual integration status, rewrites index schema/defaults,
certifies actual filesystem inventory beyond the supplied source set, validates
external registers, nor stages migration.
The source hashes allow the complete converter to bind this phase to its snapshot.

The [envelope phase](MIGRATION_ENVELOPES.md) now consumes this projection for
registry counters, prefixes, ownership/scopes and coordinated schema versions.

Full migration still requires the other V2-09 requirements: complete
full semantic reporting, update preview/write and transactional acceptance.
The [body converter](MIGRATION_BODIES.md) now implements explicit field mapping
and historical evidence preservation, with source-review diagnostics.
Production V2-10 cutover needs its reviewed dry-run and explicit owner approval.
One successful point projection does not authorize cutover.

The one-time implementation is isolated in `migration_points*.go` and
`migration_prefixes.go`, so it can be removed after accepted migration without
removing shared parsing, models, validation, identity or transaction code.

## Verification

Synthetic tests cover exact whitespace/Unicode/literal task text, historical
structured IDs and explicit expectations, missing/empty lists, canonical order,
all three states, independent origins, duplicates/collisions, invalid schemas and
shapes, source diagnostics, cancellation, detached snapshots, deterministic reruns
and numeric rollover/big integers.

An optional read-only rehearsal compares every source point independently with
the projected result, checks original bytes/index remain unchanged and repeats
planning deterministically. It holds the shared workspace reader lease:

```sh
SEC_GOVERNANCE_REHEARSAL="$SEC_CHECKOUT/governance" \
  go test ./internal/governance -run TestMigrationPointListsCurrentWorkspace -count=1 -v
```

This test is skipped unless explicitly enabled. Its output labels the limited
point-phase coverage; it is not the final V2-09 complete-conversion rehearsal.
Counts describe the actual run, never fixed migration targets.
