# V2-03 — existing YAML comment disposition review

Follow-up 2026-12-29: the owner approved the consolidated v1 preparation, which
was applied and validated. See the [completed reconciliation](yamlstatus-v2-reconciliation.md).
This document retains its original review-time snapshot and dispositions.


Read-only review on 2026-12-29 for `governance.yamlstatus-v2-03-inventory`.
This closes inspection and lossless-transfer preparation for existing comments.
No comment is deleted, no historical fact is invented, and no production
migration is performed or authorized.

Authority: [schema §2.1, §3.1, §6.2 and §11.1](governance-schema-v2.md) and
[implementation plan V2-03](yamlstatus-v2-implementation-plan.md).

## Snapshot and completeness

Current Git reference: `666435d7a80d2d578c3e1816d67bc035960e072f`.
Index SHA-256: `29201e982726517e8a9a1a299a2f8b1ebfb55bdcb69a71e69f70e9bbb603c934`.
All 46 registered source paths/hashes are in the companion
[status review data](yamlstatus-v2-status-review.json). The same shared-reader
`migration-report -json` snapshot inventories actual YAML parser head/line/foot
comments on keys, values and sequence members; quoted `#` characters and
block-scalar content are not mistaken for comment trivia.

The complete registered snapshot contains exactly **two comment blocks**, both
in `index.yaml`; registered fragment bodies contain none. Both blocks have the
same text in the pinned historical index at
`e78af899d84b3bd95bde4e305f029421f5007bef`. Matching raw bytes accounts for the
indentation stripped from comment text by the YAML parser. This does not claim
to inspect arbitrary unregistered YAML, independent registers, Sec/manual
sources or comments already deleted in older revisions.

## Comment 1 — default compiler scope

Parser anchor: `index.yaml:16`, `/fragments`, key-head.

```yaml
# Fragments count as compiler implementation unless they set
# implementation_scope: library.
```

This policy-bearing explanation is already represented by the closed
`FragmentRegistration.implementation_scope` field: compiler is the canonical
default and library is the explicit alternative (§3.1). The actual registry
contains 45 compiler registrations and one explicit library registration.
Every path, owns value, scope and explicit versus inherited scope must survive
conversion.

**Disposition:** retain the existing registration values/omissions and canonical
default semantics. There is no unique information to transfer into a new field,
note or historical annotation. Copying it into purpose, an invented metadata
field or a fabricated authored/dated comment would be redundant.

## Comment 2 — exclusion from compiler statistics

Parser anchor: `index.yaml:101`, `/fragments/40/implementation_scope`, key-head.

```yaml
# The standard library is not part of the compiler implementation;
# yamlstatus keeps library fragments out of its statistics.
```

The adjacent `stdlib.yaml` registration explicitly says
`implementation_scope: library`. This already encodes the factual distinction.
The canonical statistics contract (§6.2) preserves compiler-only default totals
and allows explicit library/all views. Libraries are counted separately and
never enter compiler totals.

“Out of its statistics” must not become a new prohibition on displaying library
statistics: that would contradict the canonical contract and working library/all
views. It informally explains the default compiler-exclusion policy; it is not
a second statistics model.

**Disposition:** preserve the explicit library registration and existing separate
accounting. No unique information needs transfer. Do not copy the imprecise
wording into a new normative field or reinterpret library work as compiler work.

## Lossless preparation and validation

There are **zero comments containing unique substantive information** absent
from canonical policy and actual structured registration. Consequently:

- No note, obligation, owner, date, verification or new field is added.
- No point/MD/BUG identity or work-state transition is implied.
- No existing scope or source field is changed.
- A serializer may retain the text; §2.1 does not require preserving it. Comment
  presence is never a substitute for scope validation.
- The blocked full report still labels candidate comment comparison
  `not-compared`. This review claims no validated installed candidate. Actual
  source comments remain untouched.

The raw index hash was checked against the shared-reader snapshot; both comment
texts were checked in current/historical raw index content after indentation
normalization. All registered scopes were independently inspected. Actual v1
`--listfiles -json` keeps `library_files_excluded_from_compiler_totals: true`
and identifies `stdlib.yaml` as library.

Existing targeted v2 tests check compiler/library/all scope accounting,
default/explicit registrations, empty status and comment reporting. The opt-in
current envelope rehearsal validates all 46 origins with unchanged
ownership/scopes/defaults, counters and original bytes, without publishing
bodies. The seven-test selection and rehearsal passed on 2026-12-29 (1.025s),
under systemd MemoryMax=2G, MemorySwapMax=0, GOMAXPROCS=2 and GOMEMLIMIT=384MiB;
the exact command/result are in the owning governance verification. No new Go
code, native compiler campaign or production migration is part of this review.

Any new comment requires fresh review before cutover. Current completeness is
not a permanent approval for future source comments.
