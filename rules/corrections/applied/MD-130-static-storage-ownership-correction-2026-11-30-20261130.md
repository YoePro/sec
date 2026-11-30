# MD-130 — Static storage availability and ownership

- **Language version:** Sec 0.1 and Sec 0.1.1
- **Document revision:** 1.0
- **Date:** 2026-11-30
- **Status:** Owner-approved design; normative integration and implementation verification pending
- **Decision:** MD-130 — `static-storage-move-out`
- **Classification:** Clarification and completion of existing ownership restrictions
- **Repository baseline:** `YoePro/sec`, main `fb92bceeff678023c746762aa7d7d37b451b13b4`
- **Governance owner:** `frontend.copy-move`
- **Primary rulebooks:** `rules/declarations/static.md`, `rules/memory/ownership.md`, `rules/memory/copy_move.md`
- **Related rulebooks:** `rules/memory/destruction.md`, `rules/memory/borrowing.md`, `rules/memory/references.md`, `rules/tooling/diagnostics.md`, `rules/compiler/semantic_ir.md`, `rules/platform/target_profiles.md`
- **Related decisions:** MD-081 (static reference initializers), MD-128 and MD-135 (transactional ownership transfers)

## § 1. Approved decision and invariant

**§ 1(1)** Static storage must remain initialized and contain a valid value throughout its active lifetime. A program shall not directly move an owned value out of static storage or explicitly discard that value so that the storage remains unavailable.

**§ 1(2)** The active lifetime begins after successful initialization and ends through the canonical static shutdown/termination model. This invariant does not prohibit initialization itself, the internal steps of a valid replacement, or destruction authorized by the static lifetime's end. It does not impose a new shutdown guarantee on a target.

**§ 1(3)** Storage duration, object lifetime, mutability, copyability and ownership authority are distinct. A persistent address is not proof that an object at that address remains initialized. Static storage must not become an ordinary conditionally available owner through user-level move-out.

**§ 1(4)** This decision is independent of target profile, physical placement and the dynamic ownership bookkeeping policy. It closes the ambiguity in the ordinary move and discard paths; existing terminal forwarding restrictions in `copy_move.md` §§ 9.2(5), 9.4(3) remain authoritative.

## § 2. Scope and canonical storage identity

**§ 2(1)** The restriction applies to module-level storage, whether or not `static` is written explicitly; function-local static storage; type-associated static storage; and each concrete specialization of generic static storage. Lexical privacy and the absence of concurrency do not create an exception.

**§ 2(2)** A projected Place that is part of the statically stored owned value is subject to the same invariant. Moving a field or fixed-array element out, for example, must not leave the static aggregate partially unavailable. The rule concerns semantic storage identity, not the spelling of an identifier or its lexical scope.

**§ 2(3)** A reference holder, pointer, property, method, or access through a separate owning abstraction is not automatically equivalent to the original static Place. Apply the ordinary provenance, projection, receiver and ownership contracts. In particular, access through a borrow does not acquire move-out authority. A property returning a fresh owned value or a separately authorized collection extraction operation is not prohibited merely because the receiver has static duration: the static object must remain valid and the operation must satisfy its own contract.

**§ 2(4)** Static lifetime does not waive synchronization, aliasing, lifetime, address stability, pinning, FFI, representation or platform requirements. No new unsafe escape hatch is authorized by this decision.

## § 3. Prohibited ownership actions

**§ 3(1)** Reject every ordinary destructive transfer whose source is a static Place or an owned projection of that Place, regardless of whether the source is copyable or move-only. An explicit move marker on a copyable value requests a move; it must not be silently treated as a copy.

Illustrative invalid forms, assuming the named static resource is otherwise validly declared and `Take` accepts an owned argument:

```sec
Take(<-GlobalResource)
let local :<- GlobalResource
return <- GlobalResource
```

A return without the marker that would require moving the static value is equally invalid.

**§ 3(2)** Reject direct moves in aggregate construction, union/Option/Result construction, closure capture, consuming receiver use, variadic transfer, spawn input preparation and compiler-known transactional collection operations whenever the ownership action would empty a static Place. MD-128/MD-135 defer commitment of a legal move; they do not make an illegal source eligible. A statically known failure of an operation is not a permission to prepare such a move.

**§ 3(3)** Reject `discard GlobalResource` and destructive discard of its owned projections. Under `ownership.md` § 23, `discard place` converges availability to `Unavailable`; this contradicts § 1. Do not prohibit discarding an independently produced temporary or a permitted copy solely because its computation reads static storage.

**§ 3(4)** Reject move-out followed by an intended reinitialization, even in one function, one scope, a lock-protected region, or consecutive statements. There is no ordinary source-level interval during which the static Place may be deliberately unavailable. Do not introduce global availability flags, null sentinels or implicit default replacement to legalize the move.

## § 4. Permitted accesses and replacement

**§ 4(1)** Copying an eligible static value is permitted under the ordinary copy rules. Shared borrowing and mutable borrowing are permitted only with their existing authority, lifetime and synchronization proofs. The invariant is not an implicit grant of access.

**§ 4(2)** A mutable static destination may receive a legal replacement, including a move assignment from an independently owned eligible source. Immutable static destinations remain immutable. Ordinary replacement of an owned field or element is permitted when all applicable rules allow it and the resulting static object remains valid.

```sec
GlobalResource <- replacement
```

Here `GlobalResource` is the mutable destination and `replacement` is an available, legally transferable source. The restriction on moving *out of* static storage does not prohibit moving *into* it.

**§ 4(3)** The ordinary replacement protocol remains authoritative (`ownership.md` §§ 24.2–24.3; `copy_move.md` § 12; `destruction.md` § 13). Prepare and validate the replacement before ending the old value. If preparation fails before commit, the old value remains installed and uncommitted sources retain their ordinary ownership. After a successful replacement the old value has been ended exactly once, subject to its destruction contract, and the destination owns the new value.

**§ 4(4)** Replacement is a semantic transition between valid states, not a requirement for a hardware atomic instruction. Existing concurrency, reference invalidation, destructor, reentry and panic rules govern its realization. The compiler must not expose a partially replaced or uninitialized static value through an otherwise legal continuing access. No rollback of an already committed transfer or arbitrary panic recovery is introduced.

**§ 4(5)** This decision does not authorize an explicit `Replace`, `Swap`, `Take` or other ownership-taking member that returns the old static value. A separately specified future operation may be considered only with a contract that preserves the invariant and all relevant lifetime and synchronization rules. No such API is introduced here.

## § 5. Explicit absence and linear ownership

**§ 5(1)** Absence of a resource can be represented by an explicit valid value of a suitable type, for example:

```sec
static let mut ActiveDevice: Option[Device] := None
```

The example is subject to the existing static initialization, type eligibility, synchronization and shutdown requirements. `None` is a valid initialized value of `Option[Device]`; it is not the ownership state `Unavailable`.

**§ 5(2)** The example does not authorize extracting a payload by a move that leaves the static Option partially unavailable, and does not introduce an Option extraction API. Any operation that transfers the contained resource must already have an applicable ownership-taking contract preserving the enclosing value's validity.

**§ 5(3)** The invariant applies to future linear types as well. A linear resource's consumption, replacement and teardown must satisfy its own contract; the static invariant neither grants permission to discard a linear value nor requires implicit destruction to be legal for every linear type. No new linear type syntax, eligibility rule, destructor exemption, or exact-once consumption mechanism is decided here.

## § 6. Analysis, diagnostics and lowering

**§ 6(1)** Sema must classify the resolved source Place and ownership action before approving a consuming operation or committing any reservation. Follow canonical static origins and owned projections rather than relying on a `static` token at the use site. Distinguish copying, borrowing, replacement of a static destination, ordinary direct move-out and lifecycle teardown.

**§ 6(2)** A prohibited destructive action is a mandatory `Error`. Reuse the existing applicable move-from-restricted-storage diagnostic identity if it covers this case; otherwise allocate a stable identity through the canonical diagnostics registry. Suggested symbolic identity for a distinct definition, if needed: `ownership.static-storage-consumption`. No numeric ID is reserved by this correction.

Suggested diagnostic:

```text
error: cannot move an owned value out of static storage
note: static storage must contain a valid value throughout its active lifetime
help: borrow the value, copy it if its type permits copying, or use a legal replacement of mutable storage
```

For explicit discard, identify the discard operation rather than describing it as a move. Point to the static declaration and projected source where available. Do not suggest a copy of a non-copyable type, mutation of immutable storage, or an API that does not exist.

**§ 6(3)** Availability analysis must not admit a continuing path that leaves the static Place `Unavailable`, `PartiallyAvailable` or `ConditionallyAvailable` because of an illegal move or discard. No runtime ownership flag or `is available` guard repairs an invalid source operation. Existing availability query semantics are not otherwise extended or restricted by this correction.

**§ 6(4)** Semantic IR and lowering shall preserve the resolved static storage identity, valid replacement semantics and destruction authority. They shall reject inconsistent facts authorizing ordinary destructive extraction of a static Place. Lowering must not synthesize default initialization, implicit copies or runtime availability bookkeeping as a substitute for source validation. Existing legal initialization, reads, borrows, replacement and shutdown paths remain supported.

## § 7. Required conformance and regression coverage

Each test must isolate the relevant rule. Static fixtures must independently satisfy initializer, type, target, borrow and shutdown requirements, so an unrelated failure cannot satisfy a negative ownership test. Where a feature is not yet implemented, record the case as pending rather than claiming successful verification.

| ID | Case | Expected outcome |
| --- | --- | --- |
| MD130-01 | Direct consuming call from immutable module static | Mandatory error |
| MD130-02 | Direct consuming call from mutable module static | Mandatory error |
| MD130-03 | Module-level binding without explicit `static` | Same restriction |
| MD130-04 | Function-local static, single caller | Same restriction |
| MD130-05 | Type-associated static | Same restriction |
| MD130-06 | Generic static specialization | Same restriction |
| MD130-07 | Explicit move of a copyable static value | Error; no implicit copy |
| MD130-08 | Ordinary permitted copy of static value | Accepted |
| MD130-09 | Ordinary copy of non-copyable static value | Existing copy error |
| MD130-10 | Move-only return from static, without marker | Error |
| MD130-11 | Return with explicit move marker | Error |
| MD130-12 | Permitted copy in return | Accepted |
| MD130-13 | Move from static-owned field | Error |
| MD130-14 | Move from static-owned fixed-array element | Error |
| MD130-15 | Static-owned field replacement with valid authority | Accepted |
| MD130-16 | Explicit discard of whole static Place | Error |
| MD130-17 | Explicit discard of owned static projection | Error |
| MD130-18 | Discard of permitted independent copy | Accepted |
| MD130-19 | Move-out followed by immediate reinitialization | Error at move |
| MD130-20 | Move-out under exclusive synchronization | Error at move |
| MD130-21 | Move-out inside unsafe context | Error at move |
| MD130-22 | Consuming closure capture of static Place | Error when it requests move-out |
| MD130-23 | Consuming receiver extracting static owner | Error |
| MD130-24 | Transactional spawn input sourced from static | Error before transfer |
| MD130-25 | Transactional Append input sourced from static | Error before transfer |
| MD130-26 | Transactional operation known to fail | Does not legalize static move |
| MD130-27 | Shared borrow of eligible static | Accepted |
| MD130-28 | Mutable borrow of eligible synchronized static | Accepted with ordinary proof |
| MD130-29 | Conflicting borrow during replacement | Existing borrow error |
| MD130-30 | Unsynchronized shared mutation | Existing concurrency rules apply |
| MD130-31 | Legal move assignment into mutable static | Accepted; source consumed, destination valid |
| MD130-32 | Replacement of immutable static | Error |
| MD130-33 | Replacement preparation fails before commit | Old value preserved; normal source cleanup |
| MD130-34 | Successful non-trivial replacement | Old value ended exactly once |
| MD130-35 | Valid initialized `Option[T].None` static | Not an unavailable Place |
| MD130-36 | Direct payload move leaving static Option partial | Error |
| MD130-37 | Authorized collection extraction preserving receiver validity | Existing operation contract applies |
| MD130-38 | Independent local owner moved after reading static | Ordinary local ownership rules apply |
| MD130-39 | Canonical static shutdown with supported teardown | Existing destruction order and exact-once rules |
| MD130-40 | Target lacks required deterministic static teardown | Existing target rejection, not an exemption |
| MD130-41 | Same invalid move on hosted and freestanding targets | Mandatory error on both |
| MD130-42 | Dynamic ownership bookkeeping enabled | Does not legalize static move |
| MD130-43 | IR containing illegal static move-out | Verification rejects inconsistent facts |
| MD130-44 | Legal static replacement lowering | No synthesized unavailable-state flag |
| MD130-45 | Future linear resource fixture | Preserve invariant and enforce independent linear contract; pending linear specification |

## § 8. Normative integration and governance

**§ 8(1)** Integrate the following amendments without renumbering existing paragraphs or weakening independent requirements:

| Authority | Integration |
| --- | --- |
| `rules/declarations/static.md` §§ 2–5, 15, 17, 20–21 | State § 1 invariant, prohibit direct move-out/discard, retain ordinary replacement and teardown; cross-reference ownership. |
| `rules/memory/ownership.md` §§ 5, 10, 14, 23–25 | State static source restriction, reject destructive transfer preparation, clarify discard and replacement. |
| `rules/memory/copy_move.md` §§ 6, 9.2, 9.4, 12, 28 | Extend the existing explicit static move-out restriction consistently to all transfer contexts; retain diagnostic class. |
| `rules/memory/destruction.md` §§ 9, 12–13, 23 | Distinguish illegal early discard from authorized replacement and static lifetime termination. |
| `rules/compiler/semantic_ir.md` | Cross-reference the invariant in the existing static Place and ownership verification contracts; no new opcode is required by this decision. |
| `rules/tooling/diagnostics.md` and canonical registry | Reuse or register the mandatory diagnostic according to § 6.2. |

**§ 8(2)** Integrate into the existing governance entry `frontend.copy-move` identified by MD-130; cross-reference relevant static storage, Sema, destruction and IR owners where appropriate. Locate the entry through the governance index rather than creating a parallel ledger or assuming a fragment filename. Preserve unrelated implementation remainders.

**§ 8(3)** After normative integration, close MD-130 in `missing-decisions.yaml` using the repository's existing resolved-decision convention and reference the applied correction. Record the implementation work and actual test results separately. An owner-approved design is not proof of compiler conformance. The known acceptance of `Take(<-Global)` is a regression target, not a newly permitted language feature.

**§ 8(4)** The owner approved the invariant, prohibition on direct move-out/discard, ordinary mutable replacement, explicit absence and applicability to future linear types. Coverage of owned projections, transfer preparation, diagnostics and verification is a mechanical integration of those decisions with existing rules. No new grammar, public API, numeric diagnostic ID, linear type contract or runtime mechanism is selected. Repository sources were reviewed at the stated baseline; no repository changes or compiler tests were performed in preparing this document.
