# yamlstatus v2 — Implementation and migration plan

| Field | Value |
|---|---|
| Revision | 1.1 |
| Date | 2026-12-25 |
| Status | Proposed implementation package boundaries; approved schema design |
| Contract | governance-schema-v2.md, revision 1.1 |
| Inventory | sec-governance-v1-inventory-for-v2-20261225.md |
| Main HEAD checked for planning | 5d7ec6e70d2d97ed59197f2571198547d894e9b7 |

## 1. Goal and rules of engagement

Implement the agreed governance schema v2 in the existing Go yamlstatus
tool. Preserve current function and JSON output where compatible, reuse the
existing v1/Y01 strict index validation and Y14 listfiles JSON, and
progressively establish internal/governance as the reusable domain engine.
Do not start a parallel competing tool or a database/MCP project.

Every coding agent receives governance-schema-v2.md before implementation.
Use the inventory for historical migration coverage, not as the current
working tree. The owner approves package boundaries and assignments.
Package IDs V2-01 to V2-11 are local planning labels, not work-point IDs
or replacements for existing Y-series tasks; do not write them into the
ledger as new obligations unless explicitly instructed.

All code, tool diagnostics, tests and technical documentation are in
English. Read repository AGENTS.md and current relevant source before
editing. Record the starting commit and reconcile concurrent changes.
Avoid unrelated formatting, broad refactors and changes to other agents'
work. Do not invent status, timestamps, expectations, verification,
versions, IDs or new schema fields. Report real ambiguities to the owner.

## 2. Package sequence

| Package | Deliverable | Prerequisites | Can be developed in parallel with |
|---|---|---|---|
| V2-01 | Typed schema/model and local document validation | Agreed contract | V2-02 (separate transaction module), V2-03 inventory review |
| V2-02 | Transaction, workspace lock, recovery | Agreed contract | V2-01, V2-03 |
| V2-03 | Read-only fresh inventory and manual data reconciliation plan | v1 source, audited inventory | V2-01, V2-02 |
| V2-04 | Workspace validation, identity and allocation | V2-01, V2-02 | V2-05 once shared model APIs agreed |
| V2-05 | Version-aware queries, statistics, detailed JSON | V2-01; V2-04 for final global queries | V2-04 with disjoint files |
| V2-06 | Point mutation operations and evidence | V2-02, V2-04, V2-05 | V2-07, V2-08 with API/file boundaries |
| V2-07 | Decision register and independent bug references | V2-01, V2-02, V2-04; existing register format verified | V2-06, V2-08 |
| V2-08 | Readiness, claims and work selection | V2-02, V2-04, V2-05; V2-07 for final readiness | V2-06, V2-07 with adapters |
| V2-09 | Temporary v1-to-v2 converter and semantic report | V2-01 to V2-05; V2-03 approved corrections | V2-06 to V2-08 on synthetic fixtures |
| V2-10 | Full repository migration and acceptance | V2-01 to V2-09, owner authorization and approved target version | None for live ledger writes |
| V2-11 | Cleanup, documentation, MCP-ready engine boundary | V2-10 accepted | No removal of legacy converter before acceptance |

Dependency order is a correctness constraint, not a requirement to serialize
all coding. Agree shared API contracts before parallel implementation and assign
one owner per source area. Integrators must synchronize before merging.
In particular, do not let separate branches allocate same-prefix live IDs
without coordination. Up to V2-10, work on code and test fixtures, not
live migration of the governance ledger. Any necessary existing governance
bookkeeping during development must continue using the appropriate current
schema, with explicit coordination.

## 3. Package specifications

### V2-01 — Typed schema and local validation

**Goal:** Implement the closed v2 document model from the contract §§2–5,
including the 95-field migration destination vocabulary, independently from
transaction, repository-wide identity and migration logic.

- Define version-dispatched index, registration, fragment, integration, point
  and named subobject types. Establish the initial internal/governance boundary.
- Enforce requiredness, types, strict unknown/duplicate keys, valid dates,
  canonical version grammar, point-ID syntax and canonical generated numbers,
  priorities, required state lists, verification and comment shapes.
- Reject trailing YAML documents and invalid additional document decodes.
  Supply actionable diagnostic paths, line context where available.
- Handle supported v1 and v2 separately; preserve existing Y01 v1 checking
  behavior and standalone inspection. Do not treat malformed indexes as absent.
- Provide local validation results with an explicit coverage distinction.
- Use small synthetic valid/invalid fixtures for every object and record type.
  Include positive historical omissions (legacy verification/date/expectation
  absent), empty lists, invalid scalar types, unknown nested fields and nulls.
- No live data migration or migration-specific field rewriting, no allocator,
  CLI mutation, lock, claim or MCP work in this package.

**Acceptance:** v1 existing tests still pass, complete synthetic v2 example
validates locally, each closed-object boundary has negative tests, no
unsupported behavior is silently accepted. Report any exact field naming
or type contradiction before expanding the schema.

### V2-02 — Safe transactions and workspace lock

**Goal:** Reusable mutation infrastructure implementing contract §10.
This is permanent code, not a migration-specific temporary routine.

- Define exclusive writer and race-free reader coordination for one workspace.
- Implement journaled multi-file staged writes with temporary sibling files,
  full candidate validation callback, original-to-backup and temp-to-original
  replacement, final validation callback, commit and cleanup.
- Track all affected paths, current path, owner, operation time, phase and
  durable recovery information. Never overwrite unrelated existing backups.
- Provide explicit lock status, recovery and release operations; do not
  remove an active or incomplete-recovery lock blindly.
- Support --keep-bak. Distinguish committed-but-cleanup-pending from
  incomplete/rollback-required.
- Use injected failures or controlled process termination at every phase,
  including journal writes, each replacement, final validation, rollback,
  backup removal and release. Tests use disposable directories.
- Include lock contention and concurrent readers, read/write overlap,
  invalid temp output, process exit after first backup, after first install,
  after last install, and after the durable commit but before cleanup.
  Check that all original bytes are preserved or fully committed, never a
  half-published successful result. Report durability limits on the target
  platform.

**Acceptance:** All failure-injection tests demonstrate recovery or explicit
safe recovery-required reporting; no data loss on an injected ordinary error;
local transaction API can be used without knowing governance schema contents.

### V2-03 — Fresh inventory and manual v1 reconciliation

**Goal:** Eliminate unnecessary one-use repair code.

- Check current main/implementation baseline before scanning. Inventory
  registered fragments, integration fields/shapes, point lists and IDs,
  verifications, historical dates, references and substantive YAML comments.
- Reconcile with the 2026-12-25 inventory. Revisit all 19 known state
  disagreements including the three empty implemented integrations and the
  three accidental prose-looking maps. See contract §11.8 for exact IDs.
- Prepare small, reviewable manual edits for verified corrections and
  unambiguous text quoting. Do not equate old completion with missing point
  evidence; do not fabricate work points or erase historical notes.
- Review historical booleans/nulls and distinguish bug references from
  correction documents. Determine current decision/bug register locations and
  schema for V2-07. Identify new fragments requiring approved prefixes.
- Produce a before/after reconciliation log including exact paths,
  integration IDs, changed values and rationale. Owner approves meaningful
  edits; keep them separate from the mechanical migration commit.

**Acceptance:** Fresh inventory can be reconciled with all 95 mapped fields,
or new findings are explicitly blocked for review; status corrections and
information-bearing comments have documented dispositions. No broad
one-off fix command added to permanent yamlstatus code.

### V2-04 — Workspace validation, IDs and index

- Validate registration/path/scope policy and v2 prefix uniqueness.
- Load only registered fragments and detect missing/unregistered fragments;
  exclude licensing, auxiliary registers, .yamlstatus and transaction files.
- Validate global integration/point/legacy ID uniqueness and origin counters;
  cross-file dependency references, hard dependency cycles and broken
  references at their proper namespaces. Represent partial coverage explicitly.
- Allocate canonical IDs only under the transaction lock, using persistent
  per-prefix counters, no reuse, maintaining identity on movement.
- Warn for supported mixed-version workspaces and refuse misleading full-v2
  operations; do not downgrade a broken index to a standalone view.
- Preserve existing check and listfiles JSON behavior where unchanged;
  integrate with V2-01 local validation and V2-02 transactions.

**Acceptance:** Tests include duplicate IDs across files and separate list
states, moved points with older origin, counter behind existing ID, prefix
collision, unknown registration, malformed index, unsupported version,
standalone scope, dangling dependency and cycles, allocation at 999999/1000000,
and simulated merged branch conflict. No auto-renumbering.

### V2-05 — Version-aware queries and reporting

- Resolve targets by point > integration > fragment > index. Preserve
  separate actual implemented_in and target_version.
- Derived integration state, version exact/cumulative filtering, library vs
  compiler views, no in-scope-point behavior, additive rules/code/tests.
- Implement detailed per-file and integration stats, point IDs and context;
  retain existing -listfiles -json, search, snapshots, diff, selectors and
  query semantics except intentional v2 changes. Make new structured outputs
  explicit about filters and validation coverage.
- Preserve effective targets for default changes and moves via shared
  functions; the actual writes are V2-06. Never misreport unknown or
  unavailable v2 state of legacy records.

**Acceptance:** Exact and cumulative reports for multiple SemVer release and
pre-release cases, empty fragment/integration, no points in filter, all states,
mixed scopes specifically stdlib excluded from compiler view; verify counts
and output compatibility with tests. No fixture forces historical 7,038
points as a hardcoded current count.

### V2-06 — Point operations and verification

- Add/show/edit, state transitions mark-done/mark-partial/reopen, optional
  comments, verify, move, remove, priority, dependency edits, reschedule.
  Reuse existing new/set/edit operations only where semantics are identical.
- Immutable canonical/legacy IDs and allocation through V2-04; changes
  including counter update are one V2-02 transaction. Require explicit
  successful dated current point evidence for mark-done, permit migrated
  historical evidence omissions, preserve evidence and notes on reopen.
- Fill dates for new creation/completion events only; never invent
  implemented_in, acceptance expectation, historical dates or authors.
- Preserve effective target and existing inherited references when moving;
  make rescheduling explicit and default changes non-retroactive unless
  specifically requested. Check dependencies and deletion references.
- Give preview and explicit write authorization for structural mutation;
  validation before publication, useful diagnostics, no silent writes.

**Acceptance:** Test every legal transition, forbidden completion without
evidence, explicit manual verification, failure evidence, reopened work,
cross-fragment moves, retained effective version and inherited references,
comments, removal with dependents, preview no changes, and transaction
rollback with counter unchanged.

### V2-07 — Missing decisions and bug references

- Inspect the existing missing-decisions.yaml, existing -md path, separate
  bug tracking system and rulebook synchronization conventions before
  settling adapter structs. Do not impose the point schema on decisions.
- Add/use implemented-decisions.yaml with complete archived records.
  Implement md list/show/add/edit/refs/check/close using shared engine,
  active-by-default results and explicit archive views.
- Move the full decision record transactionally on approved normative
  closure and synchronization, independent of compiler completion.
- Check uniqueness across active/archive and resolve point-level
  blocked_by_decisions IDs against both. Unknown must not be silently closed.
- Validate bugs as references where the separate tracker is available;
  otherwise label verification unavailable. Preserve correction documents
  and historical findings independently. No bug lifecycle management.

**Acceptance:** Known/unknown/active/archived cases, duplicate register IDs,
archival rollback, preserved full payload, active-only list, point readiness
adapter, missing tracker coverage and existing -md compatibility.

### V2-08 — Readiness, selection and local claims

- Ready = partial/remaining + all hard dependencies implemented + decisions
  closed + not actively claimed. Distinguish blocked reasons.
- Random selection default, deterministic sequential flag with version,
  priority, prefix and numeric suffix order; respect filters.
- Atomic select-and-claim under V2-02; local gitignored
  governance/.yamlstatus/claims.yaml, no claims in ledger fields.
- Lease default two hours, actual claim identity, claimed_at and expires_at
  timestamps, list/renew/release, expiry recovery. Use injected clock and RNG
  interfaces for repeatable tests. No promise of cross-checkout reservations.

**Acceptance:** Test priority/tie ordering, random eligibility (not exact
unseeded random order), blocked dependencies/decisions, no eligible point,
expiry at boundary, renewal, non-owner/active claim protection, concurrent
claim race, crash/stale claim recovery, untracked state exclusion and
interactions with completion/removal.

### V2-09 — Temporary conversion and semantic audit

- Use V2-03 results, locked prefix table and approved initial target version "0.1.1".
  Explicit mapping for all 95 observed integration fields, point conversion,
  all nested shapes, credible provenance, no catch-all legacy or extension
  bag. Reject unknown/conflicting values.
- Preserve record order, identities via legacy_id and exact descriptions;
  deterministic allocation (integration order, implemented, partial,
  remaining, each list's order). Populate counters from actual allocations.
- Convert verification field to verifications losslessly; retain scope.
  Do not synthesize missing expectations/dates/implementation versions or
  treat test requirements and audit findings as work points.
- Implement --update preview and --write transactional application via
  V2-02, strict candidate/final validation, version dispatch and no-op on
  valid already-migrated input. Dry-run has no ledger changes.
- Produce the report specified in contract §12, including point ID map and
  complete semantic before/after field accounting. No forced migration if
  discrepancies remain.
- Isolate v1-specific conversion rules so they can be removed after accepted
  migration. Use actual historical examples as small test fixtures, not
  hardcoded production path special cases.

**Acceptance:** 95-field coverage, representative all-shape records,
deterministic ID mapping, no dropped metadata, unknown type failures,
approved corrections tracked, migration dry-run unchanged, second run no-op,
transaction failures recovered, and a read-only real-workspace migration
rehearsal whose report matches actual source counts. No live execution
before V2-10 authorization.

### V2-10 — Controlled repository cutover

One integrator controls the live migration window. All other edits to the
ledger, decisions and relevant tool must be paused or merged first.

1. Confirm required packages and tests merged, clean agreed source baseline,
   inventory/reconciliation approval and default_target_version: "0.1.1"
   (unless explicitly superseded by the owner before cutover).
2. Run fresh inventory and complete dry-run; inspect report and all anomalies.
3. Owner explicitly approves the live --write operation after seeing the plan.
   Keep the starting Git commit/reference recoverable. Use --keep-bak for
   this initial cutover if owner wants backup files retained.
4. Execute the full registered workspace migration under the shared lock.
5. Validate complete installed v2 documents, compare semantic report
   independently, verify counts/IDs/references and run final yamlstatus check.
6. Re-run update as no-op. Exercise main query/statistics/selection operations
   against v2 without mutating production points. Run test/race/vet.
7. Submit the report for owner acceptance. If a failure happens, recover
   through the recorded journal; do not bypass the lock or delete evidence.
8. Keep data migration commit distinct from tool code and manual preparation
   commits wherever feasible.

**Acceptance:** Every gate in governance-schema-v2.md §12 passes; no unnoticed
information loss; owner reviews and accepts the report and migration.

### V2-11 — Cleanup and future MCP boundary

- After cutover is accepted, remove temporary v1-to-v2 special conversion
  and one-time repair code that no longer has a supported use. Retain
  permanent strict version dispatch, validation, transaction, query and
  mutation code; preserve compatibility for agreed supported read paths.
- Consolidate public CLI documentation, governance/README.md, examples and
  migration report locations. Verify no misleading old v1 schema examples
  remain in current instructions.
- Review internal/governance API boundaries for later MCP adapter: structured
  typed input/output, explicit diagnostics, read/query vs mutation,
  shared validation, no CLI-only logic required by the adapter.
- No MCP transport, SQLite, remote lock service or independent history
  store in this package. Record future-dependent limitations explicitly.
- Final tests, race tests, vet and real v2 read-only verification.

## 4. Verification and handoff requirements for every coding assignment

Each agent shall provide:
- Starting and resulting commit/reference, changed files, a concise account
  of implementation and known limitations; any parallel integration work.
- Tests added (positive and negative), actual commands and actual results.
  Run the relevant Go test suite with -race and go vet when applicable:
  e.g. go test -race ./cmd/yamlstatus/... ./internal/governance/... and
  go vet ./cmd/yamlstatus/... ./internal/governance/... after the new
  package exists. Adjust actual commands to existing package layout and
  record what was truly run.
- Unchanged existing listfiles JSON/check/stat results for v1 where the
  package must preserve them.
- No unchecked assumptions on spec fields, no unresolved conflicts hidden
  in defaults. Flag any question requiring owner approval with a small
  source example.
- Relevant documentation update and the project's existing handoff
  convention where appropriate. Do not create a fictitious completed
  governance obligation or change existing ledger state to reflect a task
  that is not actually recorded.

Cross-package integration must include end-to-end negative tests and
real-source dry-run comparison, not merely unit tests or synthetic examples.
The report must distinguish "tests pass", "data valid", and "migration
semantically confirmed".

## 5. First assignment ready to hand to Claude

Send Claude the two documents (the schema contract and this plan), plus
access to the current Sec repository. The following is the first bounded
coding task and can also be given to Codex. V2-02 can run in parallel in a
separate branch once the transaction interface boundary is agreed.

> Implement V2-01 from yamlstatus-v2-implementation-plan.md against
> governance-schema-v2.md revision 1.1. Read repository instructions and the
> current cmd/yamlstatus source, including Y01 and Y14. Establish the
> internal/governance schema/model boundary and strict local v2 document
> validation, preserving all supported v1 behavior. Implement only schema
> types, parsing and validation of document-local constraints; no live
> migration, ID allocation, transaction infrastructure, CLI write commands,
> decisions, claims, MCP or database. Do not alter live governance YAML to
> schema v2. Use synthetic fixtures for the entire closed model, including
> all metadata objects, legacy omission cases and malformed inputs. Report
> any contradiction or missing concrete field/type decision before guessing.
> Run relevant existing and new tests with -race and go vet; report actual
> commands, results, starting commit and changed files. Coordinate any
> existing handoff or ledger update with the owner and other agents.

The first alternative parallel assignment, V2-02, must be independent of
the data model implementation and use disposable fixtures. Do not allocate
the same files or live ledger writes to both agents.

## 6. Required owner inputs before live migration

- The initial Sec default_target_version is approved as "0.1.1". Confirm
  the approved value in the dry-run report; do not hardcode a guessed
  alternative or infer historical implemented_in values.
- Approve V2-03 manual dispositions, including any data or prefix changes
  since the historical inventory.
- Confirm actual decision/bug register format and any compatibility changes
  required by V2-07.
- Approve the dry-run and final acceptance report in V2-10.

No additional database, network service, centralized ID registry, or
one-off permanent repair commands are required for v2.
