# Sec Governance Schema v2

| Field | Value |
|---|---|
| Revision | 1.1 |
| Date | 2026-12-25 |
| Status | Consolidated design contract for implementation |
| Schema version | 2 |
| Replaces | governance-schema-v2-draft.md (revision 0.1, 2026-12-11) |
| v1 inventory baseline | e78af899d84b3bd95bde4e305f029421f5007bef |
| Latest checked main HEAD | 5d7ec6e70d2d97ed59197f2571198547d894e9b7 |

## 1. Purpose and authority

The governance ledger is the authoritative record of Sec implementation
obligations and their status. Version 2 makes each work point individually
addressable, adds version-aware planning and controlled mutation, and supplies
a shared foundation for CLI and a later MCP service. YAML remains authoritative;
Git is the sole change-history mechanism. Do not introduce a database, a new bug
tracker, an independent event/history log, or a new MCP server as a prerequisite.

This document consolidates the owner-approved design decisions. Sections 2–10
give the intended contract; §11 gives the explicit v1 conversion map; §12 gives
the migration acceptance gates. Concrete serialization conventions and CLI
argument spellings needed to make the decisions implementable are specified
below; where an actual value or semantic policy has not been agreed, §13
identifies the necessary owner input rather than supplying invented data. The
companion implementation plan is subordinate to this document. The older design
draft and inventory are historical source material, not competing specifications.

Relevant sources in the repository: governance/index.yaml, governance/README.md,
cmd/yamlstatus (including existing Y01 index checking and Y14 listfiles JSON).
The inventory covers the registered implementation fragments, not licensing
or other registers. The current source must be inspected at the implementation
baseline before changes are made; the historical inventory's counts are not
constants to embed in code.

## 2. Common representation and validation

### 2.1 Documents and validation

- Valid canonical documents are single YAML mappings. Reject duplicate mapping
  keys, malformed YAML, trailing documents, unknown keys, and wrong types.
  Validate the complete object including nested mappings and sequence members.
- The model is closed: no arbitrary extensions, generic metadata map, or
  catch-all legacy object. New fields require an explicit schema decision.
- Text is a YAML string; required identifying/description text must not be
  empty or whitespace-only. Preserve meaningful multiline text. A sequence
  is not interchangeable with a scalar or mapping. An optional field is
  omitted if unknown; do not generate nulls or fictitious values.
- Calendar dates use exactly YYYY-MM-DD and must be real Gregorian dates.
  Emit date scalars as quoted strings. A timestamp (operational state only)
  is a UTC date-time with a Z suffix, including date and time, to distinguish
  events during a day. Use an RFC 3339 representation, e.g.
  2026-12-25T10:15:00Z.
- Sec versions and document revisions are strings, never floating-point numbers.
  Sec version fields use SemVer 2.0.0 (major.minor.patch, optional pre-release
  and build metadata); rulebook revisions and release-series labels are separate
  types. A historical document revision such as "2.0" is not a Sec version.
- Quote text scalars when necessary to preserve their value and type. Omit
  unknown optional values; preserve explicit empty lists where meaningful.
- Ordinary YAML # comments are not part of the v2 information model. They need
  not survive serialization. Inspect existing comments before conversion and
  move substantive information not recorded elsewhere into the appropriate
  structured fields; report the migration. Normative or historical information
  must not be stored solely in future # comments.
- Human direct editing remains possible. AI agents shall use yamlstatus
  mutation commands, except for explicitly authorized repository preparation or
  schema migration work. Both interfaces are subject to the same validation.

### 2.2 Schema versions

The index specifies the default schema version. An explicitly declared
fragment schema_version takes precedence; an absent version inherits the index
default. Standalone reading without an index may use an explicitly versioned
fragment; do not infer an unspecified version from content. The supported
version set is explicit and version-dispatched. During the transition, a
workspace may contain supported v1 and v2 fragments: emit a clear warning,
apply each document's own rules, and label incomplete v2 coverage. Do not
allow a v2-only identity, dependency, scheduling or mutation operation to
silently use unmigrated data as if it were v2. Unsupported versions fail closed.
Final migration acceptance requires every registered fragment and the index to
be v2. New v2 fragments should declare schema_version explicitly for standalone
use.

### 2.3 Type notation

In the field tables below, R means required and O optional. T[] denotes a
sequence of T; text denotes a string; date and version have the grammar in
§2.1; map denotes a named, closed object defined in this document, not a free
mapping. A field in an optional object is required only when that object or
record is present. Unless a table explicitly states otherwise, every field in
a named metadata object is optional. Every record must contain meaningful
information, and no placeholder facts may be injected to satisfy a type.

## 3. Index and fragments

### 3.1 Index

Canonical path: governance/index.yaml. The index is the central policy and
fragment registry, not a work ledger.

| Field | Type | Presence / meaning |
|---|---|---|
| schema_version | integer | R; 2 |
| purpose | text | O; retain existing descriptive value |
| status_values | closed object | O; descriptive texts for implemented, partial, planned only; does not override derived status |
| legacy_migration | closed object | O; preserve v1 completed (date) and policy (text) when known |
| default_target_version | version | R; initial value "0.1.1", the current Sec version |
| fragments | FragmentRegistration[] | R |

FragmentRegistration fields:

| Field | Type | Presence / meaning |
|---|---|---|
| path | text | R; canonical clean relative YAML path, within governance/ |
| owns | text | R; ownership description |
| implementation_scope | enum | O; compiler or library; default compiler |
| point_prefix | text | R; unique permanent prefix, grammar ^[A-Z][A-Z0-9]*$ |
| next_point_id | positive integer | R; next never-issued number, starts at 1 |

Every registered path is unique. An index is not a fragment. Preserve Y01's
path restrictions: no absolute or escaping paths, no redundant path
components, no self-registration, no licensing paths; require a YAML file.
Detect any missing registered fragment and unregistered actual ledger fragment
in workspace check. Exclude licensing, decision/bug registers, operational
state, transaction artifacts, backups and temporary files from ledger
discovery. A malformed existing index is never equivalent to no index.

Prefixes identify permanent origins, not current point locations. Prefixes
must not be reused, even if an origin is retired. Retain the origin
registration and counter while IDs or references belonging to it exist;
retiring/removing a registration needs an explicit policy change, not automatic
cleanup. A rename of a fragment does not change its prefix. Never recycle
identifiers.

### 3.2 Locked initial prefix registry

| Fragment | Prefix |
|---|---|
| allocation.yaml | ALLOC |
| analysis.yaml | ANALYSIS |
| ast.yaml | AST |
| attributes.yaml | ATTR |
| collections.yaml | COLL |
| compiler.yaml | COMP |
| concurrency_atomics.yaml | ATOM |
| concurrency_await.yaml | AWAIT |
| concurrency_blocking.yaml | BLOCK |
| concurrency_cancellation.yaml | CANCEL |
| concurrency_channels.yaml | CHAN |
| concurrency_events.yaml | EVENT |
| concurrency_ipc.yaml | IPC |
| concurrency_memory_model.yaml | CMEM |
| concurrency_model.yaml | CONC |
| concurrency_mutex.yaml | MUTEX |
| concurrency_process.yaml | PROC |
| concurrency_scheduling.yaml | SCHED |
| concurrency_select.yaml | SELECT |
| concurrency_spawn.yaml | SPAWN |
| concurrency_structured.yaml | STRUCTCONC |
| concurrency_task.yaml | TASK |
| concurrency_thread.yaml | THREAD |
| concurrency_thread_local.yaml | TLS |
| control_flow.yaml | CF |
| core.yaml | CORE |
| declarations.yaml | DECL |
| errors.yaml | ERR |
| errors_diagnostics.yaml | DIAG |
| ffi.yaml | FFI |
| formatting.yaml | FMT |
| generics.yaml | GEN |
| governance.yaml | GOV |
| lexer.yaml | LEX |
| lifetime.yaml | LIFE |
| lowering.yaml | LOWER |
| memory.yaml | MEM |
| parser.yaml | PARSE |
| platform.yaml | PLAT |
| sema.yaml | SEMA |
| stdlib.yaml | STDLIB |
| testing.yaml | TEST |
| tooling.yaml | TOOL |
| tooling_lsp.yaml | LSP |
| tooling_projects.yaml | PROJ |
| types.yaml | TYPE |

The migration must use these registrations, not derive abbreviations from
filenames. Any new fragment since the inventory requires an explicit new
prefix before it can be migrated.

### 3.3 Fragment header

| Field | Type | Presence / meaning |
|---|---|---|
| schema_version | integer | O if a registered index supplies it; 2 in a v2 fragment |
| area | text | R; fragment area |
| purpose | text | R; existing purpose |
| target_version | version | O; inherited default for integrations |
| integrations | Integration[] | R; may be empty |

A fragment's implementation scope comes from its registration. An
unregistered standalone fragment may be inspected but must not be reported
as globally validated or assigned a guessed scope/prefix/counter.

## 4. Integrations and work points

### 4.1 Integration fields

| Field | Type | Presence |
|---|---|---|
| id | text | R; existing integration namespace, globally unique among integrations |
| area | text | O; inherits fragment area when absent |
| name | text | O |
| feature | text | O |
| summary | text | O |
| target_version | version | O |
| rules | text[] | O |
| code | text[] | O |
| tests | text[] | O |
| bugs | text[] | O; separate bug-system IDs only |
| verifications | Verification[] | O; integration-scope evidence |
| notes | Note[] | O |
| comments | Comment[] | O |
| documents | Documents | O |
| audit | Audit | O |
| lifecycle | Lifecycle | O |
| repository | Repository | O |
| toolchain | Toolchain | O |
| specification | Specification | O |
| relationships | Relationships | O |
| design_decisions | DesignDecisions | O |
| corrections | Corrections | O |
| evidence | Evidence | O |
| implementation_surface | SurfaceSection[] | O |
| reconciliations | Reconciliation[] | O |
| traceability | Traceability | O |
| implementation_plan | ImplementationPlan | O |
| implemented | WorkPoint[] | R |
| partial | WorkPoint[] | R |
| remaining | WorkPoint[] | R |

No persisted integration status field. It is derived from the canonical
lists (see §6). Integration ID syntax and identity are preserved from v1;
integration IDs are not point IDs.

### 4.2 WorkPoint fields

| Field | Type | Presence / meaning |
|---|---|---|
| id | text | R; permanent global ID |
| description | text | R; work obligation |
| legacy_id | text | O; permanent legacy identifier, not reused |
| target_version | version | O; planned version override |
| implemented_in | version | O; actual implementation version when known |
| created | date | O; creation date, auto-populated on new points |
| completed | date | O; completion date, auto-populated by successful mark-done |
| priority | enum | O; critical, high, normal, low; default normal |
| depends_on | PointID[] | O; hard point dependencies only |
| blocked_by_decisions | DecisionID[] | O; decisions in separate register |
| rules | text[] | O; additive with integration references |
| code | text[] | O; additive with integration references |
| tests | text[] | O; additive with integration references |
| bugs | text[] | O; references to separate bug register |
| expectation | text | O; explicit acceptance expectation, not generated from description |
| notes | Note[] | O |
| comments | Comment[] | O |
| verifications | Verification[] | O; point-specific evidence |

No point-level updated, history, status, claim, or arbitrary fields. Unknown
historical created/completed/implemented_in/expectation/verification data
must stay unknown. Neither Git commit dates nor integration-level evidence
are substitutes for a point's actual completion data. All new point states are
represented by membership in exactly one of the three mandatory integration
lists. Never count requirements, obligations, historical findings, decision
entries, or verification records as work points.

### 4.3 Identity and allocation

The ID grammar is exactly:

    ^[A-Z][A-Z0-9]*-[0-9]{6,}$

Generated numbers begin at 1 and are written with at least six decimal digits
(left padded with zeros, no truncation beyond six). For example CF-000001 and
CF-1000000. The allocator consumes the registration's next_point_id under the
workspace write lock, advances the counter, checks global uniqueness, and
publishes the new point and counter in one transaction. Validation checks
registered origins, ID uniqueness across all fragments and lists, and that
each next_point_id is strictly above every currently issued suffix of that
origin, including points moved elsewhere. Reject zero and noncanonical padding
for generated IDs. Do not silently coerce old IDs or decrease a counter.

IDs remain unchanged when moved or reopened. A legacy_id is preserved in
migration, globally unambiguous in its own namespace, and can be used for
explicit legacy lookup; do not change a legacy ID merely because the point
moves. Canonical and legacy lookups must not silently resolve to different
points. Do not automatically rewrite prose, revision strings, test IDs, or
historical evidence.

A workspace lock cannot coordinate separate Git checkouts. In v2,
coordinate same-prefix allocations manually across parallel branches and
reject duplicate IDs after merging; do not auto-renumber existing points.
No network counter service is required. Git/CI checks can recognize collisions
in the checked-out combined state, not promise global uniqueness across
unseen branches. Do not reuse removed IDs or repair counters downward.

### 4.4 Evidence and comments

Verification = closed object:

| Field | Type | Presence |
|---|---|---|
| command | text | O; command actually run; absent for manual verification |
| result | text | R; actual result, not a promise or planned command |
| date | date | O for historical records; R for newly recorded evidence |

The plural field name is verifications. Evidence may be recorded for a point
before completion, but mark-done requires explicit, current, successful
point-specific verification. Manual checks are permitted and still require an
actual result. A reported failure does not certify completion. A migrated
implemented point may legitimately have no point-specific verification, no
date, no acceptance expectation and no version. Validators must allow these
historical omissions; transition commands enforce the stronger requirements
for new activity. Reopening retains earlier evidence as historical context;
it does not allow old evidence alone to complete the reopened obligation.
Never copy integration-level verifications wholesale onto every point.

Comment = closed object {date: date R, author: text R, text: text R}.
Comments are optional deliberate human/AI annotations, not state transitions,
claims, verification, or change history. The caller supplies its actual
identity; no invented author. Date is normally set by the tool. A comment need
not accompany every mutation.

Note = closed object {kind: enum R, text: text R}, where kind is general,
status, or verification. Notes preserve contextual information including
historical notes without manufactured authors or dates. Notes and comments
do not count as evidence that an obligation is complete.

## 5. Named integration metadata

The following objects are closed. All child fields are optional unless
marked R. The v1 mapping in §11 is normative for migrated meaning; do not
collapse distinct concepts just to shorten the file.

### 5.1 Documents

Documents fields: primary (PrimaryDocument), related (text[]), canonical
(text[]), destinations (text[]), replaces (text[]), inputs (text[]).

PrimaryDocument fields:

| Field | Type |
|---|---|
| path | text |
| revision | text |
| created | date |
| last_updated | date |
| last_updated_source | text |
| revision_note | text |
| revision_declared | boolean |
| generation | text |
| normative_status | text |
| later_sync | LaterSync |
| baseline | DocumentBaseline |

LaterSync fields: date (date), commit (text). DocumentBaseline fields:
review_date (date), note (text). A primary object may record known metadata
even if its historical path was not supplied. Conflicting primary paths or
revisions require manual reconciliation. Historical replaces and textual
historical references need not name files which still exist in HEAD.

### 5.2 Audit and lifecycle

Audit fields: date (date), reviewed (date), state (text), report (text),
targets (AuditTarget[]), performed (boolean), findings (AuditFinding[]).

AuditTarget: source (text R), functions (text[] R).
AuditFinding: id (text R), severity (text R), description (text R),
owner (text), evidence (text[]). These are historical findings, not new bug
records or work points.

Lifecycle fields: created (date), prepared (date), integrated (date),
integration_confirmed (boolean), revised (date), synchronized (date),
updated (date). The boolean captures a historical affirmative integration
statement with no date; it is not a second integration status. Null legacy
dates mean unknown and are omitted with a migration report entry. Do not
automatically update lifecycle dates on arbitrary edits: they describe the
recorded event.

### 5.3 Repository and toolchain

Repository fields: baseline (RepositoryBaseline), head (text),
semantic_source_parent (text).
RepositoryBaseline fields: reference (text), state (text), tree (text),
worktree (text), repository_head (text). Preserve different historical
reference/head contexts; do not replace them with the current commit.
Commit references are optional provenance, not mandatory per-edit fields.

Toolchain fields: tools (ToolRecord[]), directories (DirectoryRecord[]).
ToolRecord: name (text R), description (text), path (text).
DirectoryRecord: name (text R), path (text R). Names/paths supplied by
legacy records are descriptive provenance, not necessarily available today.

### 5.4 Specification

| Field | Type |
|---|---|
| rule_requirements | RuleRequirement[] |
| required_tests | RequiredTest[] |
| required_fixtures | text[] |
| required_test_families | text[] |
| normative | text[] |
| normative_changes | text[] |
| required_policy | text[] |
| obligations | Obligation[] |
| excluded | text[] |
| version_exclusions | VersionExclusion[] |
| removed_content | text[] |
| post_implementation_acceptance | text[] |

RuleRequirement: id (text R), paragraphs (text[] R), requirement (text R).
RequiredTest: description (text), id (text), expectation (text).
For migrated legacy text entries retain description exactly; for structured
legacy tests retain id and expectation. Require a description or expectation,
not fabricated values. These IDs have their own contextual namespace,
not the point-ID grammar.
Obligation: id (text R), requirement (text R), rules (text[] R),
acceptance_criteria (text[] R), evidence (text[]), split (text).
VersionExclusion: id (text R), release_series (text R), description (text R).
Release series such as "0.1" describe version exclusions, not target versions.
None of these lists changes work-point count or state.

### 5.5 Relationships, decisions and corrections

Relationships fields: integrations (IntegrationRelationship[]),
references (text[]), predecessors (text[]), dependencies (text[]).
IntegrationRelationship: id (text R), kind (enum related or dependency R),
description (text). These preserve contextual integration relationships;
they are not hard point dependencies. Only references specifically declared
to be integration IDs are subject to current integration-ID existence
checks; historical package labels and free-text references retain their
meaning and need not resolve as point IDs.

DesignDecisions fields: references (DecisionReference[]), notes (text[]).
DecisionReference: id (text R), subject (text), recorded_status (text).
recorded_status is historical and does not determine current decision state.

Corrections fields: introduced_by (text), applied (text[]),
dependency (CorrectionDependency), instructions (text[]), references (text[]).
CorrectionDependency: required (boolean R), reason (text R). Corrections
and historical findings are not automatically bug-system entries.

### 5.6 Evidence, surface, reconciliation and traceability

Evidence fields: references (text[]), code (text[]), tests (text[]),
sections (EvidenceSection[]), foundations (Foundation[]).
EvidenceSection: name (text R), descriptions (text[] R).
Foundation: id (text), description (text R), confirmed (boolean).
Do not infer confirmed=true from an ordinary existing_foundations record.

SurfaceSection: area (text R), description (text R).
Reconciliation: kind (enum governance, governance_sync, rulebook, general R),
description (text R).

Traceability fields: groups (TraceabilityGroup[]), policy_source (text),
required_rules (text[]), functions (text[]).
TraceabilityGroup: topic (text R), rules (text[] R).

ImplementationPlan fields: package (text), phase (text).

## 6. Planning, state, selection and statistics

### 6.1 Version inheritance

Resolve a point's effective target_version from point, integration, fragment,
then index (most specific wins). Implementation version implemented_in is a
separate historical fact and must not be inferred from target_version.
Changing a default must not silently reschedule existing points. A controlled
default change pins affected inherited targets at an appropriate lower scope
unless explicitly included in a reschedule operation. Compute and validate
effective values before and after the edit. Moving a point preserves its
effective target; pin it if necessary and preserve its previous inherited
rule/code/test references explicitly if they would otherwise be lost.
Destination inherited references may add context. References are additive,
not overridden merely by presence of a point list.

Priority applies per point, is not inherited, and defaults to normal.

### 6.2 State derivation and filtered statistics

State is list membership. Integration status is derived from the considered
work-point set:

| Condition | Derived status |
|---|---|
| At least one point, all implemented | implemented |
| Any partial point, or implemented and remaining points both present | partial |
| All points remaining | planned |
| No points in the unfiltered integration | planned (empty integration; report distinctly if useful) |
| Nonempty integration but no points in scope after filtering | out of scope (not planned; exclude from status totals) |

Filter by effective target version before deriving statistics; the exact view
selects a specified version, cumulative view selects versions up to that
version by SemVer precedence. The target filter does not change persisted
state or claim an old release actually contained later implementations.
Keep unfiltered counts available. The tool must distinguish compiler and
library scope; by default preserve the existing compiler-only stats where
that is the existing command contract, and allow explicit library/all views.
Report the selected scope and version filter in machine-readable outputs.
Do not classify an integration without in-scope points as work remaining.

### 6.3 Hard dependencies and readiness

depends_on names canonical point IDs only. Validate existence, no self edge,
no duplicates, no cycles, globally in a complete v2 workspace. Legacy IDs
can be accepted as explicit lookup input, resolved to canonical ID before
writing a hard dependency. A point is ready only when it is partial or
remaining, all hard dependencies are implemented, all decision blockers are
closed, and it is not reserved by an active claim. Unknown decision IDs or
incomplete cross-workspace validation never imply readiness. A future target
dependency may block earlier-version work; surface that conflict rather than
pretending the dependency is satisfied. Refuse deletion that would leave
dangling hard references. Reopening a dependency must expose the downstream
readiness impact; it does not automatically erase historical completion.

### 6.4 Selection

Choose among eligible ready work points. Default selection is random within
the eligible set; deterministic sequential selection is available by flag.
Sequential ordering: effective target version (SemVer precedence), priority
(critical, high, normal, low), prefix, numeric suffix. Add a stable textual
tie-break for versions sharing precedence if necessary; compare numeric suffix
values, not their padded lexical spelling. Filters restrict the selection pool.
Report an empty pool explicitly; never choose blocked, implemented or actively
claimed work as a fallback. Selection alone is read-only unless explicitly
requesting a claim; an atomic select-and-claim operation must recheck readiness
under the lock.

## 7. Missing decisions and bug-system boundary

Missing decisions are administered by yamlstatus through a dedicated namespace.
The active register is missing-decisions.yaml and the full-record archive is
implemented-decisions.yaml. Preserve the existing repository's actual file
locations, ID grammar, record fields and references where compatible with
this design; do not infer them from the point schema. Confirm their concrete
schema against the existing register before implementing a change (see §13).

- The two registers use the same decision IDs; an ID is unique across them.
- Archive a full record, not just its ID, when it is normatively resolved and
  the required rulebook/decision documentation is synchronized.
- Closure is not a claim that the compiler implementation is complete. Keep
  implementation work in the governance ledger.
- Archive movement is transactional; no loss and no duplicate ID across
  registers. Do not delete the archive merely to reduce AI token usage.
- List active decisions by default; archive lookup is explicit. Resolve state
  through both registers. Unknown is neither active by default nor closed
  by absence. Cross-reference check and display must distinguish history
  from active blocking dependencies.
- Maintain or adapt the existing -md read path; group new operations under
  md list/show/add/edit/refs/check/close. Use the same engine and validation.
- Never create, close, prioritize or manage separate bug records in yamlstatus.
  bugs is only a list of IDs referencing that independent tracker. Validate
  references with authoritative bug data when available and distinguish
  unverifiable information from confirmed bad references. Do not turn old
  correction documents or historical audit findings into bugs automatically.

## 8. Operational claims

Claims/reservations are local operational state in a gitignored
governance/.yamlstatus/claims.yaml, not point metadata or change history.
Use work-point ID, claimant identity, claimed_at UTC timestamp and expires_at
UTC timestamp. Default lease duration is two hours; make expiry visible,
allow explicit renewal and release. A claim expires by time, not by whether
an AI has remaining tokens. Do not steal a nonexpired claim silently.
Claims apply to existing nonimplemented points; handle completed/removed
points and explicit override/release consistently under the write lock.
A crashed agent's claim must become recoverable; preserve the timestamp
of the event. A local claim cannot reserve work across separate checkouts.
Allow listing claims and filtering only active leases, and ensure
selection-and-claim is atomic. Keep this data out of ledger discovery,
statistics and commits. No database or remote service is required.

## 9. CLI and shared engine

Build the reusable domain/validation/query/mutation engine in
internal/governance, independent of CLI argument parsing and a future MCP
transport. Adapt cmd/yamlstatus to it incrementally. Avoid two independent
implementations of point state, locks, validation, version selection, or
decisions. Use structured errors and results, with file/line/field where
known. Keep existing working v1/Y01/Y14 CLI behavior where not explicitly
superseded by v2; document compatibility boundaries.

Required capabilities (command spellings below are the intended interface;
reuse equivalent existing operations instead of duplicate implementations):

| Capability | Interface / behavior |
|---|---|
| Validate | check; --validate compatible entry if supported; full workspace or scoped file, clear coverage |
| Repair | --fix; only unambiguous same-schema repairs; preview, require --write |
| Upgrade | --update; explicit schema migration; preview/dry-run by default, --write to commit |
| Detail | --detailed; per-file/integration counts implemented/partial/remaining, active IDs; JSON support |
| List/search | retain -listfiles -json, search, snapshots, diff, file path queries; fail closed on malformed index |
| Point read | show canonical/explicit legacy ID, context, effective versions and references |
| Point creation/edit | add/new, edit, change priority, set expectation, attach references, reschedule |
| State | mark-done, mark-partial, reopen; move between lists transactionally, validate transition |
| Verification | verify; record actual evidence; mark-done requires current point evidence |
| Comment | comment; optional dated authored comment |
| Move | move; retain ID, effective target, inherited references, and relationships |
| Remove | remove; confirm/require explicit write, reject dangling references; no ID reuse |
| Dependency | set/remove hard point and decision blockers, check cycles/reference existence |
| Select | random default; --sequential; apply readiness/version/scope filters |
| Claims | claims, claim, renew, release; atomic selection+claim |
| Lock | lock status/recover/release; safe recovery, no blind unlock |
| Decisions | md list/show/add/edit/refs/check/close |
| History | Git-derived if exposed; no independent history store |

Mutating operations validate before writing and preview unless explicitly
authorized (notably structural edits, repair and migration). Read commands
do not write governance data. A failed operation does not leave a partial
logical update. Repeated successful migration on v2 is a no-op; an ambiguous
repair is a diagnostic rather than a guess. A standalone check may validate
local types and references within its available scope; it cannot certify
global identity, all dependency targets, full-workspace integrity, or allocate
new canonical IDs without the registry and lock.

## 10. Transaction, safety and recovery

All persistent mutations spanning index, fragments, decisions or claims use
the same transaction mechanism. The lock is governance/yamlstatus.lock.
It protects both writers and readers from seeing a half-published workspace.
A reader must hold a compatible read lock or participate in an equivalent
race-free locking protocol; checking once for the file's absence is not
sufficient. The lock carries operation identity, owning process information,
timestamp, affected paths/current path, phase and recovery information. Its
on-disk update protocol must itself survive interrupted writes.

Order of a transaction:

1. Acquire exclusive ownership atomically, identify the input snapshot,
   preflight existing transaction artifacts and backup destinations. Do not
   overwrite an unrelated/stale .bak or temporary file.
2. Build all replacement documents in temporary sibling files while the
   originals remain in place. Finish writing and close successfully.
3. Validate complete temporary candidate documents, all cross-file invariants,
   intended semantic changes and migration reconciliation. Abort before
   backup/rename if any candidate fails. Ensure original inputs have not
   changed since the snapshot.
4. Persist the transaction journal/recovery plan. For each affected original,
   move it to its .bak name, then install the validated temporary file under
   the original name. Keep every original either at its original path or its
   backup until the complete new state has been installed and validated.
   Include new files and deletions in the recovery plan.
5. Validate the installed workspace. On any failure, restore all affected
   original files from the recoverable snapshot; preserve recovery artifacts
   if rollback itself fails. Never treat a partially installed workspace
   as successfully updated.
6. Only after successful final validation, mark the transaction committed
   durably, remove the backups unless --keep-bak was requested, clean up
   transaction temporaries, and release the lock. A cleanup interruption
   after commit must not cause automatic rollback of already committed
   data. A retained .bak is not discovered as a fragment.

Use the platform's atomic same-directory rename primitives and appropriate
file/directory flushes, with error handling. There is no single atomic rename
for multiple files: the lock, journal and rollback protocol provide logical
atomicity for cooperating tools. Do not overstate protection against
noncooperating editors, separate checkouts, unsupported storage or hardware
failure. Test recovery at each phase and at each file replacement.
If the process dies or is interrupted, recovery inspects the journal, owner
liveness and actual files, then safely restores or completes the transaction
according to its durable phase. An ordinary unlock must refuse when a
transaction is live or recovery is needed. A stale lock without a verifiable
safe state requires explicit recovery; never just delete the evidence.
The tool must expose lock status and the affected files.

## 11. v1-to-v2 migration: exhaustive field mapping

### 11.1 Input and deterministic conversion

Before migration, freeze a repository snapshot; inventory all registered
fragments, current index and record fields again. The 2026-12-25 inventory is
the review baseline, not an instruction to force current counts to it. Resolve
new or conflicting source fields with the owner before conversion. Reconcile
manual/derived status disagreements, malformed-looking prose, and substantive
YAML comments as small reviewed v1 edits first where practical, rather than
embedding one-off repair heuristics in permanent code.

Use the locked prefix registry (§3.2). For each fragment, traverse integrations
in their existing order. Within each integration traverse implemented, partial,
remaining in that order, and within each preserve original list order. Allocate
IDs sequentially from 1 for the fragment's origin. Persist next_point_id above
all allocated numbers. Initial migration allocates a new compliant canonical
ID for each legacy point, preserving every historical structured ID in
legacy_id. Convert strings directly to description. Preserve existing
descriptions exactly, except explicitly documented manual corrections. Insert
missing checklist groups as []; do not create or complete obligations just
to reconcile old status counts. Use the approved initial default_target_version
"0.1.1" for historical planning, no invented implemented_in or completion date.

Retain the index's purpose, registration paths, ownership, scopes and legacy
migration provenance. Add schema_version: 2, default_target_version: "0.1.1"
and explicit prefix/counter for each registration. Preserve/update status_values
to describe derivation, if present. Preserve fragment areas/purposes and
integration IDs. The default migration plan changes every registered fragment
and index as one logical workspace transaction. Supported mixed-version
reading is a compatibility mechanism, not permission to publish a partially
validated migration. A standalone upgrade can plan transformations, but must
not assign canonical IDs or claim registry-wide completion without the actual
index, counter and workspace.

The mapping below covers all 95 integration fields observed by the audit.
A parent path denotes the closed objects from §§4–5. A plural field is a list.
Append when several distinct legacy fields contribute to one list; retain
source order and exact text. Do not silently deduplicate distinct evidence or
notes. If two aliases explicitly describe the same fact, retain one canonical
value only after checking equality; conflicting values require review.

### 11.2 Identity, work and references

| v1 field | v2 destination / conversion |
|---|---|
| area | area |
| feature | feature |
| id | id, unchanged |
| implemented | implemented; each point converted to WorkPoint |
| name | name |
| partial | partial; each point converted to WorkPoint |
| remaining | remaining; each point converted to WorkPoint |
| status | derived from lists; reconcile discrepancies manually before removing |
| summary | summary |
| audit_report | audit.report |
| audit_targets | audit.targets; same source/functions records |
| bug_reference | bugs for verified bug-system IDs; corrections.references for historical correction document references; null omitted with report; unknown type requires review |
| canonical_arena_rule | documents.canonical, append path |
| canonical_destination | documents.destinations |
| canonical_rulebook | documents.canonical |
| code | code |
| corrections_applied | corrections.applied |
| governance_inputs | documents.inputs |
| introduced_by | corrections.introduced_by |
| primary_document | documents.primary.path |
| primary_rule | documents.primary.path, merge only when semantically same |
| related_document | documents.related, single item |
| related_documents | documents.related |
| rulebook | documents.primary.path, merge only when semantically same |
| rules | rules for string references; specification.rule_requirements for structured id/paragraphs/requirement entries |
| semantic_source_parent | repository.semantic_source_parent |
| tests | tests |
| traceability | traceability; topic/value entries -> groups with topic and rules list; policy_source -> policy_source, touched_functions_should_reference -> required_rules, functions -> functions |

### 11.3 Requirements and scope

| v1 field | v2 destination / conversion |
|---|---|
| confirmed_existing_foundations | evidence.foundations entries with description and confirmed: true |
| correction | corrections.instructions |
| excluded | specification.excluded; review accidental prose mappings before conversion |
| existing_foundations | evidence.foundations; string -> description, structured -> id + description; no inferred confirmation |
| normative | specification.normative; review accidental prose mappings before conversion |
| normative_delta | specification.normative_changes |
| not_planned_for_sec_0_1 | specification.version_exclusions; retain id/description and release_series: "0.1" |
| obligations | specification.obligations; preserve id, requirement, rules, evidence and split; acceptance -> acceptance_criteria |
| post_implementation_acceptance | specification.post_implementation_acceptance |
| removed_from_normative_book | specification.removed_content |
| required_fixtures | specification.required_fixtures |
| required_policy | specification.required_policy |
| required_test_families | specification.required_test_families |
| required_tests | specification.required_tests; string -> description, structured -> id + expectation; never invent expectations |

### 11.4 Relationships and decision context

| v1 field | v2 destination / conversion |
|---|---|
| correction_dependency | corrections.dependency, preserve required/reason |
| cross_references | relationships.references |
| decision_dependencies | design_decisions.references, preserve id/subject, status -> recorded_status; no inferred hard blockers |
| decisions | design_decisions.notes, retain text |
| dependencies | relationships.integrations; id, kind: dependency, relationship -> description |
| depends_on | relationships.dependencies; legacy integration/package context, NOT point depends_on |
| identified_bugs | audit.findings; preserve independent id/severity/description/owner/evidence |
| predecessors | relationships.predecessors |
| related_integrations | relationships.integrations with id, kind: related |
| replaces | documents.replaces; normalize string to one list item |

### 11.5 Evidence and notes

| v1 field | v2 destination / conversion |
|---|---|
| audited_state | audit.state |
| evidence | evidence.references for text list; evidence.code/tests for structured mapping |
| governance_reconciliation | reconciliations with kind: governance and description; review prose mappings |
| governance_sync_completed | reconciliations with kind: governance_sync and description |
| implementation_evidence | evidence.sections with each mapping key as name and list as descriptions |
| integrated_surface | implementation_surface with each key as area and value as description |
| later_rule_reconciliation | reconciliations with kind: rulebook and description |
| notes | notes with kind: general, text from each original list item |
| reconciliation | reconciliations with kind: general and description |
| status_note | notes with kind: status, text from original scalar |
| verification | verifications, preserve every command/result; date absent when unknown |
| verification_notes | notes with kind: verification and original text |

### 11.6 Document metadata and lifecycle

| v1 field | v2 destination / conversion |
|---|---|
| audited | audit.date for date; audit.performed: true for historical boolean true |
| created | lifecycle.created |
| document_baseline | documents.primary.baseline (note/review_date) |
| document_created | documents.primary.created |
| document_last_updated | documents.primary.last_updated |
| document_last_updated_metadata | documents.primary.last_updated_source, retain original text |
| document_later_sync | documents.primary.later_sync.date, for historical date value |
| document_later_sync_commit | documents.primary.later_sync.commit |
| document_later_sync_date | documents.primary.later_sync.date; reconcile conflicting dates |
| document_revision | documents.primary.revision |
| document_revision_note | documents.primary.revision_note |
| explicit_document_revision | documents.primary.revision_declared for explicit boolean; observed null -> absent with report, never infer false |
| integrated | lifecycle.integrated for date; lifecycle.integration_confirmed: true for historical boolean true; observed null -> absent with report |
| prepared | lifecycle.prepared |
| primary_document_created | documents.primary.created, merge only if consistent |
| primary_document_last_updated | documents.primary.last_updated, merge only if consistent |
| primary_document_revision | documents.primary.revision, merge only if consistent |
| reviewed | audit.reviewed |
| revised | lifecycle.revised |
| rulebook_generation | documents.primary.generation |
| rulebook_status | documents.primary.normative_status |
| synchronized | lifecycle.synchronized |
| updated | lifecycle.updated; historical date, not point updated |

### 11.7 Build/package provenance

| v1 field | v2 destination / conversion |
|---|---|
| baseline | repository.baseline.reference for scalar; map -> repository.baseline fields repository_head, state, tree, worktree |
| implementation_phase | implementation_plan.phase |
| lit_toolchain | toolchain.tools named lit, description = original value |
| mlir_toolchain | toolchain.tools named mlir, description = original value |
| package | implementation_plan.package |
| repository_baseline | repository.baseline.reference, preserve distinct provenance; conflict with baseline scalar requires review if both present and unequal |
| repository_head | repository.head, separate from nested baseline.repository_head |
| toolchain | toolchain.tools/directory records; preserve original named tool facts, paths and descriptions (see below) |

Observed toolchain mapping: go, sec_mlir_opt, llvm_lit are name/description
records; llvm_lit_path supplies the path for llvm_lit; sec_mlir_bin is a
directory name/path record. Preserve the names and values. The named lit or
mlir legacy scalar and a richer tool record must not be conflated solely
because names resemble each other.

### 11.8 Known v1 exceptions requiring review

Historical inventory at e78af899d84b3bd95bde4e305f029421f5007bef:

| Metric | Baseline |
|---|---:|
| Registered fragments | 46 |
| Integrations | 337 |
| Implemented | 5,286 |
| Partial | 131 |
| Remaining | 1,621 |
| Total work points | 7,038 |
| String points | 6,913 |
| Structured points with legacy ID | 125 |
| Integration verifications | 3,487 |
| Distinct integration fields | 95 |
| Missing state lists | 348 (29 implemented, 267 partial, 52 remaining) |
| Legacy point IDs matching new grammar | 0 |
| Explicit/derived integration state discrepancies | 19 |
| Marked implemented but no points | 3 (included in the 19) |

The manual preparation must recheck all 19 discrepancy IDs, using the
inventory's original locations as evidence, not hardcoded changes:

- semantic-ir.allocation
- analysis.memory-model
- analysis.storage
- analysis.reference-model
- analysis.interprocedural-coordination
- frontend.dynamic-array-semantic-identity
- frontend.dynamic-array-public-api
- compiler.platform-resolution
- frontend.impl-core-privilege
- governance.lexical-shaped-parser-status
- governance.arena-root-status-synchronization
- rulebook.arena-backing-kind-summary
- lowering.sec-mlir-package18
- platform.memory-model
- platform.storage
- platform.unsafe
- platform.arena
- platform.hardware-register-access
- frontend.target-sized-integer-semantics

Do not blindly overwrite status or change a work point's state solely to
match a status field. Review the three empty historical integrations (the
two governance entries and the rulebook entry above) against their actual
meaning and evidence; preserve their historical facts even if empty lists
remain. Report any explicitly approved changes in the migration report.

Other review items:
- errors.diagnostics has integrated: true and audited: true; retain those
  facts as booleans in their new locations, no invented dates.
- testing.compiler-verification-v1 has integrated: null; omit the unknown
  date with an explicit report entry.
- frontend.arena-value-traits-and-domain-identity has
  explicit_document_revision: null, and one bug_reference is null; record
  absence, not false or empty historical evidence.
- Three one-pair prose mappings in excluded, governance_reconciliation and
  normative need manual review (historical inventory links:
  lowering.yaml:2262, control_flow.yaml:2067, types.yaml:1155).
  Correct text quoting only when the intended prose is known.
- 33 bug_reference strings included four BUG IDs and 29 correction
  document mentions, plus one null field. Eight identified_bugs records
  remain historical audit findings. Validate the four IDs against the actual
  separate tracker; do not generate or close bugs.
- The 3,487 historical verification records contain command and result but
  no date. Preserve every record at integration scope. They must not be
  transformed into individually verified point records.

## 12. Migration acceptance and lifecycle of the migration code

Migration has an explicit planning phase, report and write phase. The plan
must be deterministic for an unchanged input snapshot and policy. Report
all transformations, unknowns, conflicts and actual semantic changes; do
not silently drop metadata. Do not write originals in the planning phase.

The report must include at least:
- input repository reference and file identities, selected migration policy
  and target version, index source and complete fragment registration list;
- before/after totals for all fragments and separately compiler/library:
  integrations, each work-state list and all point records, verification
  counts, with per-fragment/per-integration comparison;
- a traceable source-location -> canonical point ID map including legacy IDs,
  with assigned ranges and final counters;
- a semantic accounting of every source field/record: equivalent preserved
  value or documented structured conversion; explicit report of omitted
  unknown/null values, derived status replacements, intentionally discarded
  comment trivia, and owner-approved manual changes;
- all discrepancies and diagnostics; state whether standalone or full
  workspace validation and comparison were performed; any blocked migration
  has a non-success result;
- verification of final schema versions, global uniqueness, referential
  validity, completeness, and successful final yamlstatus check.

Acceptance requires:
1. Every registered fragment and the index are v2, with no silent
   unregistered/missing documents and complete closed-schema validation.
2. Integration and work-point counts/state membership match the freshly
   inventoried source except documented manual corrections. An identical
   total alone is insufficient: compare each logical record and list.
3. All original verifications and substantive source information still exist
   at the correct scope; no fabricated data. Compare structured values after
   applying the approved explicit field map, not YAML byte formatting.
4. Every canonical/legacy ID and cross-reference is valid within its
   intended namespace; no allocation or historical identity is lost.
5. The installed complete workspace passes yamlstatus check without errors.
   Explain any legitimate historical omissions and validation coverage.
6. Re-running migration is a no-op, demonstrated on the final state.
7. Transaction and recovery tests pass, including interrupted writes and
   validation failures. Report the independent review outcome.

Passing schema validation alone is not sufficient. The owner accepts the
migration only after the semantic reconciliation is reviewed. Keep Git
history; optional --keep-bak preserves the originals beyond successful
transaction cleanup. Do not remove the v1-to-v2 conversion code until
all fragments have migrated, verification has passed and the transition
has been accepted. Then remove one-time conversion/repair code when no
supported use remains. Preserve generic version dispatch, validation,
transaction/recovery and schema-upgrade architecture. Historical
conversion code remains recoverable through Git; do not maintain unused
special cases indefinitely.

## 13. Implementation boundaries and remaining concrete inputs

Design decisions are locked as described above; do not use unspecified facts
as excuses to guess. The following are concrete configuration or interface
inputs, not authorization to change the agreed design:

- The owner has approved the initial default_target_version: "0.1.1",
  the current Sec version. Migration must use this value unless the owner
  explicitly supersedes it before cutover. It does not establish historical
  implemented_in values.
- The live existing decision and bug registers and any existing -md output
  contract must be checked before their exact schema/adapters are committed.
  Preserve record fields/paths and request approval for any required
  incompatible transformation. This document does not invent an MD or bug
  registry schema.
- The exact existing command aliases and option parsing must be reconciled
  with cmd/yamlstatus; the interface names in §9 describe the required
  operations, not permission to break existing callers. Shared engine APIs,
  struct names and internal journal/claim implementation details may be
  designed by the implementer without changing the externally observable
  guarantees.
- Closed metadata subfield spellings (including integration_confirmed,
  repository.baseline.repository_head, the claim record names and the
  structured notes layout) make the previously agreed semantic mappings
  concrete. They are consolidation conventions, not claims that these exact
  spellings already exist in v1. The owner can review them before schema
  freeze; change them consistently if an inconsistency is discovered.
- When the refreshed source contains a new field/type, ambiguous conflicting
  historical values, or manually disputed status, stop that migration
  rather than silently normalize the anomaly. Provide a bounded question
  with actual source context.

## 14. Illustrative complete small v2 workspace

This is synthetic data, not a proposal to add obligations to Sec.

governance/index.yaml:

```yaml
schema_version: 2
purpose: Example governance registry
default_target_version: "0.1.1"
fragments:
  - path: core.yaml
    owns: Example core obligations
    point_prefix: CORE
    next_point_id: 3
  - path: stdlib.yaml
    owns: Example library obligations
    implementation_scope: library
    point_prefix: STDLIB
    next_point_id: 1
```

governance/core.yaml:

```yaml
schema_version: 2
area: core
purpose: Example core
integrations:
  - id: core.example
    summary: Example integration
    rules:
      - rules/example.md § 1
    implemented:
      - id: CORE-000001
        legacy_id: example-old-id
        description: Preserve the historical example behavior.
    partial: []
    remaining:
      - id: CORE-000002
        description: Add the next example behavior.
        target_version: "0.2.0"
        priority: high
        depends_on:
          - CORE-000001
        expectation: The new example passes the named test.
        comments:
          - date: "2026-12-25"
            author: Example author
            text: Verify the boundary case before completion.
```

governance/stdlib.yaml:

```yaml
schema_version: 2
area: stdlib
purpose: Example library
integrations: []
```

The example integration is partial unfiltered, implemented for the exact
0.1.1 view, planned for the exact 0.2.0 view and partial for the cumulative
0.2.0 view. CORE-000002 is ready (subject to claims/filters) because its hard
dependency is implemented. Its inherited integration rules apply alongside
any point-level rules. The example's historical implemented point deliberately
has no invented dates or verification. A new mark-done of CORE-000002 must
supply dated, current, successful point evidence.
