# Candidate-cycle classification gate

`NewCycleCandidate` and `CycleCandidate.Assess` connect the existing canonical
dependency graph to the classification requirements in
`rules/analysis/deadlock_analysis.md` §§8–10,49–58,77–82,86–89.

This is a proof **consumer** in the analysis kernel. It does not derive missing
source, context, resource, path or progress proofs. Default compiler/LSP analysis
selection still fails closed at its existing incomplete-analysis boundary.

## Candidate and evidence binding

A candidate must be a nonempty directed closed walk through declared graph
edges. Duplicate, missing and disconnected edges fail before any candidate is
published. Cyclicity alone issues no finding. Parallel causes stay distinct;
cycle rotations name the same candidate.

The immutable candidate retains the selected edges, detached edge evidence and
the call prefixes those edges actually use, including a selected alternative
that the graph engine did not prefer for its representative witness. Its
private binding covers graph kind/snapshot scope, exact endpoints and edge
identities, strength, resource/context precision, origin, source, path conditions,
uncertainty and selected call prefixes. Changed selected facts invalidate old
witness evidence. Unrelated edges and unused call prefixes do not alter this
candidate's binding. The binding is an internal fingerprint, not a normative
serialization or import/trust format.

## Verified producer contract

`CycleWitness` consumes canonical facts from a verified internal producer.
`Producer` and `WitnessID` identify ONE joint witness for the candidate binding.
Individual states that are each feasible separately cannot be combined unless
the producer establishes they belong to that same simultaneously realizable
witness. Source annotations, unverified foreign metadata and independently
possible edges are not accepted as proof producers by this API contract.

For **every selected dependency**, the producer must discharge:

- participant reachability;
- compatible canonical resource/dependency identity;
- valid blocking semantics for the dependency;
- valid ownership/progress dependency semantics;
- capacity compatibility with the blocked state;
- absence of guaranteed cycle-breaking progress.

Two additional premises apply to the **whole witness**: joint path compatibility
and joint execution compatibility, including overlap, preemption, reentry or
self-wait as required by the canonical semantics. A second execution context
is not required for self-deadlock.

Every premise is explicitly Proven, Refuted or Unproven. Proven and Refuted
require a canonical derivation identity. An inapplicable premise requires its
own canonical discharge; for example, an ownership edge need not itself be a
blocking wait, and an edge without a capacity constraint is not assigned the
capacity-one mutex model. Refuted establishes the opposite premise; it never
means merely that a proof is missing. In particular, refuting absence of
guaranteed escape establishes an actual guaranteed cycle-breaking mechanism,
not just the possibility of timeout, cancellation or completion.

The gate rejects stale bindings, missing producer/witness identities, duplicate
or unknown obligations, foreign edge references, blanket substitutes for
per-edge proofs, invalid states and missing derivation identities. Omitted
premises remain visible as Unproven in a complete canonical obligation table.
All facts are assessed for the exact snapshot; publication and incremental
current-snapshot installation remain responsibilities of later driver services.

## Outcomes

| Evidence | Outcome |
|---|---|
| Any premise is canonically refuted | Excluded candidate, no finding |
| Any selected edge lacks positive dependency support, or any participant lacks proven reachability | Unknown |
| Supported reachable cycle, with incomplete witness/edge precision | PotentialDeadlock |
| Wait-for cycle, every edge strong and precise with a canonical execution identity, every per-edge and joint premise proven, no widened path | ProvenDeadlock |

A lock-order projection remains potential even with supplied premise proofs;
the stronger result requires the cyclic wait representation. Source locations,
known names and one strong edge never upgrade missing dependency evidence.
Widening and conservative edges cannot support ProvenDeadlock.

Excluding one candidate does not establish a positive no-cycle proof, erase an
independent cycle, or claim complete graph/source coverage. Existing
`ProveNoCycle` and mandatory failure-to-prove policy remain separate APIs.
Assessment details detach edge, premise and reason slices for later tooling;
they do not register diagnostics or enable a complete source analysis.

## Verification

Tests remove and refute each individual premise, distinguish meaningful
potential cycles from arbitrary uncertainty, and reject malformed/stale proof
input. They cover wait versus lock-order graphs, self/two/longer cycles, edge
proof strength, lost identity/context and widening, candidate rotation,
registration/fact ordering, selected dependency invalidation, unrelated changes,
alternative cause paths, local refutations with another independent cycle,
proof-deletion monotonicity, detached concurrent readers and a 2,000-edge cycle
with 12,002 explicit obligations. These are synthetic verified-producer tests;
they do not claim source/runtime proof production has been implemented.
