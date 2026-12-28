# V2 point moves and version planning

These commands implement `governance/governance-schema-v2.md` §§4.2–4.3 and 6.1
through the existing complete workspace validator, target/reference resolvers
and shared staged transaction engine. They require a registered v2 workspace;
no command implicitly migrates the production v1 ledger.

```sh
yamlstatus point reschedule -version 0.3.0 EXAMPLE-000001
yamlstatus point reschedule -inherit -write EXAMPLE-000001
yamlstatus point move -to example.destination -write EXAMPLE-000001
yamlstatus point default -scope index -version 0.2.0
yamlstatus point default -scope fragment -version 0.3.0 -write example.yaml
yamlstatus point default -scope integration -version 0.4.0 -write example.integration
yamlstatus point default -scope integration -inherit -write example.integration
```

All commands accept `-dir governance`, `-json` and explicit `-write`. Flags
precede positional targets. Mutations preview unified per-file diffs until
`-write`; canonical point IDs are the default, with explicit `-legacy` lookup
for move/reschedule. Default targets use their own scope: index takes no target,
fragment takes its registered relative path, integration takes an exact ID.

## Explicit scheduling and default changes

`reschedule -version` sets one point's authored target. `reschedule -inherit`
deliberately removes that override and uses its current parent defaults.
Choose exactly one. Only the selected point may change its effective target;
implementation version, identity, state, evidence, dates and history stay intact.

`default` sets a version at index, fragment or integration scope. `-inherit`
removes an authored fragment/integration default; the required index default
cannot be removed. Changing a default preserves the **exact effective target
identity of every existing point**, including completed work and build metadata.
Points that would otherwise change receive an explicit pin to their old target.
Unchanged overrides remain unchanged. Point-level pins leave the new default
available to genuinely new work; empty integrations remain empty.

To intentionally change existing work's planning, use explicit reschedule on
those points. Changing a default does not silently opt them into a new release.
SemVer targets and actual `implemented_in` versions remain separate: an old
implementation version is never substituted for the planned version.

## Moves and preserved context

`move -to` names an existing integration. It moves the same point node between
owners in the same or another registered fragment, including compiler/library
boundaries. Its canonical ID, legacy alias, state, authored order within its
fields, annotations, verifications, historical dates and actual implementation
version remain unchanged. It appends to the same state list in the destination;
a move is never an implicit completion or reopening. Attached YAML comments
travel with the node. Moving to the current integration is a no-op.

The origin prefix/registration and all allocation counters remain unchanged.
Moving a point does not rename IDs or rewrite prose, revision strings, test IDs
or history. Hard dependency IDs remain permanent. Integration relationships stay
in their owning integration metadata; no relationship model is invented on a
point, and no integration relationship is silently removed or moved wholesale.

The effective target stays exactly the same. If destination defaults would
change it, the tool pins the point's former target. Existing point rules/code/
test lists retain their authored order and duplicates. Previously inherited
references that would be lost become explicit point references, in their prior
order. The destination may add inherited context; the effective resolver keeps
its existing additive semantics. A point's current compiler/library reporting
scope follows its destination registration, never a guess from its ID prefix.

## Atomicity and JSON

A complete candidate is checked against the deliberate typed edits and all
points' effective targets are recomputed independently. Global ID, graph and
origin-transition validation still applies. Unknown targets, invalid versions,
unsupported option combinations and incomplete workspaces fail without writes.
Same-value defaults/overrides and same-owner moves are explicit no-ops.

Write recomputes under the existing exclusive workspace lease. The declared
write set must match the fresh plan; changed ownership or an expanded pin set
requires a fresh preview. All registered sources remain fingerprinted inputs.
Cross-file moves and index/default/pin edits use one existing journaled
transaction: partial installation and failed installed-state validation roll
back originals. Readers cannot observe a half-published move. Returned previews
are detached from the staged intent. No extra lock, history store, MD/bug/claim
mutation, ID allocation or counter repair is introduced.

JSON contains schema version 1, preview flag, operation, canonical target/scope/
destination, unchanged flag, sorted pinned IDs, actual affected paths and textual
diffs. For a no-op, the affected path identifies the minimum authoring scope but
no change is staged. Source bytes are not serialized into the report.

The combined V2-06 regression matrix is exercised by the existing point-state,
authoring and planning test suites. It covers every state pair, historical and
manual/failed/current evidence, reopening, annotations and safe deletion, every
state moving within/across fragments/scopes, inherited references, exact SemVer
pins at all default levels, explicit inheritance, invalid/stale plans, unchanged
counters, detached previews, reader exclusion and first/last-install plus final
validation failure rollback. Compatible legacy editor adaptation remains its
own requirement.
