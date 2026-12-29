# Installed governance schema-v2 migration

**State: installed, verified, explicitly accepted by the owner; cleanup complete.**

The owner explicitly requested an exact backup in `bak/`, the live switch and
restoration if it failed. The complete registered workspace was migrated through
one exclusive shared-engine transaction bound to the exact reviewed source
snapshot. Publication committed with installed validation and no rollback,
uncertain commit, cleanup-pending or recovery-required state.

## Recovery

Exact original snapshot: `bak/governance-v2-20261229T223228Z/` — 436 files,
including the complete governance data, tool sources/binary, affected documents,
decision/bug authority and coordination file. `manifest.json` verifies every
saved regular file by SHA-256. Raw backup contents and retained YAML siblings
are Git-ignored. The backup also has a clean isolated Git reference:
`307f775fca84b9cfd9d26d3783e510258b926109`. The main repository index/commits were not changed.

Run `python3 bak/governance-v2-20261229T223228Z/restore.py` to verify the backup without changing
anything. `--write` is the explicit restoration operation; stop other writers
first. It refuses an active lock, unresolved engine transaction evidence or
changed cutover-created files. For an interrupted transaction use the common
`yamlstatus lock status` / `lock recover` flow first; never delete journal/lock
artifacts to force a restore. See the backup's `RESTORE.md` for exact coverage.
The original per-file `.yaml.bak` copies are retained under the backup
folder's `retained-yaml/governance/` as an additional safeguard. They were
verified byte-for-byte before relocation under an exclusive filesystem lock;
leaving these protocol siblings next to the ledger would block later writes.

The guarded restoration was exercised in a disposable copy after the switch:
all **436 original files** were restored with exact hashes and modes, the three
explicitly recorded new files were removed, and an unrelated sentinel survived.
Production was not restored and remains validated schema v2.

## Preserved migration data

| Item | Original | Installed |
|---|---:|---:|
| Registered fragments | 46 | 46 |
| Index schema | 1 | 2 |
| Integrations | 360 | 360 |
| All work points | 7209 | 7209 |
| Implemented | 5800 | 5800 |
| Partial | 60 | 60 |
| Remaining | 1349 | 1349 |
| Integration verifications | 3552 | 3552 |

Every fragment explicitly declares schema 2; default target remains **0.1.1**.
Prefixes, counters, IDs, state lists, scope and substantive metadata match the
migration map. Historical omissions remain absent. Compiler and library counts
are separately preserved in the [result manifest](yamlstatus-v2-cutover-result.json).

An independent YAML-node checker compared original backups and the actual
installed files against all source and destination values in the semantic
report: **92,899 value nodes, 360
integrations and 7,209 ID mappings** passed. Four
privacy-redacted report values were checked by their original hashes. All source
and installed candidate hashes matched before progress bookkeeping.

## Operational verification

- Complete workspace check passed.
- Repeated migration was a validated no-op, without a second publication.
- Per-file statistics, exact/cumulative target filters, compiler/library scope,
  integration selection and ready sequential selection passed.
- Decision-blocker checks passed after a bounded reader compatibility fix for
  the optional `version` SemVer metadata already in actual decision records.
  Source decision data was not modified; version does not imply a point target
  or closed decision. Parse, omission, serialization, edits and removal are tested.
- Current schema/CLI examples, help and AI editing instructions were synchronized.
- Normal tests passed: cmd/yamlstatus 1.881s, internal/governance 3.832s.
- Race tests passed: 17.324s and 18.684s; vet passed. Go checks/builds used
  MemoryMax=2G, MemorySwapMax=0, GOMAXPROCS=2 and GOMEMLIMIT=384MiB;
  the installed executable uses `-trimpath`.

## Progress and acceptance boundary

The preserved counts above describe the mechanical migration. Subsequent
controlled v2 point transitions record completion of GOV-000108 through
GOV-000112 and GOV-000117, with fresh evidence, preserving their IDs and
all unrelated points. This changes governance.yaml Remaining **9 → 3**;
it is implementation progress after reconciliation, not migration data loss.

The owner explicitly accepted this installed report (GOV-000113). The subsequent
converter retirement (GOV-000116) and final verification/handoff (GOV-000118)
complete governance.yaml: Remaining **2 → 0** for this cleanup. All historical
migration fidelity metrics above remain unchanged. The
[cleanup report](yamlstatus-v2-cleanup.md) and its
[manifest](yamlstatus-v2-cleanup.json) preserve retired paths and source hashes,
the fresh accepted-v2 backup and actual normal/race/vet and operational checks.
Permanent validation, ordinary v1 reads, queries, native editing and guarded
recovery remain. The original source/data backups remain Git-ignored.

The previous cutover-review files are historical reviewed snapshots. This
installed report records the owner's authorization of the exact current source
backup and the actual production operation. No Sec/manual source files changed.
