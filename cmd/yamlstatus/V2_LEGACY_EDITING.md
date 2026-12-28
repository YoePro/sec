# Compatible integration editing in schema 2

The existing `set`, `add`, `remove`, `move`, `verify`, `new`, `repath` and
`fmt` commands recognize the registry schema. Schema 1 retains its existing
handlers and output. A malformed or unsupported registry is an error; it never
falls back to the old writer. This does not migrate production governance.

For schema 2, these commands use `internal/governance`, the same complete
validation, reader/writer leases, candidate staging, journal, publication and
rollback used by `point`. They preview by default; `-write` explicitly authorizes
publication. Flags precede positional arguments. `-dir` names the ledger directory.
Their `ID` argument always identifies an **integration**, never an inferred point
or legacy alias. Use `point` for point-oriented authoring and explicit alias lookup.

## Compatibility map

| Existing command | Schema 2 behavior |
| --- | --- |
| `set ID summary\|area\|name\|feature TEXT` | Changes that integration scalar only. |
| `set ID target_version VERSION` | Uses the integration-default planner, pinning existing effective point targets. New work inherits the new default. |
| `add [-at N] ID remaining TEXT` | Allocates one canonical point and creation date, atomically advancing the registered origin counter. Zero appends; positive positions are one-based. |
| `add [-at N] ID rules\|code\|tests TEXT` | Adds one exact nonempty integration reference, rejecting a duplicate. |
| `remove ID STATE N\|POINT-ID\|DESCRIPTION` | Removes the selected point after global dangling-dependency validation. Counters never decrease. |
| `remove ID rules\|code\|tests N\|TEXT` | Removes that integration reference. |
| `move ID STATE N\|POINT-ID\|DESCRIPTION partial\|remaining` | Uses `mark-partial` or `reopen`, retaining point identity, history and evidence. |
| `move ID rules\|code\|tests N\|TEXT rules\|code\|tests` | Moves one reference between integration reference lists. |
| `verify ID COMMAND RESULT` | Appends plural integration verification with actual UTC date; empty COMMAND denotes manual verification. Records the actual result, never executes COMMAND. |
| `new -summary TEXT [-status planned] FILE ID` | Creates an empty integration in a registered fragment. Its status is derived; no work point, date or counter is fabricated. |
| `repath OLD=NEW ...` | Rewrites exact canonical rules/code/tests references on integrations and points across registered fragments in one transaction. Duplicate replacement targets coalesce; mappings apply simultaneously. |
| `fmt [-check] [-diff] [-write] [FILE ...]` | Formats selected registered fragments and/or index through shared staging. Without files, selects the complete registered workspace and index. `-check` fails on pending formatting changes; a repeated formatting pass is a no-op. |

File selections accept registered relative names and equivalent ledger-contained
paths. Unknown registrations, outside selections and malformed workspaces fail
before publication. Formatting uses the v2 engine's YAML emitter, independently
of the legacy v1 layout policy. Values, optional omissions and arbitrary-precision
counters must remain exactly equal after parsing. `-fix-types` does not relax v2
validation or invent repair semantics: invalid v2 input fails unchanged.

## Deliberate incompatibilities

`move ... implemented` cannot attest successful completion. Use
`point mark-done -result TEXT -success POINT-ID`, optionally supplying
`-command TEXT` and `-write`. Historical or integration evidence is insufficient.
`add ... implemented` and `add ... partial` cannot insert anonymous work or
fabricate history; use `point new`, then the appropriate controlled transition.

`set status`, identity changes, arbitrary metadata/list patches and direct edits
to dates, history, comments or evidence are rejected with controlled-command
help. Status is derived. Use `point edit`, `comment`, `note`, `verify`,
`reschedule`, `default` or `move` for their explicit contracts. `new -status`
accepts only `planned` for its empty integration.

Unlike the broad v1 list-string rewrite, v2 `repath` never rewrites descriptions,
notes, verification commands/results, hard IDs, blockers or historical metadata
as if they were file references. It does not inspect or move the referenced
source files. Compiler/library ownership remains the registry's responsibility.

## Transaction behavior

Preview IDs are tentative. Writers recompute selection and candidates under the
exclusive lease; positional selectors mean the current authoritative list, so
use a canonical point ID when the identity must remain fixed. A changed affected
file set requires a fresh preview. Every registered input and workspace inventory
is guarded, including files the operation does not replace. Installed candidates
receive the same complete validation as staged candidates.

Allocation publishes point and counter together; failures or aborts consume no
ID. Other operations preserve counter values. A multi-file repath or format is
one logical transaction. Publication failure restores originals; recovery
artifacts remain if safe rollback cannot finish. No parallel writer, state model,
identity allocator or independent history store is introduced.

The adapter, integration/reference authoring, positional allocation, formatting,
malformed-registry refusal and first/last/final-validation rollback cases run in
`internal/governance/legacy_edit*_test.go` and
`cmd/yamlstatus/legacy_edit_test.go`, alongside the existing v1 and v2 suites.
