# Temporary v1 registry and fragment-envelope conversion

> Historical implementation record. The owner accepted the installed migration;
> the one-time converter and its executable interfaces are retired. The examples
> below describe the completed operation, not current commands. See
> [accepted cleanup](../../governance/yamlstatus-v2-cleanup.md) and its manifest.


`PlanMigrationEnvelopes` implements the V2-09 registry/counter/scope/default and
schema-envelope requirement from
[governance-schema-v2.md §§3, 11.1–12](../../governance/governance-schema-v2.md).
It is a pure, isolated migration phase, with no filesystem writes or CLI update
command. The earlier [point conversion](MIGRATION_POINTS.md) supplies canonical
point identities and actual allocated origin counters.

## Planning

The API requires the actual explicit schema-1 registry and exactly its registered
immutable source set. Missing, duplicate, unregistered, unsupported and unapproved
inputs fail through the existing point planner. Registry order is authoritative.

The converted index:

- explicitly declares schema 2;
- uses `InitialMigrationTargetVersion`, the approved `0.1.1` policy;
- assigns the locked prefix for each registered origin;
- sets each integer counter to one above that origin's last tentative allocation,
  including one for an empty origin;
- preserves exact registration order, paths, owns descriptions and scope;
- retains the distinction between omitted compiler scope, explicit compiler scope
  and explicit library scope;
- preserves purpose, optional status descriptions and historical migration
  provenance, including absent fields and exact original text/dates.

An independently constructed typed expected index is compared with the shared
`ParseV2Index` result after serialization. Counters are integer YAML nodes, never
floating-point values. The shared target policy is not a historical
`implemented_in`, authored fragment target or fabricated completion date.

Every fragment envelope preserves the source's exact decoded area and purpose,
requires explicit schema 2 and carries its original integration count. Missing
or wrong header values and unexpected legacy root fields require source review;
no placeholder or new target is guessed. A fragment that inherited schema 1 gets
an explicit schema-2 envelope. Its effective target comes from the converted
index. Source hashes bind all envelope facts to the original snapshot.

`Snapshot()` returns detached index bytes/models and fragment envelope records.
Changing a returned snapshot or the caller's original buffers does not mutate
subsequent rendering or assembly.

## Rendering converted bodies and validating the complete candidate

`RenderFragment(ctx, file, body)` accepts one YAML mapping containing only an
`integrations` sequence from the separate body converter. It attaches the planned
envelope, then invokes the complete closed v2 fragment reader. Integration order,
IDs and every canonical state list must match the earlier point projection
exactly, including text, aliases and historical omissions. Added point history or
state changes fail. Raw v1 bodies, unknown metadata, outside file selections and
header overrides cannot masquerade as converted input.

`Assemble(ctx, allFragments)` requires exactly the complete registered converted
source set. Every fragment must explicitly declare schema 2 and retain its planned
header and point facts. It builds one candidate containing the converted index
and every registered fragment in registry order. The existing
`ValidateWorkspaceIntegrity` checks complete candidate identities, aliases,
registered origins, counter bounds and hard dependencies before detached
`WorkspaceChange` documents are returned. Partial or mixed-schema candidates
produce an error and no result. There is no independent writer or transaction
protocol in this phase.

## Coverage and remaining gates

Plan coverage is **migration-envelopes-only**. The renderer/assembler validate the
closed model, point conservation, envelopes and complete candidate integrity.
They do not prove the semantic conversion of the other integration fields.
The [body converter](MIGRATION_BODIES.md) preserves every source field/evidence record under
the explicit 95-field map or blocks for source review. The separate complete
migration report and approval of source corrections remain required. A caller must not substitute a point-only body for that work.

The full `--update` preview/write orchestrator must bind source snapshots, run
that independent semantic accounting, and use the existing shared
staging/journal/rollback mechanism. Physical filesystem inventory checks,
transactional migration, full-conversion rehearsal and owner-approved V2-10
cutover remain separate requirements. Passing the envelope phase alone is not
migration acceptance or authorization to write the production ledger.

One-time code is isolated in `migration_envelopes*.go` for removal after accepted
migration, preserving the shared generic schema/identity/transaction machinery.

## Verification

Synthetic tests cover exact purpose/provenance, omitted/explicit compiler and
library scopes, empty origins, computed counters, explicit/inherited source
versions, consistent output schema/defaults, closed body validation, complete
assembly, changed point facts/headers, partial/mixed/unregistered candidates,
deterministic output, cancellation and detached input/output memory.

An explicit read-only rehearsal validates the current registry conversion and
all fragment envelopes twice, independently compares source ownership, scopes,
area/purpose and list-derived counters, and verifies original bytes remain
unchanged. Real integration metadata is not converted or assembled in that test:

```sh
SEC_GOVERNANCE_REHEARSAL="$SEC_CHECKOUT/governance" \
  go test ./internal/governance -run TestMigrationEnvelopesCurrentWorkspace -count=1 -v
```
