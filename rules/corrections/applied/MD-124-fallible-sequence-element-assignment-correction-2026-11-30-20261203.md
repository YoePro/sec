# MD-124 — Fallible sequence element assignment

- **Document revision:** 1.0
- **Date:** 2026-11-30
- **Status:** Owner-approved semantic correction; normative integration and implementation pending
- **Language versions:** Sec 0.1 and 0.1.1
- **Decision:** MD-124 (`try-on-sequence-element-assignment`)
- **Repository baseline:** `fb92bceeff678023c746762aa7d7d37b451b13b4`
- **Dependencies:** Existing checked access, assignment, ownership, destruction and error-handling contracts; MD-135 transactional collection element ownership (owner-approved, integration pending).
- **Governance:** Existing collection, error-handling and lowering entries; P16 acceptance remains closed.

## § 1. Scope and decision

**§ 1(1)** A writable linear sequence element supports fallible ordinary assignment and fallible explicit move assignment. The supported sequence families are fixed arrays `T[N]`, owning dynamic arrays `T[]`, writable slices, and lists, including their bounded forms where the ordinary element assignment is legal.

**§ 1(2)** An ordinary indexed read and ordinary indexed assignment use the same spatial bounds check. A fallible indexed read and a fallible indexed assignment use the same concrete error `IndexError.OutOfBounds`. This is a correction of an asymmetric omission, not a new error model.

**§ 1(3)** The following source forms are valid when their ordinary type, Place, ownership, borrowing and error-channel requirements are satisfied:

```sec
try values[index] = value
try resources[index] <- resource
```

**§ 1(4)** Existing syntax remains authoritative. No new keyword, operator, collection member, error type, panic identity or general assignment expression is introduced. This correction uses `TryAssignmentStatement` in `rules/foundations/grammar.md` § 43.

**§ 1(5)** This decision does not reopen P16. Its original acceptance criteria are implemented according to `governance/lowering.yaml`, entry `lowering.sec-mlir-package16`; MD-124 explicitly does not block P16 acceptance. The additional lowering work is a follow-up, not a regression in that acceptance record.

## § 2. Spatial and temporal validity

**§ 2(1)** Use the ordinary sequence indexing contract (`collections.md` §§ 8.1–8.3). For a fixed array the upper bound is `N`; for a dynamic array, slice or list it is the logical `Len`, not backing capacity. The valid interval is `0 <= index < length`.

**§ 2(2)** Index expressions use the existing accepted integer categories. A signed negative index and any index at or beyond the logical length are out of bounds. Check the original index without premature narrowing, signed-to-unsigned wraparound or address computation that could make an invalid index appear valid.

**§ 2(3)** Statically established invalid indexing remains a compile-time error with or without `try`. An illegal index type, read-only destination, invalid Place, illegal move or conflicting borrow remains a compile-time error. Fallibility does not legalize an otherwise invalid assignment.

**§ 2(4)** For an unresolved dynamic spatial check, ordinary assignment retains the existing bounds panic; fallible assignment takes the typed error edge carrying `IndexError.OutOfBounds`. A sound bounds proof may eliminate this check and its unreachable failure edge under existing analysis rules. It does not eliminate unrelated checks.

**§ 2(5)** Dynamic reference validity, provenance and temporal validation precede spatial validation whenever required. `try` converts the spatial failure only; stale or invalid references retain the existing reference failure semantics. The correction does not create a recoverable use-after-invalidation operation or permit unchecked access. See P16 §§ 52–56 and `sec_semantic_ir_slice_v1.md` § 18.

## § 3. Evaluation and commit

**§ 3(1)** Preserve the ordinary assignment evaluation order (`operators.md` § 83), including the existing sequence-specific target checks (P16 § 56). Evaluate the destination receiver and index exactly once in their prescribed order; perform required temporal and spatial validation before evaluating the replacement expression. An index failure stops the assignment without evaluating its RHS.

**§ 3(2)** On the valid destination path evaluate the RHS exactly once and fully prepare the replacement. Apply the existing type compatibility, conversion, contract, ownership, borrowing, overlap and replacement rules. Retain the old destination until the replacement can validly commit. The established Place and its authority must remain valid until use; this decision does not permit an RHS to invalidate or alias the destination contrary to existing rules.

**§ 3(3)** Conceptual control flow:

```text
resolve and evaluate destination and index once
validate required reference validity
validate spatial bounds
    out of bounds -> IndexError.OutOfBounds (fallible form)
                    or existing bounds panic (ordinary form)
prepare replacement on valid path
validate all remaining assignment preconditions
commit replacement under ordinary ownership and destruction rules
continue normally
```

**§ 3(4)** A failed spatial check changes no element, length, capacity, backing identity or invalidation generation as a consequence of the assignment. A failed pre-commit replacement preparation does not destroy the old element or commit its replacement. Already completed effects of destination/index or RHS evaluation are not undone. No general transactional rollback of user code is promised.

**§ 3(5)** A successful replacement changes the selected element only, subject to independently specified effects of its evaluation and destruction. Indexed replacement is not structural insertion or growth; an index equal to `Len` never appends. No hidden allocation, capacity change or backing relocation is required by the bounds-check mechanism itself.

## § 4. Ownership and destruction

**§ 4(1)** For ordinary `=`, apply the existing copy and assignment rules. Do not implicitly move a reusable move-only value merely because assignment is fallible.

**§ 4(2)** For `<-`, the direct source transfer commits only on a valid replacement. On a failed spatial check the RHS has not been evaluated and a reusable source remains available, subject to independently completed evaluation effects. On a failed preparation after a pending transfer has been established, cancel that transfer according to existing ownership rules. A successfully committed move makes the consumed source unavailable. This follows `operators.md` § 83(3), `ownership.md` and the principle approved in MD-135.

**§ 4(3)** The source and destination must meet the existing self-assignment, overlap, mutability and borrow requirements. `try` introduces no special permission to move an element out of a collection or slice, or to replace an element with an illegal move.

**§ 4(4)** The old owned element is destroyed exactly once after a valid replacement is ready and before installation when required by the ordinary replacement contract (`collections.md` § 8.4; `destruction.md` §§ 4, 13). A slice changes the owner's element; it does not acquire ownership of it.

**§ 4(5)** An unevaluated RHS creates no temporary. Successfully created, still-owned temporaries on a failed preparation edge are destroyed under the existing full-expression and cleanup rules. A committed replacement is not destroyed by the former source's cleanup. Earlier committed nested moves and effects are not rolled back. Neither a panic during user code or destruction nor a post-commit failure is turned into a bounds error.

**§ 4(6)** Track availability on success, handled failure, propagated failure and merged continuing paths using the existing ownership and destruction analyses. A source that is available only on some continuing paths has the corresponding conditional availability; existing `is available` refinement and conditional cleanup apply. No new ownership state or runtime flag format is mandated.

## § 5. Error handling and source examples

**§ 5(1)** The spatial failure type is precisely the existing `IndexError`, variant `OutOfBounds`. Successful assignment completes normally and yields no source-level value, in accordance with `errorhandling.md` § 23. No artificial `Ok(())` result or explicit success handler is introduced.

**§ 5(2)** A bodyless `try` assignment propagates through the existing compatible enclosing error channel; local handling uses the existing statement-handler rules, including partial handling and propagation. Apply existing error typing, matching and conversion restrictions. No implicit new error union or conversion is introduced.

```sec
try values[index] = value {
    Err(IndexError.OutOfBounds) => {
        HandleInvalidIndex()
    }
}
```

```sec
try resources[index] <- resource {
    Err(IndexError.OutOfBounds) => {
        UseResource(ref resource)
    }
}
```

The examples presume otherwise legal mutable destinations, index types, resource types and helper declarations. In the second example the index-error edge retains the reusable resource because no replacement has committed.

**§ 5(3)** The bounds error is one failure source, not a blanket classification of all failures inside the statement. Preserve the established `try` boundary, first-failure order and error identity of any other supported fallible suboperation, subject to the existing error-channel rules. A called function's arbitrary panic is not caught. Reference invalidation and unrelated panic effects remain distinct.

**§ 5(4)** After a locally handled error, continuation follows ordinary statement semantics. It does not retry the assignment automatically. On propagation, enclosing cleanup follows the actual ownership state on the failure edge.

## § 6. Analysis, diagnostics and effects

**§ 6(1)** Remove the rejection of a legal fallible indexed replacement solely because sequence element assignment is not registered as a fallible assignment path (reported S1096 in MD-124). Keep that diagnostic for genuinely unsupported fallible assignment paths as defined by their owning rules.

**§ 6(2)** Resolve the exact sequence category, receiver authority, element type, original index type, length source, temporal validation requirements, spatial proof/check and failure mode. Preserve the replacement mode and ownership/cleanup facts on each control-flow edge.

**§ 6(3)** A reachable converted bounds failure contributes the existing fallible error effect rather than a bounds panic effect. A sound proof of spatial validity removes that failure cause. Other RHS, reference, contract, destruction and callable effects remain unchanged; `@noPanic`, `@noAlloc` and other guarantees require their ordinary complete proofs.

**§ 6(4)** Diagnostics retain source provenance and distinguish an out-of-bounds check, invalid type, immutable target, borrow conflict, use after move, incompatible error channel and unsupported lowering. No new diagnostic numeric identity is required by this correction.

## § 7. Semantic IR and lowering

**§ 7(1)** Use the existing canonical guarded element Place and replacement model. Preserve the original index until validation, the temporal-before-spatial ordering, the valid and invalid successors, the exact typed failure, RHS evaluation order, the write authority, ownership transition, old-element cleanup and source provenance.

**§ 7(2)** Lower a fallible spatial check to the normal typed error path, never to the bounds panic endpoint followed by attempted recovery. A failed spatial edge must not evaluate the RHS, form or access an invalid element Place, destroy the old element, consume the direct source, or publish a store. A proven-valid edge may omit the check only with established proof.

**§ 7(3)** For a slice, reuse the existing P16 index guard, guarded element Place and P15 write machinery (`P16` §§ 51–56, 106, 108). For other sequence categories use their corresponding resolved index/Place plans. Reuse the existing typed failure and handler/propagation infrastructure. Exact internal operation names and physical representations are implementation choices; no new dialect schema is prescribed by this decision.

**§ 7(4)** Verify success dominance of required validity checks, no access on failure, correct effect ordering, exact-once ownership and destruction, compatible error channels, and preservation of existing borrow/Place constraints. Do not infer semantic proof merely from an omitted check or an available backend instruction.

**§ 7(5)** P16's completed whole-value slice replacement subset remains the existing trivial subset. This correction defines source semantics for otherwise legal replacement; it does not claim non-trivial replacement, lists, dynamic arrays or physical slice lowering are already implemented. Unsupported lowering remains a named fail-closed boundary until the owning package supports it. Do not silently substitute copying, unchecked writes or early destruction.

## § 8. Scope boundaries

**§ 8(1)** Map upsert remains governed by `collections.md` § 14.5 and its own structural failure semantics. No new map insertion, replacement, key consumption or error rules are introduced here.

**§ 8(2)** The approved correction covers ordinary `=` and explicit `<-` element replacement. Compound operators retain their own arithmetic, concatenation, assignment and error contracts (`operators.md` §§ 84–87; MD-039). This document does not choose a new combined error-channel model for compound indexed assignment, or add a `try` increment/decrement form. Any independently legal compound operation is unaffected.

**§ 8(3)** No new tensor/shaped indexing, string mutation, register access, pointer operation or multi-element range assignment is introduced. No new move-out operation or borrow coercion is authorized.

## § 9. Normative integration and governance

**§ 9(1)** Integrate amendments into existing numbered sections without renumbering established references. Extend `collections.md` §§ 8.3–8.4 with the fallible write and commit rules; extend `runtime_checks.md` § 24 with ordinary and fallible write forms and temporal validity cross-reference; extend `errorhandling.md` § 23 with this fallible assignment path and error type. In particular reconcile the general requirement that a fallible assignment use `try` with the existing ordinary checked/panicking indexed replacement, just as the existing rules distinguish ordinary and fallible string concatenation assignment. Do not invalidate existing ordinary assignments.

**§ 9(2)** Cross-reference `grammar.md` § 43 (no grammar production change), `operators.md` § 83, `ownership.md` §§ 14, 20–21, 24 and `destruction.md` §§ 8, 11, 13 as necessary. Do not redefine general `try`, argument transfer, replacement or cleanup semantics. A stable appended paragraph or subsection is preferred to renumbering.

**§ 9(3)** Synchronize P16 §§ 53, 56 and its slice Semantic IR contract §§ 17–20 with the follow-up behavior, preserving the completed original acceptance subset. Add targeted conformance coverage and link any outstanding implementation work to the existing applicable collection/lowering owners. Do not reopen completed P16 solely because MD-124 is resolved.

**§ 9(4)** Use existing governance entries, including `frontend.collections`, `frontend.collection-errors`, `frontend.dynamic-array-public-api` and the applicable lowering owners (including the existing P16 reference), rather than a parallel ledger. Integrate the MD-135 ownership correction by reference once applied. Mark MD-124 resolved only when the normative correction is integrated according to repository procedure; implementation status remains evidence-based. Do not mark an unimplemented operation implemented on the strength of the design decision.

## § 10. Required conformance and regression coverage

**§ 10(1)** The following are required test intentions, not reports of executed tests. Exercise each applicable sequence/element category and supported lowering path; unsupported paths must remain explicitly rejected rather than miscompiled.

| ID | Test | Required outcome |
|---|---|---|
| MD124-01 | Fixed array, valid dynamic index, `try =` | Element replaced, success continuation. |
| MD124-02 | Dynamic array, valid dynamic index | Same replacement semantics. |
| MD124-03 | Writable slice, valid index | Owner's element replaced. |
| MD124-04 | Dynamic list, valid index | Element replaced, length unchanged. |
| MD124-05 | Bounded list, valid index | Same semantics within logical length. |
| MD124-06 | Index equal to length | OutOfBounds, no write or append. |
| MD124-07 | Index beyond length but within reserved capacity | OutOfBounds. |
| MD124-08 | Negative runtime signed index | OutOfBounds. |
| MD124-09 | Empty sequence | Runtime index fails. |
| MD124-10 | Wide index with low bits in range | OutOfBounds, no truncation bypass. |
| MD124-11 | Statically invalid index | Compile-time error even with try. |
| MD124-12 | Invalid index type | Compile-time error. |
| MD124-13 | Read-only slice | Assignment rejected. |
| MD124-14 | Conflicting borrow | Assignment rejected. |
| MD124-15 | Ordinary out-of-bounds write | Existing bounds panic. |
| MD124-16 | Fallible read regression | Existing IndexError unchanged. |
| MD124-17 | Receiver/index with observable evaluation | Exactly once, in prescribed order. |
| MD124-18 | Invalid dynamic index, observable RHS | RHS not evaluated. |
| MD124-19 | Valid index, observable RHS | RHS evaluated exactly once. |
| MD124-20 | Invalid index, non-trivial old element | Old destructor not run by assignment. |
| MD124-21 | Valid replacement, non-trivial old element | Old value destroyed exactly once under ordinary replacement rules. |
| MD124-22 | Invalid index, direct move source | Source remains available. |
| MD124-23 | Valid index, direct move source | Source unavailable after commit. |
| MD124-24 | Copyable value, ordinary `=` | Source remains owned. |
| MD124-25 | Move-only source without required move syntax | Rejected; no hidden move. |
| MD124-26 | Failed RHS preparation | Old destination retained; cleanup according to actual ownership. |
| MD124-27 | Prior independently committed move | Not rolled back by later failure. |
| MD124-28 | Temporary RHS skipped on bounds error | No construction or destruction of nonexistent temporary. |
| MD124-29 | Still-owned temporary on failed preparation edge | Exactly-once cleanup. |
| MD124-30 | Handled failure and success join | Correct conditional availability. |
| MD124-31 | `is available` on conditional direct source | Existing path refinement. |
| MD124-32 | Conditional source at scope exit | Destroy only on paths still owning it. |
| MD124-33 | Bodyless try in compatible error channel | Exact error propagated. |
| MD124-34 | Incompatible enclosing error channel | Rejected according to existing rules. |
| MD124-35 | Local Err handler | Handles OutOfBounds, continues normally. |
| MD124-36 | Explicit success handler | Rejected under fallible assignment rules. |
| MD124-37 | Partial handler | Existing propagation rules retained. |
| MD124-38 | RHS arbitrary panic | Not caught by try. |
| MD124-39 | Invalid generation and invalid index | Temporal validity failure takes precedence. |
| MD124-40 | Proven safe index | Sound check elimination permitted. |
| MD124-41 | Unproven bounds, fallible write in noPanic context | Bounds error alone adds no MayPanic; other effects still checked. |
| MD124-42 | Unrelated reachable panic | noPanic proof still fails. |
| MD124-43 | Overlapping or illegal move | Existing ownership restrictions retained. |
| MD124-44 | Successful replacement | No structural growth or invalidation transition solely from replacement. |
| MD124-45 | Failure edge in Semantic IR | No element access, RHS, move commit or old-element destruction. |
| MD124-46 | Success edge in Semantic IR | Required guard/proof dominates Place access. |
| MD124-47 | Invalid IR with unchecked index | Verification rejects. |
| MD124-48 | Invalid IR with premature source consumption | Verification rejects. |
| MD124-49 | Unsupported non-trivial physical lowering | Named fail-closed boundary, no incorrect fallback. |
| MD124-50 | Existing ordinary P16 write and read suites | No regression in accepted original subset. |
| MD124-51 | Map upsert regression | Existing map-specific rules unchanged. |
| MD124-52 | Error-handler expression has independent failure | Existing handler boundary preserved. |

## § 11. Source anchors and integration limits

**§ 11(1)** Sources inspected at the repository baseline: `missing-decisions.yaml` MD-124; `rules/collections/collections.md` §§ 8.1–8.5, 14.5; `rules/errors/errorhandling.md` § 23; `rules/errors/runtime_checks.md` §§ 9–11, 24; `rules/foundations/operators.md` §§ 83, 87; `rules/foundations/grammar.md` § 43; `rules/mlir/packages/sec-mlir-dialect_package16.md` §§ 52–56; `rules/mlir/semantic-ir/sec_semantic_ir_slice_v1.md` §§ 15–20; and the P16 governance entry. The ownership/cleanup contract follows the previously inspected `ownership.md` and `destruction.md` and the owner-approved MD-135 decision.

**§ 11(2)** The owner explicitly approved the symmetric read/write model and direct move preservation on failed bounds validation, and authorized logically entailed symmetry corrections without another approval round. Evaluation order, proof preservation, cleanup and effect behavior above are consequences of the cited existing contracts, not a general extension of `try` or transactional execution.

**§ 11(3)** The explicit scope limit on compound assignment avoids deciding a new combined error model under MD-124. The implementation mapping and test identifiers are proposed integration mechanics. No source files, governance files or compiler implementation have been modified by this correction document, and no compiler tests have been executed.
