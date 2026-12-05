# BUG-000076 — Immutable assignment diagnostics had no ID or help

- Status: fixed (2026-12-05)
- Owner: `errors.diagnostics`
- Rules: `rules/tooling/diagnostics.md` § 12; `rules/memory/ownership.md` § 8.

## Finding

`cannot assign to immutable place …` (two Sema sites, including the decimal
`Scale` setter) and `cannot assign to immutable variable …` were emitted
without registry metadata or help.

## Resolution

Registered mandatory **S1284** `variables.immutable-place-assignment` and
**S1285** `variables.immutable-variable-assignment` in family `variables`. One
shared reporter per diagnostic keeps the message and token span and adds help:
the place form names the root to declare with `let mut` or to take as a
`ref mut` parameter or borrow; the variable form suggests `let mut` or a new
binding. `cannot assign to immutable static storage` is unchanged and stays
with `diagnostics.id-migration`.

## Verification

`TestImmutableAssignmentDiagnosticsHaveRegisteredIDs` in
internal/sema/implicit_member_mutation_test.go. Full internal/sema,
internal/diagnostics and traceability pass.
