# MD-016 — Compiler-known declarations: non-shaped surface closure

- **Document type:** Normative correction and implementation synchronization
- **Document revision:** 1.0
- **Decision:** MD-016 (remaining non-shaped A/B audit)
- **Status:** Owner-approved decisions; pending repository integration and verification
- **Created:** 2026-12-26
- **Updated:** 2026-12-26
- **Sec language version:** 0.1.x; target version 0.1.1
- **Repository baseline reviewed:** `d97ea8fb67f9d09ef7c29f1af589be365b96ca11` (main, 2026-12-25)
- **Intended path:** `rules/corrections/MD-016-non-shaped-compiler-known-declarations-correction-20261226.md`
- **Primary normative owner:** `rules/compiler/compiler_known_members.md`
- **Implementation governance merge target:** `governance/core.yaml`, existing integration `compiler.compiler-known-surfaces`
- **Companion:** `MD-016-core-governance-sync-20261226.yaml`
- **Prior applied decisions:** `rules/corrections/applied/compiler-known-fundamentals-cross-rulebook-correction-20260907.md` § 21; `rules/corrections/applied/md016-shaped-metadata-declarations-correction-20261018.md`; `rules/corrections/applied/md016-shaped-public-surface-closure-20261021.md` § 18
- **Related authorities:** `rules/library/core-library.md`, `rules/collections/collections.md`, `rules/memory/layout.md`, `rules/memory/raw_pointers.md`, `rules/memory/arena.md`, `rules/memory/allocation.md`, `rules/memory/owner.md`, `rules/control-flow/flowcontrol_for.md`, `rules/declarations/interfaces.md`, `rules/types/types.md`

> This document consolidates the non-shaped decisions approved in the MD-016 discussion on 2026-12-13 and 2026-12-26. It does not redefine the shaped surface already closed on 2026-10-21. It separates normative classification from implementation status: the current implementation can be retained when it already satisfies the approved contract. The source and governance observations below represent the reviewed commit, not a new successful compiler test run.

## § 1. Purpose, classification and scope

**§ 1(1).** Complete the independent non-shaped A/B audit required by the 2026-09-07 correction § 21 and the shaped closure § 18. Every audited declaration or operation must have exactly one declaration authority:

- **A — real Sec declaration.** The authoritative declaration is a real Sec source declaration in the identified owning module. Record its full canonical syntax, exact receiver, visibility, parameters and passing modes, generics, result/error type, modifiers, eligibility and effects. The compiler may know its identity or special properties; this does not remove source-declaration authority.
- **B — compiler-semantic only.** The authoritative identity, availability and structural contract are supplied by the compiler. There is no independent Sec declaration required to create the member/type. A Sec-like signature printed in a specification or synthesized by tooling documents its public contract, not a bodyless source declaration. B may be public and callable in ordinary Sec source; it does not mean compiler-private or unsafe.

**§ 1(2).** Do not conflate A/B with the semantic authority categories of compiler_known_members.md § 5. A compiler-known privileged core declaration remains A; an intrinsic or compiler fallback with a source-visible spelling may be B. A helper body, low-level lowering operation or implementation strategy does not decide the classification.

**§ 1(3).** Classification is per canonical identity and eligible receiver (and, where necessary, overload). Equal spellings do not establish equal semantics, a common declaration owner, or universal availability. Current compiler-known IDs, resolution rules, type specialization, effects, diagnostic identities and target constraints remain unchanged unless this correction explicitly identifies an existing inconsistency to synchronize.

**§ 1(4).** The complete contract of a B entry consists of the structural signature and eligibility stated here together with the referenced normative owner paragraphs. The registry must record or unambiguously cross-reference receiver/type substitutions, applicable generic constraints, argument names and passing modes, result/error and failure behavior, addressability, mutability, authority, ownership and borrow effects, allocation, evaluation/ordering, target/profile availability and required diagnostics. A name-only list is not sufficient. Reuse an existing full contract; do not duplicate or diverge from it.

**§ 1(5).** No new grammar, type form, error variant, conversion, allocation capability, arithmetic rule, implicit adaptation, source-visible helper, member eligibility or lowering guarantee is introduced by this correction. In particular, it does not resolve other open MDs or assert completion of other packages. Section-number stability and existing traceability must be preserved.

## § 2. Fundamentals: pointer, size, length and emptiness

**§ 2(1).** The following classifications were approved:

| Identity or receiver category | Class | Public contract | Existing authority |
|---|---|---|---|
| `value.Ptr` | B | unsafe, get-only; exact `RawPtr[...]` result selected by the receiver and existing addressability rules | compiler_known_members.md §§ 23–32; raw_pointers.md § 17 |
| `value.SizeOf` | B | get-only `uint`; category-dependent physical size or logical payload byte count | compiler_known_members.md §§ 43–48; layout.md |
| `Type.SizeOf` | B | get-only associated `uint`; complete-type physical layout in the selected CompilationPlan | compiler_known_members.md §§ 43–46; layout.md |
| `value.Len` | B | get-only `uint`; logical count of the eligible receiver | compiler_known_members.md §§ 33–39; collections.md § 3.1 |
| Global `len(value)` | B | compiler-owned contextual call with one argument, `uint` result | compiler_known_members.md §§ 41–42; core-library.md § 1.4; collections.md § 3.1 |
| Collection `value.IsEmpty` | B | get-only `bool`, equivalent to `value.Len == 0` | compiler_known_members.md § 40; collections.md § 3.2 |
| `string.IsEmpty` | A | real, ordinary get-only core property, `bool`; no compiler-known collection IsEmpty entry for string | `sec/core/string.sec`, `module core` |

**§ 2(2).** Preserve all existing category-specific contracts for Ptr, SizeOf, and Len. Ptr retains the precise referent/address domain, addressability and unsafe requirements; it grants no new ownership or lifetime proof. Type.SizeOf is the layout of the complete type; value.SizeOf may instead measure represented payload. String Len counts Unicode scalar values; string value.SizeOf counts encoded UTF-8 bytes. No new payload SizeOf is acquired by map/set. The associated versus instance distinction and existing migration spellings are unchanged. Existing shaped, pack and StringView contracts are not broadened by these entries.

**§ 2(3).** The locked decision about len is an unsigned logical count, exactly the same type and count as the applicable .Len observation. The approved receiver set includes string, fixed arrays, owning dynamic arrays, shared and mutable slices, list, map and set, including their bounded variants. This is a compiler-owned receiver-family contract, not a sequence of actual source overload declarations. The generic element/key/value/extent facts are inferred from the argument. Eligibility beyond these families remains governed by the independently decided rules; no arbitrary type with a Len member qualifies. The argument is evaluated once, with no consumption, allocation, mutation, payload-byte substitution or conversion to signed int. Do not introduce user overloads, explicit type argument requirements, saturation, wrapping, or new alias spellings.

The live compiler already registers CKF-LEN with uint and checks compilerKnownSequenceType in `internal/sema/compiler_known_functions.go`; the collection-family branch uses compilerKnownCollectionName. Retain the implementation and verify the full receiver matrix through Sema, CTE when applicable, LSP and lowering. Correct outdated prose in compiler_known_members.md § 9 and its § 102 test list ("len result int"), core-library.md § 5.2 ("len(text) retains its int result"), and the incomplete receiver descriptions/examples in §§ 1.4 / 41 / 3.1 of the respective owners. In particular, do not implement a second unsigned API.

**§ 2(4).** For string.IsEmpty, use the actual declaration in module core. The source at the reviewed baseline is:

```sec
module core

impl string {
    // Reports whether the encoded string payload is empty.
    property IsEmpty: bool {
        get {
            return self.SizeOf == 0
        }
    }
}
```

This excerpt identifies the existing declaration; it is not a request for a second impl block or a body rewrite. It is an ordinary core property, not the compiler-known collection property and not a zero-argument method. The getter is non-consuming and non-allocating. Under the existing string invariant, empty encoded payload and zero scalar length are equivalent. Synchronize core-library.md §§ 1.2–1.3, 5.3 and other stale IsEmpty() presentations to the existing property form for string. Do not change the separately specified StringView API by spelling alone. The Sema registry already excludes StringType from collection IsEmpty synthesis; preserve this exception and verify ordinary source resolution and LSP definition navigation.

## § 3. Text representation and materialization

**§ 3(1).** The following source-owned APIs are **A**, in trusted module `core`. Ordinary core declarations give source identity and definition location; compiler-known formatting or lowering metadata may still refer to the selected declaration.

| Source family | Canonical declaration/owner |
|---|---|
| string identity ToString | `impl string`, `sec/core/string.sec`, `fn ToString() Result[string, StringError]` |
| bool ToString | `impl bool`, `sec/core/bool.sec`, same result contract |
| char and rune ToString | `impl char` and `impl rune` respectively, `sec/core/char.sec` and `sec/core/rune.sec`, same result contract |
| Numeric ordinary/source-owned ToString and formatting overloads | Concrete core impl declarations in the relevant numeric core files; retain the exact approved overload set and `Result[string, StringError]` |
| Strict string construction and string-to-array materialization | `impl string`, `sec/core/string.sec`; exact signatures in § 3(2) |
| Text failure types | `StringError`, `FormatError`, source declarations in `sec/core/error.sec` (§ 3(4)) |

The baseline includes real declarations in `sec/core/int.sec`, `uint.sec`, `decimal.sec`, `decimal128.sec` and the explicit byte radix-format overload in `byte.sec`. The two decimal types have the three existing formatting overloads (no argument, format, format with decimal/group separators); preserve their signatures, even where an implementation remains a placeholder. Do not manufacture a source declaration for every numerically eligible receiver merely because the compiler can select a fallback. A source-owned overload required by the normative core surface but missing in the tree must be reconciled with its owning core rule, not silently reclassified as a new independent B overload. Record each real source-owned declaration individually with its actual owning file, full receiver and parameters.

**§ 3(2).** The approved core string conversion declarations are the following canonical signatures in `impl string`. They are declaration contracts to be implemented with ordinary source bodies, not an instruction to emit bodyless implementations.

```sec
impl string {
    // Strictly decodes borrowed UTF-8 bytes to an independent string.
    static fn FromByteArray(data: ref byte[]) Result[string, StringError]

    // Materializes borrowed Unicode scalar values in order.
    static fn FromRuneArray(data: ref rune[]) Result[string, StringError]

    // Materializes the exact encoded UTF-8 bytes of the string.
    fn ToByteArray() Result[byte[], CollectionError]

    // Materializes one char with the numeric value of each UTF-8 byte.
    fn ToCharArray() Result[char[], CollectionError]

    // Materializes the decoded Unicode scalar values in order.
    fn ToRuneArray() Result[rune[], CollectionError]
}
```

Existing authorities: core-library.md §§ 5.2–5.3, compiler_known_members.md §§ 63–68, 71–73, MD-050, MD-072, MD-073, MD-109. Static constructors take a borrowed array, preserve it on success and failure, and produce independently owned immutable text. FromByteArray performs strict canonical UTF-8 validation; FromRuneArray takes valid scalar values, not encoded bytes. The three instance conversions materialize independent owning arrays, report CollectionError on storage failure and never return an aliased or misleading successful empty array. ToCharArray is byte-preserving, not rune-by-rune conversion or implicit transcoding.

At the reviewed baseline, FromByteArray, FromRuneArray, ToByteArray and ToRuneArray have actual source declarations. ToCharArray is a required compiler-known registry entry but no source implementation/declaration was found in string.sec. Integrate its existing approved source-owned A contract with the MD-073/P23 work, preserving exact result and ownership semantics; retain a named implementation boundary until executable support exists. Do not add FromCharArray or a new general constructor cast. A compiler helper such as _stringFromUtf8 is not a public alternative.

**§ 3(3).** The compiler-provided general ToString fallback is **B**, including availability through an unconstrained generic parameter as specified by MD-122. All compiler-known array and slice family ToString operations, including byte, char and rune sequences, are **B**. Each has the canonical no-argument contract `fn ToString() Result[string, StringError]` interpreted structurally, with argument and receiver rules and exact existing formatting selected by compiler_known_members.md §§ 52–62. They must not be instantiated as source impls for each array length or slice form.

- Dynamic byte[] produces the type summary "byte[]" irrespective of its contents (MD-091), not a UTF-8 decode. Fixed byte arrays and borrowed byte views keep their existing collection fallback semantics; do not change their formatting to the dynamic array summary by analogy.
- Char/rune sequence text rules, the universal fallback on other concrete types, and the precise precedence of user/core declarations versus fallback remain unchanged.
- Under MD-126, StringView is already a compiler-known opaque view with structural member contracts in core-library.md § 5.8 and compiler_known_members.md § 21. Its ToString is materialization of borrowed text and is B; it is not the ordinary string identity method. Preserve the existing StringView IsEmpty() method and its complete previously defined member set without making it a string alias or synthesizing other members.
- Every ToString, including declared overloads and user-owned replacements, retains the uniform Result[string, StringError] result and existing signature diagnostic (MD-035). Compiler fallback eligibility never creates a second competing ordinary declaration.

**§ 3(4).** The two text error families are A; their source authority and exact variant sets already exist. The following is the canonical declaration shape from core-library.md § 15.1 and trusted core error.sec (documentation comments are descriptive; no new payload or variant is introduced).

```sec
module core

// Invalid or unsupported text formatting.
enum FormatError error {
    InvalidFormat,
    UnsupportedFormat,
    InvalidSpecifier,
    InvalidPrecision,
}

// Canonical failure family shared by text-producing operations.
type StringError union error {
    // Storage for a materialized string could not be obtained.
    Allocation(AllocationError),
    // The requested formatting operation failed.
    Format(FormatError),
    // Zero-based starting byte of an invalid UTF-8 sequence.
    InvalidUtf8(uint),
    // A code point was outside the supported scalar domain.
    InvalidCodePoint,
    // Access exceeded the represented string bounds.
    OutOfBounds,
}
```

The existing independent AllocationError, CollectionError, IndexError, and other dependent failure identities are not redefined, moved into a new module, or aliased by this correction. In particular the reviewed implementation supplies AllocationError and CollectionError as semantic builtin enum identities, rather than ordinary core source declarations (internal/sema/types.go and collection_errors.go). Their existing structural contracts are:

| Current identity | Current compiler-owned contract (B authority as implemented, not a new error design) |
|---|---|
| AllocationError | Closed error enum with uint carrier; OutOfMemory, Unsupported, InvalidSize, InvalidAlignment, in the existing order |
| CollectionError | Closed error enum with uint carrier; AllocationFailed, CapacityExceeded, SizeOverflow, in the existing order |

Record their present authority in the audit; do not introduce a second real declaration solely to satisfy a pseudodeclaration. If a distinct source-declaration migration is desired later, that must be separately authorized; do not silently infer one from the word "core". Preserve their exact representation, error handling and all existing mappings.

## § 4. Numeric properties and methods

**§ 4(1).** All applicable numeric type properties below are B. No source declaration is required for every primitive, named, unit-bearing or constrained type.

| Member | Eligible family | Structural result |
|---|---|---|
| Min, Max | Integer and binary-float families where the existing rules define them | exact resolved T |
| Bits | Integer families where defined | uint, semantic bit width |
| Epsilon, Infinity, NegativeInfinity, NaN | Eligible binary-float types | exact resolved T, with existing availability predicates |
| Unit | Every numeric type under MD-150 | Option[string], associated only |

The associated properties remain compile-time resolved facts of the type under the active CompilationPlan, not per-instance fields or runtime reflection. For float Min/Max, use the existing most-negative/largest finite semantics, with contract-derived extrema for constrained types; Epsilon remains the next representable value above one minus one; the infinities and canonical quiet NaN are permitted only where the carrier, unit and effective contracts admit them. No unavailable constant becomes an Option or runtime failure. Unit is Some of canonical declared unit-identity text or None, with no base-unit substitution, allocation or instance spelling. Other numeric family availability and layout rules are not expanded. Canonical PascalCase spellings are retained. Correct stale examples such as int32.min, int32.max and int32.bits in core-library.md §§ 7–8; do not add lowercase aliases where rejected.

**§ 4(2).** Decimal and decimal128 Scale is B, a mutable-in-the-applicable-case **instance** property of type int32, not a type property. Its getter and fallible setter obey the existing MD-066/MD-068 contract; a successful setter preserves the mathematical value and commits the exact signed scale, and a failure does not partially update the receiver. The fixed-scale named forms under MD-049 expose only the getter. Preserve the canonical migration spelling policy. See core-library.md §§ 10.1, 10.4, 10A and compiler_known_members.md §§ 74.3, 113A; no new scale convention or error case is introduced.

**§ 4(3).** The MD-150 binary floating-point instance properties Abs, Floor, Ceiling, Truncate, Round, IsFinite, IsInfinite, IsNaN, IsNormal and IsSubnormal are B. Classification predicates return bool and inspect the original carrier value. The value-producing getters specialize to the exact resolved T, including nominal identity, carrier, declared unit and effective contracts; where the resolved type-level contract permits a violation the public result is Result[T, ContractError], otherwise T. A receiver-specific proof cannot change the public signature. No call-style alias is introduced. Existing P20 float value, rounding, classification and special-value semantics and check order are unchanged.

**§ 4(4).** MD-150 instance methods are B and remain methods, not associated constants or properties:

```text
Min(other: T) -> T
Max(other: T) -> T
Clamp(minimum: T, maximum: T) -> Result[T, RangeError]
```

T is the exact resolved receiver type with carrier, nominal identity, unit and contracts. Typed arguments must match T exactly; contextual literal shaping and explicit conversion follow the existing rules. No hidden unit conversion or dropped contract is allowed. Min/Max select a valid operand according to P20 rules and remain total. Clamp preserves the existing bad-bounds error. See core-library.md § 9.4 and the MD-150 amendment to compiler_known_members.md.

**§ 4(5).** Do not use this correction to settle the separate existing integer/decimal predicate spelling audit (for example signed/unsigned IsEven/IsOdd), the numeric formatting language MD-147, additional math methods, or further unit conversions. The appropriate owners continue to govern these distinct items.

Baseline evidence: governance/core.yaml records the MD-150 instance shape, constant and Unit CTE/IR work, derived constrained constants and checked getters; governance/types.yaml records Scale getter/setter native lowering. Preserve that existing evidence and keep residual specialized lowering independently tracked.

## § 5. Collection operations

**§ 5(1).** The following compiler-known collection semantic identities are B, for precisely the receivers and argument/result contracts already defined by collections.md and the compiler_known_members.md registry:

```text
Fill, Reverse, Append, Insert, RemoveAt, Remove, Clear,
Contains, ContainsKey, IndexOf, Sort, SortBy,
Add, Union, Intersection, Difference, SymmetricDifference
```

The classification does not make every member available on every collection or permit a member by name alone. Record each applicable receiver family, bounded versus dynamic form, exact type substitution and passing modes, result/error family, structural mutation or observation, ownership transfers and storage invalidation, allocation effects and applicable target/profile restrictions from its canonical section (collections.md §§ 5–7, 12–15; registry § 97.3). Existing collection operation plans and semantic identities remain authoritative. If the owner already defines additional compiler-known collection operations, preserve their existing authority; do not invent operations by extrapolating the list.

**§ 5(2).** The contextual form fill is B by its pre-existing definition (compiler_known_members.md § 50). It is not a globally overloadable source function. The expected destination type selects fixed-array, dynamic-array or string construction; value evaluation, copying, exact element/repetition count, signed-count restrictions (MD-155), allocation/failure behavior and diagnostics are unchanged. The mutable-slice Fill member has a distinct identity and cannot be synthesized on a shared slice. This is a synchronization of an existing decision, not a new overload selection model.

**§ 5(3).** The MD-058 capacity surface is B:

| Member | Receiver eligibility | Structural signature |
|---|---|---|
| Capacity | list/map/set, dynamic and bounded, under existing rules | get-only uint |
| Reserve | mutable dynamic list/map/set only | `Reserve(additional: uint) -> Result[void, CollectionError]` |
| WithCapacity | dynamic list/map/set type namespace only | `WithCapacity(capacity: uint) -> Result[exact collection type, CollectionError]` |

Capacity is not length or byte size. Reserve is transactional, may relocate backing and follows the existing structural mutation and invalidation contract. WithCapacity creates an empty new owner and follows its existing zero/nonzero capacity allocation contract. Bounded collections retain their declared capacity but do not gain Reserve/WithCapacity. Dynamic arrays, fixed arrays and slices do not gain these capacity members. Preserve the exact mapping to CollectionError.SizeOverflow, AllocationFailed and CapacityExceeded. See collections.md §§ 13.12, 14.8, 15.5 and registry § 97.4.

## § 6. Raw-pointer operations

**§ 6(1).** B for the existing RawPtr[T] compiler-known operations and unsafe properties below. Their source spelling is regular member syntax but their semantics are compiler authoritative.

| Operation | Existing structural contract |
|---|---|
| Read(), VolatileRead() | typed read yielding T, only with valid concrete compatible pointee interpretation and required read authority |
| Write(value), VolatileWrite(value) | typed write of T subject to valid storage, representation and mutable/exclusive authority and the non-trivial destruction restrictions |
| Offset(elements: int) | element-measured raw-pointer arithmetic; invalid on RawPtr[void] |
| AddBytes(bytes: int) | byte arithmetic on RawPtr[byte] |
| Difference(other: RawPtr[T]) | int element difference for compatible same-element-type pointers where target/address domain permits |
| AsRef, AsRefMut | unsafe, get-only properties returning ref T and ref mut T respectively; typed RawPtr[T] only |

**§ 6(2).** Preserve exact signatures,/result types, eligibility and diagnostics from raw_pointers.md §§ 5, 11–18A, platform/volatile.md and compiler_known_members.md § 75. In particular, making a raw address does not establish a safe reference proof; raw-to-safe formation requires the existing caller obligations and provenance. Operations remain unsafe where required, volatile accesses remain distinct observable physical effects and are not aliases to ordinary load/store, and target/address space restrictions do not disappear. No new general source impl or arithmetic operator is introduced. Update older registry inventory § 97.7 to include the already-decided AsRef/AsRefMut entries without renaming them.

## § 7. Arena and allocation members

**§ 7(1).** Arena itself already has B declaration authority: arena.md § 5 says the semantic builtin does not require an ordinary source declaration and that the compiler owns member existence, signatures, domain identity, effects, dependency, IR and target/profile contracts. This correction records that existing authority; it does not redefine Arena. The reviewed tree contains no separate arena.sec source declaration.

**§ 7(2).** B for the existing Arena members; the following is an inventory of their existing structural contracts, not a new set of declarations.

| Identity | Structural contract / owning section |
|---|---|
| Arena.FromBuffer(buffer: ref mut byte[]) | Arena, borrowed fixed backing; arena.md § 10 |
| Arena.WithCapacity(capacity: uint) | Result[Arena, AllocationError], fixed owned backing; § 12 |
| Arena.Growable(initialCapacity: uint) | Result[Arena, AllocationError], where enabled; § 13 |
| arena.New[T]() | Result[ref mut T, AllocationError], exactly one initialized value; §§ 18–20 |
| arena.Alloc[T](count: uint) | Result[ref mut T[], AllocationError], exactly count initialized elements; §§ 16, 18–22 |
| arena.Reset() | void, mutable non-consuming lifecycle transition, epoch-exhaustion panic as already specified; §§ 35–42 |
| arena.Release() | void, terminal compiler-known ownership consumption; §§ 43–46 |
| arena.HasResetHeadroom | get-only bool, read-only observation and scoped proof; § 132, MD-153 |
| arena.NewOwner[T](init arguments) | constructor-selection family, Result[Owner[T], AllocationError] for an infallible initializer or Result[Owner[T], OwnerCreationError[E]] for a fallible initializer with declared error E; § 133 and owner.md §§ 5, 9.2–9.3 |
| arena.PrepareOwner[T]() | Result[PreparedOwner[T], AllocationError]; § 133 and owner.md §§ 6, 9.2 |
| arena.AbandonPrepared[T](-> prepared: PreparedOwner[T]) | void, exact-once reservation termination; § 133 and owner.md §§ 6, 9.2 |

Alloc uses the existing uint element count (also validated in analyzer_arena.go). Initialization requirements and passing modes come from their owning rulebook/registry; this document does not create a new overload. ArenaDomain identities, exclusive backing borrow, allocator/provider selection, mutable access, allocation effects, stable/nonrelocating growth, epoch validity, exact failure/atomicity and destruction remain governed by arena.md, allocation.md, owner.md and the existing plan. Release is the special terminal lifecycle operation; it does not generalize whole-self-consuming user methods. HasResetHeadroom neither exposes an epoch counter nor authorizes Reset independently of borrower/dependency legality. Owner and PreparedOwner remain opaque compiler-known types with their already-defined contracts; their Arena producer integration does not introduce hidden controller authority or a new allocation API.

**§ 7(3).** Synchronize the incomplete older Arena inventories in compiler_known_members.md §§ 76 and 97.8 with § 132 (HasResetHeadroom) and § 133 (the three Owner producers). The existing Sema semantic entries and resolved facts are to be reused, not replaced with normal source impls. At the reviewed commit the native path includes owned fixed and growable construction, New, Reset, Release and HasResetHeadroom. Borrowed fixed Arena native lowering and Alloc's dynamic-epoch slice representation remain tracked separately (MD-167), as do Owner construction/reservation cleanup lowering and remaining frontend composition/provider work. Do not mark those tasks implemented as a consequence of this audit. Consult governance/memory.yaml, governance/allocation.yaml and their existing lowering owners.

## § 8. Iterator protocol

**§ 8(1).** The existing canonical Iterator[T] interface identity and its Next requirement are B. In ordinary source notation its full structural contract is:

```sec
interface Iterator[T] {
    // Advances state and returns one owned value, or None at exhaustion.
    mut fn Next() Option[T]
}
```

This notation describes the compiler-provided interface, not a requirement to add a duplicate real Sec interface declaration in core. The intrinsic identity already exists in internal/sema/compiler_known_interfaces.go. The concrete Next implementations required by explicit conformance remain ordinary Sec methods in the implementing type's primary impl. A method named Next without conformance is not the iterator protocol.

**§ 8(2).** Preserve the two previously defined dispatch paths from flowcontrol_for.md §§ 37–37.1 and interfaces.md § 7.1: concrete/constrained generic iteration resolves Next statically; the legal ref mut Iterator[T] borrowed interface view uses runtime interface dispatch. No implicit heap allocation or boxing is introduced. The source is evaluated once, mutable receiver authority is required, the loop recognizes Some/None with one owned yielded element or discard binding, and the existing temporary retention, borrowing, ownership and cleanup rules apply. No implicit ref/ref mut element yield, Iterable[T] protocol, or name-based discovery is introduced.

**§ 8(3).** Correct the stale unconditional “dispatch: statically resolved; runtime support: none” description in compiler_known_members.md § 97.9 so that it accurately records both already-approved paths. Semantic IR, compiler, LSP and lowering must use the existing resolved conformance or borrowed-view facts. Do not reopen or falsely close MD-108 (borrowed interface view representation) or another independent implementation boundary merely by recording this protocol.

## § 9. Registry and rulebook integration

**§ 9(1).** Add an explicit A/B declaration-authority record (or an existing equivalent with unambiguous owner references) to the normative registry. Do not require a second enum or a new source-visible keyword to describe it. A/B belongs to the normative inventory; existing registry implementation metadata may be sufficient if it supplies the same stable facts. Use receiver-specific records, and exact overload/owner references for A, rather than a blanket member-name classification.

**§ 9(2).** For A entries, the trusted source declaration is the definition; preserve the existing compiler checks and authority (including trusted-core restrictions). A canonical LSP definition must resolve to the source when it exists. Required but not yet executable declarations must carry a clear implementation boundary; do not fabricate results or a second API. For B entries tooling may generate read-only definition documentation from the structural contract. Such generated presentation is not an authoritative real source declaration. Sema, resolution, completion, hover, diagnostics, CTE, effects, Semantic IR, Sec MLIR and lowering must consume the same resolved facts; no LSP-only inventory is permitted.

**§ 9(3).** A correction to inconsistent wording must follow the actual already-authoritative rule or accepted decision. In particular:

- Reconcile len's unsigned type and supported receiver families (§ 2), the existing ordinary string.IsEmpty property and compiler-registry exception.
- Reconcile text conversion declaration authority, including the outstanding source-owned ToCharArray contract (§ 3); preserve MD-073/MD-109 and related independent work.
- Preserve numeric member shapes/contract substitutions; fix the obsolete lowercase associated property examples and clarify that decimal Scale is instance-only (§ 4).
- Mark collection and RawPtr metadata/operations B and include capacity and raw-to-safe reference entries (§§ 5–6).
- Synchronize Arena's full existing member inventory (§ 7).
- Reconcile the Iterator borrowed-view dispatch paragraph (§ 8).
- Record the already-defined structural contracts for non-source dependent types without inventing fields, enum variants, public member eligibility, or migrations. A conflict not deterministically resolved by a locked decision or existing normative authority is a governance finding, not permission to guess.

**§ 9(4).** Update cross-rulebook references in place, preserving stable paragraph identifiers and recording the revision/date and MD-016 provenance. Retain the shaped A/B portion in compiler_known_members.md § 113 unchanged. Integrate newly needed assertions/tests under existing governance owners and preserve all existing evidence and pending tasks.

## § 10. Verification and acceptance

**§ 10(1).** Apply the companion YAML as a merge-only synchronization supplement to the existing compiler.compiler-known-surfaces integration. Do not replace its implemented, partial, remaining or verification lists wholesale or create parallel owner entries. Its implementation items distinguish source repair, documentation, semantic/registry validation, and closure. An already passing test or matching source may close a specific item with fresh evidence; no unnecessary code rewrite is required.

**§ 10(2).** At a minimum, verify these behavioral families and positive/negative boundaries under the current rulebooks. Use existing regression fixtures where available and add missing tests with rulebook/paragraph traceability.

| Test group | Acceptance |
|---|---|
| F1 Fundamentals | Ptr and both SizeOf forms maintain existing category behavior and availability; Len and len produce the identical uint count for each eligible family, including bounded collections; a user Len impostor or user len overload is rejected; no int fallback or signed overflow path |
| F2 Emptiness | string.IsEmpty resolves to the actual core property, not a synthetic collection member; other eligible collection IsEmpty resolves to the compiler entry; rejected incompatible/call spellings follow the existing property rule; StringView retains MD-126's separate shape |
| T1 Source text | Ordinary core ToString and declared format overload identity, string conversion source owner, correct return/error shapes and source navigation |
| T2 Fallback | Generic fallback and array/slice family preserve B identity; dynamic byte[] summary never decodes; char/rune and fixed/borrowed byte forms preserve their individually defined behavior; user overrides resolve with the existing precedence and signature checking |
| T3 Conversions | FromByteArray strict UTF-8 matrix, independent materialized arrays/text, source retention, error path, byte-preserving ToCharArray; use existing independent allocation/lowering gates and do not claim native support where the gate remains closed |
| N1 Numerics | Canonical PascalCase; type versus instance lookup; exact T, unit and contract substitution; unavailable float constants rejected; Scale getter and migration alias, legal setter and fixed-scale rejection; MD-150 properties cannot be called as methods |
| C1 Collections | Per-family method signatures, bounded/dynamic availability, transactional Reserve/WithCapacity and result/error channels, fill vs Fill distinction, no synthetic public declarations on ineligible receivers |
| R1 Raw pointers | Unsafe and typed access requirements, exact AsRef/AsRefMut results, void rejection, volatile preserved as distinct effects, target/address-domain arithmetic rules |
| A1 Arena | Existing builtin registry signatures including headroom and three Owner producers; Reset/Release dependency and consumption; no ordinary Arena impl required; preserve the current named lowering boundaries and existing tests for the supported native subsets |
| I1 Iterator | Explicit conformance required, concrete/generic static dispatch and borrowed mutable view dynamic dispatch; generated interface contract matches real concrete Next implementations; shared reference and name-only cases rejected |
| G1 Registry/governance | Each audited identity has one authority and an exact declaration or complete structural contract through owner references; no duplicate public source declaration, registry spelling, signature, ID or independent tooling inventory; shaped decisions still unchanged; all residual decisions and implementation gaps explicitly accounted for |

**§ 10(3).** Run the relevant compiler and tooling test suites, e.g. Sema, Semantic IR, Sec MLIR lowering, traceability, focused compiler/LSP and native fixtures under their required target profiles; use the repository's actual test selection and yamlstatus validation commands. Record actual commands, results, dates and tested commit. A documented unsupported lowering must fail with its existing named boundary; do not synthesize fake executable success or mark a dependent task implemented. Test suite names/paths may have advanced since the reviewed baseline.

**§ 10(4).** Closure procedure: integrate and review the correction into the owning rulebooks; synchronize registry/source/tooling as applicable; verify the complete non-shaped inventory against the live tree; synchronize existing governance and retain any independent remaining implementation items; only then remove MD-016 from missing-decisions.yaml according to that ledger's closure policy. Move the correction into rules/corrections/applied at successful integration and update the references accordingly. If an audited item has no complete structural/source-declaration contract and cannot be resolved from an approved decision, do not claim full closure; explicitly identify the residual missing decision and obtain owner approval before declaring it settled. Do not reopen shaped closure or clear MD-010, MD-052, MD-108, MD-147, MD-167 or other unrelated entries.

## § 11. Baseline evidence and source references

**§ 11(1).** Reviewed main: [d97ea8f](https://github.com/YoePro/sec/commit/d97ea8fb67f9d09ef7c29f1af589be365b96ca11). The current missing-decisions.yaml records MD-016 open; its shaped portion is applied. The decision status in this correction is distinct from repository application.

**§ 11(2).** Evidence consulted at that baseline:

- `rules/compiler/compiler_known_members.md` §§ 5, 9, 21, 23–50, 52–76, 97, 102, 113 and MD-150 amendment; `rules/library/core-library.md` §§ 1, 5, 7–10, 15.1, 20.
- `rules/collections/collections.md` §§ 3, 5–7, 12–15; `rules/memory/raw_pointers.md` §§ 11–18A; `rules/memory/arena.md` §§ 5, 10–22, 35–46, 132–133; `rules/memory/allocation.md`; `rules/memory/owner.md` § 9.
- `rules/control-flow/flowcontrol_for.md` §§ 37–37.1; `rules/declarations/interfaces.md` § 7.1.
- `sec/core/string.sec` (real IsEmpty property, static constructors, ToByteArray, ToRuneArray, ToString); `sec/core/error.sec` (real StringError/FormatError); the concrete bool/char/rune/numeric source declarations listed in § 3.
- `internal/sema/compiler_known_members.go`, `internal/sema/compiler_known_functions.go`, `internal/sema/compiler_known_interfaces.go`, `internal/sema/analyzer_arena.go`, `internal/sema/owner_producers.go`, `internal/sema/collection_errors.go`.
- `governance/core.yaml` (compiler.compiler-known-surfaces), `governance/types.yaml`, `governance/collections.yaml`, `governance/memory.yaml`, `governance/allocation.yaml`, `governance/control_flow.yaml`, and `missing-decisions.yaml`.

**§ 11(3).** No repository files were changed and no new compiler test run was performed when preparing this correction. The companion YAML is a proposed work-list merge, not a declaration of implementation success.
