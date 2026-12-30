# Canonical mixed wait-for projection

`ProjectWaitFor` implements the canonical graph-construction boundary of
`rules/analysis/deadlock_analysis.md` §§ 4–9, 23–29, 35–37, 47–51, 60–61, 67
and 82. The existing `Graph`/`Analyze` SCC engine and `CycleCandidate` witness
gate consume its graph; it introduces no second cycle or proof algorithm.

## Explicit dependency facts

Producers supply a snapshot-qualified scope and finite typed canonical nodes:
execution, resource, task completion, thread completion, foreign completion,
event/condition progress, platform progress, resource availability and explicitly
unknown progress. Type and opaque identity are both retained in length-framed
graph identities. A resource and execution with identical spelling remain
different nodes. No resource kind, owner, callback or foreign behavior is
inferred from a name.

Three normalized relations represent the graph:

| Relation | From | To |
|---|---|---|
| `ExecutionWaitsFor` | Execution | Resource or progress |
| `ResourceOwnedBy` | Resource | Owning execution |
| `ProgressProvidedBy` | Resource or progress | Canonical provider execution, resource or progress |

Progress-to-progress edges retain dependencies such as foreign completion that
depends on callback/event progress. These facts can form mixed cycles involving
completion, execution and held resources. An ordinary synchronous call is not a
completion wait; [the synchronous summary consumer](SUMMARIES.md) retains its
separate same-context behavior.

All endpoints must be explicitly declared. Duplicate node/edge identities,
unsupported categories, category/endpoint contradictions, dangling endpoints,
invalid proof/path/source metadata and invalid cause references fail before
publication, including facts that do not participate in a cycle. Parallel
dependencies and isolated declared nodes survive. Nodes, edges, observations
and call frames are normalized independently of registration order.

Evidence retains original source location, context, origin, symbolic path,
proof strength, localized uncertainty and shared cause prefixes. Node kinds and
graph cyclicity never manufacture stronger proof. Missing evidence remains
Unknown. Reentrancy, capacity, guaranteed progress, execution overlap and joint
reachability remain explicit witness obligations of their existing owners.

## Unknown foreign waits

A canonical foreign contract that identifies blocking but not its resource or
progress dependency supplies `UnknownForeignWait`. This observation records its
exact context, foreign origin, reason, source/path and optional call cause. It
does not create a graph node, owner, progress provider or dependency edge. Adding
unrelated resources therefore cannot turn one unidentified wait into speculative
dependencies on all those resources.

Evidence for an unidentified dependency must remain Unknown with no claimed
precise target. Contradictory/strong target claims, missing context/origin/reason,
invalid source/path/cause facts and duplicate observation/dependency IDs fail.
Unknown observations preserve the full validated prefix table for explanation;
SCC representative pruning must not erase their call causes.

The immutable projection exposes detached `Details()` for graph/type/relation
and uncertainty inspection. Use its `ProveNoCycle(scope)` method for a positive
query: it carries local foreign unknowns and explicit unknown progress nodes
into the shared proof consumer's unresolved obligations. A complete-coverage
claim cannot accidentally certify the projection safe just because its known
edge subgraph is acyclic. Conversely, an unrelated unknown observation does not
erase or contaminate an independently established cycle witness. The same proof
gate must still establish every premise of that witness.

## Scope and tests

This is the canonical dependency **consumer**. Source/resource/ownership,
task/thread join, callback/reentry, foreign contract, condition-release/reacquire,
ISR and platform producers retain their existing separate obligations. No
runtime scheduling semantics, implicit task/thread, external contract syntax,
automatic CLI/LSP integration or whole-program completeness is introduced.

Tests exercise mixed completion/resource cycles through SCC and witness gates,
every node category, progress chains, typed Unicode identity separation,
parallel causes, source/context/path/call retention, malformed input, localized
foreign waits, refusal of positive proof under unresolved dependencies,
independent cycle witnesses, immutable concurrent readers and a 3,000-node
finite graph. Synthetic complete witnesses test proof consumption, not the
existence of source or runtime proof producers.
