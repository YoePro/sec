# Effective references and context preservation (v2 engine)

These shared V2-05 helpers implement the read/preservation policy of
`governance/governance-schema-v2.md` §§4.1–4.4 and 6.1. They prepare or validate
in-memory values. Actual default changes, point movement, explicit rescheduling
and transactional source writes belong to V2-06.

## Additive references

`ResolveEffectiveReferences(point, integration)` returns `EffectiveReferences`
with `Rules`, `Code` and `Tests`. Integration references precede point references
in authored order. A point's empty list never overrides its parent. Exact equal
strings appear once in the derived identity view; original source lists,
including duplicates, remain unchanged. Case, whitespace, path spelling and
paragraph text are not normalized. Distinct reference strings stay distinct.

Only these canonical fields participate. Historical evidence/requirements,
integration relationships, decisions and bugs are separate namespaces. The
resolver rejects blank references but performs no filesystem lookup: historical
references need not still name files present in the checkout.

`query.EffectiveReferencesOf(id)` exposes detached values for any source point
in a validated version query, including points excluded by its filter. Unknown
IDs return false. This lookup neither asserts filter membership/readiness nor
broadens the query's existing validation coverage.

## Before/after contexts

`PointContext` supplies the existing typed `Integration`, `FragmentHeader` and
optional validated `Index` context. It describes inheritance; it is not proof of
global validity or authorization. The before/after contexts can represent:

- different integrations/fragments during a point move;
- one integration whose target default or inherited references changed;
- unchanged point/integration records under a changed fragment/index default.

The shared target resolver remains authoritative. Its derived header cache is
not a second default. An unknown previous target cannot be guessed from
`implemented_in`, product version or migration policy.

## Preparing preservation

`PreservePointContext(point, before, after)` returns a deep detached copy:

1. Resolve the original effective target and additive references.
2. Resolve how the same point would behave at the destination.
3. Pin the old target explicitly only if the destination changes it or has no
   target. Compare exact version identity, including build metadata.
4. Append old effective rule/code/test references only when the destination's
   inheritance and the existing point references would otherwise lose them.
5. Re-resolve and validate the prepared result against the original context.

Existing point references keep their order and exact content. A reference
already supplied by the destination does not need a redundant point pin;
destination references may add context. Nil versus explicitly empty optional
lists remain unchanged when no pin is needed.

Canonical/legacy identity, description, creation/completion dates, historical
implementation version, priority, hard dependencies, decision blockers, bugs,
expectations, notes, comments and verification records are retained. The helper
does not allocate an ID, update counters, change state-list membership, create
evidence or invent historical dates.

## Validating a prepared point

`ValidatePointContextPreservation(original, candidate, before, after)` checks
that effective target identity is unchanged, every former effective reference
remains available, and fields outside target/reference context have not changed.
Diagnostics identify target/reference loss or unrelated record changes. Failures
return no partially prepared point from `PreservePointContext`.

Both helpers are pure: no input/context is mutated and no files are read or
written. A destination without a local target can be planned by pinning a known
old target; that does not make an unregistered/standalone destination a valid
global mutation. Invalid explicit defaults or references fail rather than being
silently repaired beneath a pin.

## Mutation boundary

A future controlled default-change operation must apply preservation to every
affected existing point unless an explicit reschedule includes that point.
Point-level pinning is one valid lower scope. The future command must retain
canonical list membership or deliberately perform its own state transition,
validate full workspace identities/origins/dependencies and operation semantics,
and publish under the existing exclusive transaction lease. These helpers alone
authorize neither rescheduling nor persistence.

No CLI flag, source-file migration, default edit or actual point move is enabled
by this implementation. Existing v1 CLI output remains unchanged.
