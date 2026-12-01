# Owner and PreparedOwner

- **Status:** Normative — consolidates the owner-approved design; integrated into the repository 2026-12-01 together with `rules/versions/sec-0.1.x.md`
- **Created:** 2026-10-14 (initial design baseline)
- **Last updated:** 2026-12-01
- **Document revision:** 1.0 (candidate)
- **Sec language version:** 0.1.1
- **Canonical path:** `rules/memory/owner.md`
- **Replaces:** `Sec-Owner-0.1.1.md`, revision 0.2 (2026-10-15; removed from the repository root at integration, history in git); preserves its numbered paragraphs and resolves their former open choices through the approved decisions below. No existing canonical rulebook paragraph is renumbered or replaced by this draft.
- **Repository baseline reviewed:** `YoePro/sec`, `main`, `0f409db2ad11cc4df261156ccc0a2f66d1c7041a` (2026-11-30 commit)
- **Decision authority:** Sec language owner
- **Related decision:** MD-018 (recursive owning indirection; resolved by this rulebook at integration 2026-12-01, see § 11(2) integration note)
- **Implementation governance:** Existing owners only (synchronized 2026-12-01): `frontend.ownership-v2`, `frontend.borrowing`, `frontend.destruction` (`governance/lifetime.yaml`); `frontend.arena`, `frontend.layout`, `semantic-ir.arena`, `lowering.arena`, `lowering.layout`, `tooling.memory-model` (`governance/memory.yaml`); `analysis.arena-reset-release-dependency-legality` (`governance/analysis.yaml`); `frontend.unions` (`governance/declarations.yaml`); `frontend.errorhandling-v2` (`governance/errors.yaml`). No new implementation owner or schema is assigned here.
- **Related rulebooks:** `rules/memory/ownership.md`, `copy_move.md`, `borrowing.md`, `references.md`, `reference_model.md`, `storage.md`, `lifetime_analysis.md`, `destruction.md`, `layout.md`, `allocation.md`, `arena.md`; `rules/declarations/impl.md`, `functions.md`, `generics.md`, `unions.md`; `rules/errors/errorhandling.md`; `rules/analysis/effect_analysis.md`; `rules/compiler/semantic_ir.md`, `compiler_known_members.md`.
- **Revision policy:** Preserve paragraph identities. Historical design alternatives remain in the design records, not in the normative API.

> This candidate defines Owner and PreparedOwner, including their explicitly approved integration operations on an existing Arena. It does not redefine Arena, allocation providers, ordinary function contracts, collection transactions, reference semantics or destruction. Implementation and test execution are not claimed. Appendix A identifies the remaining proof/integration obligations and the source of each decision.

---

## § 1. Purpose and authority

**§ 1(1)** `Owner[T]` is a compiler-known, unique value-ownership capability for one initialized `T` in separately provided storage. `PreparedOwner[T]` is the compiler-known, unique reservation capability used to prepare storage for such a value before transferring ownership of an existing `T`. These are the approved public names for Sec 0.1.1.

**§ 1(2)** The primary purpose is safe finite-sized owning indirection, including recursive data structures. Mentioning an owning-indirection type in a declaration does not itself allocate storage.

**§ 1(3)** Value ownership, storage ownership, reservation rights, borrowing, availability, storage validity and reclamation are distinct. Their existing canonical rules remain authoritative. This rulebook defines the obligations introduced by these two types and their operations only.

**§ 1(4)** Normative statements below consolidate the accepted semantics of the original baseline and the subsequent construction, reservation and API decisions. Historical working names, alternative protocols and general relational-contract investigations do not establish additional language features. The version and proof records in § 11 and Appendix A do not authorize invented semantics where a fact remains unproved.

**§ 1(5)** The only storage producer defined for these types in this rulebook is the approved Owner integration with `Arena`. Existing Arena construction, provider selection, New/Alloc, Reset, Release, epochs, growth, concurrency and backing ownership remain governed by `arena.md` and its related canonical rules. No general individual-allocation release operation is introduced.

## § 2. Value ownership

**§ 2(1)** An available `Owner[T]` identifies exactly one valid, fully initialized live `T` and carries its unique destruction responsibility. Its existence must be supported by legitimate ownership and storage provenance. A borrowed reference is not an Owner.

**§ 2(2)** The Owner carrier has finite target-resolved layout independent of recursive expansion of the inline layout of `T`. It is an indirection boundary in the canonical layout graph. This is a semantic requirement, not a prescribed pointer size, field list, ABI or representation optimization.

**§ 2(3)** Declaring, storing, moving or borrowing an Owner does not by itself allocate, promote a value to the heap, copy the referent or repair an invalid lifetime. The backing storage required for a live Owner must have been established by an authorized producer.

**§ 2(4)** Explicit construction may acquire storage and perform initialization according to the selected producer and initializer contracts. Allocation and other effects are governed by the existing allocation and effect rulebooks; there is no allocation-effect exemption merely because the backing is already reserved.

**§ 2(5)** Owner is MoveOnly. A lawful move transfers the carrier and its destruction responsibility once; it does not by itself relocate the stored `T`. Named reusable source Places require the canonical explicit move notation where prescribed. The source becomes unavailable on committed transfer. No implicit copy or duplicate owner is permitted.

**§ 2(6)** Owner is non-null and has no empty available state. Absence is represented by ordinary `Option[Owner[T]]`. `None` is not a moved-from Owner. A default, cast or user struct literal must not manufacture an available Owner without a live initialized value and its unique ownership authority. Neither Owner nor PreparedOwner has an implicit empty default.

**§ 2(7)** Ending an available Owner must end the value lifetime and its own storage dependency, including when `T` has trivial destruction. This requirement does not prescribe a physical cleanup routine or a new general destruction classification. A compiler may eliminate physical cleanup work only under the existing observable-semantics rules.

## § 3. Relationship to other ownership forms and admissible types

**§ 3(1)** `ref T` and `ref mut T` are non-owning safe references. A `RawPtr[T]` likewise does not, by itself, convey ownership. None can be upgraded to Owner by a cast, reference conversion or implicit construction.

**§ 3(2)** Owner owns the initialized value, not the underlying Arena storage or controller. Destroying or moving the value is distinct from returning, resetting or releasing its backing bytes. The supplying Arena retains the storage responsibilities established by its existing contract.

**§ 3(3)** `Box[T]` is a separate companion design for value ownership combined with storage responsibility. Its public API, construction and delivery scope are not established by this rulebook. Do not equate Owner with Box, introduce an alias, or infer a Box implementation from Owner's representation.

**§ 3(4)** Immediate safe-reference type arguments (`ref U` and `ref mut U`) are invalid for both Owner and PreparedOwner. The restriction also applies when constructing or instantiating the corresponding types through generic substitution. A struct, union or other ordinarily admissible owned value is not prohibited merely because it contains borrowed fields; every dependency carried by those fields remains subject to ordinary lifetime, borrowing and storage rules. This excludes references as the direct owned payload without reclassifying borrowed authority as ownership.

**§ 3(5)** No additional class of types is admitted merely by wrapping it in Owner. The payload must be a lawful storable value under the canonical type, generic, layout, initialization, ownership and target rules. Directly constructing a payload does not require that it can later be relocated; Commit and Take require a lawful actual relocation/transfer. A finite carrier layout does not itself establish that the payload can be constructed on a particular target.

## § 4. Identity, lifetime and prepared storage

**§ 4(1)** Each Owner carries the logical association to its particular initialized object, storage identity and applicable validity dependency. A PreparedOwner carries the association to one particular reserved extent and its ArenaDomain/epoch dependency. These are semantic facts, not mandatory runtime fields or public properties.

**§ 4(2)** A live Owner or PreparedOwner keeps its required storage valid. Existing Arena Reset/Release and destruction restrictions apply to those validity-preserving dependencies and to lawful references derived from an Owner. Ending one carrier does not end another dependency that still requires the storage. The rules must also account for dependencies contained in the payload, including nested owners and borrowed fields.

**§ 4(3)** Moving a carrier preserves its association. A move of the Arena controller likewise preserves its ArenaDomain under the existing Arena contract. The numeric address or spelling of either controller or carrier does not establish domain equality. Actual movement of `T` must satisfy canonical move, reference validity, borrowing and address-stability rules.

**§ 4(4)** Owning or reserving storage does not create a stale-capable handle. Existing generation and epoch rules remain applicable wherever their selected representation requires them. This rulebook introduces no public generation accessor, new handle family, universal domain registry or mandatory runtime identity comparison.

**§ 4(5)** A reservation is an exclusive right to complete one construction in sufficient, correctly aligned storage. No initialized `T` exists in a merely prepared reservation; it exposes no readable or writable `ref T`, `ref mut T`, pointer conversion or user-accessible uninitialized object. The token can be moved but not copied, forged, committed twice or revived after termination.

**§ 4(6)** A successful preparation retains the required storage dependency but no persistent exclusive loan of the Arena controller. The temporary controller borrow used by the producing operation follows the ordinary Arena/borrow contract. A later legal exclusive controller borrow is not prohibited merely by the existence of the storage dependency; invalidating operations remain prohibited while that dependency is live.

## § 5. Construction and ownership issuance

**§ 5(1)** Ownership is issued only from the legitimate producer and a fully initialized value. No reference-to-owner conversion, duplicate capability, hidden promotion or post-failure resurrection is permitted.

**§ 5(2)** Path B, direct construction, is the primary operation: resolve the selected `T.init` or permitted implicit construction path, reserve valid final storage and initialize `T` there. Publish exactly one Owner on complete success. The initializer's ordinary parameter types, transfer modes and construction contract apply. Do not create a separate completed `T` at an intermediate location and then relocate it as the semantic construction path.

**§ 5(3)** Path A, supplementary construction, accepts an already initialized and legitimately owned `T`. It is expressed as A1: first PrepareOwner, then Commit. The stored value and its final ownership responsibility are the same kind of Owner as produced by path B; no parallel ownership model is introduced.

**§ 5(4)** PrepareOwner reserves sufficient storage without consuming the pre-existing source `T`. Failure publishes no token, leaves the existing value owned and observes the existing reservation-allocation atomicity contract. Successful preparation creates one available PreparedOwner. Commit consumes the token and the already initialized `T` at the ordinary call-transfer boundary, places `T` in the protected destination, terminates the reservation and issues one Owner. Commit is infallible for a lawful transfer; it does not allocate or call `T.init`.

**§ 5(5)** The two construction operations are explicitly selected by the source. The direct producer must not silently switch to relocation, or vice versa, when that would change ownership, initialization, object identity, failure ordering or other observable semantics. A physical optimization is legal only under existing equivalence rules.

**§ 5(6)** No generalized storage-producer selection API is introduced here. The approved producers use the receiver Arena's existing backing, policy and verified provider facts. Unsupported target/provider/representation combinations follow existing fail-closed rules. The constructor-selection and reservation operations do not change the contract of existing `Arena.New[T]` or `Arena.Alloc[T]`.

**§ 5(7)** The direct producer borrows its Arena receiver exclusively for the entire invocation, including storage reservation, initialization and applicable cleanup (OC-O02, B1). Existing borrowing and effect rules reject conflicting independent access to that controller. Other lawful allocation contexts remain governed by their own existing rules. No special release/reacquisition of receiver authority occurs.

**§ 5(8)** Argument evaluation, consumption and failure cleanup of direct construction use `ownership.md` §§ 13–14, `functions.md` and `impl.md` §§ 15–18. There is no separate OC-O04 ownership mechanism. In particular, ordinary named consuming arguments commit at call entry and are not reinstated when a later reservation fails. A failed preparation of outer call arguments does not commit that outer call. Still-owned inputs and initialized subresources are cleaned by the existing destruction rules. The caller-preservation guarantee of A1 is achieved by performing preparation separately, before the move into Commit.

**§ 5(9)** Failure to reserve the target storage before initialization begins is capacity-neutral under the existing Arena allocation contract. Once initialization begins, a failure cleans every still-owned initialized subresource using canonical partial construction cleanup; no completed Owner is published and the incomplete outer value's completed-value `free` is not invoked. Some reservation capacity may remain consumed after initializer failure (OC-D05). Lawful recovery is permitted but is not guaranteed for a construction that has begun initialization. The mandatory eligible-tail rule in § 6(10) concerns unused prepared tokens, not arbitrary failed or committed objects.

**§ 5(10)** Direct construction preserves the distinct allocation and initializer error channels specified in § 9. There is no new error mechanism, runtime generic dispatch or return-type overload selection. Select the initializer before determining the producer result type.

## § 6. Borrowing, transfer and termination

**§ 6(1)** Ordinary owner moves and consuming calls preserve the single ownership responsibility. Reference borrowing is non-consuming. Canonical availability and call-entry transfer rules apply; neither type receives a general acceptance-based or outcome-dependent move exception.

**§ 6(2)** Borrow returns ordinary `ref T`; BorrowMut returns ordinary `ref mut T` under an admissible exclusive receiver borrow. Their referent is the owned object. They preserve its origin, lifetime and required storage dependency under the existing returned-reference and borrow rules. BorrowMut grants mutation of the referent, not authority to terminate the Owner or reclaim its storage. Conflicting moves, extraction, destruction and borrows are rejected under the ordinary rules. Neither method grants a borrow of the Arena controller.

**§ 6(3)** Ending a live available Owner by a legal ordinary terminal action destroys the initialized `T` exactly once using the existing destruction rules. This includes applicable `free` and remaining field/element destruction. Ending the Owner also ends its own dependency, subject to all surviving lawful dependencies. It does not generally reclaim its backing bytes or reset/release its Arena. A moved-from source performs no duplicate cleanup.

**§ 6(4)** Recursive ownership and destruction follow `destruction.md` § 29 without amendment: the runtime owning graph must be finite; recursive cleanup is permitted subject to target/profile restrictions; equivalent iterative lowering is allowed. No universal constant-stack guarantee is introduced. Existing `defer`, error exit and panic cleanup rules determine when cleanup executes and its order. No new unwinder, user-callable lifecycle method or custom recursive destruction system is provided.

**§ 6(5)** Ordinary restrictions on partial moves and access apply to the payload. Borrow and BorrowMut expose only ordinary references; they do not authorize destructive extraction of a borrowed referent or bypass the restrictions on partial moves of types with custom `free`. No transparent Owner field projection or special dereference/move-out syntax is added. Existing generic, callable, task/thread and other boundary contracts must preserve ownership and lifetime facts; this paragraph does not establish any new transferability or foreign ABI.

**§ 6(6)** Take consumes an available Owner and transfers its initialized payload into an independently owned result. The source becomes unavailable; the result assumes the destruction obligation without destroying `T` in the transfer. Take is infallible for a lawful transfer and introduces no allocation or individual Arena reclamation. It must reject a transfer not permitted by ordinary relocation, address-stability, pinning, availability, borrowing or lifetime rules. It does not discard dependencies contained in the returned payload.

### § 6.1 Unused prepared reservations: F and E1

**§ 6(7)** An available PreparedOwner has exactly one terminal disposition: successful Commit, explicit AbandonPrepared, or ordinary prescribed destruction of the unused token. Moving the token transfers, but does not duplicate or terminate, this obligation. No terminal abandonment initializes a `T` or invokes `T.free`.

**§ 6(8)** F is the automatic terminal behavior for an unused token, including ordinary legal `discard`. Ending the reservation always terminates its unique commit right and its own storage dependency at the canonical cleanup boundary. If controller mutation cannot lawfully occur at that point, use a mutation-free abandonment: do not write an Arena cursor, shared control field, registry or counter, create a hidden loan, enqueue deferred reclaim, or otherwise obtain authority from the token. Capacity can remain occupied until ordinary independently valid Arena bulk reclamation. Lack of reclaim authority is not by itself an error in otherwise legal F cleanup.

**§ 6(9)** E1 is the explicit AbandonPrepared operation on an existing Arena receiver. It consumes one matching prepared token with ordinary explicit mutable receiver authority. At the operation, Sema must establish that both operands denote the same ArenaDomain on every reachable path using existing provenance, ownership, borrow and lifetime analysis. A proven different domain or an unproved relation is a compile error. Independent equal origin sets do not establish correlated identity. Moving the controller does not change domain identity. A helper may perform E1 if its body can establish the relation under existing rules; support for helpers with unproved independent parameters is not required. No new attribute, relational parameter contract, hidden cross-call grant or runtime domain-matching fallback exists (OC-D14, OC-D16).

**§ 6(10)** When prescribed cleanup of an unused reservation executes, immediate restoration of its reserved capacity is mandatory when all of the following hold (OC-D09–OC-D11):

1. The reservation is still prepared and uncommitted immediately before its terminal cleanup.
2. Its complete reserved extent, including attributable alignment padding, occupies the current eligible tail of the relevant allocation cursor/segment; no later live or retained allocation occupies space beyond it.
3. The original cursor/extent can be established and restoration will not overlap, relocate, alter or invalidate another live allocation, reference, token or dependency.
4. Exclusive controller mutation is lawfully available under the ordinary borrow, execution and non-concurrency rules at that actual cleanup point.
5. The selected storage provider and representation support exact local restoration without allocation, hidden synchronization, panic, fallibility or unapproved effects.

The simple local case of a successful preparation followed by ordinary abandonment with no intervening allocation or conflicting access must restore the prior usable capacity when these conditions are met. Explicit E1 provides ordinary mutable receiver authority; it does not establish the other conditions merely by being called. Automatic F may perform the approved local eligible-tail recovery only under lawful control authority already available at its cleanup point; it must not manufacture a hidden controller argument or acquire a controller through an unrelated parameter. The exact lowering of that local operation is a proof obligation, not permission to change the source borrowing model.

**§ 6(11)** If lawful restoration is unavailable, the token ends without reclaiming its reserved extent; it does not remain available for retry. An interior reservation must not be recovered by cursor rollback across later occupied storage. No promise of automatic deferred reclamation, arbitrary hole reuse, compaction, or individual freeing of committed values is added. A later legal Reset/Release remains governed by the Arena rulebook.

**§ 6(12)** Reservation termination is infallible and panic-free when executed. The cleanup guarantee applies to ordinary canonical cleanup and to panic paths where the existing target/profile policy guarantees cleanup; it does not invent cleanup for paths where that policy does not run it. Tail/capacity state may be checked at runtime after legal authority and domain identity have been established. A check must not act as a substitute for static domain proof or borrow authority.

**§ 6(13)** Actual restoration and its omission are semantically observable through later bounded allocation. Required capacity behavior may not change through optional inlining, optimization, debug mode or incremental compilation. Preserve exact restoration, including any attributable padding, for every supported layout and provider for which § 6(10) holds. Do not count capacity as restored unless it is safely reusable. Zero-sized and segmented cases use their existing layout and Arena contracts; the physical proof of correct recovery remains an implementation obligation.

## § 7. Recursive types and optional ownership

**§ 7(1)** Owner is an indirection boundary for finite type layout. Direct by-value recursion remains invalid. A recursive declaration must satisfy ordinary type/layout constraints after the Owner boundary is recognized (`layout.md` § 25).

**§ 7(2)** Example of a finite recursive union type:

```sec
type List[T] union {
    Node {
        value: T
        next: Owner[List[T]]
    }

    End
}
```

**§ 7(3)** The `next` field in the Node variant owns a real initialized List value, even when its active variant is End. End does not make an Owner optional or automatically provide backing storage.

**§ 7(4)** Where a next node may be absent, use ordinary optional ownership:

```sec
type Node[T] struct {
    value: T,
    next: Option[Owner[Node[T]]],
}
```

**§ 7(5)** None is an available Option value without an owned payload; an unavailable moved-from carrier is not None. No equal-size niche representation is promised. The examples describe approved source shapes; they are not claims of currently executable compiler support.

## § 8. Version boundaries

**§ 8(1)** Owner and PreparedOwner use the existing Sec 0.1/0.1.1 affine ownership and destruction model. No dependency on an implemented Sec 0.2 linear-type facility is introduced.

**§ 8(2)** The historical intent to extend Owner to future linear obligations is retained as design history, not as a requirement to implement those obligations in 0.1.1.

**§ 8(3)** No rules for discharging future linear obligations, new general `where`/`require` syntax, relational attributes, generalized allocator protocols, independent Box API or runtime ownership checker are established by this document.

## § 9. Complete approved public surface

**§ 9(1)** Owner and PreparedOwner are compiler-known opaque generic types; user code cannot declare or initialize their internal fields. The following signatures describe compiler-known operations, not bodyless user-defined `impl` declarations. Public method names and return types are exact. Ordinary Sec call notation and transfer markers apply.

### § 9.1 Owner operations

```sec
// Consume a prepared reservation and an existing initialized value.
static fn Commit(-> prepared: PreparedOwner[T], -> value: T) Owner[T]

// Consume the owner and transfer its initialized value into the result.
static fn Take(-> owner: Owner[T]) T

// Borrow the initialized object without transferring ownership.
fn Borrow() ref T

// Exclusively borrow the initialized object without transferring ownership.
fn BorrowMut() ref mut T
```

**§ 9(2)** These members belong to `Owner[T]`. Commit and Take are static, with no receiver. Borrow has shared receiver access; BorrowMut requires exclusive mutable receiver access. The ordinary `fn` spelling is used for concrete methods; the compiler-known receiver contract determines the access mode. No consuming instance-method grammar is added. PreparedOwner has no additional public member introduced by this specification; it participates in ordinary availability, movement and destruction.

### § 9.2 Owner producer integration

The following two methods belong to the existing Arena receiver only as the Owner integration surface. Each uses ordinary exclusive mutable receiver access for the duration of its operation.

```sec
// Reserve storage for one T without initializing or consuming a T.
fn PrepareOwner[T]() Result[PreparedOwner[T], AllocationError]

// End one matching unused prepared reservation with explicit control authority.
fn AbandonPrepared[T](-> prepared: PreparedOwner[T]) void
```

**§ 9(3)** NewOwner is a compiler-known constructor-selection family on the same existing receiver, not an ordinary user-defined variadic function. Its invocation form is `arena.NewOwner[T](init_arguments...)`, where `init_arguments...` in this sentence denotes the exact argument list of the selected existing initialization path, not a new source spread or a literal parameter name. Its receiver authority is B1 (§ 5(7)). The compiler must resolve the actual argument signature before validating the operation; it must not invent a generic catch-all overload. The selected initializer's declared parameter list, including ownership/borrow modes, supplies the operation's effective parameter signature. Exact expression result types are:

| Selected initialization path | Result type |
|---|---|
| Infallible | `Result[Owner[T], AllocationError]` |
| Fallible with declared error type `E` | `Result[Owner[T], OwnerCreationError[E]]` |

**§ 9(4)** The approved generic error union is:

```sec
type OwnerCreationError[E: error] union error {
    // Acquiring the target storage failed before initialization began.
    Allocation(AllocationError)

    // The selected initializer returned its declared error.
    Initialization(E)
}
```

The original typed payload is preserved under the existing Result/error and ownership rules, including MD-120. No widening, conditional argument transfer or hidden conversion is inferred from this result type. A nested failure returned by the initializer is an Initialization error, even if its own error concerns allocation. Existing syntax governs handling and propagation.

**§ 9(5)** Examples of the approved calls (assuming ordinary legal declarations, initializer signatures, bindings, receiver authority and payload types):

```sec
let direct := try arena.NewOwner[Node](42)

let prepared := try arena.PrepareOwner[Node]()
let owner := Owner[Node].Commit(<-prepared, <-existing)
let value := Owner[Node].Take(<-owner)

let unused := try arena.PrepareOwner[Node]()
arena.AbandonPrepared(<-unused)
```

These demonstrate call forms, not an executable standalone program. In the first line Node denotes a concrete type with an initializer compatible with the argument `42`; in the remaining lines Node denotes the payload type of the corresponding prepared reservation and source value. For ordinary unused-token cleanup, `discard unused` in place of AbandonPrepared follows § 6(8). For Owner access, `owner.Borrow()` and `owner.BorrowMut()` produce the references in § 6(2) while the owner is available and the borrow is legal. The examples must not be read as authorizing later use of the consumed `owner`.

**§ 9(6)** No other Owner/PreparedOwner producer, user-defined representation, conversion, `.Value` property, general `Free` method, runtime domain predicate or allocator API is introduced. Ordinary compiler-known member rules apply in their established domains; they do not expose the opaque carrier's payload or hidden storage merely by inference.

## § 10. Compiler and conformance obligations

**§ 10(1)** Implement and verify the approved semantics using the existing ownership, type, lifetime, borrowing, storage, allocation, effect and destruction analyses. Lowering must consume resolved semantic facts; it must not invent alias permissions, ownership commit points, initializer selection or physical provider facts. At minimum verify:

| Existing test family | Required Owner evidence |
|---|---|
| OC-T01–OC-T07 | Direct initialization in final storage, reservation failure atomicity, typed initializer failure, partial cleanup, B1 and ordinary call-entry consumption |
| OC-T08–OC-T10 | Explicit A1 preparation, source preserved if preparation fails, infallible commit, invalid relocation rejected |
| OC-T11 | Borrow/BorrowMut, conflicting use rejection, move, Take, discard and exactly-once destruction |
| OC-T12 | Finite recursive Owner layout, invalid inline recursion and recursive destruction under existing target restrictions |
| OC-T13 | Live storage dependencies prevent premature Reset/Release; moves and terminal dispositions preserve correct domain lifetime |
| OC-T14 | Precise constructor result channels and ownership of error payloads |
| OC-T15 | Sema/IR/verifier/native consistency, cold/incremental equivalence and faithful target/profile diagnostics |
| SEC-0.1.1-T18 | E1 matching/different/unknown domains, moved Arena, correlated origins, rejection of unproved helpers; no hidden authority |

The existing Box families OC-T16/OC-T17 are not part of this Owner rulebook's acceptance gate. The approved direct-reference restriction and Take must be covered by positive and negative fixtures within the applicable Owner families; do not renumber the historical families.

**§ 10(2)** F and E1 tests must demonstrate exact-once terminal cleanup, mutation-free fallback in the absence of legal authority, mandatory restoration of eligible tail capacity, retained capacity for ineligible/interior reservations, padding, zero-sized and segmented cases where supported, normal/error/defer exits, and panic cleanup only where the existing policy guarantees it. Demonstrate that no initialization or completed-value `free` is invoked for an uninitialized reservation. Include source-visible capacity consequences and verify the absence of unauthorized control writes. Respect actual target/profile and provider support; do not advertise unsupported cases as implemented.

**§ 10(3)** Use ordinary diagnostics and LSP metadata for the exact public member identities, selected initializer, ownership modes, failure channel, invalid type arguments, overlapping loans and missing domain proof. Verify rejected programs before dependent executable lowering. No schema, native ABI, provider or implementation capability is certified by this candidate. Required tests must have concrete fixtures and recorded results before completion is claimed.

**§ 10(4)** Semantic IR must retain enough resolved facts to distinguish unique initialized ownership from the uninitialized reservation, transfer from termination, allocation failure from initializer failure, payload destruction from backing lifetime, and the two lawful reservation-cleanup outcomes. At E1, verifier evidence must establish the same-domain proof and legal mutation authority; the latter also governs any authorized local F restoration. Preserve ordinary call transfer and cleanup ordering. The physical realization and exact IR operation names are implementation matters subject to canonical verifier requirements.

## § 11. Decision and proof register

**§ 11(1)** The public names, API, construction paths, error channels, type-argument restriction, Take, recursive-destruction policy, B1 and reservation termination rules are decided. No additional language-design question is opened solely because a representation or proof has not yet been implemented. The following outstanding work must be kept distinct from decided source behavior:

| Obligation | Required result before executable acceptance |
|---|---|
| Finite carrier representation and ABI | Target-resolved layout and valid ownership/provenance transfer across supported boundaries; no unapproved descriptor or universal runtime requirement |
| Direct placement and legal relocation | Correct selected initializer, ordinary call entry, final destination, partial failure cleanup, and Commit/Take movement checks |
| Reservation lowering | Exact-once terminal token transitions, no-write fallback and mandatory eligible-tail recovery using lawful existing authority; physical support proven rather than presumed |
| Dependencies and access | Existing analysis proves storage validity, reference origin and transfer restrictions, including rejection of unproved E1 |
| Integration and verification | Canonical cross-references, governance, tests and native support consistent with this rulebook |

**§ 11(2)** MD-018 remains open in the reviewed repository. This document supplies the approved owning-indirection design but does not, by itself, close MD-018 or certify a complete implementation. Synchronize its relevant canonical rules and governance under the repository's existing closure policy.

*Integration note (2026-12-01).* The synchronization was performed at integration: `rules/declarations/unions.md` § 18, `rules/memory/layout.md` § 25(6), `rules/memory/destruction.md` § 29(6), `rules/memory/arena.md` § 133, `rules/compiler/compiler_known_members.md` (Amendment Owner) and `rules/compiler/semantic_ir.md` (Amendment Owner) reference this rulebook, and every implementation obligation has its own item in the owners listed in the header. MD-018 was therefore removed from `missing-decisions.yaml` as a decision; the implementation stays tracked in governance and no implementation is certified.

**§ 11(3)** If implementation demonstrates a concrete contradiction or a missing semantic choice that prevents meeting the approved requirements, record that specific gap for owner review before inventing behavior. Do not reopen already approved principles or enlarge this work to general Arena, callable, allocator or runtime design.

## § 12. Normative synchronization boundary

**§ 12(1)** Reconcile `rules/declarations/unions.md` § 18's unresolved recursive owning-indirection example with the approved Owner form and the existing layout graph rules. Preserve existing paragraph numbers. This does not rename all historical Box examples or define Box.

**§ 12(2)** Add only the necessary integration references/recognition for Owner and PreparedOwner in the existing type, ownership, borrowing, destruction, layout, compiler-known members, error and lowering rulebooks. The Arena rulebook remains authoritative for Arena; a reference to the three Owner integration members may be added without restating or changing its general contract. Existing MD-136, MD-140, MD-151 and MD-153 decisions retain their own authority. MD-130 static-storage restrictions and ordinary lifetime restrictions also apply. No general Arena amendment is part of this handoff.

**§ 12(3)** This is a candidate rulebook for final owner review and submission. No code change, compiler feature flag, runtime representation, successful test execution, MD closure or repository edit is claimed. Dependent implementation follows the approved specification submission.

---

## Appendix A. Decision provenance and review status (non-normative)

### A.1 Source records

- Original repository design `Sec-Owner-0.1.1.md` rev 0.2, §§ 1–12 (2026-10-15), unchanged at the reviewed repository baseline.
- `SEC-0.1.1-OWNER-CONSTRUCTION` rev 0.2, § 2: OC-D01–OC-D08 (explicit B/A selection, final-place construction, ownership separation, capacity policy C, typed errors, equivalence and A1).
- `SEC-0.1.1-OC-O06-ANALYSIS` rev 1.6, §§ 4(7), 12–13, 17–19, 20–25: OC-D09–OC-D16 (F/E1 and static-domain proof). OC-D16 supersedes the earlier requirement to deliver cross-parameter helper contracts in OC-D15. R1 remains archived for possible future independent use.
- `SEC-0.1.1-OWNER-E1-SCOPE` rev 0.2, including its controlling OC-D16 amendment.
- `SEC-0.1.1-OWNER-PUBLIC-API` rev 0.6, §§ 2–6, 9–13(1) (approved API/error types, direct-reference restriction, recursive destruction, Take and B1). Its § 13(2) proposal is superseded by the owner's instruction of 2026-11-30 to use existing call/failure rules rather than define another Arena-related decision.
- `SEC-VERSION-0.1.1` rev 2.2, § 3.1(12o)–(12x), § 7, and subsequent consolidation in revision 2.3. All referenced historical IDs remain unchanged.

### A.2 Latest repository reconciliation (2026-12-01)

Repository `main` advanced from `fb92bceeff678023c746762aa7d7d37b451b13b4` to `0f409db2ad11cc4df261156ccc0a2f66d1c7041a`. Reviewed relevant changed ownership, copy/move, borrowing, destruction, reference, function, error and Semantic IR rules and the MD register. The Arena rulebook and original Owner baseline are unchanged between these two snapshots.

MD-135 has now been normatively integrated (`ownership.md` § 14.2 amendment, `collections.md` § 6.7A, the destruction/errorhandling amendments and Semantic IR § 127(MD-135)), and its missing-decision entry has been removed. The correction `rules/corrections/applied/MD-135-transactional-collection-ownership-correction-2026-11-30-20261130.md` § 1(6) explicitly retains ordinary call-entry commitment for ordinary synchronous calls. It does not generalize the collection acceptance-based exception to Owner. Repository governance reports scoped P18 non-trivial Append implementation and passing selected tests; native/physical and broader acceptance evidence remain separate. This consolidation does not independently execute those tests or audit the entire version.

### A.3 Remaining proof boundary

No additional public design decision was inferred in the consolidation. The largest concrete engineering obligation is realizing OC-D10/OC-D11's local eligible-tail restoration without inventing hidden cross-call control authority, and proving that unsupported or unproved cases fail closed without losing the approved automatic cleanup guarantee. The target-resolved representation/ABI and complete operation lowering are not yet demonstrated. Any semantic gap actually exposed by those proofs must be raised narrowly. Do not infer completion of P18/P19, provider support, FFI or transport from the approved source-level API.

### A.4 Revision history

- 2026-10-14 / 2026-10-15, rev 0.1–0.2: initial approved direction; working name and API open.
- 2026-12-01, rev 1.0 candidate: consolidates approved OC-D01–OC-D16, public API, recursive destruction, direct-reference exclusion, Take and B1. Retains the baseline's §§ 1–12 and existing paragraph IDs; clarifies their prior open/status language in place, appends additional paragraphs where necessary. OC-O04 is not a new design decision. No canonical Arena redesign, independent Box delivery decision or implementation claim.
