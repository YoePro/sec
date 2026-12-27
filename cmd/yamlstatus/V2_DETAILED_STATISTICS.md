# Detailed governance statistics (v2 engine)

The shared engine provides detailed statistics independently of CLI argument
parsing. This is the implementation/output contract for the V2-05 detailed
statistics point. The canonical policy remains
`governance/governance-schema-v2.md` §§6.1–6.2 and 9.

## API and coverage

Call `query.DetailedStatistics(ctx, scope)` on a validated
`WorkspaceVersionQuery`. The query has already checked complete workspace
integrity, resolved effective targets and applied its version filter. Statistics
reuse `IntegrationStatuses`; there is no second status classifier or YAML scan.
Nil/zero queries, invalid scopes and cancellation fail without a partial report.

The returned immutable `DetailedStatistics` offers:

- `Snapshot()`: a detached typed `DetailedStatisticsReport`;
- `WritePlain(writer)`: English text;
- `WriteJSON(writer)`: versioned structured JSON;
- `Coverage()`: `workspace-detailed-statistics-only`.

Both writers consume the same collected report. Writer failures and short writes
are returned as errors. Free-form labels and descriptions are quoted in plain
output so tabs, newlines and control characters cannot create misleading rows.
Source/query/report snapshots remain unchanged by consumers and rendering.

Coverage includes validated source integrity, effective-target selection,
derived integration status and the reported aggregates. It is not a readiness,
external decision/bug lookup, migration acceptance or historical-release proof.

## Scope and totals

`StatisticsScope` accepts `compiler`, `library` and `all`. An empty scope means
`compiler`. The scope is taken from each actual registry entry; names such as
`stdlib.yaml` do not independently classify a fragment.

`files` contains only the chosen scope's registered fragments. The report always
retains separately labeled `totals.compiler`, `totals.library` and
`totals.selected`. The selected total follows the requested scope. Library
points never enter the compiler total, even for an all-scope report. A
library-only workspace therefore has an empty default compiler file array and
zero selected/compiler counts, while its library totals remain available.

Each total and file summary includes filtered and unfiltered point metrics and
integration status totals. Unfiltered means before the version filter within
that bucket's scope. Empty files remain visible and count as files, with zero
points; no source metadata becomes a work point.

## Counts, status and percentages

Point metrics are distinct for `implemented`, `partial` and `remaining`. Only
canonical list members contribute. Metadata requirements, audit findings,
verifications and historical prose do not count as points. Partial entries do
not become remaining entries or receive fractional completion credit.

Each metric has a numeric `count` and `percentage`. Its denominator is the sum
of the three lists in that integration, file or total. Aggregates add integer
counts first and compute their own percentages, never average file percentages.
Empty denominators yield zero. Plain output displays one decimal place; JSON
retains numeric precision without NaN, infinity or numeric strings.

Integration status totals contain:

- `records`: all integration records in the bucket;
- `total`: records included in status totals, excluding `out_of_scope`;
- `implemented`, `partial`, `planned`, `out_of_scope`: derived status counts;
- `empty`: originally empty records, a subset of descriptive planned records;
- `with_unfinished_work`: records with selected, unfinished work.

Empty planned integrations are explicitly marked and are not unfinished work.
Nonempty records with no selected points are out of scope, excluded from status
totals and not counted as planned work. Unfiltered status totals are retained
separately. Per-integration rows expose both statuses and these distinctions.

## Active IDs and versions

Per-file integration rows retain source order and include selected and
unfiltered point metrics. `active_points` means points in the selected version
view, including implemented points; it is not a claim that those points remain
unfinished or existed in a historical release.

Each active point includes its canonical string ID, canonical list `state`,
exact description, effective target version and winning target source.
`implemented_in` is included only when known, independently of target version.
Unknown history is omitted in JSON and shown as `<unknown>` in plain output.
No version or evidence is backfilled. Point order is implemented, partial,
remaining, preserving authored order within each list.

## JSON envelope

This is a distinct detailed-report format, not a change to the existing
listfiles JSON contract:

- `schema_version: 1`: this report's transport schema;
- `governance_schema_version: 2`: the validated ledger format;
- `kind: "governance-detailed-statistics"`;
- `coverage`, `scope` and `filter`: explicit query context;
- `library_excluded_from_compiler_totals: true`;
- `totals`: selected/compiler/library summaries;
- `files`: per-file and per-integration detail.

`filter` always records `mode`; `version` is present for exact/cumulative
selection and absent for all versions. Counts and percentages are numbers.
IDs, versions and state/scope names are strings. Empty result, integration and
point arrays are `[]`. File order is deterministic from registered discovery;
integration order remains authored. Repeated rendering is byte-deterministic.

## Rollout boundary

These APIs operate on validated v2 queries and synthetic acceptance fixtures.
Existing v1 CLI output is unchanged. [The read-command adapters](V2_READ_COMMANDS.md)
now wire registered schema-v2 workspaces into these APIs, including `-detailed`
and compatible listfiles/search/diff/selection presentation. Production migration
remains a separate owner-approved gate.
