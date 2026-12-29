# V2-10 historical pre-cutover review

Historical snapshot prepared 2026-12-29 before authorization. The owner has
subsequently authorized the production cutover; see the
[installed result](yamlstatus-v2-cutover-result.md). The text and counts below
retain the original reviewed snapshot.

**At this review, production was schema v1.** This report prepares
[V2-10](yamlstatus-v2-implementation-plan.md#v2-10--controlled-repository-cutover);
it does not approve or execute production migration. The earlier V2-03 approval
covered its 31 source corrections only. The initial target remains the already
approved **0.1.1**; no new target-version decision is requested.

## Exact reviewed input

- Current production Git reference: `666435d7a80d2d578c3e1816d67bc035960e072f`.
- Clean isolated Git recovery baseline: `911f9c193cc68f41cc5f58902226308d39f559b5`.
- The isolated baseline captures the registered ledger, decision/bug authority,
  Go module files and the three source packages needed by yamlstatus. It is a
  separate local recovery repository; the main checkout index, commits and
  unrelated working files were not changed. No Sec/manual sources were copied.
- All 46 registered fragment hashes and the index hash match the freshly
  reviewed production input. The [JSON manifest](yamlstatus-v2-cutover-review.json)
  records each source/candidate hash, scope, prefix, ID range and next counter.
- The complete semantic report is retained locally with the recovery baseline.
  The manifest records its digest and the complete point-map digest, without
  committing the 40 MB report or exposing machine-specific paths.

| Preserved data | Before | Candidate |
|---|---:|---:|
| Integrations | 360 | 360 |
| All work points | 7205 | 7205 |
| Implemented | 5787 | 5787 |
| Partial | 62 | 62 |
| Remaining | 1356 | 1356 |
| Integration verifications | 3551 | 3551 |

**0 migration diagnostics.** Registration order and compiler/library scopes are
preserved. All source metadata is accounted for; absent historical information
is not invented. Current source additions are included in this fresh snapshot.

## Rehearsal and independent verification

A trimpath executable was built from the isolated recovery baseline. The
complete copied workspace was migrated under the normal shared transaction
engine with backups. Installed validation passed; a second write request was a
no-op. Per-file statistics, exact `-target 0.1.1`, cumulative `-through 0.1.1`,
compiler/library scope and integration selection returned valid JSON.

An independent Python/YAML-node checker compared all source fields and candidate
field destinations from the semantic report against original backups and the
actual installed files: **92,879 value nodes,
360 integrations and 7,205 point
mappings**. It checked original hashes for the four privacy-redacted report
values. Every fragment's original and installed hashes matched the report.

Normal tests passed: cmd/yamlstatus 3.525s; internal/governance 5.908s.
Race tests passed: 27.848s and 28.171s. Vet passed. All Go checks/builds used
MemoryMax=2G, MemorySwapMax=0, GOMAXPROCS=2 and GOMEMLIMIT=384MiB.
This verifies an **isolated copy**, not installed production v2 data.

## Proposed production operation

One integrator controls the cutover. Pause other governance, decision and tool
edits, approve the baseline and live write, then require a fresh preview to match
the manifest's source snapshot. If it differs, review the changed input first.
The preview, staged and installed data must all pass the existing validations.

```sh
# YAMLSTATUS_V2_BIN names the reviewed trimpath executable.
"$YAMLSTATUS_V2_BIN" --update -dir governance -json > "$MIGRATION_PREVIEW"
# After explicit owner authorization of the matching snapshot:
"$YAMLSTATUS_V2_BIN" --update --write --keep-bak -dir governance -json > "$MIGRATION_RESULT"
"$YAMLSTATUS_V2_BIN" check
"$YAMLSTATUS_V2_BIN" --update -json
"$YAMLSTATUS_V2_BIN" -detailed -target 0.1.1 -scope all -json
```

Keep the original-byte backups and recovery evidence through acceptance. On a
publication/recovery error, inspect the shared lock/journal; do not delete them
or retry blindly. Preserve compatibility readers and the converter until the
owner accepts the actual installed migration report. Only then finish V2-11
converter removal, current documentation/AI instruction consolidation and final
production validation/handoff. A successful rehearsal is not that acceptance.

## Remaining gate

The owner must explicitly approve the live write after this review, as required
by V2-10 step 3: “Owner explicitly approves the live --write operation after
seeing the plan.” Final production acceptance is separately required before
one-time conversion code is removed. No implicit approval is recorded here.
