# BUG-000064 — Static ownership extraction passed IR verification

## Status

Fixed, 2026-11-30.

## Report and reproduction

The source-backed regression in `internal/ir/semantic/static_ownership_test.go`
builds valid static reads and replacements from
`testdata/semantic_ir/static_ownership.sec`, then inserts destructive ownership
operations on the static Place or an owned projection. Before the fix, moving
out of the static field and destroying static fields or elements passed
Semantic IR verification. Static array-element moves were rejected only by the
unrelated partial-array-move boundary.

## Expected behavior and scope

`rules/compiler/semantic_ir.md` § 28(7) and the applied MD-130 correction
§§ 2, 6(4), MD130-43/44 require rejection of ordinary destructive extraction
from static storage. A conditional cleanup flag grants no lifecycle authority.
Copies, borrows and valid replacement remain legal. The owner is
`frontend.copy-move`; this finding concerns Semantic IR and Sec MLIR verification,
not source validation (which already rejects these programs).

## Resolution

Semantic IR follows static roots through owned field, payload and array-element
projections before ownership-state updates. Sec MLIR performs the equivalent
root check before allowing move-from-place or destroy-place, including
conditional cleanup. Both keep independent copied values and reference holders
separate from the static owner. No new shutdown representation is introduced.

Regression coverage includes source-backed Semantic IR mutation tests, eight
Sec MLIR negative cases, valid static-field replacement and copy/move/discard
of an independent copy, and source-backed replacement emission on 32/64-bit
plans before and after scalar/integer normalization. Existing ownership lit
regressions pass. Physical static lifecycle lowering is outside this verifier
point and remains with its existing owners.
