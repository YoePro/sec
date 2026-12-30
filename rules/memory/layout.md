# Layout

- Status: Normative
- Created: 2026-09-02
- Last updated: 2026-12-30 (§§ 21(6)–(6a), 22(7)–(8), 23A dynamic, selected and stored references); 2026-12-29 (§ 23A function value layout); 2026-12-28 (§ 21(7a) dynamic `list[T]` descriptor); 2026-12-26 (§ 20(10) `UnitDimension` value); 2026-12-15 (§§ 20(9), 21(6)–(7), 22(6), 23(5), 25(7) descriptor representations, owner decisions); 2026-12-01 (§ 25(6) `Owner[T]` indirection boundary, Sec 0.1.1); 2026-11-24 (§§ 8(8), 28(7), 47.6 atomic storage layout, MD-095); 2026-11-20
- Document revision: 2.1
- Sec language version: 0.1
- Canonical path: `rules/memory/layout.md`
- Implementation governance: `governance/memory.yaml`
- Replaces: previous revision of `rules/memory/layout.md`
- Repository baseline reviewed: `814a584` (latest publicly verifiable `main`; current `main` contents reviewed 2026-09-02)

---

## § 1 Purpose and authority

§ 1(1) This rulebook defines the physical representation of materialized Sec values within storage.

§ 1(2) Layout answers size, alignment, field placement, stride, padding, union tag/payload placement, register storage width, descriptor representation, and representation-validity questions.

§ 1(3) Layout does not determine ownership, storage origin, storage lifetime, allocation, callable ABI classification, serialization, reference validity, or transferability.

§ 1(4) `storage.md` owns storage origin/lifetime, backing storage, relocation, memory spaces, and reclamation.

§ 1(5) Type/declaration rulebooks own semantic type identity and declaration semantics.

§ 1(6) `reference_model.md` and `references.md` own safe-reference semantics and profile-selected reference representation requirements.

§ 1(7) `allocation.md` owns allocation operations/failure.

§ 1(8) `destruction.md` owns cleanup/destruction.

§ 1(9) FFI/ABI rulebooks own foreign representation compatibility and callable ABI classification.

§ 1(10) Target-profile rules own target pointer width, target data layout, endianness, supported alignments, address spaces, and target-specific representation constraints.

§ 1(11) Semantic IR may remain target-independent until a concrete `CompilationPlan` is resolved; layout-sensitive lowering must consume Sec-resolved layout rather than inventing it.

§ 1(12) This rulebook does not by itself introduce final syntax for packing, alignment, offsets, endianness, explicit representation, or general reinterpretation. The source spelling of struct packing, minimum alignment and field offsets is `pack(N)`, `minAlign(N)` and `byteOffset(N)` (MD-019, 2026-11-05; `grammar.md` "Struct type declaration"; `struct.md` § 15A); endianness and general reinterpretation keep no source modifier.

---

## § 2 Core principles

§ 2(1) Layout is resolved for one concrete `CompilationPlan`.

§ 2(2) Sec distinguishes semantic layout, native layout, and explicit layout.

§ 2(3) Materialized struct fields retain declaration order unless an explicit future layout contract canonically says otherwise.

§ 2(4) Native padding is not semantic data.

§ 2(5) Physical layout similarity does not imply type compatibility.

§ 2(6) Storage layout and callable ABI are separate concerns.

§ 2(7) A value must have complete sized layout before it may be stored by value.

§ 2(8) Size and alignment do not imply that every bit pattern is a valid value.

§ 2(9) Initialization is separate from layout.

§ 2(10) Direct recursive by-value layout is invalid.

§ 2(11) Generic layout is resolved per concrete instantiation.

§ 2(12) Backends consume Sec-resolved layout and must not redefine it independently.

---

## § 3 CompilationPlan

§ 3(1) Every concrete native layout is resolved under one `CompilationPlan`.

§ 3(2) Layout-relevant plan facts include at least:

```text
target architecture
target pointer width
target data layout
target endianness
selected ABI
target profile
supported scalar alignments
supported aggregate alignments
supported unaligned accesses
compiler layout rules
explicit layout contracts
concrete generic arguments
selected reference representation
selected descriptor representation
```

§ 3(3) Two compilation plans may produce different native layouts for the same semantic type.

§ 3(4) A layout query that depends on the target must not be evaluated from compiler-host layout.

§ 3(5) Layout caches must include every plan fact that can alter the result.

---

## § 4 Semantic, native, and explicit layout

### § 4.1 Semantic layout

§ 4.1(1) Semantic layout records representation requirements fixed by the language/type independent of one target.

§ 4.1(2) Examples include field declaration order, fixed-array element count, enum underlying type when explicit, register semantic bit width, and union variant set/order.

### § 4.2 Native layout

§ 4.2(1) Native layout is the target-resolved physical representation selected by Sec under a concrete `CompilationPlan`.

§ 4.2(2) Native layout may include target-dependent padding, alignment, pointer width, descriptor representation, and tag placement.

§ 4.2(3) Native layout is not a portable serialization format.

### § 4.3 Explicit layout

§ 4.3(1) Explicit layout is a user/platform/FFI contract constraining physical representation beyond ordinary native layout.

§ 4.3(2) Explicit layout contracts must be validated against target capabilities and semantic type validity.

§ 4.3(3) An impossible explicit layout contract is a compile-time error.

§ 4.3(4) This rulebook defines the semantics such contracts must preserve without locking all source syntax. For structs the source contracts are the MD-019 modifiers (§§ 27–29).

---

## § 5 Complete and incomplete layout

§ 5(1) A layout is complete when size, alignment, and all required representation facts are resolved for the intended use.

§ 5(2) A layout may remain incomplete while semantic analysis has insufficient target or generic-instantiation information.

§ 5(3) Incomplete layout is permitted only where no operation requires complete physical layout yet.

§ 5(4) By-value storage, field-offset queries, ABI materialization, raw memory access, and layout-sensitive lowering require complete layout.

§ 5(5) An incomplete type/layout must not be assigned guessed size/alignment.

§ 5(6) An `extern "C"` struct without a body never gets a complete layout in Sec (`rules/platform/ffi.md` § 17). Its layout is opaque: the type is known, its size and alignment do not exist, and no target or instantiation supplies them.

§ 5(7) The members of an `extern "C"` union overlap: each starts at byte 0 (`rules/platform/ffi.md` § 18). Its size is that of the largest member rounded up to the strictest member alignment, which is its alignment. Bytes that some member covers are not padding, and the union itself puts no validity condition on them.

§ 5(8) The bitfields of an `extern "C"` type are placed by the rule of the C ABI model (`rules/platform/abi.md` § 20). The layout records for each one its width, its first bit and the field whose bytes hold it. A bit that no named bitfield covers is padding. `byteOffset` and `minAlign` do not apply to a bitfield.

§ 5(9) A flexible-array member `c::flex[T]` has size 0 and the alignment of `T`. The struct gets the size and alignment that follow from that, so its first element may lie before the end of the struct (`rules/platform/ffi.md` § 22).

---

## § 6 Sized values

§ 6(1) A by-value materialized type must have finite target-representable size.

§ 6(2) Zero-sized types are sized.

§ 6(3) Runtime-sized backing storage does not make a descriptor value unsized.

§ 6(4) A bare owning dynamic array `T[]` is a sized descriptor value; its runtime-sized element backing is separate storage.

§ 6(5) A safe slice `ref T[]` or `ref mut T[]` is a sized non-owning descriptor/reference representation selected by the reference/layout model.

§ 6(6) Older wording describing bare `T[]` itself as unsized is non-canonical.

---

## § 7 Size

§ 7(1) `T.SizeOf` returns the byte size of the complete materialized representation of `T` for the active plan.

§ 7(2) Size excludes separate backing storage unless that storage is embedded in the value representation.

§ 7(3) Size includes required padding within the representation.

§ 7(4) Size computation must use checked arithmetic.

§ 7(5) A size that cannot be represented by the target/compiler layout model is a compile-time error.

§ 7(6) Size of a descriptor is the descriptor size, not the total storage reachable through it.

§ 7(7) The maximum byte extent of a materialized value under a plan is 2^(W−1) − 1 bytes, where W is the plan pointer width in bits. A size, offset or stride above it is the compile-time error of § 7(5). (Decided by the owner 2026-11-19.)

---

## § 8 Alignment

§ 8(1) Alignment is the placement constraint required for a materialized value of `T`.

§ 8(2) Native alignment is target/plan dependent unless a semantic or explicit contract constrains it.

§ 8(3) Aggregate alignment is derived from Sec layout rules and target capabilities.

§ 8(4) Alignment is not automatically equal to size.

§ 8(5) Alignment requests stricter than target support are rejected unless a target-defined mechanism provides them.

§ 8(6) Misaligned safe reference formation is invalid.

§ 8(7) Unsafe unaligned access requires explicit target-supported semantics; `unsafe` does not manufacture target support.

§ 8(8) (MD-095) Atomic storage alignment is distinct from the natural alignment of its carrier: a target may require a stronger minimum for atomic access, which is part of the canonical atomic storage layout (§ 47.6) and is not an ordinary source-visible field.

---

## § 9 Stride

§ 9(1) Stride is the byte distance between adjacent elements of an array-like materialized sequence.

§ 9(2) Fixed-array stride must satisfy element size/alignment and target layout rules.

§ 9(3) Stride may exceed element semantic data size because of padding/alignment.

§ 9(4) Raw-pointer `Offset(elements)` uses canonical `sizeof/stride` semantics required by the raw-pointer rule.

§ 9(5) A layout query for stride requires complete layout.

---

## § 10 Padding

§ 10(1) Padding is physical representation space not belonging to semantic stored fields/payload data.

§ 10(2) Padding bytes are not semantic values.

§ 10(3) Ordinary equality/hash/serialization must not treat unspecified padding contents as semantic data unless a canonical representation contract explicitly defines otherwise.

§ 10(4) Copy lowering may copy padding where representation-safe, but doing so must not make uninitialized padding observable through safe language semantics.

§ 10(5) FFI/export of padding-sensitive representations must prevent uninitialized-data leakage where required by the ABI/security contract.

§ 10(6) Explicit layout may constrain padding ranges.

---

## § 11 Field placement

§ 11(1) Materialized struct fields retain source declaration order under native Sec layout.

§ 11(2) Native layout may insert padding between or after fields.

§ 11(3) The compiler must resolve canonical field offsets before layout-sensitive lowering.

§ 11(4) A property is not stored instance layout unless its owning declaration rule explicitly defines backing storage.

§ 11(5) `impl` members do not add instance fields.

§ 11(6) Type-associated static storage is not part of instance layout.

---

## § 12 Fixed arrays

§ 12(1) `T[N]` is a fixed-size aggregate containing exactly `N` element slots.

§ 12(2) Fixed-array length is compile-time known.

§ 12(3) Zero-length fixed arrays are valid when the element type/layout rules permit the type.

§ 12(4) Fixed arrays contain no hidden pointer, length, capacity, or allocator field.

§ 12(5) Total size is computed from canonical element stride and count with checked arithmetic.

§ 12(6) Embedded fixed arrays follow enclosing storage placement and relocation.

---

## § 13 Struct layout

§ 13(1) Struct layout contains stored fields in declaration order.

§ 13(2) Field semantic identity is independent of physical offset.

§ 13(3) Native struct layout may add padding but must not reorder fields.

§ 13(4) Struct total alignment/size are resolved canonically for the plan.

§ 13(5) Nested structs use their resolved nested layouts.

§ 13(6) Direct recursive by-value struct cycles are invalid.

§ 13(7) Recursive indirection through reference/raw pointer/descriptor/owning dynamic storage does not itself create a by-value layout cycle.

---

## § 14 Enum layout

§ 14(1) A fieldless enum with a selected underlying scalar representation occupies that representation unless an explicit canonical rule requires more.

§ 14(2) Explicit enum values must be representable in the selected underlying type.

§ 14(3) Bit-backed enums use their canonical bit width and representation rules.

§ 14(3a) Outside a register layout (owner decision 2026-12-19), a bit-backed enum `enum E bit[N]` is stored in the smallest unsigned integer storage of 8, 16, 32, 64, 128 or 256 bits that holds `N` bits, with that storage's size and alignment. The value occupies the low `N` bits; every carrier bit above `N` is zero in a valid value. The valid bit patterns are therefore exactly `0 ..= 2^N - 1`, the complete open domain of the enum (`enums.md` § 10), not only its declared members. A register field keeps its own bit placement under the register layout rules.

§ 14(4) String-underlying enums are semantic enum values and do not imply that the enum is represented as a C integer.

§ 14(5) Layout of string-underlying or otherwise non-integer enum representations must follow the canonical enum/type representation contract.

§ 14(6) The backend must not silently force default enums to `i32` when Sec semantics/CompilationPlan require another representation.

---

## § 15 Tagged-union layout

§ 15(1) A tagged union requires representation for an active-variant discriminator and sufficient storage for the selected active payload.

§ 15(2) Variant semantic identity/order is declaration-defined.

§ 15(3) Native tag width/placement may be target/layout dependent.

§ 15(4) Payload storage size/alignment must accommodate every possible payload.

§ 15(5) Padding and inactive payload bytes are not semantic data.

§ 15(6) The compiler must not read inactive payload storage as another variant.

§ 15(7) Direct recursive by-value union layout is invalid.

§ 15(8) Niche/tag-elision optimization is permitted only when the language/reference/type contract proves every semantic invariant and representation-validity rule remains preserved.

§ 15(9) Native tagged-union layout (owner decision 2026-12-14, P24-22). Under the native layout contract the discriminator is the smallest `IntegerStorage(8)`, `IntegerStorage(16)` or `IntegerStorage(32)` that holds the variant count, the tag value of a variant is its declaration index (0-based), and the tag is placed first at offset 0. The payload area has the maximum size and the maximum alignment of all payloads (a variant without payload contributes size 0, alignment 1) and is placed at `AlignUp(tagSize, payloadAlign)`; every variant's payload starts at that offset. The union's alignment is `max(tagAlign, payloadAlign)` and its size `AlignUp(payloadOffset + payloadSize, alignment)`, using the ordinary native placement of § 47.3(2). A payload with several named fields is one anonymous native aggregate. No niche or tag-elision optimization is performed (§ 15(8) stays unused natively).

---

## § 16 Result and Option

§ 16(1) `Result[T,E]` and `Option[T]` are tagged/variant values whose physical representation may use canonical layout optimizations.

§ 16(2) Their semantic alternatives remain explicit even if physical tag representation is optimized.

§ 16(3) Layout optimization must not change matching, ownership, destruction, reference, or FFI semantics.

§ 16(4) A backend may not invent a niche optimization independently of Sec-resolved layout.

§ 16(5) Natively `Result[T,E]` is the tagged union `Ok(T)`, `Err(E)` and `Option[T]` the tagged union `Some(T)`, `None` under § 15(9): a 1-byte tag (Ok/Some = 0, Err/None = 1) followed by the payload area of `max(T,E)` resp. `T`. No niche optimization (owner decision 2026-12-14).

---

## § 17 Register layout

§ 17(1) Register declarations have exact semantic bit widths defined by register rules.

§ 17(2) Register bit fields are semantic hardware bit positions, not ordinary struct field offsets.

§ 17(3) Target-specific storage unit, alignment, access width, and endianness must be validated before physical hardware access.

§ 17(4) Active-high/active-low interpretation is not layout semantics.

§ 17(5) Addressed register storage uses platform hardware-access contracts in addition to layout.

§ 17(6) A detached `register[N]` value is stored in exactly the whole bytes that hold `N` bits, `ceil(N / 8)`, with alignment 1 (owner decision 2026-12-22: such values describe file headers and network packets, where the compiler may add no space). `register[24]` is 3 bytes. No padding is placed before, inside or after it; `register[N][M]` has stride `ceil(N / 8)`. A field after it is still placed at its own type's alignment (§ 47.3(2)).

§ 17(7) The bytes hold the complete `N`-bit value in the register's declared byte order (registers.md § 8). Without a declared byte order the byte order of the `CompilationPlan` applies.

§ 17(8) When `N` is not a multiple of 8 the unused high bits of the most-significant byte are zero in every valid value. Every pattern of the low `N` bits is valid.

---

## § 18 Scalar layout

§ 18(1) Fixed-width integer types have their semantic widths.

§ 18(2) `int` and `uint` use the canonical target/profile pointer-sized integer rule.

§ 18(3) Backend paths must not hardcode `int`/`uint` to a host or legacy width.

§ 18(4) `bool`, rune/character types, floats, decimal types, and other scalars use their canonical type representation rules.

§ 18(4a) Plain `float` uses the same canonical target/profile width fact as `int` and `uint`: float32 width on a 32-bit platform and float64 width on a 64-bit platform. The resolved scalar plan exposes that one platform width to layout and value-domain analysis so both agree; no independent float-width selector exists, and backends must not hardcode plain `float` to a host or legacy width (MD-014; `rules/corrections/applied/missing-decisions-md010-md014-correction-20261003.md` §§ 6.8–6.9, 6.21).

§ 18(5) Representation-validity constraints remain distinct from size.

---

## § 19 Decimal representation

§ 19(1) Canonical decimal representations are:

```text
decimal:
    { i64, i32 }

decimal128:
    { i128, i32 }
```

§ 19(2) Legacy direct LLVM representations that differ from the canonical representation are implementation debt, not alternative language semantics.

§ 19(3) Field placement/alignment within these composite scalar representations is resolved by Sec under the plan.

---

## § 20 String layout

§ 20(1) String semantic behavior is owned by string/core rules.

§ 20(2) The materialized string descriptor representation is selected by the canonical string/reference/layout model for the plan.

§ 20(3) A string descriptor does not include separate backing storage in `string.SizeOf`.

§ 20(4) Static literal storage, borrowed/view storage, and owning materialized storage may have different storage contracts without changing semantic string type identity where allowed.

§ 20(5) Layout must not assume every string owns heap storage.

§ 20(6) **Hosted string descriptor (owner decision 2026-12-11).** On the hosted plans (`hosted` target profile, any registered OS and pointer width), the string descriptor of § 20(2) is exactly two fields in this order: a data pointer to the first UTF-8 payload byte, then the payload byte count as an unsigned integer of the plan's index (pointer) width. `string.SizeOf` on the type is therefore two pointer-width words under the plan's alignment, and `value.SizeOf` (MD-058) is the second field.

§ 20(7) The hosted descriptor has no capacity, rune-count or ownership field. Static literals, views and materialized strings share this shape; a string never grows in place, copies share their backing (`rules/memory/copy_move.md` § 4.5) and runtime concatenation is one materialization (MD-004), so a capacity would be unusable on a string value. Ownership and lifetime of materialized backing follow the selected allocation context (§ 20(5); `rules/memory/allocation.md`), never a descriptor flag.

§ 20(8) The payload is not NUL-terminated and the data pointer is not a C string (`rules/platform/ffi.md`). An empty string has byte count zero; its data pointer is never read. Static literal payload is immutable, read-only static data with no runtime allocation. The descriptor of § 20(6)–(7) is also the descriptor of the `freestanding` and `rtos` plans (owner decision 2026-12-13), with the byte count at that plan's index width (for example 32 bits on Cortex-M, RISC-V32 and wasm32, 64 bits on wasm64); on those plans static literal payload is read-only static data (for example flash or rodata). A target profile not named here keeps § 20(2) plan selection until its plan records a descriptor.

§ 20(9) **StringView descriptor (owner decision 2026-12-15; `types.md` § 9.5(14)).** On the plans of § 20(6)–(8) a `StringView` is the same two-field shape as the string descriptor: `data`, the address of the view's first UTF-8 byte, then `byte_len`, the view's UTF-8 byte count at the plan's index width. Its rune count (`Len`) is computed, never stored. The shape is not an FFI/ABI-visible layout.

§ 20(10) **`UnitDimension` value.** A stored `UnitDimension` (`rules/types/units.md` § 18(8)–(11)) is three fields in this order: `axes`, the address of the canonical axis mapping in immutable static data, null for the dimensionless value; `byte_len`, that mapping's length as `uint64`; and `axis_count` as `uint64`. The mapping is spelled so that equal bytes mean equal dimensions, so equality never uses the address. The value owns nothing and needs no cleanup. The shape is not an FFI/ABI-visible layout.

---

## § 21 Collection descriptors

§ 21(1) Owning dynamic collection values are sized descriptors unless their canonical collection rule defines a different embedded representation.

§ 21(2) Descriptor layout includes only descriptor state physically stored in the value.

§ 21(3) Element backing storage is separate unless explicitly embedded.

§ 21(4) Capacity/length fields and pointer/reference representation are defined by the canonical collection/layout/profile model.

§ 21(5) Safe slice/view descriptors are non-owning and must preserve reference-model validity requirements.

§ 21(6) **Slice descriptor (owner decision 2026-12-15).** On the `hosted`, `freestanding` and `rtos` plans a safe slice `ref T[]`/`ref mut T[]` with proven validity is exactly two fields in this order: `data`, the address of the first element, then `len`, the element count as an unsigned integer of the plan's index (pointer) width. The dynamically checked, mixed-policy and stored forms are those of § 21(6a). There is no capacity, owner or byte-length field; a zero-length slice has `len` 0 and its `data` is never dereferenced. The element layout does not change the descriptor's size or alignment.

§ 21(6a) **Dynamic slice descriptor (owner decision 2026-12-30).** A slice that requires dynamic epoch validation is `data`, `len`, `domain`, `epoch`, in this order: `domain` is the address of the invalidation-domain record (§ 21(8)) and `epoch` the expected epoch at the plan's logical epoch width. No owner, capacity, byte length or element metadata is stored; shared and mutable authority do not change the shape, and a zero-length slice keeps its no-dereference meaning without discarding facts an operation requires. The domain and epoch belong to the slice and follow its subranges, copies, transfers, reborrows, projections and escapes; a new expected epoch is never fabricated from the current generation. Creating or converting a descriptor allocates nothing.

§ 21(7) **Owning dynamic-array descriptor (owner decision 2026-12-15).** On the same plans an owning dynamic array `T[]` (P18, move-only) is exactly four fields in this order: `data` (address of the first element of the separate backing, § 21(3)), `len` and `capacity` (unsigned integers of the plan's index width; `.Len` and `.Capacity` are distinct observations, MD-058), then `allocator`, the address of the allocation context that owns the backing. An empty array with no backing has `capacity` 0 and its `data` is never dereferenced.

§ 21(7a) **Dynamic list (2026-12-28).** On the same plans a dynamic `list[T]` has the descriptor of § 21(7). This is an implementation choice of the native layout contract, not source semantics (`collections.md` § 13.2): `list[T]` and `T[]` stay different types with no conversion between them. A bounded `list[T, Capacity]` has no representation here yet.

§ 21(8) **Arena value and domain record (owner decision 2026-12-19, MD-168).** On the `hosted`, `freestanding` and `rtos` plans an `Arena` value is exactly four fields in this order: `base` (the address of the first usable byte of its current backing), `cursor` (the next allocation offset from `base`) and `capacity` (the usable bytes from `base`), both unsigned integers of the plan's index width, then `allocator`, the address of the allocation context that owns or lent the backing. The ArenaDomain record is separate, stable storage at the start of the backing: exactly one field `epoch`, the current epoch as an unsigned integer of the plan's logical epoch width (`reference_model.md` §§ 33–34, MD-140). Its address is the domain identity that a dynamic reference's `domain` (§ 22(6)) and an `Owner`'s `domain` (§ 25(7)) hold. The record's size and alignment are Arena metadata that consume backing capacity (`arena.md` § 114A); `capacity` excludes it. Moving an Arena copies only the value and never moves the record (`arena.md` § 7(5)–(7)). A default Arena without backing (`arena.md` § 131(3)) has `capacity` 0, a `base` that is never dereferenced and no domain record until its first backing. The form is the same on all three plans; epoch metadata elimination stays governed by `arena.md` §§ 38(7), 105.

§ 21(8a) **Lent backing (compiler choice under § 21(8), 2026-12-27).** An Arena over a caller's buffer (`arena.md` § 10) has a null `allocator`: its backing is never grown or released. The domain record is placed at the first address of the buffer with the record's alignment, and `base` follows it directly, so the record and its alignment take at most 15 bytes of the buffer. A buffer without room for the record gives a valid Arena with `capacity` 0 and no domain record; its `allocator` is a compiler-owned marker, so that it is not mistaken for a default Arena that may acquire a first backing.

---

## § 22 Reference layout

§ 22(1) Source-level `ref T` and `ref mut T` semantics do not require one universal physical representation.

§ 22(2) A proven reference may lower to a machine address when all required guarantees are statically established.

§ 22(3) Profiles may require generation/epoch/capability/address-space metadata.

§ 22(4) Layout records must preserve the selected representation needed by reference semantics.

§ 22(5) Safe-reference layout is distinct from `RawPtr[T]` layout even where both happen to be one machine word on a target.

§ 22(6) **Reference representations (owner decision 2026-12-15).** A proven reference (§ 22(2)) is the machine data address alone. A reference whose validity is checked dynamically under the epoch model is exactly three fields in this order: `address` (the referent's data address), `domain` (the address of its invalidation-domain record) and `epoch` (the expected epoch as an unsigned integer of the plan's logical epoch width, 64 bits by default on 32- and 64-bit targets alike; `reference_model.md` §§ 33–34). The policy is selected per reference by the plan and proof facts, never by the source type; an unselected policy keeps the layout unsupported. The epoch is never narrowed to the pointer width.

**§ 22(7)** **Selected validity (owner decision 2026-12-30).** Where one physical value must
represent a proven or a dynamically checked reference or slice of the same type,
it uses the wide shape (`address`, `domain`, `epoch`, or `data`, `len`, `domain`,
`epoch`), with a null `domain` reserved for the proven alternative and `epoch`
then unused (it may be normalized to zero). A non-null `domain` is the actual
record of the selected alternative. A null domain says nothing about a null or
expired referent, `none`, an uninitialized holder or absent backing, and no
additional origin or policy tag exists. A moved or uninitialized holder is never
published as proven through the null domain.

**§ 22(8)** **Stored references (owner decision 2026-12-30).** A reference or safe slice
stored in a struct field, array or collection element, union payload (including
`Option` and `Result` payloads), nested aggregate or concrete specialization uses
the common wide shape, whatever the proof of a particular value. One concrete
nominal type has one layout per compatible CompilationPlan; size, alignment,
stride, offsets and ABI never depend on the values held. The layout grants no
right to store, copy, retain or escape a reference, and the aggregate stays
non-owning. A reference to the aggregate itself is a distinct reference that may
be compact when proven. Unused metadata may be optimized away only when layout,
ABI and behavior are unchanged; storing only proven values needs no runtime
generation support. The domain of a stored reference is its referent's domain,
never the holder's, and provenance is not reconstructed from addresses.

---

## § 23 RawPtr layout

§ 23(1) `RawPtr[T]` uses the selected target raw-pointer/address-space representation.

§ 23(2) Raw-pointer representation must preserve target pointer width and address-space semantics.

§ 23(3) Capability/tagged/non-flat targets may require richer raw-pointer representation than an integer.

§ 23(4) Layout must not derive safe-reference metadata from raw-pointer representation.

§ 23(5) In the default data address space `RawPtr[T]` is the plan's data address. In a plan-supplied address domain it is an unsigned integer of exactly that domain's address width when the plan records an alignment fact for it; otherwise the layout is unsupported. A domain address is never truncated or widened to the pointer width.

---

## § 23A Function value layout

§ 23A(1) A function value is `{code, environment}`: the data address of a function made for the callable type, then one word of the size and alignment of a data address. A named function type has the layout of its function type. The form belongs to the target plan and is not guaranteed by the source language (`rules/declarations/lambda-functions.md` § 38).

§ 23A(2) The code address is never null. The environment word is zero for a function without captures.

§ 23A(3) An environment holds the captures in source order, each at the lowest free offset that satisfies its own alignment (§ 8). A borrowed capture is stored as the address of its referent. The environment word holds the environment itself when the captures fit in it and no call of the closure changes them. Bytes that no capture fills are then zero.

§ 23A(4) Any other environment lies in the frame of the function that makes the closure, with the size and largest alignment of its captures, and the environment word is its address. This form requires proof that no use of the closure can outlive the scope that makes it, and, when calls change a capture, that no copy of the closure exists (`rules/declarations/lambda-functions.md` §§ 24, 25 and 27). The word alone does not tell the forms apart; only the closure's own code reads it.

§ 23A(5) A closure without that proof has no layout under this section, and neither has one that must run cleanup for a capture it owns. The compiler refuses it by name until another form is defined; it never allocates to make one.

§ 23A(6) The environment word is no pointer to the reader of a value. Debug information, comparison and foreign code must not dereference it.

**§ 23A(7)** Two callable values with the same physical representation may differ in copy classification. The representation never authorizes an implicit copy; independent mutable capture state and exactly-once cleanup follow the classification (`rules/declarations/lambda-functions.md` § 48).

---

## § 24 Zero-sized types

§ 24(1) Zero-sized types have size zero but remain semantic values/types.

§ 24(2) Zero-sized fields/elements must not create invalid overlapping semantic identity merely because they consume no bytes.

§ 24(3) The implementation may assign canonical addresses/offsets for zero-sized materialization only when alias/reference semantics remain valid.

§ 24(4) Arrays of zero-sized elements retain their semantic element count.

§ 24(5) Pointer/reference arithmetic over zero-sized element types requires a dedicated canonical rule and must not be inferred from division by zero or arbitrary address changes.

§ 24(6) A struct without stored fields has size 0 and alignment 1 under native layout. (Decided by the owner 2026-11-19.)

---

## § 25 Recursive layout

§ 25(1) Layout resolution uses a by-value dependency graph.

§ 25(2) A cycle containing only by-value containment with no indirection/storage boundary is invalid.

§ 25(3) Diagnostics must show the recursive layout path.

§ 25(4) Recursive types through reference/raw-pointer/owning dynamic indirection may be valid because the recursive payload is not embedded by value.

§ 25(5) Generic instantiation may introduce a cycle even when the generic declaration alone does not.

§ 25(6) **Amendment Owner (2026-12-01, Sec 0.1.1, `rules/memory/owner.md` §§ 2(2), 7(1)).** `Owner[T]` is an indirection/storage boundary in the by-value dependency graph: its carrier has a finite target-resolved layout independent of the inline layout of `T`, so `next: Owner[List[T]]` and `next: Option[Owner[Node[T]]]` break the cycle. No pointer size, field list, ABI or niche representation is promised. `PreparedOwner[T]` is likewise finite. A finite carrier does not prove that the payload can be constructed on a target.

§ 25(7) **Owner representation (owner decision 2026-12-15).** On the `hosted`, `freestanding` and `rtos` plans `Owner[T]` and `PreparedOwner[T]` are exactly two fields in this order: `address`, the non-null address of the payload (or reserved storage) in the Arena backing, then `domain`, the address of the owning ArenaDomain record. Owning storage still creates no stale-capable handle (`owner.md` § 4(4)); the stored domain does not by itself establish domain equality (`owner.md` § 4(3)). § 25(6) keeps the carrier finite for any `T`.

---

## § 26 Generic layout

§ 26(1) Generic layout is resolved for each concrete instantiation that requires physical layout.

§ 26(2) Layout cache keys must include concrete semantic type identity and relevant `CompilationPlan`.

§ 26(3) A generic type may remain layout-incomplete before instantiation.

§ 26(4) Constraints requiring sized/FFI-compatible/explicit-layout behavior must be checked after or through sufficient layout proof.

§ 26(5) Separate compilation may serialize validated layout requirements/summaries but must not trust stale incompatible cache data.

---

## § 27 Packing

§ 27(1) Packing is an explicit layout contract that reduces or removes ordinary padding/alignment placement.

§ 27(2) Sec 0.1 layout semantics define packing behavior but this rulebook does not lock a final source spelling unless another canonical declaration/attribute rule does so. For structs, `struct.md` § 15A defines the type-level `pack(N)` modifier (MD-019).

§ 27(3) Packing must not permit formation of an invalid aligned safe reference to a misaligned field.

§ 27(4) Access to packed/misaligned fields may require compiler-generated unaligned operations or explicit unsafe/platform operations where supported.

§ 27(5) Packing does not change semantic field identity/order.

§ 27(6) `pack(N)` caps the ordinary/natural field alignment used for placement at `N` bytes (`N` a compile-time positive power of two supported by the target). It does not erase an explicit field `minAlign`, a nested field type's own type-level `minAlign`, or the nested type's internal layout; these remain separate resolved facts and override the cap (MD-019 § 6).

---

## § 28 Explicit alignment

§ 28(1) An explicit alignment contract may raise or otherwise constrain alignment according to target rules.

§ 28(2) Requested alignment must be target-supported. On a target with a verified data layout (§ 47.2) every power of two up to the native-track code generator's documented maximum alignment of 2^32 bytes is supported for explicit `minAlign(N)` and `pack(N)`; the resulting sizes, offsets and strides remain bounded by the maximum byte extent of § 7(7). A target without verified layout facts supports no explicit alignment above its unresolved facts (owner decision 2026-12-15; whether another limit or a per-target platform fact is needed is investigated in MD-165).

§ 28(3) Explicit alignment affects placement/size but not semantic type compatibility by itself.

§ 28(4) Over-aligned allocation must use an allocation/storage provider capable of satisfying the resolved alignment.

§ 28(5) The struct source contract is `minAlign(N)` on a type or stored field (MD-019): a minimum in bytes, never an exact or lowered alignment; `N` is a compile-time positive power of two supported by the target. A type-level minimum applies to every object of the type, including nested placement; a field minimum applies to that field and may raise the aggregate's alignment and size. A syntactically valid `minAlign` is not proof that every allocator, Arena or foreign provider can satisfy it.

§ 28(6) Alignment precedence: a field's natural alignment may be capped by an enclosing `pack`; explicit field and nested-type minima stay in force; type-level `minAlign` bounds the enclosing struct from below; target/ABI constraints are additional requirements, never an override of explicit minima. Lowering consumes these resolved facts and never reconstructs their precedence.

§ 28(7) (MD-095) A verified atomic storage minimum is a target-mandated minimum under § 47.3(4): `pack(N)` cannot reduce it, and an explicit placement, `byteOffset`, external storage contract or other constraint that cannot satisfy it fails under the layout and capability rules instead of silently producing an unaligned atomic access or changing the explicit layout (§ 47.6(3)).

---

## § 29 Explicit field offsets

§ 29(1) Explicit field offsets constrain field placement.

§ 29(2) Offsets must not violate field size, required alignment unless explicitly permitted, total representation bounds, or overlap rules.

§ 29(3) Overlapping stored fields require a union/overlay representation explicitly defined by a canonical rule; ordinary structs must not accidentally overlap fields.

§ 29(4) Explicit offsets must be validated before FFI/hardware use.

§ 29(5) The struct source contract is `byteOffset(N)` on a stored field (MD-019): the field starts exactly `N` bytes from the start of the object; `N` is a compile-time nonnegative integer and need not be a power of two. It must satisfy the field's effective alignment from § 28(6); otherwise, or if the target cannot realize the placement, it is a compile-time error naming the requested and required placement.

---

## § 30 Endianness

§ 30(1) Target endianness is a `CompilationPlan` fact.

§ 30(2) Native integer/scalar layout follows target endianness where observable through low-level representation operations.

§ 30(3) Endianness is not ordinary semantic numeric value identity.

§ 30(4) Explicit endian representation contracts may constrain byte layout for FFI/protocol/hardware representations.

§ 30(5) Serialization/network order remains owned by serialization/protocol APIs unless an explicit layout contract is used.

§ 30(6) MD-019 introduces no struct or field endian modifier; struct byte order follows the resolved target and ABI, and `register[N]` keeps its own bit- and byte-order declarations.

---

## § 31 Representation validity

§ 31(1) A sized/aligned bit pattern is not automatically a valid value of `T`.

§ 31(2) Representation validity includes enum discriminants, union active state, bool/character/rune validity, named-type constraints where representation-relevant, safe-reference invariants, and other canonical type invariants.

§ 31(3) Raw/uninitialized storage must not become readable `T` until validity is established.

§ 31(4) Padding bytes are excluded from semantic validity unless an explicit contract says otherwise.

§ 31(5) Unsafe construction may accept proof obligations but cannot make a compiler-proven invalid representation valid.

---

## § 32 Initialization and padding

§ 32(1) Object initialization establishes semantic fields/payloads, not arbitrary semantic values in padding.

§ 32(2) Safe code must not observe uninitialized padding as semantic data.

§ 32(3) FFI/export/copy-to-byte-buffer operations must respect padding-leak rules of their owning contracts.

§ 32(4) Zero-initialization is valid for `T` only when `T`'s representation rules define the all-zero representation as valid.

§ 32(5) Semantic default initialization is not synonymous with zero-filled bytes.

---

## § 33 Layout compatibility

§ 33(1) Two types having equal size/alignment/field offsets does not make them safely interchangeable.

§ 33(2) Layout compatibility is a separate verified relation for a specific purpose such as FFI or explicit representation conversion.

§ 33(3) Compatibility must include representation validity, alignment, field/variant meaning, endianness, and relevant ABI/target rules.

§ 33(4) Native layout coincidence across compiler versions/targets is not a stability guarantee.

---

## § 34 Layout stability

§ 34(1) Layout stability describes the scope over which a representation is guaranteed not to change.

§ 34(2) Useful categories may include:

```text
NativeUnstable
TargetStable
ContractStable
```

§ 34(3) Exact internal names are implementation details.

§ 34(4) Native layout is not automatically stable across target, compiler version, profile, or ABI.

§ 34(5) FFI/on-disk/network/shared-memory contracts requiring stability must use an explicit canonical stable representation contract.

---

## § 35 Layout queries

§ 35(1) Canonical layout queries may include `SizeOf`, `AlignOf`, `StrideOf`, and `FieldOffset` when defined by compiler-known-member rules.

§ 35(2) A query requiring target-resolved layout must be evaluated under a concrete plan.

§ 35(3) Queries must fail at compile time when the requested layout is incomplete or unavailable.

§ 35(4) Layout queries do not make an otherwise unstable representation stable.

§ 35(5) `SizeOf` is not allocation size of reachable backing storage.

---

## § 36 FFI layout

§ 36(1) FFI-safe representation requires explicit ABI/layout compatibility with the foreign contract.

§ 36(2) Sec native layout must not be assumed C-compatible merely because sizes appear equal.

§ 36(3) Foreign struct/union/enum layout must be validated against the selected ABI.

§ 36(4) Foreign padding/alignment/packing/endianness requirements must be represented explicitly.

§ 36(5) FFI function ABI classification is owned by ABI rules and consumes resolved storage layout.

---

## § 37 Hardware/register layout

§ 37(1) Register declarations use semantic bit layout plus target storage/access rules.

§ 37(2) Fixed-address placement does not change type layout but constrains storage/access.

§ 37(3) MMIO exact access width may be stricter than ordinary layout load/store width choices.

§ 37(4) Register views/mappings must consume canonical resolved register layout and hardware access contracts.

---

## § 38 Semantic IR requirements

§ 38(1) Plan-resolved Semantic IR must retain or reference every resolved layout required for later lowering.

§ 38(2) Relevant facts include:

```text
semantic type identity
resolved physical layout identity
size
alignment
field identities
field offsets
padding ranges where required
array stride
union tag/payload rules
descriptor representation
reference representation
representation validity
explicit layout contracts
source locations for user layout requirements
layout stability class
```

§ 38(3) Target-independent Semantic IR may retain unresolved layout requirements until a concrete plan is available.

§ 38(4) Before layout-sensitive MLIR/backend lowering, every required concrete layout must be attached/referenced through the canonical resolved layout model.

§ 38(5) Semantic IR verification must reject contradictory/incomplete layout facts where complete layout is required.

---

## § 39 ResolvedLayout model

§ 39(1) The compiler must converge on one canonical resolved-layout representation or equivalent shared service.

§ 39(2) A resolved layout must represent at least:

```text
type identity
CompilationPlan identity
size
alignment
layout completeness
field layouts
array stride
union representation
padding where needed
representation validity
stability/contract provenance
```

§ 39(3) A resolved field layout must preserve semantic field identity independently of offset.

§ 39(4) MLIR/LLVM data-layout queries may assist target calculation but are not a second normative layout engine.

---

## § 40 Lowering

§ 40(1) Lowering consumes Sec-resolved layout.

§ 40(2) MLIR/LLVM must not silently reorder fields, change enum width, reinterpret `int`, choose incompatible union tags, or alter explicit contracts.

§ 40(3) Lowering must preserve target-correct size/alignment/stride/offset.

§ 40(4) Required unaligned operations must use target-supported lowering rather than forming invalid aligned references.

§ 40(5) Backend optimizations may change physical placement only when representation-observable and address-sensitive semantics are preserved.

§ 40(6) Layout-specific metadata must not be discarded before every consumer has an equivalent lower-level representation.

---

## § 41 Representation observability

§ 41(1) Ordinary safe Sec code should not depend on unspecified native padding or backend-only representation details.

§ 41(2) Representation becomes observable through explicit layout queries, FFI, raw/unsafe access, serialization adapters, hardware/register access, inline assembly, or another canonical low-level operation.

§ 41(3) Once representation is observable, the compiler must preserve the corresponding canonical contract.

§ 41(4) Optimizations may not rewrite observable representation beyond the contract.

---

## § 42 Diagnostics

§ 42(1) Layout diagnostics must identify the type, target/plan, unresolved or conflicting requirement, and relevant field/variant/recursive path.

§ 42(2) Diagnostics should distinguish semantic-type incompatibility from physical layout incompatibility.

§ 42(3) Explicit-layout diagnostics should state requested versus supported offset/alignment/size where known.

§ 42(4) Recursive-layout diagnostics should show the by-value cycle.

§ 42(5) Padding/representation diagnostics should use programmer-facing language rather than backend jargon.

---

## § 43 LSP and tooling

§ 43(1) LSP and `sec analyse` must consume the same resolved layout service/facts as compilation.

§ 43(2) Tooling may expose size, alignment, field offsets, stride, layout class/stability, target dependence, and explicit contract provenance.

§ 43(3) Tooling must not calculate independent approximate layout from syntax alone.

§ 43(4) Layout information shown without a resolved target must clearly identify target dependence or unresolved state.

§ 43(5) Incremental invalidation must include target/profile, type declaration, generic instantiation, representation attribute, ABI, and reference/descriptor representation changes.

---

## § 44 Required test families

§ 44(1) Scalar tests include fixed integers, `int`/`uint` target width, floats, decimals, bool/character validity, and pointer/reference representations.

§ 44(2) Aggregate tests include field order, padding, alignment, fixed arrays, zero-length arrays, structs, enums, unions, Result/Option, and descriptors.

§ 44(3) Recursive/generic tests include valid indirection recursion, rejected by-value cycles, instantiated generic layout, and cache separation across plans.

§ 44(4) Explicit-layout tests include packing, alignment, offsets, endianness, impossible contracts, and misaligned field-reference rejection.

§ 44(5) FFI/hardware tests include C-compatible representations, non-compatible native layout rejection, register widths, exact MMIO access requirements, and fixed-address separation from layout.

§ 44(6) Representation tests include invalid discriminants, uninitialized padding leakage, zero-init validity, and raw-to-value validation.

§ 44(7) IR/lowering tests include canonical `ResolvedLayout`, no backend field reordering, plan-sensitive `SizeOf`, target-correct stride, and layout metadata preservation.

§ 44(8) Tooling tests include compiler/LSP parity.

---

## § 45 Completion criteria

§ 45(1) Frontend layout support is complete when every concrete Sec 0.1 materialized type obtains one canonical plan-resolved layout where required.

§ 45(2) Aggregate support is complete when offsets, padding, alignment, array stride, union tags/payloads, descriptor layouts, and representation validity are canonical.

§ 45(3) Explicit-layout support is complete when every supported contract is parsed by its owning syntax rule, validated against target capabilities, and represented in resolved layout.

§ 45(4) FFI/platform support is complete when foreign ABI and hardware/register access consume the same resolved layout.

§ 45(5) Semantic IR/lowering support is complete when layout-sensitive backends consume canonical Sec layout rather than redefining it.

§ 45(6) Tooling support is complete when compiler, LSP, diagnostics, and analysis use one layout service/fact model.

---

## § 46 Core summary

§ 46(1) Layout describes physical representation of a materialized value.

§ 46(2) Layout is resolved under a concrete `CompilationPlan`.

§ 46(3) Sec distinguishes semantic, native, and explicit layout.

§ 46(4) Native struct fields retain declaration order; padding is not semantic data.

§ 46(5) Physical similarity never implies type compatibility.

§ 46(6) A bare `T[]` is a sized owning descriptor; runtime element backing is separate storage.

§ 46(7) Safe-reference and raw-pointer representations are profile/target facts but remain semantically distinct.

§ 46(8) Direct recursive by-value layout is invalid; generic layout is resolved per instantiation.

§ 46(9) Representation validity is separate from size/alignment.

§ 46(10) Sema/plan resolution establishes canonical layout; Semantic IR preserves it; MLIR/LLVM/backends implement it without becoming a competing source of language semantics.

## § 47 Canonical scalar storage and native placement (MD-141, MD-142)

Integrated 2026-11-20 from `rules/corrections/applied/MD-141-MD-142-scalar-and-aggregate-layout-normative-correction-2026-11-20-20261121.md`. §§ 7(7), 24(6) and the MD-019 rules of §§ 27–29 are unchanged.

### § 47.1 Scalar storage representations (MD-141)

§ 47.1(1) `bool` occupies 1 byte with valid stored values `0x00` (false) and `0x01` (true) only (`types.md` § 9.1(7)). `rune` occupies 4 bytes holding a Unicode scalar value in the target byte order (`types.md` § 9.4(9)). `byte` and `char` occupy 1 byte with all patterns valid. A fixed integer of N bits occupies N/8 bytes; `int`, `uint` and plain `float` use the plan width; `float32`/`float64` occupy 4/8 bytes.

§ 47.1(2) The scalar storage representations are `IntegerStorage(8, 16, 32, 64, 128, 256)` and `BinaryFloatStorage(32, 64)`. `bool`, `byte` and `char` use `IntegerStorage(8)`; `rune` uses `IntegerStorage(32)`; signed and unsigned integers of one width share a representation. Sharing a representation never merges the Sec types.

§ 47.1(2a) `c::long_double` is no Sec float. Where the C ABI gives it x87's 80-bit format or binary128, it occupies the storage of that ABI, 16 bytes aligned to 16, and the C ABI model supplies both facts (`rules/platform/ffi.md` § 5). The padding of the 80-bit format has unspecified content.

§ 47.1(3) Addressable native scalar storage is never silently bit-packed. A physical load or materialization may not create an invalid `bool`, `rune`, named scalar or enum.

### § 47.2 Target-derived scalar alignment (MD-141)

§ 47.2(1) The required alignment of each storage representation is a typed plan fact keyed by representation class and width, not by byte size: integer and binary-float storage of equal size are distinct facts. Every value is a positive power of two.

§ 47.2(2) The facts come from the selected target's verified data layout/ABI description or a validated compiler-maintained target description, with provenance. They are never derived from the compiler host, the byte width, the pointer width or an architecture-name heuristic.

§ 47.2(3) A missing fact makes every dependent layout incomplete with the target and representation named; a target known not to support a representation yields unsupported; contradictory facts are invalid. No fallback table is substituted.

§ 47.2(4) Each registered target is verified independently; equal pointer widths do not authorize sharing alignments. The facts, the target layout identity and the compiler layout revision are part of the layout cache key.

### § 47.3 Native aggregate alignment and field placement (MD-142)

§ 47.3(1) An ordinary nonempty struct has alignment `max(1, A[0], ..., A[n−1])` of its fields' effective placement alignments. A verified target minimum or a type-level `minAlign` may raise it; a target maximum is a capability check and never lowers it.

§ 47.3(2) Fields are placed in declaration order: with `C = 0` and `A = 1`, for each field `Offset[i] = AlignUp(C, A[i])`, `C = Offset[i] + Size[i]`, `A = max(A, A[i])`; the size is `AlignUp(C, A)`. Bytes between fields are interior padding and bytes after the last field are tail padding; padding is not semantic data.

§ 47.3(3) A zero-sized field occupies no bytes and may share an offset with other fields; it keeps its field identity and proves no aliasing. A struct whose fields are all zero-sized follows § 47.3(2); the fieldless struct keeps § 24(6).

§ 47.3(4) For each field the effective placement alignment is the field type's alignment, capped by the enclosing `pack(N)` for its natural part, raised by field- and type-level `minAlign` and by verified target requirements; a cap never lowers an explicit or target-mandated minimum. `byteOffset(N)` overrides the computed offset under MD-019; the cursor then continues from the largest extent placed so far.

§ 47.3(5) All arithmetic is exact and checked against the maximum byte extent of § 7(7).

### § 47.4 Fixed arrays and decimal carriers (MD-142)

§ 47.4(1) `T[N]` has the element alignment, stride `AlignUp(Size(T), Align(T))` (zero when `Size(T) == 0`) and size `N × stride`, raised to a positively established array minimum when one exists; `N == 0` has size zero. A zero stride authorizes no pointer arithmetic or address-identity claim.

§ 47.4(2) `decimal` and `decimal128` place their fields `coefficient: i64|i128` then `scale: i32` with § 47.3(2); size, padding and alignment come from the target's integer storage facts, never from a packed 12- or 20-byte record. The fields are a layout fact, not a public struct or a C ABI equivalence.

### § 47.5 One layout authority

§ 47.5(1) Sema, Semantic IR, LSP and MLIR lowering consume the same canonical layout service. Only a complete layout satisfies layout-sensitive emission; an unresolved scalar keeps every dependent layout incomplete. Lowering preserves every recorded offset, alignment and stride.

### § 47.6 Atomic storage layout (MD-095)

Integrated 2026-11-24 from `rules/corrections/applied/MD-095-atomic-capability-requirements-correction-2026-11-24-20261124.md` (owner-approved; `rules/concurrency/atomics.md` § 37A(7)).

§ 47.6(1) The canonical layout service is the sole authority for the size, alignment, placement and stride of atomic storage; it consumes the selected frozen plan, including `ResolvedScalarPlan`, the verified target layout and the typed scalar alignment facts of § 47.2. Atomic analysis implements no second layout calculator.

§ 47.6(2) The source carrier's size and natural alignment are distinct from the atomic object's effective storage alignment. A verified target atomic minimum raises the latter and is a target requirement under § 47.3(4). It is provided automatically for valid native storage: standalone values, statics, aggregate fields, array elements (every element's stride and placement satisfy it) and storage from approved allocation mechanisms. It is never selected by processor word size alone.

§ 47.6(3) An enclosing `pack(N)` cannot reduce the atomic minimum. An explicit offset, placement, external storage contract or other layout constraint that cannot satisfy it is rejected; the programmer's explicit layout is never silently changed and no unaligned atomic access is produced.

§ 47.6(4) A capability request names the access extent (the atomic value's size) and the guaranteed alignment of the accessed storage after canonical placement and target requirements. A separate complete layout describes `Atomic[T]` itself, including target-required private storage and placement constraints; aggregate padding and wrapper size are never the access extent.

§ 47.6(5) The atomic storage requirements of a target producer are resolved before the final concrete operation-capability query. An object's alignment is never inferred from whichever method is used first, and a published layout is never changed after operation selection; every implementation used on one object is compatible with that object's single canonical storage contract.

§ 47.6(6) A missing size, alignment or representation fact makes the dependent layout incomplete, keeping the missing fact and its provenance; it is never a usable zero or a guess from width, architecture name or host alignment. Contradictory facts are invalid and proven unsupported representations stay unsupported. Layout-sensitive executable lowering requires a complete layout. `atomic.Fence` has no carrier, size or alignment.

## Debug-information integration

Debuggers may consume resolved physical representation metadata while
presenting canonical Sec source types according to
`rules/compiler/debug_information.md`. Doing so does not make private or
internal layout a stable public source ABI unless this rulebook already grants
that guarantee.
