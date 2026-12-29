# Read-only semantic migration report

> Historical implementation record. The owner accepted the installed migration;
> the one-time converter and its executable interfaces are retired. The examples
> below describe the completed operation, not current commands. See
> [accepted cleanup](../../governance/yamlstatus-v2-cleanup.md) and its manifest.


`yamlstatus migration-report` exposes the V2-09 report required by
[governance-schema-v2.md §12](../../governance/governance-schema-v2.md).
`BuildMigrationReport` is the pure engine API; `ReadWorkspaceMigrationReport`
adds stable source reads, the shared reader lease and physical inventory checks.
Neither API publishes candidate documents or authorizes production cutover.

```sh
bin/yamlstatus migration-report
bin/yamlstatus migration-report -json > migration-report.json
bin/yamlstatus migration-report -dir "$SEC_CHECKOUT" -repo-ref REVIEWED_COMMIT -json
```

Without `-repo-ref`, the CLI records current Git HEAD. Per-file SHA-256 identities
also identify the actual working source bytes, including uncommitted changes.
Use an explicit reference for an input tree without Git. `-dir` accepts the ledger
or checkout root. Help works without loading Git or governance. `-write` is not
supported. Ordinary report/statistics modes retain their existing behavior.

A blocked migration still prints its report and exits nonzero. JSON on stdout is
valid even then; the error summary goes to stderr. Do not equate an available
report with successful conversion or suppress a blocked exit code to migrate.
The plain view prints totals, files, owners, tentative ID ranges and every
diagnostic. JSON is the complete field/record reconciliation artifact.

## JSON schema version 1

The root has `schema_version: 1`, `kind: governance-migration-report` and status
`ready-for-review` or `blocked`. It records the repository reference, selected
schema/prefix policy, target schema 2 and approved target version `0.1.1`.

- `index_sha256`, the exact tagged `index_source` value tree, `index_fields` and
  optional `candidate_index_sha256` identify the registry before and after.
- `files` follows registry order and preserves registration ownership, explicit
  scope, original hash, candidate hash/schema when available, origin prefix,
  tentative assigned range and exact next counter. Empty origins have no assigned
  range and counter one. Input inheritance is recorded separately from schema.
- `totals.all`, `.compiler` and `.library` contain before/after integration,
  implemented/partial/remaining/total-point and verification counts. Every file
  and owner has the same comparison. Counts are JSON numbers. Library counts
  remain separate from compiler counts.
- `points` maps original file/line/integration/state/position to canonical and
  optional legacy ID, with original text-field shape. IDs are tentative until a
  separately authorized transaction commits. `inserted_lists` records the source
  locations of missing lists normalized to empty.
- Every original owner field has its exact source value, position, explicit
  destination route, disposition and actual canonical target values when a full
  validated candidate exists. `records` inventories every nested value by JSON
  pointer, node kind and source line. The original integrations container links
  to these owner fields instead of duplicating the complete source tree.
- Scalar value trees retain YAML tags and exact lexical text, except for explicitly
  recorded private-prefix redactions. Large integers,
  timestamps, nulls, false and strings are never rounded or conflated. Map entry
  and sequence order survive. JSON pointers escape `~` and `/` canonically.
- `equivalent` means actual source and canonical value trees compare equal.
  `converted` identifies an explicit structured transformation under §11.
  Derived status and omitted unknowns have separate dispositions. Blocked reports
  label intended mappings `mapped-unvalidated` and expose no partial target values.
- `approved_corrections` contains only explicit caller-supplied reference,
  description and registered-file declarations. The current CLI supplies none.
  These annotations are not proof of approval and never waive converter checks.
- `comments` inventories exact source trivia and its attachment node/position.
  A node line anchors the comment; it is not a reconstructed exact comment range.
  When a candidate exists, comments are classified as text retained or not
  retained. Equal text does not certify unchanged attachment or substantive
  review. Without a candidate, comments are marked not compared. No comment is
  silently treated as a work point or automatically approved for deletion.
- `diagnostics` reports source file/line/field/message. Unknown fields, conflicts,
  unresolved source anomalies and changed or unregistered inputs remain errors.

## Private paths in the report artifact

The CLI/reader masks known checkout and home directory prefixes as
`${SEC_CHECKOUT}` and `${HOME}`. It covers source/target values, comments,
diagnostics and escaped source pointers. `redactions` records every changed
report JSON pointer, the exact original string's SHA-256 and the variable names.
No raw private prefix is included in that accounting. Longest prefixes take
precedence. Source/candidate hashes still identify original bytes.

This explicit artifact redaction never changes the ledger or candidate documents,
and does not authorize publishing underlying source values. Semantic comparison
runs over original values before masking. A reviewer can locate the original
field in the source snapshot using its identity and recorded hash. Pure engine
callers preparing a shareable artifact must supply their known `PrivacyRoots`;
the pure API does not inspect the host environment to infer them.

## Coverage and failure behavior

`source_totals_available` distinguishes measured source totals from unavailable
counts after an early input failure. `after: null` means unknown, not zero.
Blocked conversion never fabricates final counts, hashes or schema certification.
A physical inventory/snapshot failure invalidates candidate after-values as well.

Coverage records complete supplied inputs, physical inventory, source syntax,
point mapping, field/record accounting, candidate schema/integrity and installed
checking separately. Pure API calls cannot claim physical discovery. The reader
uses existing stable regular-file snapshots, shared inventory exclusions and
before/after source checks under the existing reader lease. Registers and
operational/backup artifacts are not ledger fragments. Bug authority is the
independent identity projection used by the converter.

Field/record accounting is a traceable source/candidate comparison, not a second
converter or a claim of independent final semantic acceptance. Current source
corrections are never guessed. `installed_check` is always false: reporting does
not run a migration or certify an installed result. The transactional updater,
full differential/recovery acceptance and owner-approved V2-10 cutover remain
separate gates. The future writer must guard all source and authority inputs and
reuse shared staging/journal/rollback.

Synthetic tests cover all 95 fields/records, exact values and large numeric text,
identity maps, compiler/library totals, comments/omissions, blocked reports,
source inventory, JSON/error/help handling, Git reference resolution, output
failures and source immutability. Reports are deterministic for the same source,
reference, authority and supplied correction declarations.

The explicit [update operation](MIGRATION_UPDATE.md) reuses this report and
converter under the shared leases. It guards source/authority identities and
validates exact candidate and installed bytes through the permanent transaction
engine. This read-only command still never claims installed validation or grants
owner acceptance; V2-10 remains responsible for the production cutover.
