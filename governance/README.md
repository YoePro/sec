# Governance ledger fragments

`governance/` is the canonical, split implementation-status ledger.  It
replaces the large root ledger as the place for all new governance work.

## Read only what applies

1. Read this file and `index.yaml`.
2. Open the fragment whose `area` owns the requested behavior.
3. Read rulebooks and corrections named by that fragment's integrations.
4. Follow cross-links only when they affect the requested behavior.

Do not load every fragment merely to work in one area.

## Approved v2 design and rollout

[Governance Schema v2](governance-schema-v2.md) revision 1.1 is the approved
design contract. The [implementation plan](yamlstatus-v2-implementation-plan.md)
defines V2-01 through V2-11, tracked by the eleven `governance.yamlstatus-v2-*`
integrations in [governance.yaml](governance.yaml). The original supplied
tracking input is archived under `rules/corrections/applied/`.

The live index and fragments still use schema v1 and the fragment contract
below. New v2 code initially operates on synthetic inputs. An internal loader's
ability to recognize a v2 header does not mean the CLI can validate a v2 ledger.
Closed-model validation, workspace validation and migration have separate gates.
The production cutover requires the reviewed dry-run and explicit owner approval
specified by V2-10. Do not convert the live ledger merely because a v2 package
has been implemented.

## Fragment contract

Every fragment uses the header:

```yaml
schema_version: 1
area: example-area
purpose: Short ownership description.
integrations: []
```

`integrations` uses the entry shape and status vocabulary of the retired root
ledger: `implemented`, `partial`, and `planned`.
An integration has one canonical owner.  Related work is referenced through
rulebook paths or integration IDs; it is never copied into a second fragment.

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
test evidence, not another work state. `verification` records actual runs. `plans` records structured plan evidence,
not planned work items.
`normative`, `obligations` and rule requirements describe the specification;
`evidence` and foundation/baseline records preserve implementation audits/history.
`excluded` records scope exclusions. `cross_references` and dependency metadata
refer to work owned elsewhere and must not become a second backlog. Active work
must be recorded in one of the three state lists of its canonical owner.

`yamlstatus check`, statistics, selection and snapshots reject non-canonical point
fields, duplicate points and unknown list/map metadata containers. The explicit
metadata vocabulary is maintained in `cmd/yamlstatus/checklist_policy.go`; adding
metadata requires defining its meaning there rather than hiding work in an
unrecognized field. Scalar descriptive metadata remains extensible.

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
