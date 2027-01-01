# Shared engine and adapter boundary

The supported engine lives in `internal/governance`. The CLI is an adapter;
its argument parser, text rendering and exit handling are not prerequisites
for calling the engine. Contract: governance schema v2 §§8–10 and implementation
plan V2-11. The optional MCP transport lives in `cmd/sec-mcp`, not this package.

## Structured operations

| Responsibility | Shared API |
|---|---|
| Parse documents and obtain located diagnostics | `LoadDocument`, `ParseV2Fragment`, `Diagnostic` |
| Discover registered inputs and validate global integrity | `DiscoverV2Workspace`, `CheckV2Workspace` |
| Select effective target versions and compute statistics | `FilterWorkspaceVersions`, `WorkspaceVersionQuery.DetailedStatistics` |
| Inspect active/archive decision authority | `ReadDecisionRegisters`, `DecisionRegisters.Lookup`, `List`, `Show` |
| Inspect readiness and advisory reservations | `ReadWorkspaceReadiness`, `PreviewWorkspaceClaim`, `ListWorkspaceClaims` |
| Select ready implementation work | `SelectWorkspaceWork` |
| Preview point allocation and changes | `PreviewWorkspacePointAllocation`, `PreviewWorkspacePointChange` |
| Stage a point operation under exclusive ownership | `AcquireWorkspaceWrite`, `WorkspaceLease.StagePointAllocation`, `StagePointChange` |
| Publish, abort and recover | `StagedWorkspace.Publish`, `Abort`, `InspectWorkspaceLock`, `RecoverWorkspace` |

Other point-planning, relocation, legacy editing and decision mutation APIs use
the same preview/stage/publication model. A future adapter translates its typed
request into these existing request types and returns structured snapshots,
diagnostics and publication flags. It must not parse CLI output, construct a
parallel point/status model, bypass global validation or implement another writer.

The preliminary `governance.select` MCP tool calls `SelectWorkspaceWork` directly
and returns its `WorkSelection` model. Its explicit launch-selected ledger is not
a request parameter; it adds no governance mutations or reservations. See
`cmd/sec-mcp/README.md` for filters, all-version defaults and startup.

Coverage markers are narrow: local syntax validity is not workspace integrity,
statistics are not readiness, and absent archived decisions are not known closed
decisions. Compiler/library scope follows registrations. Detached snapshots
cannot mutate validated state. Context cancellation and publication outcomes
must be preserved; `committed`, `cleanup_pending` and `recovery_required` cannot
be flattened into a misleading generic retry or success response.

`adapter_boundary_test.go` imports this package externally. It exercises located
diagnostics, cancellation, global validation, decisions, filtered statistics,
allocation preview, staged allocation and point completion without importing a
CLI package, parsing flags or writing candidate data through an alternate path.
The fixtures are synthetic and never edit the production ledger.

## Coordination, state and history

Filesystem leases and journaled transactions coordinate cooperating processes
in one local checkout. They do not provide distributed locking across independent
clones, hosts or network filesystems. Recovery must inspect and preserve the
recorded transaction; a client must not remove lock or journal artifacts itself.

Claims are advisory local reservations with explicit owner/expiry semantics.
They neither authorize semantic completion nor lock another clone. A client must
revalidate the actual workspace before a mutation and honor active claims rather
than treating a successful query as a lasting reservation.

Git remains the durable shared change history. Operational lock, staging,
journal and claim files are excluded according to the existing state policy;
they do not become work points or an independent history database. No SQLite,
remote coordinator, transport server or authentication model is added by this
engine review. Cross-checkout conflict handling continues to use Git and the
shared validation rules.

## Accepted rollout and permanent boundary

The production migration and installed report have been explicitly accepted.
The one-time converter is retired; complete source and data backups remain
outside the shared tree under ignored bak/. `CheckExplicitV2Workspace` and the
CLI `--update` no-op compose permanent validation only. The conversion-only
initial target fallback is gone; ordinary resolution still needs explicit or
validated inherited configuration. Accepted cleanup changes no lock, recovery,
query, mutation, scope or trust obligations described above.
