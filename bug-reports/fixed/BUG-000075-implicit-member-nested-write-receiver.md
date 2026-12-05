# BUG-000075 — Nested write through an implicit member did not infer a mutating receiver

- Status: fixed (2026-12-05)
- Owner: `frontend.ownership-v2`
- Rules: `rules/memory/ownership.md` § 8; `rules/declarations/impl.md` § 8;
  `rules/foundations/names_scopes_visibility.md` § 17 (lookup step 4).

## Finding

In `sec/stdlib/os/env/env.sec` `Set`:

```sec
_entries[index].Value = *value
```

was rejected with `cannot assign to immutable place _entries[*].Value`, while
`self._entries[index].Value = ...`, `_entries[index] = ...` and `_count = ...`
were accepted. Receiver-mutability inference
(`assignmentTargetUsesUnshadowedMember`) recognized a nested member write only
when its object used `self`, so a field or element write through an implicit
member (`_single.Value`, `_entries[i].Value`) left the method non-mutating.

## Resolution

A member-expression assignment target now also counts when its object is an
unshadowed implicit member path, the same rule as for `self.`. The mutating
receiver is enforced at call sites as before: calling such a method through
`ref Env` is rejected.

## Verification

`TestImplicitMemberNestedWriteInfersMutatingReceiver` in
internal/sema/implicit_member_mutation_test.go (indexed, field and match-arm
writes; call through `ref mut` accepted, through `ref` rejected). The test
fails without the fix. Full internal/sema passes; `sec check
sec/stdlib/os/env/env.sec` reports 0 errors.
