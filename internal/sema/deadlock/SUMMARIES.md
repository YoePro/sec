# Symbolic function summaries

`SummarizeFunction` and `InstantiateFunctionSummary` implement
`rules/analysis/deadlock_analysis.md` §§ 5, 12–20, 28–29, 32, 38–43, 47, 82
and the summary-instantiation cases of § 90. They extend the existing
[resource-flow kernel](RESOURCE_FLOW.md) rather than introduce another graph,
alias engine, held-state lattice or deadlock classifier.

## Summary boundary

The producer supplies a canonical callable identity, snapshot scope, finite
resource-event CFG, symbolic origins, explicitly designated normal-return
blocks, execution effects and localized uncertainty. The resulting
`FunctionSummary` is immutable; its zero value cannot be read or instantiated.
It retains no AST or analyzer. Callers need only the normalized transfer
summary, not the callee source body.

The transfer CFG preserves every acquisition, failed acquisition, release and
wait in order, including branches and loops. This is necessary: merely
exporting precomputed internal order edges would lose acquisitions relevant to
caller-held resources and would mishandle aliases and releases at call sites.
The existing flow solver derives orders, waits and held state. `InitialHeld`
retains represented entry requirements. `HeldOnReturn` joins designated,
reachable normal exits only; panic/non-returning exits do not weaken that state.
An absent normal return differs from a reachable return holding nothing.

Execution facts carry opaque canonical effect kinds and target identities,
optional resource dependencies and per-effect uncertainty. This consumer
preserves facts, not runtime semantics inferred from names. `EffectsComplete`
defaults to false; an empty effect list does not prove absence of effects.
Summary-level uncertainty is also retained. Neither a valid summary nor its
empty uncertainty list certifies whole-program coverage or deadlock freedom.

## Origins and aliases

Each flow resource has exactly one structural origin: a parameter ordinal,
receiver, captured origin, static symbol, allocation site, foreign origin or
identified unknown origin. Canonical field/element projections remain ordered.
`AnyIndex` widens only its coordinate, retaining the collection root and other
projections. No runtime collection is expanded into a resource per element.
Duplicate structural origins under different flow identities are rejected.
Different origins are not automatically disjoint.

Each call supplies complete, explicit symbolic-to-actual resource bindings in
the same semantic snapshot scope. Canonical Place/alias producers must give
proven-equal resources the same actual identity. Explicit Same, Disjoint,
MayAlias and Unknown relations are validated and retained; omission remains
Unknown. Contradictions, extra or missing bindings, duplicate relations and
unknown endpoints fail before a result is published. There is no spelling
heuristic, implicit fallback origin or reuse across a different plan snapshot.

Instantiation re-solves the bound transfers instead of renaming solved edges.
A release through an equal alias removes the shared hold. A release through a
MayAlias or Unknown relationship weakens affected holds; a proven Disjoint
relationship preserves their precision. Entry requirements are coalesced by
actual identity, retaining a definite requirement if either alias requires it.
Resource origins, execution effects and uncertainty survive substitution.
Block/event/effect IDs are length-framed with the canonical call site; original
event identities are retained for cause navigation. Synthetic alias-release
transfers have a separate identity namespace.

When canonical resource semantics establish an exclusive, non-reentrant
resource, a represented acquisition or wait while it remains held exposes a
`SelfAliasCandidate`. Same actual identity across distinct parameters therefore
becomes visible. Unknown capacity/reentrancy does not manufacture this finding.
Possible holds remain possible; unreachable events contribute no candidate.
These are structural candidates, not `ProvenDeadlock` or `PotentialDeadlock`:
the existing witness gate still owns reachability, blocking, capacity, joint
execution and guaranteed-progress obligations.

## Ordinary synchronous calls

`AnalyzeSynchronousCall` consumes a selected summary together with the canonical
caller identity, execution context, additional resource universe and actual
entry held/wait state (§§ 23, 38–43). It uses the same binding and transfer
implementation as abstract instantiation. An external caller-held resource
need not appear in the callee signature: it remains a predecessor for callee
acquisitions, including an internal/static resource. Both definite and possible
holds retain their original certainty. The returned instantiated
`HeldOnReturn` is the continuation state and can feed the next synchronous call.

Callee entry requirements are checked against caller facts before transfers
are used. Missing definite/possible ownership or required pending-wait facts
fail as unavailable precondition evidence, not as a fabricated source deadlock
diagnostic. Duplicate/dangling resources, invalid held certainty and stale
facts at an unreachable entry fail validation. An explicit unreachable call
contributes no reachable acquisition, wait, self-alias or normal return. A
reachable call with no normal return still contributes its represented
dependencies, but has no reachable continuation.

Canonical `HoldEnded` events from releases or ownership transfers remove
inherited holds before later acquisitions are correlated. `HoldMayEnd`,
conditional releases and MayAlias/Unknown relationships preserve possible
ownership instead of silently ending it or retaining false definite holds.
These are already-normalized ownership facts: the consumer does not decide
whether moving a particular guard ends the original authority. Those canonical
source producers remain separately owned.

`ResourceFlow.InitialWaits` preserves existing pending-wait facts through the
same solver; `EntryUnreachable` distinguishes bottom from a reachable empty
entry. Both are validated and copied through summary construction. The call
consumer adds **no** independent call-completion wait and creates **no** new
execution identity. Its `LockOrder` edges record the supplied caller context,
source event and canonical synchronous caller/callee cause frame; graph proof
strength stays Unknown. Foreign/callback/other execution effects retain their
separate canonical identities and uncertainty, not rewritten caller identities.
This API applies only to ordinary synchronous calls, not task/thread creation,
callbacks with different execution semantics or a generalized wait-for graph.

## Consumers and remaining integration

The instantiated `Flow` goes directly to `AnalyzeResourceFlow` or
`ProjectLockOrder` and the existing SCC/witness engine. Missing edge proof
metadata remains Unknown even if a self-alias is exposed. Source event producers
(ANALYSIS-000720), canonical guard/token/lifetime producers (ANALYSIS-000726),
call-graph fixed points (ANALYSIS-000727), canonical task/thread/foreign/event
progress producers and the CLI/LSP drivers remain separately tracked work.
The [wait-for projection](WAIT_FOR_GRAPH.md) now consumes their explicit typed
dependency facts and retains unknown foreign waits without speculative edges.
No thread runtime, event/blocking API, separate-compilation serialization or
successful whole-program deadlock verification is introduced here.

Tests cover all origin kinds, bounded/widened projections, acquisition/release/
wait preservation, entry and normal-return states, panic/unreachable exits,
loops/joins, exact and uncertain aliases, contradictory bindings, scope
compatibility, execution-effect uncertainty, call identity framing, immutable
snapshots, concurrent readers and consumption by the existing graph kernel.
Synchronous-call tests additionally cover caller-only resources, callee static
acquisitions, release/transfer before acquisition, conditional and unknown-alias
releases, unmet entry requirements, inherited waits, unreachable/non-returning
calls, sequential call continuation, same-context provenance and absence of
invented call-completion waits.
