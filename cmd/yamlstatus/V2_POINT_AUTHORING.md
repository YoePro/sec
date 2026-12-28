# V2 point authoring, annotations and safe removal

These commands implement the authoring, annotation and dependency requirements
of `governance/governance-schema-v2.md` §§4.2–4.4,6.3,7,9–10. They require a
complete registered schema-v2 workspace. They do not migrate production v1 data
or replace its existing editing interface. All mutations preview by default;
add `-write` to publish through the shared transaction engine.

## Look up, create and edit

```sh
yamlstatus point show -json EXAMPLE-000001
yamlstatus point show -legacy historical-item-id
yamlstatus point new -file example.yaml -integration example.integration \
  -description "An exact obligation" -priority high -expectation "Explicit acceptance"
yamlstatus point new -file example.yaml -integration example.integration \
  -description "An exact obligation" -write
yamlstatus point edit -field description -value "Revised text: exact punctuation" -write EXAMPLE-000001
yamlstatus point edit -field priority -value critical -write EXAMPLE-000001
yamlstatus point edit -field expectation -unset -write EXAMPLE-000001
```

All commands accept `-dir governance` and `-json`; flags precede positional IDs.
`show` is read-only and rejects `-write`. It reports the canonical identity,
source/state context, a structured closed-model `record`, effective target and
additive effective references. Date fields remain calendar strings even when
original YAML used timestamp tags. The effective-reference view uses the shared
model's `Rules`, `Code` and `Tests` lists. `-legacy` is an explicit alias lookup,
never a guessed fallback. Point and integration namespaces remain distinct.

Creation uses an explicitly registered origin fragment and owning integration.
The existing persistent origin counter supplies a canonical ID under the writer
lock; allocation is never inferred from gaps or the current maximum. Creation
starts in remaining and records the actual UTC date. Priority and expectation
are optional authored inputs. Missing priority reads as normal without being
persisted, and expectation is never copied from description. Historical dates,
evidence, comments and implemented versions are not fabricated.

A preview ID is tentative. Write recomputes under the same exclusive lease used
for staging/publication and atomically updates the fragment and index counter.
Failure/abort does not consume an ID. Removal never decrements the counter, so
a removed number is not reissued. The engine allows injected creation clocks for
repeatable tests; normal CLI creation always uses the actual clock.

`edit` changes exactly one closed authorable field: description, priority,
expectation, rules, code, tests, bugs, depends_on or blocked_by_decisions.
Description/priority/expectation values are exact scalar text. List values are
YAML sequences. Null is not omission: use `-unset` for optional fields, and use
an explicit `[]` when an authored empty list is intended. Description cannot be
unset. Unknown/reserved fields, wrong types, malformed/multiple YAML documents,
invalid UTF-8 and unsupported enum values fail without publishing a change.
An unchanged field assignment is an explicit no-op.

Identity/legacy identity, state, dates, comments, notes, verification and versions
cannot be patched through edit. Use their controlled operations. Rescheduling, changing defaults and moving
between owners are documented in [V2_POINT_PLANNING.md](V2_POINT_PLANNING.md).
No point status or independent change-history field is introduced.

## Comments and structured notes

```sh
yamlstatus point comment -author Codex -text "Actual deliberate annotation" -write EXAMPLE-000001
yamlstatus point note -kind general -text "Historical context" -write EXAMPLE-000001
yamlstatus point comment -integration -author Codex -text "Integration context" -write example.integration
yamlstatus point note -integration -kind verification -text "Context about earlier checks" example.integration
```

Comments require actual nonempty author and text; their date is the actual UTC
operation date. There is no default/invented identity. Notes require kind general,
status or verification and exact nonempty text. They carry no fabricated author
or date. Both append only at the explicitly selected point/integration scope.
Existing records/order, source comments, dates and evidence remain intact.

Annotations are optional: creation, edit, state changes and removal do not invent
one. Neither note kind status nor note kind verification changes work state or
certifies completion. Only canonical list membership counts work; actual
verification uses [the controlled evidence commands](V2_POINT_STATE.md).

## Dependencies, references and removal

```sh
yamlstatus point edit -field depends_on -value '[EXAMPLE-000002]' -write EXAMPLE-000001
yamlstatus point edit -field blocked_by_decisions -value '[MD-010]' -write EXAMPLE-000001
yamlstatus point edit -field code -value '[internal/example.go]' EXAMPLE-000001
yamlstatus point edit -field bugs -value '[BUG-000001]' EXAMPLE-000001
yamlstatus point edit -field depends_on -unset -write EXAMPLE-000001
yamlstatus point remove EXAMPLE-000001
yamlstatus point remove -write EXAMPLE-000001
```

Hard edges name canonical point IDs only. Complete existing global validation
rejects missing targets, self/duplicate edges and cycles before a preview can
succeed, including across compiler/library files. Editing decisions checks both
actual MD registers: active/archived identities are known, while unknown IDs
cannot be newly authored as hard blockers. No decision is created or closed.

New bug references use only the independent tracker's known BUG IDs. Confirmed
missing identities are broken references; absent/unreadable/invalid authority is
reported separately and cannot authorize new unverified references. No bug
lifecycle is managed. Untouched historical unknown references remain readable;
clearing/unsetting a reference list does not require inventing an authority.
No-op assignments likewise do not manufacture new proof about old references.

Inspected authority files are unchanged fingerprinted transaction inputs,
including a missing archive. A changed register or newly appearing archive
invalidates publication. Only the point's owning fragment is written. Other
reference lists preserve authored text/order; the shared effective view remains
additive. File-reference existence remains the separate `-paths` check, because
historical missing paths are permitted by the reference contract.

Removal is explicit and requires `-write` to publish. It is rejected while any
hard incoming dependency would dangle. Remove that edge deliberately first.
Historical prose mentions do not become hard dependencies. Removing a point
removes its owned annotations/evidence, preserves the origin registration and
counter, and relies on Git for history. Operational claim records are not
silently removed: a stale reservation remains visible/releasable or recoverable
after expiry using the existing claim commands.

All operations use the existing complete workspace validator, scoped write set,
staging, candidate checks, source fingerprints, journal, rollback and recovery.
No standalone/mixed workspace can certify an allocated ID or authorize a write.
No MD/bug/claim lifecycle, database or extra lock protocol is introduced.
