# MD-135 — Transactional collection element ownership

- **Language version:** Sec 0.1; applicable to Sec 0.1.1
- **Document revision:** 1.0
- **Date:** 2026-11-30
- **Status:** Owner-approved design; normative correction pending integration
- **Decision:** MD-135 (`dynamic-array-append-failure-element-ownership`)
- **Repository baseline:** `fb92bceeff678023c746762aa7d7d37b451b13b4` (`main`)
- **Primary governance owner:** `lowering.sec-mlir-package18`
- **Related governance owners:** `frontend.dynamic-array-public-api`, `frontend.collections`, `frontend.map-indexed-upsert`, `lowering.sec-mlir-package19`
- **Primary authority:** `rules/collections/collections.md` § 6.7; `rules/memory/ownership.md` §§ 13–14; `rules/memory/destruction.md` §§ 4, 8–11, 17.3; `rules/mlir/packages/sec-mlir-dialect_package18.md` §§ 35–38, 65–66, 90–91

This correction resolves the ownership of an element presented to a fallible collection insertion operation. It extends the same transaction principle already adopted for execution creation in MD-128 to compiler-known transactional collection operations. It does not make arbitrary function calls transactional.

The numbered paragraphs below are normative requirements for integration. Existing paragraph identities in the owning rulebooks must be preserved. The conformance cases describe required behavior, not test execution results.

## § 1. Approved decision and scope

**§ 1(1)** A compiler-known transactional collection operation shall commit a pending destructive transfer from a reusable source Place only when the operation actually accepts ownership of the value into the destination collection. Returning `Ok` alone does not establish acceptance.

**§ 1(2)** If such an operation returns a structural/resource failure without accepting the value, its pending transfer is cancelled. The source remains owned and available to the caller. The operation must neither destroy that source nor require it to be reconstructed from an error payload.

**§ 1(3)** A normal unsuccessful insertion, such as `Ok(false)` from `list.Insert` for an invalid position or `set.Add` for an already present element, likewise cancels the pending transfer. Normal non-insertion remains distinct from a structural/resource error.

**§ 1(4)** The primary implementation target of this decision is single-element `Append` on owning dynamic arrays `T[]`, including non-copyable and non-trivially destructible element types. The general ownership contract also applies to the compiler-known list insertion operations, set insertion and the value transfer in fallible map upsert, subject to their existing operation-specific contracts (§ 6).

**§ 1(5)** The canonical `CollectionError` and existing public result types remain unchanged. No value-restoration payload, wrapper error type, new source marker, overload or grammar production is introduced. This is a semantic correction to Sec 0.1, also applicable to Sec 0.1.1.

**§ 1(6)** Ordinary synchronous functions and methods continue to commit their consuming argument transfers at call entry under `ownership.md` § 14. An ordinary function returning `Result` or `bool` does not acquire conditional consumption merely by returning a failure or negative result. Compiler-known transactional semantics are identified by the canonical operation identity and its owning rule, not its spelling or result type. MD-128 remains unchanged.

## § 2. Preparation, acceptance and commit

**§ 2(1)** Resolve the receiver, argument modes, element types, conversions, ownership requirements, destination mutation authority and allocation requirements under their existing rules. Evaluate source expressions once in the prescribed source order. For method calls, use the existing receiver/argument evaluation order; for indexed assignment, use the existing assignment evaluation order.

**§ 2(2)** Preparation of a destructive transfer of a reusable source creates a pending reservation for the exact source Place, following `ownership.md` §§ 14.1–14.3. The caller remains the owner until collection acceptance commits. The reservation prohibits conflicting reads, writes, moves, copies, borrows, replacement, destruction and other overlapping accesses; proven-disjoint Places remain independently usable.

**§ 2(3)** Preparation may include checking the insertion position, membership, size arithmetic, capacity, allocation context, backing growth and any other preconditions already prescribed for the operation. No fallible preparation may irreversibly consume a directly reserved caller-owned source. No hidden clone, move out of an overlapping receiver, or bypass of a borrow restriction is permitted.

**§ 2(4)** Successful acceptance commits the pending transfer exactly once. A destructively transferred source becomes `Unavailable`; the destination owns the inserted or replacement element and its cleanup obligation. The collection publishes its successful element, length and backing state according to the operation's existing contract. A copied argument does not consume its source.

**§ 2(5)** The acceptance commit is part of the operation, not a consequence of observing, matching, projecting or propagating its result. The implementation must not postpone ownership commitment until a later `match`, `try` handler or availability test.

**§ 2(6)** If acceptance does not occur, cancel the operation's reservations, end its temporary loans at their required boundary and clean its provisional resources under their actual ownership and reclamation policies. The original collection retains its prior live elements and logical state, and all directly reserved reusable sources retain their ownership. Preserve unrelated pre-existing borrows and already completed effects.

**§ 2(7)** The transaction is semantic. It does not mandate a general rollback runtime, synchronization primitive or thread-safe collection API. Ordinary exclusive access and alias rules remain mandatory. Atomicity of collection validity is not concurrent atomicity.

## § 3. Dynamic array Append

**§ 3(1)** Retain the canonical semantic signature from `collections.md` § 6.7:

```text
Append(value) -> Result[void, CollectionError]
```

`Ok()` is the success value; `Err(error)` is the existing failure value. A reusable move-only element must use the explicit call-site move marker `<-`. An independently permitted copy follows the ordinary parameter and copy rules.

**§ 3(2)** On success, exactly one new element becomes live at the previous `Len`, `Len` increases by one, and the owning array accepts the prepared element. Any required backing transition is committed with its prescribed invalidation and reclamation effects. A directly moved source becomes unavailable.

**§ 3(3)** On `Err(CollectionError...)`, no element has been appended. The array retains its previous `Len`, initialized element values and ownership, active backing identity and logical capacity. An uncommitted attempted growth does not publish a new backing incarnation or advance its storage epoch. Provisional allocations receive the cleanup allowed by the selected provider; allocator-internal effects are not generally rolled back.

**§ 3(4)** The directly reserved input Place remains available on the failure path, including a non-copyable value or a value with nontrivial destruction. It must not be destroyed by the failed Append, nor become a second owned value through temporary storage or rollback.

Example (assuming `Resource` is move-only, the array is mutable, and the named helper operations have the appropriate types):

```sec
let resource := CreateResource()

match resources.Append(<-resource) {
    Ok => {
        // resources now owns the resource.
    }
    Err(error) => {
        Handle(error)
        Use(ref resource)
    }
}
```

The success arm cannot use `resource`; the error arm can. The bare `Ok` pattern selects the payload-less success of `Result[void, CollectionError]` under the existing pattern rules.

**§ 3(5)** For a fresh temporary, successful Append forwards its ownership into the array. Failed Append leaves the temporary subject to ordinary failure-path/full-expression cleanup (§ 4), with no invented source binding and no error payload that returns the temporary.

**§ 3(6)** The same result-dependent contract applies whether capacity already exists or growth is required. Proven infallibility may remove a failure path, but cannot change the public result type or invent an unconditional move on a path that can fail. Size overflow and other existing structural failures preserve the same uncommitted ownership state.

**§ 3(7)** Range-segment Append retains § 6.7 and § 5.6a: the whole segment appends in order or none of it appends. Its existing element restrictions and compact representation remain intact; this correction neither extends range syntax nor introduces a move-only range source.

## § 4. Temporaries and independently completed transfers

**§ 4(1)** Apply `destruction.md` § 8 to temporary arguments and § 9 to transfers. A temporary whose ownership has not been accepted is destroyed exactly once at its canonical cleanup boundary. Do not shorten its lifetime in a way that changes observable destruction order, defer behavior or reference validity.

```sec
try resources.Append(CreateResource())
```

If the Append fails after the creation of the temporary, the temporary receives ordinary cleanup. On success, the array alone owns and eventually destroys it. If evaluation fails before the temporary exists, there is no temporary to destroy.

**§ 4(2)** An ordinary copyable argument whose evaluation creates an independently owned copy retains the source's ordinary copy semantics. The copy is accepted by the collection on success or cleaned according to its actual temporary ownership on non-acceptance. Copyability and trivial destruction are independent properties; neither proves the other.

**§ 4(3)** An independently completed move is not rolled back by a later collection failure. This includes a nested call, closure construction, aggregate construction or other independently completed ownership transfer during receiver/argument evaluation.

```sec
try resources.Append(Transform(<-resource))
```

If `Transform` has consumed `resource` and produced a fresh value, failure of Append does not restore the original `resource`. The returned temporary receives cleanup if it is not accepted. If `Transform` itself fails or panics before Append, apply the nested operation's own ownership and failure rules.

**§ 4(4)** If a later argument, conversion or other preparation step fails before the collection operation commits, cancel only the pending transfers of this operation. Independently completed calls, mutations, I/O and allocation-provider effects are not undone. Preserve the actual failure channel; do not relabel unrelated operand failure as `CollectionError`.

**§ 4(5)** No arbitrary panic is caught by the collection transaction or by `try`. On pre-commit abnormal exits that perform cleanup, pending sources remain owned and unaccepted temporaries are cleaned under the existing panic, destruction and effect contracts. Post-commit cleanup follows the committed ownership state. No new panic-recovery mechanism or unwinding guarantee is introduced.

## § 5. Result-sensitive availability and destruction

**§ 5(1)** For a directly reserved, initially available reusable source, analysis retains the following facts on the operation's own result edges:

| Operation outcome | Pending destructive source | Destination ownership |
|---|---|---|
| Accepted | Unavailable | Owns the transferred value |
| Normal non-acceptance | Available | No new ownership of that value |
| Structural/resource failure before acceptance | Available | No new ownership of that value |

The table does not apply to earlier independent transfers or to ordinary copies. A fresh temporary has no reusable source Place to refine.

**§ 5(2)** `match`, local `try` handling, propagation, and ordinary control-flow analysis must retain the applicable result/acceptance facts where their provenance is established. In particular, successful `try resources.Append(<-resource)` leaves the source unavailable on the continuation; a handler for the Append's own `Err` sees the source available. On propagated error, that still-owned source participates in ordinary scope cleanup.

**§ 5(3)** An ordinary `try` unwraps `Ok(false)` just as it unwraps `Ok(true)`. For a boolean-returning insertion, successful `try` by itself does not establish that the move committed. Analysis of the returned boolean may refine the source only when its relation to the same insertion and its unchanged source state is established.

```sec
let inserted := try items.Insert(index, <-resource)
if !inserted {
    Use(ref resource)
}
```

Assume the only possible source transition is the displayed insertion and the returned boolean is still related to its result. No new `try` meaning is introduced.

**§ 5(4)** A join of continuing paths with different source availability uses the existing `ConditionallyAvailable` state (`ownership.md` §§ 20–21). An ordinary use requiring availability needs a proof on the current path; a legal `is available` test can refine it. Reinitialization, replacement and explicit discard obey the existing rules. No unconditional restoration or destruction may be synthesized at a join.

**§ 5(5)** A stored operation result does not create a second owner or hold the original element. While the result is unresolved, any use of the source must respect its actual conditional availability. Copying, moving, transforming, projecting or discarding a result does not itself commit or cancel the element transfer. Track result provenance only where sound; a stale result may not refine availability after an independent source transition. Unproven correlations retain conservative availability facts.

**§ 5(6)** Cleanup follows actual ownership: exactly once on each path, not once for each possible owner. On acceptance the collection owns the element's destruction; on non-acceptance the caller retains the reusable source's cleanup obligation. Conditional cleanup follows `destruction.md` §§ 10–11. Existing P17 cleanup ordering, defer and partial-initialization rules remain authoritative.

## § 6. Consistent application to other collection operations

**§ 6(1)** The owning collection rules explicitly identify compiler-known transactional insertion operations. The following table states their acceptance condition without changing any API or ordinary unsuccessful result into an error.

| Operation | Acceptance | Non-acceptance |
|---|---|---|
| `T[].Append(value)` | `Ok()` | `Err(CollectionError...)` |
| `list.Append(value)` | Element appended | Existing failure outcome |
| `list.Insert(index, value)` | `Ok(true)` | `Ok(false)` for invalid position; `Err` for structural/resource failure |
| `set.Add(value)` | `Ok(true)` | `Ok(false)` for existing value; `Err` for structural/resource failure |
| Map indexed upsert | Value inserted or replacement committed | Existing structural/resource failure before commit |

**§ 6(2)** For list Insert and set Add, a directly moved reusable value remains available on `Ok(false)` as on `Err`. An unaccepted temporary or independently created copy is cleaned according to § 4. A duplicate set element is not an error, and must not cause replacement or destruction of the existing stored element.

**§ 6(3)** Dynamic and bounded forms share this ownership rule. Existing capacity and error rules determine whether a valid insertion can be completed. For example, a bounded set's existing-member outcome is not converted into an error solely because it is full. Do not redefine collection equality, hash, membership or index semantics.

**§ 6(4)** Existing map upsert syntax remains unchanged (`collections.md` § 14.5):

```sec
try users[id] = user
try users[id] <- user
```

For an existing legal destructive value transfer, acceptance is the committed insertion or replacement. On pre-commit failure the reusable value source remains owned, and the existing entry is unchanged. On replacement, the old value follows ordinary replacement and destruction rules; no new failure recovery is defined for arbitrary panic during independently specified cleanup.

**§ 6(5)** This correction does not decide new move-only map-key syntax, whether an equal incoming key replaces a stored key, or new key-consumption modes. It applies to an existing legally specified pending transfer of a key if that key is actually accepted, but the map rulebook must establish the key's mode and acceptance condition before an implementation assumes such a transfer. Do not infer key consumption merely from value acceptance. Unspecified key ownership remains an explicit separate design boundary if encountered.

**§ 6(6)** This correction does not generalize transaction semantics to removal, sorting, non-consuming set algebra, arbitrary user-defined methods, ordinary assignments or a new collection-literal construction model. Any additional transactional operation must identify its own acceptance condition and commit boundary. In particular, MD-124 and MD-137 remain independently governed; their syntax or failure semantics are not changed here.

## § 7. Semantic analysis and resolved plans

**§ 7(1)** Frontend analysis shall resolve the canonical operation identity, destination Place, element type and ownership/destruction classifications, receiver access authority, argument evaluation and conversion order, source Place and transfer mode (copy, pending destructive transfer or temporary), loan conflicts, allocation and storage-transition plan, operation-specific acceptance condition, result type and source provenance.

**§ 7(2)** Extend the existing pending transfer reservation model of `ownership.md` § 14. The transaction boundary for an identified compiler-known collection insertion is its acceptance, not ordinary call entry. Preserve the existing argument conflict rules and the distinction between reservation and committed move. Do not introduce a second availability analysis.

**§ 7(3)** Publish acceptance, non-acceptance and failure edge ownership facts, including partial Place availability, temporary cleanup and any actual backing transition. Retain sufficient correlation with the result for § 5, subject to ordinary alias, mutation and control-flow analysis. Where a result cannot be correlated soundly, use conservative availability.

**§ 7(4)** Distinguish the following proofs: language legality of the insertion; legal ownership and borrow preparation; possibility of growth; resource failure behavior; actual acceptance; physical relocation legality; and selected target/provider support. Neither copyability nor trivial destruction implies arbitrary physical relocatability. Preserve the separate P18 relocation restrictions.

**§ 7(5)** Diagnostics and LSP must identify conditional transfer, the originating insertion, and the outcome or availability proof needed for later use. Reuse existing missing-move, borrow-conflict, unavailable/conditionally-available and capability diagnostics. Do not issue an unconditional use-after-move diagnostic on an established non-acceptance path, or suggest a retry from an already committed source. No new public diagnostic ID is required by this correction.

## § 8. Semantic IR, P18 and cleanup lowering

**§ 8(1)** Extend the existing Semantic IR dynamic-array operation and storage-transition model (`semantic_ir.md` § 127) with resolved transaction facts. Preserve the prepared source/temporary, destination, conditional transfer, success/failure/non-acceptance edges, live-element count, cleanup obligations, provider and backing-transition plan, and source provenance until all relevant semantics are lowered.

**§ 8(2)** For dynamic-array Append the conceptual lowering order is:

```text
resolve and evaluate receiver and element input
prepare/reserve source without consuming its ownership
check required extent and capacity
if necessary, attempt fallible backing preparation
if preparation fails:
    retain prior collection and source ownership
    cancel reservation and clean provisional resources/temporaries
    produce Err(CollectionError...)
else:
    complete the verified backing and acceptance commit
    transfer or construct the element at old Len
    publish new initialized length and ownership
    produce Ok()
```

This is a semantic ordering constraint, not a fixed machine-instruction sequence. Internal relocation or backing preparation must obey the already defined P18 storage transition and ownership contracts. Once any externally relevant part of the collection commit begins, the remaining steps must be proven capable of completing without a recoverable insertion failure, or an equivalent verified transaction must preserve the full pre-commit failure state.

**§ 8(3)** The existing `DynamicArrayAppendPreparedOp` and `sec.dynamic_array.append_prepared` consume an owned prepared `T` with available capacity and no allocation effect (P18 §§ 35, 65, 90). They are acceptance-side primitives, not permission to consume the caller's source before growth can fail. A destructive source materializes as an owned operand only at the verified commit boundary; alternatively an internal reservation representation may defer consumption with equivalent proof. Do not pass an already consumed reusable value into a fallible growth path and then drop it on failure.

**§ 8(4)** `grow_backing` and associated storage transitions retain their transactional failure behavior (P18 §§ 36–38, 66, 91). Successful physical relocation preserves element ownership and logical order; failure leaves the old owner and backing valid. An internal growth step that publishes backing must not precede another recoverable step that could leave the enclosing Append partially committed. Do not duplicate `free` on relocation or treat relocation as a source-level move between owners.

**§ 8(5)** Cleanup lowering shall distinguish a pending reusable source, an unaccepted temporary, an accepted element, initialized prefix and uninitialized capacity. Reuse the P17 cleanup model. Never invoke a destructor for an uninitialized slot, destroy the reusable source on non-acceptance, or destroy a transferred temporary from both the caller and the collection. Existing reverse logical index destruction of `T[]` remains in effect.

**§ 8(6)** Verification must reject an IR path that consumes a reusable source on a pre-commit failure, leaves an accepted destructive source available, publishes a failed backing transition, changes `Len` on failure, loses a temporary cleanup obligation, duplicates an owner, or performs acceptance without the required capacity, lifetime or ownership proof.

**§ 8(7)** Physical lowering and verifier changes belong to the existing P18 implementation and dialect/schema ownership. This correction mandates semantic facts, not an unreviewed new opcode, schema number, serialized attribute encoding or ABI. Reuse the existing operations wherever they can represent the full contract. If a representation change is necessary, specify it in the owning dialect revision and retain the unsupported boundary until verification succeeds.

**§ 8(8)** Arena-backed arrays retain their provider-specific reclamation and dependency contract: the array owns initialized element lifetimes, while Arena policy controls backing reclamation (`destruction.md` § 17.3). Failure does not grant permission to Reset or Release an Arena, shorten a dependency, or reclaim Arena bytes individually. This decision removes the normative MD-135 dependency for P19, not the other P19 implementation gates.

## § 9. Required conformance and regression coverage

The following tests are requirements for the implementation. Use test-only deterministic allocation failure, capacity conditions and ownership/destruction observations; do not depend on actual system memory exhaustion. Where an executable test is blocked by an independent lowering capability, retain a named test gate and cover the frontend/IR portion independently. Test examples must obey the current Sec source syntax, Result patterns and ordinary lifetime rules.

| ID | Required case | Expected behavior |
|---|---|---|
| T01 | Move-only Append with capacity available | One accepted element; source unavailable |
| T02 | Move-only Append with successful growth | Source unavailable; all old elements retained; one new element |
| T03 | Move-only Append with forced allocation failure | Source available; original array unchanged |
| T04 | First allocation fails on empty array | Empty owner unchanged; source available |
| T05 | Size overflow before growth | Existing CollectionError; no source consumption |
| T06 | Copyable plain argument, success | Original source remains available |
| T07 | Copyable plain argument, failure | Source remains available; independent copy cleanup if required |
| T08 | Legal explicit destructive transfer of copyable value | Conditional consumption follows acceptance |
| T09 | Copyability independent of destructor classification | No trivial-destruction assumption |
| T10 | Missing explicit move for named move-only source | Existing mandatory diagnostic |
| T11 | Move of disjoint aggregate field, success | Exact field unavailable; sibling state preserved |
| T12 | Move of aggregate field, failure | Field retains original availability |
| T13 | Overlapping source use during reservation | Existing borrow/ownership error |
| T14 | Conflicting borrow of receiver backing | Existing structural mutation restriction |
| T15 | Fresh temporary Append success | Collection alone owns cleanup |
| T16 | Fresh temporary Append failure | Temporary destroyed exactly once at canonical boundary |
| T17 | Fresh temporary creation fails | No Append acceptance; no nonexistent temporary cleanup |
| T18 | Nested call consumes source, then Append fails | Earlier source not restored; returned temporary cleaned |
| T19 | Earlier independent side effect before failure | Side effect preserved |
| T20 | Later argument/preparation failure | Pending transfer cancelled; actual failure channel preserved |
| T21 | Match success arm uses moved source | Mandatory unavailable-use error |
| T22 | Match error arm reads original source | Legal under remaining borrow/type rules |
| T23 | Retry in Append error handler | Original source can be presented again |
| T24 | Bodyless try success | Source unavailable on continuation |
| T25 | Bodyless try propagates Append error | Still-owned source cleaned by enclosing failure path |
| T26 | Local handler for Append error | Source available in matching handler |
| T27 | Success/error branches rejoin | Conditional availability if both continue |
| T28 | Availability test after join | True branch permits valid use; false branch does not |
| T29 | Stored creation result later matched | Refine using sound preserved provenance |
| T30 | Result discarded or transformed without proof | No invented availability; preserve mandatory result rules |
| T31 | Old result after independent source reinitialization | Cannot refine using obsolete ownership facts |
| T32 | List Insert succeeds | `Ok(true)` commits transfer |
| T33 | List Insert invalid position | `Ok(false)` leaves source available |
| T34 | List Insert structural/resource failure | `Err` leaves source available |
| T35 | Set Add inserts unique value | `Ok(true)` commits transfer |
| T36 | Set Add duplicate | `Ok(false)` retains source and stored element |
| T37 | Set Add fails growth | `Err` retains source and set state |
| T38 | Bounded set duplicate at full capacity | Existing-member result, no transfer |
| T39 | Bounded set unique insertion exceeds capacity | Existing capacity error, no transfer |
| T40 | Normal non-acceptance of temporary in Insert/Add | Temporary cleaned once |
| T41 | `try` unwraps `Ok(false)` | No consumption merely because try succeeded |
| T42 | Boolean result guard with preserved provenance | Refine source on accepted/non-accepted branch |
| T43 | Map upsert inserts moved value | Acceptance commits value transfer |
| T44 | Map upsert growth fails | Value source and old map unchanged |
| T45 | Map upsert replaces existing value | New value accepted; prior value cleaned by replacement rules |
| T46 | Unspecified map key ownership mode | No invented key consumption or syntax |
| T47 | Ordinary fallible function consumes at entry then returns Err | No implicit source restoration |
| T48 | User method named Append or Add | No compiler-known transaction by name alone |
| T49 | Range Append successful | Complete ordered segment appended |
| T50 | Range Append allocation failure | No partial segment appended |
| T51 | Failed growth with existing live elements | Same Len, backing identity, capacity and live elements |
| T52 | Successful relocatable backing growth | Ownership preserved; correct storage transition |
| T53 | Unproven relocation of restricted element | Existing named boundary, not unsafe relocation |
| T54 | Destroy source after failed insertion | Exactly one destructor invocation for source |
| T55 | Destroy collection after accepted insertion | Exactly one destructor for accepted element |
| T56 | Destroy collection after failed insertion | No destructor for nonexistent appended element |
| T57 | Conditional scope cleanup after branch join | Exactly one actual owner destroyed |
| T58 | Uninitialized spare capacity | Never destroyed as live T |
| T59 | Several nontrivial temporaries on failure | Existing cleanup order preserved |
| T60 | IR consumes source before fallible growth without rollback proof | Verifier rejects |
| T61 | IR publishes Len or backing on failed append | Verifier rejects |
| T62 | IR double ownership or missing temporary cleanup | Verifier rejects |
| T63 | Prepared-append op without capacity or ownership proof | Verifier rejects |
| T64 | Arena-backed nontrivial Append failure | Prior ownership preserved; provider-specific cleanup only |
| T65 | Arena-backed array later destroyed | Element lifetimes end before required backing invalidation |
| T66 | Unsupported physical lowering | Focused capability boundary; no partial executable emission |

## § 10. Normative integration and governance

**§ 10(1)** Apply this correction without renumbering existing paragraphs or replacing unrelated normative text. Add uniquely numbered amendment paragraphs/subsections where necessary and update revision/date headers in accordance with each owner's current metadata convention.

| Owning source | Integration action |
|---|---|
| `rules/collections/collections.md` § 6.7 | Resolve the meaning of “element is not lost”; define pending transfer, acceptance and failure state |
| `collections.md` §§ 13.5, 13.10, 14.5, 15.3 | Add acceptance-based ownership for list Append/Insert, map value upsert and set Add; preserve result types |
| `rules/memory/ownership.md` §§ 13–14.3 | Add the compiler-known collection acceptance specialization alongside MD-128; retain ordinary call-entry commit |
| `ownership.md` §§ 20–21, 25 | Cross-reference acceptance-dependent availability, joins, refinement and destruction |
| `rules/memory/destruction.md` §§ 8, 9.2, 11, 17.3 | Clarify unaccepted temporary cleanup, uncommitted source ownership and collection element ownership |
| `rules/errors/errorhandling.md` §§ 12–13, 32 | Cross-reference actual acceptance facts through result handling and failure cleanup; no new try mechanism |
| `rules/compiler/semantic_ir.md` § 127 | Preserve collection transfer and commit facts using the existing dynamic-array model |
| `rules/mlir/packages/sec-mlir-dialect_package18.md` §§ 35–38, 65–66, 90–91 | Specify nontrivial Append preparation/commit, conditional source ownership and verification |
| `rules/mlir/normative-sync/sec_dynamic_array_sync_v1.md` | Synchronize relevant ownership/growth/cleanup requirements with this correction |
| `package18-todo.md`, P18 implementation report | Replace MD-135 design blocker with explicit outstanding implementation and conformance work |
| P19 implementation planning and governance | Replace the MD-135 design dependency for Arena-backed nontrivial arrays with the relevant P18 implementation dependency |

**§ 10(2)** Update the existing governance entries rather than creating a parallel status ledger: `lowering.sec-mlir-package18` is primary; `frontend.dynamic-array-public-api`, `frontend.collections`, `frontend.map-indexed-upsert`, and `lowering.sec-mlir-package19` require corresponding cross-references where affected. Reconcile exact current statuses and test evidence in the corresponding governance fragments during integration. Retain independent remaining items.

**§ 10(3)** MD-135 can be recorded as decided/resolved from the normative design side once this correction is integrated. Do not claim P18-17, P18-22, P19 or any frontend/lowering implementation complete solely because the design is closed. At the baseline, governance records trivial single/range Append support and an outstanding nontrivial Append boundary; the physical implementation and test acceptance are separate.

**§ 10(4)** Retain the distinct P18 non-relocatable-element, producer and partial-construction constraints wherever they are still open. This correction does not close MD-034, MD-072, MD-074, MD-124, MD-137, or any other independent decision by implication. The map-key boundary in § 6(5) is deliberately outside the approved decision; record a separate decision if necessary rather than choosing a key policy during implementation.

**§ 10(5)** Canonical source, Sema, LSP, Semantic IR, dialect verification, backend execution and governance must agree on the same acceptance-based ownership semantics before a previously unsupported path is advertised as implemented. Test inventory alone is not execution evidence.

## § 11. Source anchors and rationale

The following repository sources were inspected at the stated baseline:

- [`missing-decisions.yaml`](https://github.com/YoePro/sec/blob/fb92bceeff678023c746762aa7d7d37b451b13b4/missing-decisions.yaml), MD-135: ownership ambiguity and P18-17 blocker.
- [`collections.md`](https://github.com/YoePro/sec/blob/fb92bceeff678023c746762aa7d7d37b451b13b4/rules/collections/collections.md), §§ 6.4–6.7, 13.5, 13.10, 14.5, 15.3: growth and operation result semantics.
- [`ownership.md`](https://github.com/YoePro/sec/blob/fb92bceeff678023c746762aa7d7d37b451b13b4/rules/memory/ownership.md), §§ 13–14, 20–21: ordinary call-entry commitment, pending reservations, nested effects and conditional availability.
- [`destruction.md`](https://github.com/YoePro/sec/blob/fb92bceeff678023c746762aa7d7d37b451b13b4/rules/memory/destruction.md), §§ 8–9, 11, 17.3: full-expression cleanup, committed transfer and element lifetime.
- [`MD-128 applied correction`](https://github.com/YoePro/sec/blob/fb92bceeff678023c746762aa7d7d37b451b13b4/rules/corrections/applied/MD-128-spawn-transactional-ownership-correction-2026-11-24-20261124.md), §§ 1–4: precedent for the transaction and its independently completed effects.
- [`P18`](https://github.com/YoePro/sec/blob/fb92bceeff678023c746762aa7d7d37b451b13b4/rules/mlir/packages/sec-mlir-dialect_package18.md), §§ 35–38, 65, 90: prepared append and fallible growth boundaries.
- [`semantic_ir.md`](https://github.com/YoePro/sec/blob/fb92bceeff678023c746762aa7d7d37b451b13b4/rules/compiler/semantic_ir.md), § 127: owning dynamic array representation.
- [`governance/collections.yaml`](https://github.com/YoePro/sec/blob/fb92bceeff678023c746762aa7d7d37b451b13b4/governance/collections.yaml), [`governance/lowering.yaml`](https://github.com/YoePro/sec/blob/fb92bceeff678023c746762aa7d7d37b451b13b4/governance/lowering.yaml), [`package18-todo.md`](https://github.com/YoePro/sec/blob/fb92bceeff678023c746762aa7d7d37b451b13b4/package18-todo.md): baseline implementation evidence and blockers.

The approved principle is deliberately symmetric with MD-128: an ownership transfer prepared for a compiler-known transaction commits only when the requested destination actually accepts ownership. The corresponding negative result leaves the reusable source owned; it does not undo independent effects. The mechanical refinements in §§ 2–10 follow existing availability, cleanup and lowering rules. Map key policy and a concrete new IR encoding were intentionally not selected. No repository source was changed or compiler test executed in preparing this correction.
