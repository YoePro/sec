# Version-aware read commands

A registered workspace whose `index.yaml` declares `schema_version: 2` uses
one shared, fully validated version query for read reports. The production
ledger remains v1. No command here migrates it or enables v2 editing.

```bash
yamlstatus -dir V2_LEDGER -detailed -json
yamlstatus -dir V2_LEDGER -listfiles -target 0.1.1 -json
yamlstatus -dir V2_LEDGER -grep allocation -through 0.2.0 -scope compiler
yamlstatus -dir V2_LEDGER -id example.integration -target 0.1.1 -json
yamlstatus -dir V2_LEDGER -uses internal/example.go -scope all
yamlstatus -dir V2_LEDGER -paths -go
yamlstatus -dir V2_LEDGER -snapshot counts.json -target 0.1.1
yamlstatus -dir V2_LEDGER -diff counts.json -target 0.1.1 -json
yamlstatus -dir V2_LEDGER -diff HEAD -through 0.2.0
```

`-target VERSION` selects exact effective target identity, including build
metadata. `-through VERSION` selects cumulative SemVer precedence, ignoring
build metadata for ordering. They are mutually exclusive. Omitting both selects
all target versions. Target resolution is point > integration > fragment >
index. `implemented_in` describes history and never selects work.

`-scope compiler|library|all` controls the report scope. Statistics and
`-detailed` default to compiler. Existing listfiles, search, selection, reference
and count commands default to all, preserving library visibility. Compiler and
library totals remain separate; filename spelling never determines scope.

The complete registered workspace is validated before version, scope, file or
integration filtering. Mixed v1/v2 sources, malformed or unsupported registries,
unregistered files, duplicate IDs, invalid origin counters and invalid hard
dependencies prevent a complete v2 report. There is no standalone fallback for
these global commands. New query flags on a v1 workspace fail without rewriting
it. Existing v1 command output, JSON schemas and human-readable tables retain
their contracts.

## Output and selection

`-detailed` and default v2 `-json` statistics use the shared detailed-statistics
report described in [V2_DETAILED_STATISTICS.md](V2_DETAILED_STATISTICS.md): report
schema 1, governance schema 2, explicit scope/filter/coverage, numeric metrics,
selected and unfiltered totals and per-integration empty/out-of-scope facts.

Other v2 JSON reports use a transport envelope:

```json
{
  "schema_version": 2,
  "kind": "listfiles",
  "context": {
    "governance_schema_version": 2,
    "coverage": "workspace-detailed-statistics-only",
    "scope": "all",
    "filter": {"mode": "all"},
    "readiness_validated": false
  },
  "data": {}
}
```

`data` is the established report payload for that command, retaining numeric
counts/percentages and existing field names. A nested payload's `schema_version`
versions that payload, independently of the v2 transport. Kinds are `listfiles`,
`selection`, `grep`, `uses`, `paths` and `count-diff`. Plain output adds an
explicit v2 coverage/scope/filter prefix before the established presentation.
HTML statistics carry the context in an HTML comment. Detailed plain output
prints the shared report's explicit context instead.

File rows sort by filename; source integrations and points retain authored
order. `-file` and `-id` restrict search, references and selection only after
whole-workspace validation. File selectors must name YAML files inside the
ledger. Selection remains uniform over matching **remaining** points with
`-random`, or first matching source order otherwise. Partial points are never
silently offered as remaining. This is query selection, not the later V2-08
ready-work scheduler: `readiness_validated` remains false.

Navigation retains original YAML source lines. Checklist indices and recursive
reference field indices describe the filtered view (legacy reference field
indices remain zero-based); use the retained line and stable point ID when
locating the original source. Selected integration content contains the
filtered canonical point lists. Derived status is a report field and is never
written back. References combine the integration's authored lists and selected
points' authored lists; no excluded point contributes a path reference.

`-paths` reports missing references before exiting nonzero. Read reports never
rewrite registry/fragment data. They may create the shared operational
`yamlstatus.lock/` guard used for coordinated reads; that directory is excluded
from governance inputs. Checkpoint creation writes only the requested new file.

## Snapshots and HEAD

V2 count snapshots have `schema_version: 2`, `entries` and the same query
`context`. They contain only counts, derived status, ledger-relative paths and
scope. Filtered-out integrations remain explicit `out-of-scope` records with
zero counts; originally empty integrations remain `planned`. Existing files
are never overwritten.

Diff requires matching schema, scope and version filter. Both directions of a
v1/v2 comparison are rejected; there is no silent historical upgrade. HEAD is
read into an isolated temporary workspace and queried with the same options,
without checkout/index changes. Added/removed IDs, scope/status changes and
moves keep their established labels. Removal is not evidence of completion;
equal-count rewrites are outside a count snapshot's scope.

`check` dispatches v2 registries to composed integrity validation and labels
successful coverage `workspace-integrity-only`. External bug/decision lookups,
readiness, claims, mutation commands and production migration retain their
separate implementation owners. Incompatible read modes and unsupported v2
audit modes fail explicitly rather than mixing legacy parsing with v2 totals.

Regression coverage is in `v2_read_test.go`, the existing v1 JSON/CLI suites,
and shared engine version/status/statistics/integrity tests.

## V2-05 acceptance matrix

The complete engine and CLI suites run together. Their boundaries are explicit:

| Requirement | Executable regression evidence |
| --- | --- |
| Exact identity, cumulative precedence, prereleases and build metadata | `internal/governance/semver_precedence_test.go`, `version_query_test.go`; CLI list/detail/search/snapshot filters in `v2_read_test.go` |
| Point/integration/fragment/index inheritance, historical versions stay distinct | `effective_target_test.go`, `version_query_test.go`, CLI inherited/default targets |
| Empty workspace, originally empty integrations, fully excluded integrations, zero metrics | `integration_status_test.go`, `detailed_statistics_test.go`, CLI empty/filtered reports and snapshots |
| Explicit compiler/library/all scope, deterministic rows, numeric metrics | `detailed_statistics_output_test.go`, CLI listfiles/detailed/snapshot tests |
| Stable navigation, references and unchanged sources | CLI selection/reference tests and source-byte comparisons; engine immutable query tests |
| Invalid data outside requested file/version/scope cannot yield complete totals | `workspace_integrity_test.go`, `version_query_test.go`, CLI whole-workspace rejection tests |
| Existing v1 JSON/output, mixed-schema snapshot rejection, HEAD without checkout changes | Existing CLI/listfiles/snapshot suites, CLI bidirectional schema/context rejection and isolated Git fixture |
| Additive refs, minimal target pinning and retained point context | `effective_references_test.go`, `point_context_preservation_test.go` |
| Detached results, cancellation, readers/writers and output failures | Engine query/statistics/concurrency suites and CLI writer-error tests |

These tests certify the V2-05 query/report boundary. They do not certify
production migration, external decision/bug resolution or ready-work scheduling.
