# BUG-000055 — Ordinary raw access bypassed ownership checks

## Status

Fixed 2026-11-28.

## Reproduction

`testdata/sema/raw_access_ownership/access_invalid.sec` reads `@noCopy` and
custom-free values through `RawPtr.Read`, overwrites a nontrivial value with
ordinary `Write`, and passes a reusable noncopyable value to `Write` without
an ownership transfer. The original raw-operation implementation accepts all
four cases. A temporary Go overlay restoring only that implementation makes
`TestRawAccessOwnership` fail with zero errors instead of the required four.

## Contract and scope

`rules/memory/raw_pointers.md` §§11(3–5),12(2–4) requires copy-readable
values and forbids ordinary writes bypassing required destruction. Unsafe
permission does not duplicate ownership. Argument preparation and transfer
follow `rules/memory/copy_move.md` §§3–5,8.1.

Owner: `frontend.raw-pointers`. Affected phase: Sema. Pointer arithmetic,
raw-to-safe validity, volatile physical eligibility and native lowering
retain their separately tracked requirements.

## Resolution

Ordinary access validates sized pointees and copy/destruction requirements
before publishing a memory effect. Write reuses ordinary call ownership
validation and commits explicit argument moves. Concrete generic requirements
are checked through the existing specialization graph, including forwarding;
uninstantiated templates remain deferred. The Arena requirement traversal is
extracted and shared without changing its requirements.

Regression tests cover direct violations, generic forwarding, valid nominal
reads/writes, explicit moves, rejection without successful memory effects,
CLI pre-IR rejection and editor diagnostics. Existing raw-pointer registry,
unsafe, null, origin, memory-effect and Arena specialization tests pass.
