# Selecting ready schema-v2 work

`yamlstatus select` implements `governance/governance-schema-v2.md` §§6.3–6.4
and 8 through the existing readiness and local-claim engine. It requires a
complete, registered schema-v2 workspace; it does not migrate the live v1
ledger. Existing legacy checklist selection retains its documented coverage.

```sh
yamlstatus select -json
yamlstatus select -sequential -through 0.2.0
yamlstatus select -scope library -file stdlib.yaml -id library.example -json
yamlstatus select -sequential -claim -by Codex
yamlstatus select -sequential -claim -by Codex -write
```

All commands accept `-dir governance`; flags precede arguments. Default scope
is compiler; `-scope library|all` is explicit. `-target VERSION` selects exact
SemVer identity, while `-through VERSION` selects cumulative SemVer precedence.
They cannot be combined. `-file` names a registered fragment relative to `-dir`;
`-id` names an exact integration. Unknown files/IDs are errors; valid filters
with no matching eligible work produce an explicit empty result.

The eligible pool contains only partial/remaining points whose hard dependencies
are implemented, explicit MD blockers are archived, and local leases are not
active. The complete unfiltered workspace, both MD authorities and claim state
are validated before file/integration filtering. An excluded library or future
version never hides an unsatisfied dependency. Unknown decisions, malformed
claims, duplicate IDs, cycles and incomplete input cannot establish eligibility.
See [V2_CLAIMS.md](V2_CLAIMS.md) for readiness and expiry rules.

Default selection is uniform random over **points**, not integrations. The
sequential flag orders by effective target SemVer precedence, priority
(critical, high, normal, low), prefix, then numeric point suffix. Version build
metadata does not override priority or point identity. A stable version-text/ID
tie-break follows those keys if necessary. Version components and point suffixes
are compared without machine-integer limits or padded lexical ordering.
Filtering uses target versions, not historical `implemented_in`.

An empty eligible pool succeeds with `empty: true`, `eligible: 0`, `point: null`
and a human-readable explanation. No blocked, completed, reserved or filtered
fallback is selected. Random sources are not invoked for empty pools or
sequential mode. Selection by itself changes neither the ledger nor claims.

## Atomic selection and reservation

Add `-claim -by NAME` to preview the choice and ordinary local claim diff.
Add `-write` to recompute readiness and choose **inside** the existing exclusive
writer lease, then stage and publish the claim through the common transaction
engine. `-lease` accepts a positive Go duration; zero uses the two-hour default.
`-by`, `-lease` and `-write` require `-claim`. Selection never silently overrides
a live reservation and has no force option.

A preview is not a reservation. The committed choice may differ because another
worker reserved/completed/removed work or changed its dependencies meanwhile,
or because a fresh random choice differs. A previous point ID is never accepted
as authorization for this operation. Competing writers inspect updated claims
under the same lock, so they cannot reserve the same ready point concurrently.
An empty pool returns without creating a reservation or operational directory.

Workspace, MD and claim snapshots are guarded unchanged at publication. Manual
source changes after staging invalidate the candidate and leave no partial
reservation. The operation reuses ordinary claim staging, fingerprints,
journal, rollback and interrupted-write recovery. Completed/removed points are
not eligible; stale reservation records remain visible and owner-releasable by
`claims list`/`release`, or removable after expiry by `recover-expired`.

A committed reservation preserves its actual UTC event timestamp if an agent
stops. Staged interruptions require the existing `yamlstatus lock recover`
protocol. Fully published claims expire by time and may then be recovered or
reclaimed; credit/token exhaustion has no effect on a live lease. Reservations
coordinate **only one checkout**, not separate clones or remote agents.

## JSON and reusable APIs

Read-only output has numeric `schema_version: 1`, coverage
`workspace-ready-work-selection`, UTC `observed_at`, `mode`, scope, version
filter, optional file/integration filter, numeric `eligible`, boolean `empty`
and `point`. A selected point includes canonical ID, description, file,
integration, state, scope, effective target, priority and readiness facts.

Claim output has numeric schema version 1, a `preview` boolean, the same
`selection`, `claim` (ordinary before/after operational records), and textual
`diffs`. An empty result has `claim: null` and an empty diffs array.

The shared engine exposes `SelectWorkspaceWork`,
`PreviewWorkspaceSelectionClaim` and writer-owned `StageSelectionClaim`.
`SelectionRequest.Clock` and `SelectionRequest.Random` support deterministic
clock/RNG tests. The injected RNG must supply a uniform `IntN(n)` in `[0,n)`;
an invalid index is an error. Production uses the current UTC clock and the
standard random source. Results are detached; no second point, decision,
readiness, lock, claim or history model is maintained.
