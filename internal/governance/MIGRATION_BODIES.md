# Temporary explicit v1 integration conversion

> Historical implementation record. The owner accepted the installed migration;
> the one-time converter and its executable interfaces are retired. The examples
> below describe the completed operation, not current commands. See
> [accepted cleanup](../../governance/yamlstatus-v2-cleanup.md) and its manifest.


`PlanMigrationBodies` implements the two V2-09 requirements for the complete
95-field integration map and preservation of historical verification/evidence.
Authority: [schema contract §§11.1–11.8](../../governance/governance-schema-v2.md).
The implementation is isolated in `migration_bod*.go` for eventual removal after
accepted migration. It reuses the point/envelope plans, closed Integration model
and global workspace validator. It introduces no alternate state or writer.

## Conversion contract

Inputs are the actual schema-1 registry, exactly its immutable registered source
set, and the independently loaded immutable bug authority when BUG references
occur. Planning performs no IO, executes no commands and writes no originals.
The output contains the converted index and every registered fragment together.

The explicit field table covers exactly the 95 source fields listed in the
canonical contract; a test checks that inventory. Every mapped value goes to a
named closed destination. No unknown metadata is copied into an extension or
legacy bag. Generic transient YAML nodes serve parsing/serialization only.

- Source integration and canonical point order, text and aliases are retained
  by the existing point/envelope validation. Metadata requirements, foundations,
  audit findings and historical decisions are never counted as work points.
- Direct references retain their exact strings and authored duplicates. Mixed
  string/structured rules split into references and specification requirements.
- Aliases targeting the same scalar must have equal decoded values; a conflict
  requires source reconciliation. Distinct fields contributing list records
  append in source order without silent deduplication.
- Nested legacy shapes map explicitly: requirements, acceptance criteria,
  foundations, relationships, decisions, topic/rule traceability, evidence
  sections, reconciliation notes, document provenance and named tool facts.
  The shared model rejects unexpected nested fields and wrong value types.
- `depends_on` and decision metadata retain historical integration/package
  context. They do not become hard point dependencies or active MD blockers.
- Real BUG IDs must exist in the independent tracker. Historical `.md`
  references remain correction references; audit finding IDs stay findings.
  Missing/invalid authority or unclassified references block conversion.
- Historical booleans remain explicit audit/integration/revision facts, including
  false. Calendar dates remain original dates. Allowed unknown/null historical
  values are omitted with an `omitted-unknown` accounting row, never false or
  fabricated dates. Numeric revisions/commit references require review.
- Manual v1 status must agree with the shared status derived from canonical
  lists before it is removed. Mismatches, including historical empty owners
  marked implemented, require source review; points are never completed to fit
  an old status field.

## Verification and evidence scope

Every source `verification` becomes integration `verifications` at the same
owner, in the same order. Exact command/result strings and duplicates survive;
unknown historical dates remain absent. Empty historical commands stay explicit
empty strings. A historical result is neither executed nor interpreted as proof
of current completion. No integration record becomes point-specific evidence.

References, structured code/tests, named evidence sections and foundations keep
their meaning and scope. Plain foundation statements do not acquire a confirmed
flag. Required tests never manufacture an acceptance expectation. Notes preserve
their general/status/verification kind without fabricated authors or dates.
Point dates, versions, evidence and annotations stay exactly as the point phase
requires; the envelope renderer rejects invented point history.

## Results and review failures

A successful immutable plan has coverage **migration-bodies-only**. Its detached
snapshot includes complete candidate documents, original index/fragment hashes
and one source-position/destination/disposition row for every original field.
This field accounting feeds the [migration report](MIGRATION_REPORT.md), which
adds exact source/candidate values, nested record inventory, counts, identity
mapping, comments, supplied correction references and explicit coverage.

`MigrationConversionProblems` reports source file/line/field diagnostics across
owners. Unknown fields, conflicting aliases, malformed records, status mismatches
and unresolved prose/type anomalies block conversion; no partial candidate is
returned. Current-source corrections are never hardcoded by integration ID.

The complete candidate passes closed local models, exact point conservation,
consistent envelope/default/registry checks and shared global integrity. This
is not itself publication or owner acceptance. The explicit
[update operation](MIGRATION_UPDATE.md) composes the report, physical inventory,
source/authority guards and shared staging/journal/rollback engine. Production
V2-10 cutover still needs its reviewed plan and explicit owner authorization.

## Tests and current-source rehearsal

`testdata/migration/all-fields.yaml` exercises all 95 inventoried fields with
independent assertions over the canonical typed result. Tests cover alternate
observed nested forms, alias equality/conflicts, exact strings and duplicates,
null/false/date distinctions, historical omissions, cross-owner/library evidence,
namespace separation, unknown/type/prose anomalies, bug authority, cancellation,
deterministic output and detached memory.

An optional read-only rehearsal runs the complete converter against current
registered bytes and reports any unresolved source anomalies. It separately
compares every historical command/result/order at its original owner, even when
unrelated source metadata correctly blocks full conversion:

```sh
SEC_GOVERNANCE_REHEARSAL="$SEC_CHECKOUT/governance" \
  go test ./internal/governance -run TestMigrationBodiesCurrentWorkspace -count=1 -v
```

A successful diagnostic rehearsal is not successful migration. Counts and review
findings belong to the actual run; no source changes or partial publication are
performed to force a historical inventory baseline to match.
