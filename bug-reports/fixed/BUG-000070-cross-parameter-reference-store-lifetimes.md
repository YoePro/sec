# BUG-000070 — Cross-parameter reference stores lack lifetime validation

## Status

Fixed 2026-12-01.

## Report

Sema accepted `self.Registry.Item = ref self.Value` even though the Registry
referent can outlive self. A helper storing a reference parameter into another
reference parameter's storage was likewise accepted without an outlives proof.
The ordinary call-bounded validity of both parameters supplies no such proof.

## Reproduction

`testdata/sema/reference_stores/invalid.sec` contains eleven stores: receiver,
independent parameters, aliases, nested carriers, indexed storage, whole
referent replacement, reborrowing, an owned parameter, a reference-field path
through a parameter, and aggregate parameter/copy forms. Before the fix the
minimal original two cases analyzed without errors. A temporary Go overlay
restoring the old escape hook accepts all eleven cases in the final fixture;
`TestReferenceStoreLifetimes` then reports an empty diagnostic list.

## Scope

- Phase: Sema and shared CLI/LSP diagnostics.
- Rules: `rules/memory/references.md` §§7,10,12;
  `rules/memory/lifetime_analysis.md` §§12–15,29;
  `rules/analysis/escape_analysis.md` §§6,10.2.
- Governance: `frontend.destruction` in `governance/lifetime.yaml`.

## Resolution

Validate every represented retained origin against the destination's canonical
storage authority. Reference-field dereferences preserve an independent
lifetime boundary; the current implicit receiver gets a canonical declaration
identity. Static origins and common-authority stores remain accepted. Missing
origin or outlives proof fails closed with S1129, `Unproven`, origin navigation
and correcting help, without asserting a concrete dangling pointer or local
storage origin when that is not known. Known-empty Option/union stores remain
valid, and unrelated type errors retain the assignment diagnostic.

A helper body does not gain a relationship from its callers: an
unproven cross-parameter store is rejected at the store itself. General inferred
retention contracts and separate compilation remain with their existing owners.

Source-backed Sema, CLI and LSP regressions are in
`reference_store_lifetimes_test.go` in their respective packages. The old
custom-free copy-of-a-reference-field positive now expects the general
missing-proof error; storing a borrow within self's own storage remains valid.
