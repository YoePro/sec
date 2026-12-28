# V2 point state and verification

These commands implement `governance/governance-schema-v2.md` §§4.2–4.4 and 9–10
using the existing closed models, global validation and transaction engine.
They require a complete registered v2 workspace. Legacy production data is not
migrated, and the original v1 editing commands keep their existing interface.

```sh
yamlstatus point verify -result "Actual manual check result" EXAMPLE-000001
yamlstatus point verify -command "go test ./example -count=1" -result "PASS: actual result" -write EXAMPLE-000001
yamlstatus point verify -integration -result "Actual integration check" -write example.integration
yamlstatus point mark-done -result "PASS: fresh point-specific check" -success -write EXAMPLE-000001
yamlstatus point reopen -write EXAMPLE-000001
yamlstatus point mark-partial -write EXAMPLE-000001
```

All commands accept `-dir governance`, `-json` and `-write`; flags precede the
single target ID. Changes preview unified diffs by default. `-legacy` explicitly
resolves a permanent legacy ID to its canonical point; there is no implicit
fallback. Integration targeting is available only for verification.

`mark-done`, `mark-partial` and `reopen` move the same point node to implemented,
partial and remaining respectively. The canonical/legacy ID, description,
references, versions, expectations, annotations and historical evidence remain
unchanged. No second stored status is introduced. Other points keep their order;
the moved node appends to its destination list with attached YAML comments.
A same-state request without new evidence is an explicit no-op. Use `verify`
when recording another check on a point already in its intended state.

`verify` appends one plural `verifications` record at exactly the selected point
or integration scope. `result` must describe an actual check. Omit `-command`
for manual verification; supplied commands must be nonempty and are **never
executed**. New records get the actual operation's UTC date. Exact result and
command text is preserved; no result text, author, expectation, historical date
or implementation version is manufactured.

Completion requires a fresh inline point-specific result and `-success`, the
operator's explicit attestation that this actual check succeeded and is current
for this point. This is a caller assertion, not machine proof about an external
check. Free-form result wording is not classified with a pass/fail heuristic.
A failed check can be recorded by `verify`; it cannot complete a point through
an operation that lacks the required successful-current attestation. Do not
attest success for a failed or planned check.

Old point or integration evidence alone cannot mark work done. Checks recorded
before completion stay available, but completion deliberately requires a newly
confirmed inline result. Even same-day historical evidence cannot by itself
complete a reopened obligation. Integration evidence is never copied wholesale
to points. Previously implemented records remain valid without dates or evidence;
a no-op does not fabricate either. A real completion sets `completed` to the
actual UTC date. Reopening/marking partial retains that historical completion
date and all prior verifications; state remains solely list membership.

Every write re-resolves the target under the exclusive shared lease. If its
owning file moved since preview, the operation requires a fresh preview instead
of guessing a broader write set. The only write target is its owning fragment;
the full index and every registered fragment are unchanged fingerprinted inputs.
Candidate and installed-state validation check global integrity, intended typed
preservation and current inventory. The existing journal, rollback and recovery
protocol remains authoritative. Failures do not consume IDs or change counters.
Returned previews are detached from the staged plan.

These operations do not alter dependencies, MDs, or local reservations. Reopening
a dependency exposes the resulting readiness impact without erasing any other
point's historical completion. A completed point's existing claim becomes a
visible stale reservation and remains releasable using the normal claim commands.

JSON has numeric schema version 1, a preview boolean, operation, canonical target,
point/integration scope, file, from/to lists, unchanged flag, optional recorded
verification (command, result, UTC date) and textual diffs. No private source
bytes or opaque ID/date structs are serialized into the report.

For canonical/legacy lookup, creation, closed field editing, comments/notes and
safe dependency/reference removal, see [V2_POINT_AUTHORING.md](V2_POINT_AUTHORING.md).
