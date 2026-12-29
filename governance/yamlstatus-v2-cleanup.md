# Accepted governance-v2 cleanup

The owner explicitly accepted the installed migration report (GOV-000113).
This completes V2-11's conditional removal and final verification, tracked by
GOV-000116 and GOV-000118. The implementation and verification results below
are finalized together with their canonical point records.

## Retired implementation

The one-time converter, semantic conversion report generator, orchestration,
95-field conversion rules, temporary migration fixtures and migration-only
initial target helper are removed from the active source tree. The
[cleanup manifest](yamlstatus-v2-cleanup.json) records every retired source/test
path, its hash and its former owning code/tests reference. Exact pre-cleanup
files remain in the Git-ignored backup named in the manifest. Earlier migration
reports and verification commands remain historical evidence; they are not
rewritten to claim the new tests rerun the retired converter.

## Permanent behavior

Strict schema/version dispatch, ordinary v1 read compatibility, closed v2
models, global IDs/counters/dependencies, queries, decisions, readiness, local
claims, native mutations, staging, journal, rollback and recovery are retained.
No alternate writer or metadata model is introduced.

`yamlstatus --update` remains a read-only complete explicit-v2 check. Its
successful JSON retains `preview.unchanged: true` and a zero publication result;
no migration snapshot is issued (`snapshot_id` is empty). Deprecated `--write`
and `--keep-bak` combinations retain this same no-write outcome for valid v2
input only. V1, mixed, inherited-only, malformed or globally invalid workspaces
fail unchanged. The command no longer converts or repairs data. The old
`migration-report` entry only explains retirement and the historical report
location; it cannot regenerate conversion candidates. `-repo-ref` is retired.

The permanent `CheckExplicitV2Workspace` composes the existing discovery and
integrity services and checks explicit fragment versions. It does not certify
readiness or external authorities. Ordinary legacy reads use their existing
separate adapters and never fall back from invalid registered v2 data.

## Regression and operational verification

The new CLI tests cover unchanged v2 text/JSON results, deprecated no-op flags,
absence of backups or source rewrites, output failures, v1 reading without
conversion, invalid flag combinations and actionable retired-command help.
They reject mixed/unsupported/inherited schemas, missing/unregistered files,
counter corruption and dangling dependencies. Existing permanent transaction,
recovery, model, query, mutation and external-adapter tests are retained.

Final normal/race/vet results, real-workspace version/scope/readiness queries,
backup/reference/privacy checks and the completed handoff are recorded in the
final manifest and owning point verifications. No Sec/manual sources, main Git
index, commits or pushes are changed by this cleanup.

Actual final results: normal cmd/yamlstatus **2.183s**, internal/governance
**3.639s**; race **18.264s** and **17.258s**; vet and targeted retirement tests
passed. Actual production integrity/decision checks, per-file statistics,
exact/cumulative 0.1.1 queries, all scopes, ready selection and both read-only
update no-op forms passed. All Go checks/builds used MemoryMax=2G,
MemorySwapMax=0, GOMAXPROCS=2 and GOMEMLIMIT=384MiB. The replacement executable
was built with `-trimpath` and checked for private paths.
