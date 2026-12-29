# Governance ledger fragments

`governance/` is the canonical, split implementation-status ledger.  It
replaces the large root ledger as the place for all new governance work.

## Read only what applies

1. Read this file and `index.yaml`.
2. Open the fragment whose `area` owns the requested behavior.
3. Read rulebooks and corrections named by that fragment's integrations.
4. Follow cross-links only when they affect the requested behavior.

Do not load every fragment merely to work in one area.

## Current schema and rollout

The index and all 46 registered fragments use **schema v2**, with the approved
`default_target_version: "0.1.1"`. The owner authorized the 2026-12-29 cutover
with an exact backup in the Git-ignored `bak/` directory. See the
[installed result](yamlstatus-v2-cutover-result.md) and its manifest for actual
source/candidate comparison, validation and recovery evidence.

[Governance Schema v2](governance-schema-v2.md) revision 1.1 is the design
contract. The [implementation plan](yamlstatus-v2-implementation-plan.md) defines
V2-01 through V2-11, tracked in [governance.yaml](governance.yaml). The
[pre-cutover review](yamlstatus-v2-cutover-review.md) is historical evidence,
not the current installed-state report. The installed report has been accepted and temporary conversion code removed;
see [cleanup](yamlstatus-v2-cleanup.md). Normal reads and edits never migrate
implicitly; `--update` only validates the current explicit-v2 workspace.

## Fragment contract

The registered index supplies the default target, scope, permanent prefix and
next-point counter. A fragment may override the target as specified by the
schema. Its work points have persistent IDs; every integration has all three
state lists, including empty lists:

```yaml
schema_version: 2
area: example-area
purpose: Short ownership description.
integrations:
  - id: example.integration
    implemented: []
    partial: []
    remaining:
      - id: EXAMPLE-000001
        description: A concrete implementation obligation.
```

The example assumes a registered `EXAMPLE` prefix with the next counter at
least 2. New point IDs and counters are allocated transactionally by
`yamlstatus point new`; do not fabricate them. Integration status is derived,
not stored. Preserve unknown historical dates, versions and verification facts
as absent rather than inventing them. Each integration has one canonical owner.

Use `yamlstatus point show ID` for an exact point and
`point mark-done -result "PASS: actual evidence" -success -write ID` to complete
it. See [CLI documentation](../cmd/yamlstatus/README.md) for controlled changes,
version/scope filters, decisions and compatible integration edits.

## Checklist accounting

Work items have exactly one canonical state list: `implemented`, `remaining` or
`partial` (owner decision 2026-12-06). No alternate names or parallel lists are
allowed, including `unimplemented`, phase-specific `*_remaining`, `todo`,
`deferred`, `known_holes` or `incorrect_or_partial`. Preserve a work item's stable
ID when moving it. The same ID or identical text cannot occur twice in the owning
integration's state lists. Nested state lists under metadata are also forbidden;
requirement IDs and acceptance clauses remain specifications, with historical
implementation notes under evidence. Phase labels belong in the item's text, not its key.

`tests`, `required_tests`, `required_fixtures` and `required_test_families` specify
test evidence, not another work state. `verifications` records actual runs, with historical omissions preserved. `plans` records structured plan evidence,
not planned work items.
`normative`, `obligations` and rule requirements describe the specification;
`evidence` and foundation/baseline records preserve implementation audits/history.
`excluded` records scope exclusions. `cross_references` and dependency metadata
refer to work owned elsewhere and must not become a second backlog. Active work
must be recorded in one of the three state lists of its canonical owner.

`yamlstatus check`, statistics and queries reject non-canonical point fields,
duplicate identities and unknown metadata. The closed v2 vocabulary lives in
`internal/governance/records_v2.go` and `metadata_v2.go`; extensions require an
explicit schema meaning and validation. Legacy standalone inputs retain their
separate compatibility policy; they do not weaken the registered v2 contract.

The 2026-12-06 normalization exposes previously uncounted work; an increase in
Remaining from that migration is a corrected baseline, not newly invented work.
No feature is implemented merely by moving or normalizing its ledger entry.

## Semantic IR schema ownership

`governance.semantic-ir-v2` owns the executable-schema maintenance policy in
[internal/ir/semantic/SCHEMA.md](../internal/ir/semantic/SCHEMA.md). It identifies
the single version authority, compatibility boundaries and coordinated change
procedure. Semantic IR schema numbers, rulebook revisions and Sec MLIR dialect
schemas are independent; package completion does not change them automatically.

[semantic-ir-amendments.md](semantic-ir-amendments.md) maps every retained
package amendment and report to canonical responsibilities and live status
owners, and defines the maintenance workflow for future packages.

## Known holes

A verified soundness hole (an invalid program the compiler currently
accepts) is recorded as a `remaining` item of the owning integration that
starts with `known hole (verified YYYY-MM-DD):`, names a minimal accepted
example and the violated rule.  List them with:

```text
grep -rn "known hole" governance/
```

Remove the item, and record the fix under `implemented`, when the hole is
closed.

## Legacy ledger

The root `implementation-status.yaml` was fully migrated into these fragments
and deleted on 2026-10-10.  Every integration, including the moved ones with
their IDs and history, now lives in exactly one fragment.  Historical
verification commands inside entries may still name the retired file.

Keep `index.yaml` small: it registers fragment paths and ownership only.  Add
or rename a fragment through the index in the same change.  Do not put full
integration entries or copied status text in the index.
`yamlstatus check` validates the index against its schema version (required
`schema_version`, `fragments`, and `path`/`owns` per entry; `implementation_scope`
`compiler` or `library`; unique, canonical paths inside this directory) and
reports unregistered and missing fragments; see
[cmd/yamlstatus/README.md](../cmd/yamlstatus/README.md#index-validation).

## Choosing a fragment

Choose the primary semantic owner, not every affected compiler phase.  For
example, a raw-pointer integration that reaches Semantic IR and lowering still
lives in `memory.yaml`; a backend-only Sec MLIR package lives in
`lowering.yaml`.  Use `governance.yaml` only for governance/traceability work,
not as an overflow file.

## Analysis ownership

[analysis-ownership.md](analysis-ownership.md) maps the specialized analysis
rulebooks to their existing fact and implementation-status owners, separates
coordination from consumers, and indexes P1–P14 as implementation history.
Follow its links to the live owning integration; the map contains no duplicate
analysis checklists.
