# Canonical resource-flow facts

`AnalyzeResourceFlow` is a flow-sensitive consumer in the existing deadlock
analysis kernel. It solves an explicit normalized CFG and publishes held/wait
facts at every block and resource event. Its authority is
`rules/analysis/deadlock_analysis.md` §§5–6,12–20,47,59,82.

## Producer boundary

The caller supplies one snapshot-qualified scope, the existing opaque `NodeID`
resource identities, a canonical entry, finite blocks/successor edges and
resource events already resolved through ownership/Place/resource semantics.
This package does not recognize method spellings, infer aliases from variable
names, choose mutex capacity/reentrancy, or define thread/runtime behavior.
Producers must normalize identities into the same flow snapshot before joining
facts. Distinct scopes are never merged by this API.

The CFG lists edges possible in this semantic scope. A proven-unreachable edge
is excluded by its producer; an unreachable block contributes no hold, wait or
order facts. An empty reachable state differs explicitly from an unreachable
one. Every supplied record, including unreachable records, is validated for
consistent identities and supported event kinds.

`InitialHeld` and `InitialWaits` describe represented entry facts.
`EntryUnreachable` explicitly marks an unreachable entry, with no stale held or
waiting data; the zero value keeps the existing reachable-entry behavior.
Initial waits are sorted, validated and preserved independently of ownership.
Missing facts are not proof
that the real program has no other dependencies. No complete source-coverage
certificate or positive deadlock-freedom proof is issued by this consumer.

## Events and held-state transfer

| Event | Ownership change | Wait change |
|---|---|---|
| `AcquireWait` | none | add a possible acquisition wait |
| `AcquireSucceeded` | resource definitely held | end its acquisition wait |
| `AcquireFailed` | none, including any pre-existing hold | end its acquisition wait |
| `HoldEnded` | remove this represented hold | none |
| `HoldMayEnd` | weaken this existing hold to possibly held | none |

`HoldEnded` is a canonical fact that ownership has fully ended, not merely one
release/decrement on a counted or reentrant resource. `HoldMayEnd` is used for
conditional or unresolved alias effects on the affected represented identities;
it does not erase unrelated holds or create a previously absent hold. Actual
count/guard/move/destruction/defer/call/error-path producers remain responsible
for their canonical semantics. They are separate governance work.

At joins, a resource is `DefinitelyHeld` only when every reachable predecessor
holds it definitely. A hold present on some paths becomes `PossiblyHeld`.
Unreachable predecessors do not weaken facts; the initial entry state also
participates when a loop returns to entry. Possible waits join independently
by union, without becoming ownership or simultaneous-wait proof.

A finite may/must worklist reaches a fixed point before output events are
replayed. Provisional first-iteration states cannot leak as definite evidence.
The algorithm does not enumerate runtime paths or use an arbitrary iteration
cutoff that silently certifies a partial result. Snapshots and relation order
are deterministic and detached from caller inputs/other returned snapshots.

## Acquisition order and waiting

A successful acquisition emits one `AcquisitionOrder` from each resource still
represented as held immediately before that event. A prior completed release
therefore removes that predecessor. Conditional/uncertain release preserves a
possible predecessor, with its held certainty explicitly retained in the fact.

Waiting emits `AcquisitionWait`, with the waited resource/event and held-state
snapshot; it grants no ownership. A failed/nonblocking acquisition cannot
create an owned resource or an acquisition order. Wait-for graphs can later use
wait dependencies separately from these successful acquisition relationships.

`Orders` themselves are not graph `EdgeEvidence` or `ProvenPossible`
classifications. `ProjectLockOrder` supplies the projection described below.
A self relation for a resource-specific successful acquisition is not classified
as a self-deadlock: capacity/reentrancy/progress semantics must still be consumed
by the realizability layers.

## Lock-order graph and evidence

`ProjectLockOrder(LockOrderInput)` runs the validated flow analysis and connects
its successful-acquisition relationships to the existing `Graph`/`Analyze` SCC
and representative-cycle engine. It keeps declared isolated resources and one
edge per static acquisition/predecessor cause, including parallel and self
relationships. Length-framed opaque edge identities remain stable across block,
resource and metadata registration order. A looping CFG does not unroll runtime
paths or instances: edges are bounded by static events times abstract resources.
This is the compact lock-order projection; the separate
[canonical wait-for projection](WAIT_FOR_GRAPH.md) consumes explicit typed
execution/resource/progress facts for mixed dependencies.

Optional event evidence supplies an upper bound on the producer-established
dependency strength for **all** that event's normalized predecessor relationships.
It is not merely evidence that the acquisition instruction exists. Missing
evidence stays `Unknown`, even for definitely-held predecessors. `PossiblyHeld`
caps `ProvenPossible` at `ConservativePossible` and records its uncertainty.
Widened path summaries also cap strength; no source location, context identity,
call path or definite hold upgrades the producer's evidence.

Every edge retains its canonical origin, execution context, source position,
call-path prefix, symbolic path-condition summary, proof strength and localized
uncertainty. `Path == nil` means unavailable. A present empty, non-widened path
means an explicitly unrestricted conjunction. Predicates are opaque canonical
identities within the snapshot, not parsed source expressions. Terms are sorted
and deduplicated; empty or contradictory predicates fail validation rather than
silently removing an edge. A widened summary retains its precise surviving terms
and its explicit precision-loss marker. These are provenance facts, not a path
compatibility or concurrent-instance solver.

Both generic graph analysis and `CycleDetails` validate and detach path data.
The latter exposes context/path evidence alongside outermost-first call frames
for stable diagnostic construction. Input, per-edge, result and detail mutations
cannot alter other snapshots. Parallel causes retain their own proof and path;
choosing a representative never combines facts from different causes into a
stronger synthetic edge. Metadata for non-ordering or unreachable acquisitions
is validated too; unknown/non-success event references fail atomically.

No complete source-coverage certificate or deadlock classification is created.
Opposite orders from exclusive paths may still appear as structural candidates;
execution-instance/path/overlap reasoning must decide realizability separately.

## Implementation and verification boundary

The flow layer completes definite/possible held state, waiting versus successful
ownership, and acquisition relationships restricted to still-held predecessors.
The projection layer completes the three existing requirements for weaker
possibly-held edge proof, compact `LockOrderGraph` construction and dependency
evidence for stable cycle explanations (§§7,19,49–51,61,82). It does not enable a
whole-program deadlock result, implement missing source event producers, claim
complete cleanup/interprocedural/thread modeling, or make `sec analyse deadlocks`
return successful verification. Existing fail-closed driver behavior remains.

The separate [candidate classification gate](CLASSIFICATION.md) consumes
verified, exact-snapshot witness facts to distinguish proven, potential and
unknown cycles. It does not derive the missing simultaneous-realizability
proofs or change this flow/source-producer boundary.

[Symbolic function summaries](SUMMARIES.md) now preserve these transfers and
resource origins without the callee AST. Call-site instantiation re-solves the
bound CFG, retains alias uncertainty and exposes self-alias candidates before
the same flow/projection/classification consumers. Automatic source producers
and whole-program propagation remain separate obligations.

Tests cover successful/failed acquisition and waiting, release-before-acquire,
conditional and uncertain releases, independent unaffected holds, joins,
unreachable predecessors, loops including entry backedges, normalized ordering,
detached snapshots, malformed input and a 5,000-block iterative traversal.
An independent finite concrete-state oracle checks 160 seeded cyclic/branching
CFGs, every event's before-state and all successful acquisition relationships.
It enumerates test states only, independently of the production lattice.
Projection tests independently check another 160 seeded cyclic/branching CFGs
against that concrete-state oracle, all producer/held strength combinations,
widening, source/context/path/call retention through cycle details, malformed
metadata including unreachable records, distinct parallel causes, explicit
release, self relationships, delimiter/Unicode identities, detached concurrent
readers and 4,000 static acquisition sites on a cyclic CFG.
