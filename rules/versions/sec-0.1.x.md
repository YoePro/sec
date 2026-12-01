# Sec 0.1.1 — Language Additions

- **Status:** Normative — designated normative by the language owner 2026-12-01; integrated 2026-12-01
- **Created:** 2026-12-01
- **Last updated:** 2026-12-01
- **Document revision:** 1.0
- **Language version:** Sec 0.1.1
- **Base language version:** Sec 0.1
- **Document ID:** `SEC-VERSION-0.1.1-NEW`
- **Document kind:** Version-specific normative language delta
- **Repository baseline reviewed:** `0f409db2ad11cc4df261156ccc0a2f66d1c7041a` (`YoePro/sec`, `main`, verified 2026-12-01)
- **Canonical path:** `rules/versions/sec-0.1.x.md`
- **Book scope:** Cumulative book for the Sec 0.1.x line (owner decision 2026-12-01): later 0.1.x steps are added here as new sections rather than separate files; the book is renamed for Sec 0.2 when every step is in place. The sections below are the Sec 0.1.1 step.
- **Primary feature rulebook:** `rules/memory/owner.md` (revision 1.0, integrated 2026-12-01)
- **Revision policy:** Preserve all numbered paragraph identities. Extend the document through new paragraphs or explicitly identified amendments. Do not reuse retired requirement identifiers.

This book specifies the new language functionality selected through the Sec 0.1.1 version-design work. It is not a release schedule, implementation-status ledger, correction register or replacement for the existing language rulebooks. The earlier version-planning and design records remain historical working documents. Approval of this candidate does not itself constitute evidence of compiler support.

---

## § 1. Authority and version boundary

**§ 1(1)** Sec 0.1.1 builds on the existing Sec 0.1 language. The additions in this book extend that language only within their expressly stated scope. Existing semantics continue to apply unless amended by an authoritative rulebook.

**§ 1(2)** This book establishes the version boundary for new features approved in the version-design work. Each feature's detailed semantics belong to its named canonical feature rulebook. For owning indirection, that authority is `rules/memory/owner.md`. The requirements in this book and the detailed feature rulebook shall be integrated consistently before dependent implementation begins.

**§ 1(3)** Corrections, resolution of missing decisions, completion of existing compiler support and independently approved amendments are managed separately in their respective canonical rulebooks and governance records. They are not work items of this book. This separation neither cancels those decisions nor changes their language-version applicability.

**§ 1(4)** A design alternative, historical investigation, implementation technique or unapproved public API shall not become a language feature merely because it appears in a planning document. New functionality outside the approved boundary requires a separately approved extension to this book.

## § 2. New language functionality

**§ 2(1)** The approved new feature family is finite owning indirection, identified by `SEC-0.1.1-01` in the earlier version-design records. It introduces the following compiler-known types and operations:

| Addition | Meaning | Detailed authority |
|---|---|---|
| `Owner[T]` | Unique ownership of an initialized value in separately supplied storage | `owner.md` §§ 1–4, 6–7 |
| `PreparedOwner[T]` | Unique reservation for construction from an already initialized owned value | `owner.md` §§ 4–6 |
| `OwnerCreationError[E: error]` | Distinct typed allocation and initialization errors for fallible direct construction | `owner.md` §§ 5, 9 |
| `Owner[T].Commit` | Consume a prepared reservation and an existing owned value | `owner.md` §§ 5, 9 |
| `Owner[T].Take` | Consume an owner and transfer its payload into the result | `owner.md` §§ 6, 9 |
| `Owner[T].Borrow`, `BorrowMut` | Ordinary shared and exclusive borrowing of the payload | `owner.md` §§ 6, 9 |
| `Arena.NewOwner[T]` | Direct initialization in final storage | `owner.md` §§ 5, 9 |
| `Arena.PrepareOwner[T]`, `AbandonPrepared[T]` | Reserve and explicitly terminate unused prepared storage | `owner.md` §§ 5–6, 9 |

**§ 2(2)** These types and members shall be recognized in Sec 0.1.1 according to the existing compiler-known type and member rules. Their introduction does not establish a general new syntax for type declarations, method calls, variadic parameters, consuming receivers, reference conversions or generic constraints.

**§ 2(3)** The additions on Arena are limited to the approved integration operations necessary to construct or abandon these ownership capabilities. Existing Arena construction, allocation, growth, provider selection, Reset, Release, concurrency and storage policies remain governed by `rules/memory/arena.md`. No general individual-allocation release operation is introduced.

## § 3. Owning indirection

### § 3.1 Ownership and type identity

**§ 3.1(1)** An available `Owner[T]` uniquely owns one live, fully initialized `T`. Its own representation provides a finite indirection boundary independent of recursive expansion of the inline layout of `T`. The representation shall satisfy canonical target layout rules; no fixed pointer size or representation is promised here.

**§ 3.1(2)** Owner is non-copyable and non-nullable. A consuming move transfers the ownership capability, not necessarily the physical payload. A committed transfer makes its source unavailable. Absence of ownership is expressed by `Option[Owner[T]]`; an unavailable Owner is not an available empty Option.

**§ 3.1(3)** PreparedOwner is a unique move-only capability associated with sufficient, correctly aligned reserved storage. It carries no initialized `T` and cannot expose that storage as a safe reference to `T`. Neither type permits user construction of its opaque representation, forging by conversion, or an implicit empty default.

**§ 3.1(4)** Immediate safe-reference arguments `ref U` and `ref mut U` are not admissible for either type. Apply this restriction after generic substitution as well as at direct use. An otherwise admissible owned aggregate is not excluded merely because it contains borrowed fields. Its contained dependencies remain subject to the existing lifetime and borrowing rules.

**§ 3.1(5)** Declaring, moving, embedding or borrowing an Owner does not implicitly allocate storage or promote an object to the heap. Owning the value does not confer ownership of the Arena or general authority to reclaim its backing storage. A live Owner or PreparedOwner preserves its required storage dependency under the existing lifetime and storage rules.

### § 3.2 Public operations

**§ 3.2(1)** The following signatures are the approved members of the compiler-known type `Owner[T]`. They describe the public interface; they are not user-definable bodyless implementation declarations.

```sec
// Consume a prepared reservation and an already initialized value.
static fn Commit(-> prepared: PreparedOwner[T], -> value: T) Owner[T]

// Consume an owner and transfer its initialized value into the result.
static fn Take(-> owner: Owner[T]) T

// Borrow the initialized object without transferring ownership.
fn Borrow() ref T

// Exclusively borrow the initialized object without transferring ownership.
fn BorrowMut() ref mut T
```

**§ 3.2(2)** Commit and Take are static operations with consuming parameters. Borrow requires shared receiver access; BorrowMut requires exclusive mutable receiver access. All argument-transfer markers, availability checks, returned-reference origins and conflicting-access checks follow the existing rules. PreparedOwner introduces no additional public member.

**§ 3.2(3)** The following two producer-integration members belong to the existing Arena type. Both require ordinary exclusive mutable receiver access.

```sec
// Reserve storage for one T without initializing or consuming a T.
fn PrepareOwner[T]() Result[PreparedOwner[T], AllocationError]

// Terminate one matching unused prepared reservation.
fn AbandonPrepared[T](-> prepared: PreparedOwner[T]) void
```

**§ 3.2(4)** `NewOwner[T]` is a compiler-known constructor-selection family on the same Arena receiver. Its effective argument signature is the selected existing initialization signature of `T`, preserving parameter types and passing modes. It is not a general variadic function and introduces no new parameter-pack mechanism. Select initialization before establishing the result type:

| Selected initialization | Exact result type |
|---|---|
| Infallible | `Result[Owner[T], AllocationError]` |
| Fallible with error type `E` | `Result[Owner[T], OwnerCreationError[E]]` |

**§ 3.2(5)** The error union for fallible initialization has exactly the following public variants:

```sec
type OwnerCreationError[E: error] union error {
    // Acquiring the target storage failed before initialization began.
    Allocation(AllocationError)

    // The selected initializer returned its declared error.
    Initialization(E)
}
```

The original typed error payload is preserved. An allocation-related error returned by the initializer is still an Initialization error of the outer operation. Existing error-handling and ownership rules govern these results.

### § 3.3 Construction

**§ 3.3(1)** Direct construction through NewOwner initializes `T` in its final reserved storage and publishes exactly one Owner on successful completion. The exclusive receiver borrow lasts for the entire invocation, including applicable initialization and cleanup. Ordinary argument evaluation, transfer, partial initialization and error cleanup apply without a new exception to call ownership.

**§ 3.3(2)** Construction from an existing value uses the separate PrepareOwner and Commit operations. PrepareOwner does not consume an existing payload. Failed preparation publishes no token and preserves that payload. Successful preparation creates one live reservation, without retaining an exclusive borrow of the controller beyond the operation.

**§ 3.3(3)** Commit consumes the prepared token and the already initialized `T`, places `T` in the protected destination and issues exactly one Owner. It is infallible for an admissible transfer and neither allocates nor invokes a new initializer. Existing relocation, borrowing, lifetime, availability and address-stability rules determine admissibility.

**§ 3.3(4)** Failure to obtain target storage before direct initialization begins observes the existing allocation failure contract. Failure after initialization begins publishes no Owner and performs the existing partial-construction cleanup. Reservation capacity recovery is governed by `owner.md` § 5(9); the unused-token recovery guarantee does not extend to an arbitrary partially initialized object.

**§ 3.3(5)** The following call forms illustrate the two construction paths and extraction. The examples presume an eligible `Node` type, an existing owned `existing` value, a valid mutable Arena receiver and an appropriate enclosing error context.

```sec
let direct := try arena.NewOwner[Node](42)

let prepared := try arena.PrepareOwner[Node]()
let owner := Owner[Node].Commit(<-prepared, <-existing)
let value := Owner[Node].Take(<-owner)
```

### § 3.4 Access and termination

**§ 3.4(1)** Borrow and BorrowMut return ordinary safe references to the initialized payload. They do not transfer the ownership capability or grant storage-reclamation authority. The compiler shall preserve the associated origin, access authority and storage dependency. Conflicting operations remain prohibited by the existing borrowing rules.

**§ 3.4(2)** Normal destruction of an available Owner ends the lifetime of the owned value exactly once and terminates the carrier's own storage dependency, subject to all surviving dependencies. Existing `free`, field cleanup, recursive destruction, `defer` and error-exit rules apply. Destruction does not generally reclaim the backing allocation. No new destruction model is introduced.

**§ 3.4(3)** Take is a transfer, not destruction of the payload. It consumes the Owner and returns the initialized `T` with its destruction responsibility and any surviving contained dependencies. Take requires no new allocation and is infallible for an admissible move. It does not authorize relocation of a value whose existing rules prohibit that relocation.

### § 3.5 Unused prepared reservations

**§ 3.5(1)** A live PreparedOwner has one terminal disposition: Commit, AbandonPrepared or ordinary cleanup of the unused token. Moving the token transfers its obligation. Abandonment does not initialize or destroy a `T`.

**§ 3.5(2)** AbandonPrepared requires a static proof that the reservation belongs to the receiver's ArenaDomain. Existing provenance, borrowing and lifetime facts supply this proof. A mismatch or absence of proof is rejected. No new attribute, general parameter relation or runtime domain-matching substitute is introduced.

**§ 3.5(3)** Immediate capacity recovery of an unused reservation is mandatory when all conditions of `owner.md` § 6(10) hold: eligible current-tail extent, established original cursor, no invalidation of other allocations or dependencies, lawful exclusive mutation authority and provider support for exact, infallible, panic-free restoration without unapproved effects. When these conditions do not hold, cleanup terminates the unused token without reclaiming its extent. The operation must not create hidden controller authority.

**§ 3.5(4)** The capacity behavior of the preceding paragraph is part of the observable Owner reservation contract, not an optional optimization. Termination remains infallible and panic-free when the existing cleanup policy executes it. Existing target/profile cleanup guarantees remain unchanged.

### § 3.6 Recursive values

**§ 3.6(1)** Owner establishes a finite layout boundary in recursive type definitions. Direct infinitely sized by-value recursion remains invalid. A field of type Owner always owns a real initialized value; an empty variant does not automatically produce an Owner or reserve storage.

```sec
type List[T] union {
    Node {
        value: T
        next: Owner[List[T]]
    }

    End
}
```

**§ 3.6(2)** Optional owning indirection represents the absence of a next object without requiring an initialized terminal payload:

```sec
type Node[T] struct {
    value: T,
    next: Option[Owner[Node[T]]],
}
```

**§ 3.6(3)** Recursive ownership and destruction remain subject to `rules/memory/destruction.md` § 29 and `rules/memory/layout.md` § 25. The runtime owning graph must be finite. Existing target/profile restrictions apply to recursive cleanup; equivalent iterative lowering is permitted. No general constant-stack destruction guarantee is introduced.

## § 4. Integration with existing language rules

**§ 4(1)** `rules/memory/owner.md` is the detailed semantic authority for the new feature. The version boundary in this book and the feature rulebook shall agree on public declarations, type admissibility, transfer, lifetime and observable failure behavior.

**§ 4(2)** Existing rules for ownership, copy and move, borrowing, references, storage, lifetime analysis, allocation, layout, initialization, destruction, errors and effects remain authoritative within their domains. The feature shall use their established analyses rather than introduce parallel general-purpose systems.

**§ 4(3)** Canonical recursive-type examples and layout recognition shall be reconciled with Owner. Update compiler-known declarations and affected rulebooks only as required for the new functionality; retain established paragraph identities and existing behavior unrelated to it.

**§ 4(4)** The compiler shall preserve the new types' identity, ownership, availability, storage dependencies, operation selection, cleanup and transfer facts through specialization, Semantic IR, verification, lowering and separate compilation. Physical representation, target compatibility and ABI evidence shall be supplied through the established layout and compiler contracts. No particular descriptor, ABI field list, foreign interoperability or new lowering schema is selected by this version book.

## § 5. Exclusions

**§ 5(1)** No new general allocation model, allocator API, Arena lifecycle operation, reference model, user-defined conditional transfer rule, callable-contract mechanism or runtime ownership checker is established by this book.

**§ 5(2)** This book does not establish a public `Box[T]` type or API. The previously accepted conceptual distinction between value ownership and combined value/storage ownership is preserved. Inclusion of a separate Box feature in this version requires explicit approval and a complete normative specification; the present candidate does not make that scope decision final.

**§ 5(3)** Future linear-type obligations are not part of this feature. Owner and PreparedOwner use the existing ownership and destruction model. Other future language additions are not authorized through the introduction of owning indirection.

**§ 5(4)** Independently specified changes remain governed by their own rulebooks and applicable version boundaries. Their status is neither inferred nor altered by this book.

## § 6. Specification and conformance boundary

**§ 6(1)** The public semantics of the owning-indirection feature shall be established before dependent implementation. A missing physical representation or unverified compiler proof shall not be repaired by inventing observable language semantics. A demonstrated contradiction or genuinely undecided requirement shall be resolved explicitly through the applicable specification process.

**§ 6(2)** Conformance for this new feature requires the positive and negative behavior specified in `owner.md` § 10, including finite recursive layout, uniqueness, legal moves, ordinary borrowing, lifetime preservation, exact-once cleanup, direct and prepared construction, typed failures, Take, unused-reservation termination and capacity recovery. The target/provider cases actually claimed as supported must satisfy the applicable contracts.

**§ 6(3)** Tooling, diagnostics and generated artifacts shall describe the same public types and operations as the accepted rulebooks. Unsupported combinations shall fail under the established target and capability rules rather than silently substitute a different storage or ownership model.

**§ 6(4)** Acceptance of the specification and acceptance of an implementation are distinct. This book states the required language behavior, not that any compiler implementation, backend, target or test has already met it. Implementation status remains in the existing governance system.

---

*End of normative specification candidate.*
