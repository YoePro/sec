# Collections

**Created:** 2026-08-11  
**Last updated:** 2027-01-01 (element writes into constrained collections); 2026-12-30 (slice descriptor and validity); 2026-12-28 (§ 3.1 `len` receiver families); 2026-12-03 (§§ 8.3–8.4 fallible element replacement, MD-124); 2026-12-01 (§§ 5.6b, 15.1A set literals and protected collection literals, MD-137, Sec 0.1.1); 2026-11-30 (§ 6.7A transactional element ownership, MD-135); 2026-11-08 (§ 14.4 missing-key failure: panic, or IndexError.OutOfBounds under try); 2026-10-19 (P16-04 canonical slice normalization, failure and classification synchronization)
**Document revision:** 1  
**Language version:** Sec 0.1  
**Status:** Draft for Sec 0.1

## Purpose

This rulebook defines Sec collection semantics for:

```text
T[N]
T[]
ref T[]
ref mut T[]

list[T]
list[T, Capacity]

map[K, V]
map[K, V, Capacity]

set[T]
set[T, Capacity]
```

It replaces the collection semantics previously split between:

```text
arrays-slices.txt
collections-shaped-types.md
```

Shaped-value semantics belong to `shaped-types.md`.

This rulebook preserves still-valid array and slice semantics from
`arrays-slices.txt` and synchronizes them with later Sec 0.1 decisions,
including P14-P18 Semantic IR/MLIR work.

Implementation status does not belong in this rulebook.

---

# 1. Collection design principles

Sec has a small first-class collection set whose semantics benefit materially
from compiler knowledge.

The collection hierarchy is intentionally simple:

```text
T[N]
    fixed-size owning contiguous sequence

T[]
    basic dynamic owning contiguous sequence

ref T[]
ref mut T[]
    borrowed contiguous sequence views

list[T]
    richer dynamic ordered contiguous collection

map[K, V]
    associative key/value collection

set[T]
    associative unique-value collection
```

`T[]` is deliberately useful without becoming a complete high-level collection
framework.

`list[T]` is the richer ordered collection.

More specialized data structures belong in libraries, for example:

```text
LinkedList[T]
OrderedMap[K, V]
OrderedSet[T]
```

The standard library may provide free generic algorithms over collection
interfaces or accepted collection categories.

The standard library does not gain privileged permission to add arbitrary
members to compiler-owned fundamental collection types.

Compiler-owned public members are defined by the language/compiler-known core
surface.

---

# 2. Compiler-known collection type constructors

The following lowercase constructors are compiler-known and require no import:

```text
list
map
set
```

Arrays and slices use language type syntax rather than named constructors:

```text
T[N]
T[]
ref T[]
ref mut T[]
```

Compiler-known collection names are not standard-library aliases.

---

# 3. Shared collection properties

Collection state that is naturally observed rather than executed is exposed as
a property, not a method.

The canonical property spelling uses an initial uppercase letter.

Do not use legacy spellings such as:

```text
.len
.ptr
IsEmpty()
```

when the canonical property is:

```text
.Len
.Ptr
.IsEmpty
```

## 3.1 `Len`

`Len` is a read-only property.

For all collections and slices in this rulebook:

```text
Len means logical element or entry count.
Len never means payload size in bytes.
```

`Len`, `Capacity`, and value-form `SizeOf` are different observations (MD-058,
2026-10-12, `rules/corrections/applied/md058-collection-capacity-reservation-correction-20261012.md`):

| Category | `.Len` | `.Capacity` | Instance `.SizeOf` |
|---|---|---|---|
| `string` | Unicode scalar count | not provided | encoded UTF-8 payload bytes |
| `byte[]`, `char[]`, `rune[]` | element count | not public (§ 6.3) | represented element payload bytes |
| `list[T]` | element count | available element capacity | initialized element payload bytes |
| `map[K, V]` | entry count | available entry capacity | no payload `SizeOf` contract |
| `set[T]` | distinct element count | available entry capacity | no payload `SizeOf` contract |
| bounded `list`, `map`, `set` | live entry count | declared maximum entry count | existing representation rules |

No public `ByteLen`, `RuneLen`, or `CharLen` alias exists: `.SizeOf` is the
encoded byte count of a string and `.Len` its scalar count.

The result type is:

```text
uint
```

Examples:

```sec
values.Len
view.Len
users.Len
activeUsers.Len
```

For `T[N]`, `Len` is the compile-time constant `N`.

For `T[]`, `ref T[]`, `ref mut T[]`, and `list[T]`, `Len` is the current
number of live logical elements.

For `map[K, V]`, `Len` is the current number of stored entries.

For `set[T]`, `Len` is the current number of stored unique values.

The compiler-known global:

```sec
len(value)
```

is defined for strings, fixed and owning arrays, shared or mutable slices,
`list`, `map` and `set`, including bounded forms
(`rules/library/core-library.md` § 1.4). `len(value)` and `value.Len` describe
the same logical count and both have type `uint` (MD-074/MD-088, 2026-10-17);
there is no signed `len` and no conversion inside it. Signed offset arithmetic
uses an explicit checked conversion.

## 3.2 `IsEmpty`

`IsEmpty` is a read-only `bool` property.

It is equivalent to:

```text
Len == 0
```

but is exposed as a direct semantic observation.

Examples:

```sec
if values.IsEmpty {
    return
}
```

For `T[N]`, `IsEmpty` is compile-time constant.

## 3.3 `Ptr`

`Ptr` is a read-only unsafe property only for collection/view types whose
source contract guarantees contiguous addressable element storage.

In this rulebook it is available on:

```text
T[N]
T[]
ref T[]
ref mut T[]
list[T]
```

It is not available on:

```text
map[K, V]
set[T]
```

`Ptr` does not:

```text
transfer ownership
extend lifetime
pin storage
prevent later invalidation
make a safe reference
make an FFI descriptor stable
```

The result is governed by the raw-pointer and FFI rules.

A pointer obtained from relocatable storage becomes invalid when the owning
storage transition invalidates that backing incarnation.

For an empty sequence, the pointer value is implementation-defined within the
raw-pointer rules and must not be dereferenced.

## 3.4 Instance `SizeOf`

For contiguous sequence instances in this rulebook:

```text
value.SizeOf
```

is a read-only `uint` property describing the byte extent of the represented
logical payload.

It is not the descriptor size, the allocated capacity, allocator metadata, or
reserved but uninitialized slots.

Conceptually:

```text
payload byte size = Len * element layout stride
```

For a `string` value, `SizeOf` is the number of encoded UTF-8 payload bytes,
without a terminating NUL, unused capacity, descriptor, or allocation header,
while `Len` counts Unicode scalars (MD-058):

```sec
let text := "Hej π"

// text.Len    == 5
// text.SizeOf == 6
```

`map` and `set` are not contiguous logical payloads; their `Capacity` gives
them no `Ptr` and no `Len * entry stride` payload size.

The multiplication is not revalidated as an ordinary runtime arithmetic
expression when observing an already valid collection value. Storage creation,
growth, layout, and slicing must already have established a representable
payload extent.

Examples:

```sec
let values: int32[10]

values.Len       // 10
values.SizeOf    // payload byte extent
```

For a dynamic array or slice:

```sec
buffer.Ptr
buffer.SizeOf
```

form the ordinary explicit pointer/byte-count pair used by many FFI wrappers.

Associated type layout remains a different query:

```sec
T.SizeOf
```

Those forms describe the physical layout size of one value/type `T` according
to the layout rulebook.

The exact general `SizeOf` rules are owned by
`compiler_known_members.md`.

---

# 4. `ToString`

Collection types may expose:

```sec
value.ToString()
value.ToString(format)
```

according to the common Sec formatting and compiler-known-member rules.

This rulebook does not define the general formatting grammar.

For ordinary array/slice collection values, the no-argument representation is
type-oriented rather than an implicit dump of all data.

Canonical examples:

```text
int[4].ToString()      -> "int[4]"
int[].ToString()       -> "int[]"
ref int[].ToString()   -> "ref int[]"
```

Exact `char[]` and `rune[]` sequence conversions are intentional special cases
defined by the compiler-known string conversion rules: their no-argument
`ToString()` materializes the represented text. Rune sequences encode scalar
values and may therefore emit multiple bytes per element. Byte sequences are
not decoded: their text is the type, such as `byte[]`
(`compiler_known_members.md` § 59(6)).

A data-revealing formatting overload must borrow rather than consume the
sequence.

The common formatting rulebook owns the exact format strings and overload set.

---

# 5. Fixed arrays `T[N]`

## 5.1 Type syntax and identity

A fixed-size array uses postfix syntax:

```sec
T[N]
```

Examples:

```sec
byte[256]
int[4]
Packet[32]
```

`N` is the number of elements.

Array length is part of type identity.

These are distinct:

```text
int[4]
int[5]
uint[4]
```

`N` must be a non-negative compile-time integer representable by `uint`.

The compiler must reject:

```text
negative lengths
non-integer lengths
runtime-dependent lengths
constant-evaluation overflow
lengths not representable by uint
total layouts exceeding target layout limits
```

Zero-length arrays are valid.

## 5.2 Layout

A fixed array owns `N` contiguous elements of `T`.

The fixed array itself contains no hidden runtime:

```text
pointer
length field
capacity field
allocator identity
```

Its length comes from the type.

`T` must be sized.

The complete layout uses checked layout arithmetic.

## 5.3 Nested arrays

Postfix dimensions are written from outermost to innermost.

```sec
int[3][4]
```

means three outer elements, each of type:

```text
int[4]
```

Every dimension participates in type identity and layout checking.

## 5.4 Default construction

A mutable fixed array may omit its initializer only when every element can be
validly default-constructed.

Example:

```sec
let mut values: int[4]
```

constructs four valid default `int` elements.

A zero-length array is defaultable without constructing an element.

Partial undefined element storage must never become a readable safe array.

Construction of non-trivial elements tracks cleanup for any already initialized
prefix if later construction fails.

An immutable array requires an initializer.

## 5.5 Array literals

Array literal syntax:

```sec
[expression, expression, expression]
```

A trailing comma is allowed.

Target context provides element type and required length:

```sec
let values: byte[3] := [1, 2, 3]
let percentages: Percent[2] := [10, 20]
```

When no target type exists, the compiler may infer `T[N]` when:

```text
the literal contains at least one element
every element resolves to the same type
N equals the number of values the literal contributes
```

A plain element contributes one value, a spread its source length, and a range
segment its value count (§ 5.6a).

Example:

```sec
let values := [10, 20, 30]
```

infers:

```text
int[3]
```

An empty literal requires target context:

```sec
let empty: int[0] := []
```

## 5.6 Spread in fixed-array literals

Spread is valid according to the canonical spread rules.

Example shape:

```sec
let all: int[6] := [1, ...middle, 6]
```

Multiple fixed-array spreads are allowed when the total result length is
compile-time known and exactly matches the target array length.

Spread does not create dynamic-length fixed arrays.

## 5.6a Range segments in array literals

An array literal element may be a range segment:

```sec
let lower := [224r..246r, 248r..255r, 257r..383r]
let digits: uint8[13] := [0..<10, 42, 7..8]
```

A segment `lower..upper` contributes every value from `lower` through `upper`
in ascending order; `lower..<upper` excludes `upper`. Consecutive values are
consecutive integers, or for `rune` consecutive Unicode scalar values.

Rules (user decision 2026-10-05):

- both bounds are required and are compile-time constants, so the literal's
  length is compile-time known;
- the element type is the target element type when one exists, otherwise the
  bounds' common type, and it must be a built-in integer type or `rune` without
  contracts;
- each bound must be representable in the element type;
- a segment whose lower bound exceeds its upper bound is invalid; an exclusive
  segment with equal bounds contributes no values;
- a `rune` segment must not cover any surrogate code point `U+D800..U+DFFF`;
- range segments build fixed arrays `T[N]`; owning dynamic-array literals are
  not defined in Sec 0.1, so a segment cannot initialize `T[]` — use `Append`
  (§ 6.7).

A range segment is one source entry: the compiler represents it compactly and
does not expand it into one entry per value.

## 5.6b Protected array literals (Sec 0.1.1, MD-137)

**Amendment MD-137 (2026-12-01, `rules/corrections/applied/MD-137-set-literals-channel-capabilities-v0.1.1-correction-2026-11-24-20261201.md` § 6).** An array literal may be the direct operand of `try` (`rules/errors/errorhandling.md` § 9). `try` changes neither the inferred type nor the extent rules of §§ 5.1–5.6a: `try [1, 2, 3]` is `int[3]`, `let typed: byte[3] := try [1, 2, 3]` and `let empty: int[0] := try []` keep their contextual types, and `try []` without an expected type is still invalid. No dynamic array, heap storage, ownership conversion or array error type follows from `try`. Static invalidity (extent mismatch, invalid range segment, incompatible element, forbidden ownership operation) is a compile-time error with or without `try`. Fallible element expressions keep their own short-circuit and error channel. Owning dynamic-array population literals remain undefined.

## 5.7 Fixed-array public surface

Read-only properties:

```text
Len
IsEmpty
Ptr
SizeOf
```

Compiler-known methods may include:

```text
ToString()
ToString(format)
```

There is no required:

```text
AsSlice()
AsMutableSlice()
Slice()
First()
Last()
```

Slice creation uses explicit `ref` or `ref mut` syntax.

Indexing, slicing, iteration, and equality are language operations rather than
methods.

---

# 6. Owning dynamic arrays `T[]`

## 6.1 Meaning

A dynamically sized owning array uses:

```sec
T[]
```

It is a first-class owning value type.

It is distinct from:

```text
T[N]
ref T[]
ref mut T[]
list[T]
```

Its length is runtime state and is not part of type identity.

Every `T[]` is:

```text
MoveOnly
non-trivially destructible
owning its live logical elements
```

regardless of whether `T` itself is copyable.

Ordinary assignment, parameter transfer, return, and aggregate transfer do not
implicitly deep-copy `T[]`.

## 6.2 Empty default

A mutable `T[]` may use the canonical empty default.

The empty default has:

```text
Len = 0
internal capacity = 0
backing storage = none
allocation = none
live elements = none
```

It is valid independently of whether `T` is defaultable.

Example:

```sec
let mut values: int[]
```

is an initialized empty owner.

An immutable declaration still requires an initializer.

## 6.3 Internal capacity

A dynamic array may maintain compiler/internal capacity.

Capacity is not public source state.

Do not expose:

```text
Capacity
capacity
Reserve
Resize
```

as part of the Sec 0.1 dynamic-array API.

Exact growth factor and allocator over-allocation are not source semantics.

The fundamental invariant is:

```text
0 <= Len <= internal capacity
live initialized elements = [0, Len)
capacity-only slots contain no live T
```

## 6.4 Allocation and growth

A non-empty operation that requires new backing storage is allocation-capable.

It must have a resolved allocation context before backend lowering.

No hidden global heap is assumed.

Growth is transactional.

On growth failure:

```text
the original array remains valid
Len is unchanged
all existing live elements remain owned by the original array
no new backing becomes observable
```

Internal allocator failures remain `AllocationError` at the allocation layer.

The public collection operation maps resource/growth failure to the
collection-facing failure type defined in this rulebook.

## 6.5 Storage identity and invalidation

Direct references and slices derived from `T[]` depend on the current backing
incarnation.

Ordinary element mutation in place does not invalidate backing identity.

A backing relocation may:

```text
advance the storage epoch
or
replace the backing domain
```

according to the storage/reference rules.

A structural mutation that may invalidate an active direct dependency is
illegal while a conflicting reference or slice is live.

No runtime borrow checker is introduced.

## 6.6 Dynamic-array public surface

Read-only properties:

```text
Len
IsEmpty
Ptr
SizeOf
```

Methods:

```text
ToString()
ToString(format)

Append(value)
Clear()
RemoveAt(index)
```

No required methods:

```text
Push()
Reserve()
Resize()
Capacity()
AsSlice()
AsMutableSlice()
Slice()
First()
Last()
```

`Push` is not an alias for `Append`.

## 6.7 `Append`

Canonical semantic signature:

```text
Append(value) -> Result[void, CollectionError]
```

`Append(value)` appends one element at logical index:

```text
Len
```

and increases `Len` by one only after successful element transfer and any
required growth.

The operation may require allocation.

Source-level failure uses:

```text
CollectionError
```

Examples:

```sec
try values.Append(value)
```

or a local handler:

```sec
try values.Append(value) {
    Err(error) => Handle(error)
}
```

`Append` also accepts a range segment (§ 5.6a) and appends its values in
ascending order:

```sec
try values.Append(0r..127r)
```

The segment follows the § 5.6a rules for the array's element type. The
operation is all or nothing: on failure no value of the segment is appended.
`list[T]`, `Fill`, and other collection operations do not accept a range.

`Append` must be atomic with respect to collection validity.

The element is not lost on allocation failure: § 6.7A defines what that
means for ownership.

A structural growth that relocates backing follows the ordinary reference/slice
invalidation rules.

## 6.7A Transactional element ownership (MD-135)

Integrated 2026-11-30 from `rules/corrections/applied/MD-135-transactional-collection-ownership-correction-2026-11-30-20261130.md` (owner approved 2026-11-30). The correction holds the full text and conformance cases T01–T66; this section is its owning summary.

**§ 6.7A(1)** A compiler-known transactional collection insertion commits a pending destructive transfer from a reusable source Place only when the operation actually accepts the value into the collection; `Ok` alone does not establish acceptance. A structural or resource failure, and a normal non-insertion such as `Ok(false)`, cancel the pending transfer: the source stays owned and available, is not destroyed, and is never rebuilt from an error payload. `CollectionError` and every public result type are unchanged; no restoration payload, wrapper error, source marker, overload or grammar is added. Ordinary functions still commit consuming arguments at call entry (`ownership.md` § 14), and the transaction is identified by the canonical operation identity, never by a method name or result type.

**§ 6.7A(2)** Preparation resolves receiver, argument modes, conversions, ownership, mutation authority and allocation in the existing evaluation order and reserves a destructively transferred reusable source (`ownership.md` §§ 14.1–14.3) without consuming it; the reservation forbids conflicting access. No fallible preparation (position, membership, size arithmetic, capacity, allocation, growth) may irreversibly consume a reserved source. Acceptance commits the transfer exactly once inside the operation: the source becomes `Unavailable` and the collection owns the element and its cleanup. Without acceptance, reservations are cancelled, temporary loans end, provisional resources are cleaned under their real policies, and the collection keeps its prior state. The transaction is semantic and needs no rollback runtime; it is not concurrent atomicity.

**§ 6.7A(3)** For `Append(value) -> Result[void, CollectionError]` on `T[]`, including move-only and non-trivially destructible `T`: `Ok()` means exactly one new element is live at the previous `Len` and a directly moved source is unavailable; `Err` means nothing was appended, `Len`, elements, backing identity and logical capacity are unchanged, an uncommitted growth publishes no new backing or epoch, and the moved source stays available (it is neither destroyed nor duplicated). A fresh temporary is accepted on success and otherwise receives ordinary full-expression cleanup exactly once. The same holds with or without growth; proven infallibility may remove the failure path but never changes the result type. Range Append stays all or nothing (§§ 5.6a, 6.7).

**§ 6.7A(4)** An independently completed transfer (a nested call, closure or aggregate construction consuming a source while evaluating the operands) is not rolled back by a later collection failure; its produced temporary is cleaned if not accepted. A later operand or preparation failure cancels only this operation's pending transfers and keeps its own failure channel. No panic is caught.

**§ 6.7A(5)** On the operation's own result edges a directly reserved, initially available reusable source is Unavailable after acceptance and Available after normal non-acceptance or failure. Successful `try` of `Append` leaves it unavailable on the continuation, the Append's own `Err` handler sees it available, and on propagated error it is cleaned by ordinary scope cleanup. `try` unwraps `Ok(false)` like `Ok(true)`, so for a boolean insertion only an established relation to the returned boolean refines the source. Joins use `ConditionallyAvailable` (`ownership.md` §§ 20–21); a stored, copied or discarded result neither commits nor cancels the transfer, and unproven correlations stay conservative. Cleanup follows actual ownership exactly once per path.

**§ 6.7A(6)** The same acceptance rule applies to `list.Append`, `list.Insert` (`Ok(true)` accepts, `Ok(false)` for an invalid position and `Err` do not), `set.Add` (`Ok(true)` accepts; a duplicate is `Ok(false)`, not an error, and never replaces or destroys the stored element) and the value transfer of map indexed upsert (`try users[id] <- user`: acceptance is the committed insertion or replacement; on pre-commit failure the value source stays owned and the entry is unchanged). Map key ownership modes, removal, sorting, set algebra, user methods, ordinary assignments and collection literals are outside this decision.

**§ 6.7A(7)** Sema publishes the operation identity, destination, source Place and transfer mode, acceptance condition and per-edge ownership facts through the existing pending-reservation model (no second availability analysis); Semantic IR keeps the prepared source or temporary, conditional transfer, success/failure edges, live count, cleanup obligations and backing plan (`semantic_ir.md` § 127). A destructive source becomes an owned operand only at the verified commit boundary: `dynamic-array.append-prepared` is an acceptance-side primitive and never receives a source consumed before a fallible growth. Verification rejects a path that consumes a reusable source before failure, leaves an accepted source available, publishes a failed backing or `Len`, loses a temporary cleanup or duplicates an owner. Diagnostics reuse the existing missing-move, borrow, unavailable and conditionally-available identities. Arena-backed arrays keep their provider reclamation contract (`destruction.md` § 17.3).

## 6.8 `Clear`

`Clear()`:

```text
destroys every live element
uses reverse logical index destruction
sets Len to 0
retains reusable backing storage when present
does not allocate
does not expose capacity
```

Example:

```sec
values.Clear()
```

`Clear()` is infallible under ordinary destruction rules.

## 6.9 `RemoveAt`

Canonical semantic signature:

```text
RemoveAt(index) -> Option[T]
```

The index accepts the same integer index categories as ordinary `[]` indexing:

```text
signed integer index
unsigned integer index
compatible named integer index
```

Negative signed indexes are unsuccessful.

An invalid index does not produce an Error.

It returns:

```text
None
```

A valid index:

```text
moves the removed T out
shifts every later live element one logical slot to the left
decrements Len by one
leaves the former last slot uninitialized
does not default-construct a replacement
does not allocate
returns Some(removed)
```

Example:

```sec
let removed := values.RemoveAt(index)
```

Ignoring the returned `Option[T]` follows normal discard/destruction semantics.

`RemoveAt` never leaves a readable hole in `[0, Len)`.

For:

```text
[A B C D E F G H]
```

removing index `5` produces:

```text
[A B C D E G H]
```

and returns `Some(F)`.

This order-preserving compaction is intentionally O(number of later elements).

`T[]` is not a sparse collection.

---

# 7. Slices

## 7.1 Slice types

A slice is a non-owning borrowed view of contiguous initialized elements.

Canonical source types:

```sec
ref T[]
ref mut T[]
```

A slice:

```text
does not own elements
does not own capacity
does not choose an allocator
does not deallocate backing storage
does not implicitly copy elements
```

Its physical representation is compiler-defined and is not an FFI-stable
struct layout.

`ref T[]` is a copyable shared bounded reference (CopyTrivial); `ref mut T[]`
is an exclusive bounded reference (MoveOnly). Copy and move transfer only the
reference value, never elements. Both are trivially destructible: ending a
slice borrow destroys neither elements nor backing storage. Owning `T[]`
remains a different semantic category. Slice `==` and `!=` are invalid in
Sec 0.1; neither content equality nor descriptor/range identity is introduced.


## 7.2 Slice sources

A slice may borrow any source that guarantees a contiguous, unit-stride,
initialized element range of exact element type `T` and whose lifetime and
relocation rules can preserve the borrow.

Canonical Sec 0.1 sources include:

```text
T[N]
T[]
list[T]
ref T[]
ref mut T[]
```

A slice is not a general view over:

```text
map[K, V]
set[T]
```

Shaped views use `tensor_view` and the shaped-type rules where appropriate.

## 7.3 Explicit slice creation

Slice creation is explicit.

Shared:

```sec
let view := ref values[..]
```

Mutable:

```sec
let writable := ref mut values[..]
```

Subrange:

```sec
let middle := ref values[1..<4]
let inclusive := ref values[1..3]
```

There is no required `AsSlice()` or `Slice()` method.

A shared borrow `ref values` of a whole owning dynamic array `T[]` is a slice over
every element, exactly like `ref values[..]`: its type is written `ref T[]`, the
slice type itself (owner decision 2026-12-28). The borrow stays visible, and it
blocks growth of the owner like any other slice. A fixed array `T[N]` still
requires `[..]`; that and the other forms of MD-149 are undecided.

There is no implicit owner-to-slice conversion.

A `ref mut T[]` requires mutable borrowing authority over the source.

A shared slice may be borrowed from mutable storage without granting mutation.

## 7.4 Ranges

Slice ranges use Sec range syntax.

Exclusive upper bound:

```sec
source[start..<end]
```

Inclusive upper bound:

```sec
source[start..end]
```

Open forms:

```sec
source[..]
source[start..]
source[..end]
source[..<end]
```

Descending ranges are invalid.

A slice range does not reverse a sequence.

Empty slices are valid.

Semantic analysis normalizes valid ranges to:

```text
[start, endExclusive)
```

for borrow and bounds reasoning.

Negative endpoints are invalid.


Missing start means zero; missing end means the source length. An inclusive
end becomes `endExclusive = end + 1` only after range validation. Static
endpoints and nested static range composition use arbitrary-precision integers,
never compiler-host `int64` limits. Original signedness and exact values remain
available to validation; normalization must not overflow before selecting the
canonical error. Source, explicit start and explicit end are evaluated once
in that order.

A range with exclusive equal endpoints is a valid empty slice, including a
full borrow of a zero-length source. Empty slices retain their storage origin,
borrow and lifetime dependencies; they permit no element access. Nested static
ranges compose exactly. Dynamic or unknown ranges conservatively overlap
unless compiler proof establishes disjointness; no runtime borrow checker is
introduced. Borrow relationships remain owned by `rules/memory/borrowing.md`.

## 7.5 Fallible slicing

Compile-time invalid constant ranges are compile-time errors.

Compile-time-provable invalid bounds follow the same ordered classification as
the runtime `RangeError` (`sec-mlir-dialect_package16.md` § 19): (1) negative
or otherwise invalid endpoint, (2) start after end, (3) endpoint beyond the
source bound. One invalid range expression gets **one primary diagnostic**, for
the first provable failure in that order; lower-priority failures of the same
range are not reported as further primary errors. With `fixed: int[4]`,
`fixed[9..<7]` reports the descending range, not also a bounds overflow. A
constant start after a constant end is diagnosed even when the source length is
unknown at compile time. The compiler may attach related notes, but notes are
not primary errors and do not change the precedence (MD-094, 2026-10-18).

Ordinary unproven slice construction can panic with `panic.bounds` and
`slice-range` operation provenance. The explicit fallible forms are:

```sec
let part := try ref values[start..<end]
let writable := try ref mut values[start..<end]
```

Parenthesizing the reference expression is equivalent. A bare
`try values[start..<end]` does not create a slice.

The canonical core `RangeError` is selected in this order:

1. A negative/invalid endpoint, or otherwise unrepresentable normalization,
   produces `RangeError.InvalidRange`.
2. An explicit start greater than the explicit represented end produces
   `RangeError.StartAfterEnd`.
3. Start beyond source length, exclusive end beyond source length, or
   inclusive end at or beyond source length produces `RangeError.OutOfBounds`.

These checks retain their precedence under optimization; valid inclusive
normalization must not introduce an intermediate target-width overflow.

Evaluate the source and endpoints before validation. If the source slice
requires dynamic direct-reference validation, validate generation/provenance
before checking spatial bounds. A stale slice takes
`panic.invalid-reference-generation`; `try` converts only the spatial
`RangeError`, never stale-reference failure.

Slice element indexing follows `0 <= index < slice.Len`. A fallible spatial
failure is `IndexError.OutOfBounds`; ordinary failure is `panic.bounds` with
`slice-index` provenance. Reference validity likewise precedes the spatial
check. No separate `BoundsError` is introduced.

Safe bounds checking remains required inside `unsafe`.

Unchecked traversal belongs to raw-pointer operations.

## 7.6 Reborrowing

A slice may be sliced again.

Shared reborrow:

```sec
let part := ref view[2..<5]
```

Mutable reborrow:

```sec
let part := ref mut writable[2..<5]
```

A mutable reborrow requires mutable source authority.

The result lifetime cannot exceed:

```text
the source slice lifetime
the ultimate storage-owner lifetime
the current backing/storage epoch
```

## 7.7 Slice public surface

Shared slice properties:

```text
Len
IsEmpty
Ptr
SizeOf
```

Shared slice methods may include:

```text
ToString()
ToString(format)
```

Mutable slices expose the same observations and additionally:

```text
Reverse()
Fill(value)
```

Slices do not expose structural mutation:

```text
Append
Insert
RemoveAt
Remove
Clear
Reserve
Resize
```

A slice cannot change the owner's collection length.

## 7.8 `Reverse`

`Reverse()` is valid on:

```text
ref mut T[]
```

It reverses the represented elements in place.

It:

```text
does not allocate
does not change Len
does not change storage identity
does not require T to be Copy
does not consume the slice
```

The compiler/core implementation may use move-based swap semantics.

`Reverse()` works for move-only `T`.

## 7.9 Slice `Fill`

`Fill(value)` is valid on:

```text
ref mut T[]
```

when `T` is implicitly copyable (`copy_move.md` § 3: trivially copyable, or
conditionally copyable resolving to trivially copyable at the use site).

The operation:

```text
evaluates value exactly once
uses the value as the source for each replacement
visits logical elements in increasing index order
replaces every represented element
destroys each replaced owned value exactly once through normal replacement semantics
does not allocate
does not change Len
does not change storage identity
```

`Fill(value)` is unavailable when `T` is move-only or otherwise cannot be
repeatedly copied under the ordinary copy rules.

Member availability depends on `T`, not on runtime slice length.

## 7.10 String ranges (MD-126)

Decided 2026-11-05 (`rules/corrections/applied/MD-126-borrowed-string-ranges-rune-iteration-applied-20261105.md`).

A `string` or `StringView` source accepts the range forms of § 7.4 directly:

```sec
let text := "Aπ😀b"

let first := text[1..2]       // "π😀", inclusive end
let second := text[1..<3]    // "π😀", exclusive end
let empty := text[2..<2]     // valid empty view
let tail := text[2..]        // "😀b"
let all := text[..]          // whole text
let nested := second[0..<1]  // "π", relative to second
```

The result is a borrowed `StringView` (`types.md`, `string`), not
`ref T[]`. Unlike array slicing (§ 7.2), no `ref` is written: this is the one
source-kind-specific bracket-view exception, and no other collection or user
type gains implicit slice creation. `ref text[a..<b]` and
`ref mut text[a..<b]` are not string-range forms.

Endpoints are zero-based **rune** indexes relative to the source; `Len` is the
upper bound and `SizeOf` must never be used as a rune bound. The source is
evaluated once, then explicit start and end once each in source order, and the
range is normalized to `[start, endExclusive)` exactly as in § 7.4, without
overflow on inclusive normalization. `text[text.Len..<text.Len]` is empty;
`text[text.Len..text.Len]` is out of bounds.

Failure follows § 7.5 with the same identities and precedence:
`RangeError.InvalidRange`, `RangeError.StartAfterEnd`,
`RangeError.OutOfBounds`. Because endpoints are rune boundaries, no
mid-scalar error variant exists. A provably invalid constant range is a
compile-time error (MD-094); a dynamic failure in the ordinary form is
`panic.bounds` with `slice-range` provenance, and `try text[a..<b]` yields
`RangeError` on its failure edge with `StringView` as success type.

A view of a view uses relative rune indexes and keeps the ultimate source
origin; it may narrow but never widen the source range or lifetime. Allowed
sources are a live `string` Place, a valid shared reference to `string`, or a
live `StringView`. Ordinary borrow creation and lifetime rules apply; a
non-addressable temporary does not gain explicit-borrow lifetime extension,
and a view may not escape the proven lifetime of its origin
(`borrowing.md` § 5.5).

Creating a string range performs no allocation and copies no text; creation
may cost O(prefix rune count). A standalone `text[index]` is outside this
rule. Public `string.Slice(start, end)` is removed; deprecated or unrelated
`Slice()` concepts on other types are unaffected.

---

# 8. Indexing

## 8.1 General rule

Indexing syntax is:

```sec
target[index]
```

For linear sequence types, indexing produces an element Place.

It does not inherently:

```text
copy
move
borrow
```

Use context determines the operation.

Examples:

```sec
let value := values[index]
values[index] = value
let element := ref values[index]
let element := ref mut values[index]
```

## 8.2 Valid index types

Valid index categories include:

```text
built-in signed integers
built-in unsigned integers
compatible named integer types without incompatible unit dimensions
```

Invalid categories include:

```text
floating point
decimal
bool
string
unit-bearing non-index values
```

Negative signed indexes are invalid/out of bounds.

## 8.3 Bounds

For `T[N]`:

```text
0 <= index < N
```

For `T[]`, slices, and `list[T]`:

```text
0 <= index < Len
```

A statically known invalid index is a compile-time error.

A dynamic index uses the normal checked access path.

The fallible access form uses the canonical `IndexError` family.

(MD-124, 2026-11-30, integrated 2026-12-03, `rules/corrections/applied/MD-124-fallible-sequence-element-assignment-correction-2026-11-30-20261203.md` §§ 1–2.) Fallible
element replacement is symmetric with fallible reads. A writable linear sequence
element of `T[N]`, `T[]`, a writable slice or a list (including bounded forms
where ordinary element assignment is legal) supports

```sec
try values[index] = value
try resources[index] <- resource
```

using the existing `TryAssignmentStatement` (`rules/foundations/grammar.md` § 43);
no new syntax, error type or panic identity is introduced. The ordinary and the
fallible write use the same spatial check as the corresponding read, against `N`
or the logical `Len` (never backing capacity), checking the original index without
premature narrowing or signed-to-unsigned wraparound. An out-of-bounds index fails
with `IndexError.OutOfBounds` in the fallible form and keeps the existing bounds
panic in the ordinary form. A statically known invalid index, an illegal index
type, a read-only destination, an invalid Place, an illegal move or a conflicting
borrow stays a compile-time error with or without `try`. Required reference
validity, provenance and temporal checks precede the spatial check; `try`
converts only the spatial failure. A sound bounds proof may remove the check and
its unreachable failure edge. Every index of the destination path converts, not
only the selected element's: in `try grid[i][j] = value` an out-of-bounds `i` or
`j` both fail with `IndexError.OutOfBounds` before the replacement is evaluated,
symmetric with the protected read `try grid[i][j]` (owner decision 2026-12-03).

## 8.4 Replacement

Indexed assignment requires:

```text
mutable element Place
assignable replacement value
no conflicting borrow
valid index
fully evaluated replacement before old-value destruction
```

The old owned value is destroyed exactly once after the replacement is ready
and ownership transfer is valid.

(MD-124 §§ 3–4.) A fallible replacement evaluates the receiver and index once in
the ordinary order (`rules/foundations/operators.md` § 83), performs the required
temporal and spatial validation, and only on the valid path evaluates the
replacement exactly once and prepares it under the ordinary type, conversion,
contract, ownership, borrowing and overlap rules; the old element stays until the
replacement can validly commit. An index failure evaluates no replacement,
creates no temporary, forms or accesses no element Place, destroys no old element,
consumes no `<-` source (a reusable source stays available) and changes no
element, length, capacity, backing identity or invalidation generation. A failed
preparation after a pending transfer cancels that transfer under the existing
ownership rules; already completed evaluation effects are not undone and no
transactional rollback of user code is promised. Ordinary `=` never moves a
reusable move-only value implicitly; a committed `<-` makes the source
unavailable, and `try` grants no new permission to move out of a collection or
slice. A successful replacement changes the selected element only: an index equal
to `Len` never appends and no allocation, capacity change or relocation is
implied. Availability on success, handled failure, propagated failure and their
joins follows the existing ownership and destruction analyses (conditional
availability and `is available` refinement); the MD-135 transactional element
ownership rules apply. Map upsert (§ 14.5) and compound indexed assignment keep
their own rules.

## 8.5 Move-only indexed reads

Ordinary runtime indexing does not move a move-only element out of an owning
collection.

Borrow the element instead.

Dynamic-array `RemoveAt` is the explicit owning extraction operation defined by
this rulebook.

A slice never transfers ownership merely through indexing.

An explicit move `<-values[i]` out of a fixed array is an error in Sec 0.1.x, also
at a constant index (`rules/memory/ownership.md` § 18.1).

---

# 9. Iteration over linear sequences

Fixed arrays, dynamic arrays, slices, and lists participate in `for` iteration.

Iteration must preserve:

```text
index order
copy rules
borrow rules
element ownership
```

A plain binding such as `for item in items` copies the yielded element and is
valid only when the element type is implicitly copyable. It never implicitly
moves, borrows, clones, or duplicates a move-only element.

Sequential collections that provide stable addressable elements support
`for ref item in items` as a shared element borrow. Sources with mutable
element authority additionally support `for ref mut item in items` as an
exclusive mutable element borrow.

For two-binding sequential iteration, the first binding is an ordinary `int`
index or `_`; `ref` and `ref mut` apply only to the element binding.

A discarded component `_` introduces no symbol and does not require copying or
moving the yielded component merely to discard it.

Structural mutation that can invalidate the iterator's storage/range is not
permitted while the iteration or an element borrow is active. Element mutation
through an approved `ref mut` binding remains valid when it preserves
structural stability.

Sec 0.1 ordinary `for` iteration is not consuming. Owning extraction remains an
explicit collection-specific operation.

---

# 10. Equality

Fixed arrays support:

```text
==
!=
```

when `T` supports equality.

Comparison is element-by-element in increasing index order.

Both operands must have the same fixed-array type, including the same length.

Slices do not use ordinary `==`/`!=` for content equality because reference
identity and content equality are distinct concepts.

Dynamic-array/list/set/map content equality is not implied merely by their
storage representation.

Any public content-equality operation must be explicitly defined by the
relevant collection/core rules.

---

# 11. Function parameters and return values

A by-value fixed array follows normal copy/move classification derived from `T`.

A by-value `T[]` transfers the owning dynamic array by move.

A slice parameter borrows the source.

Examples:

```sec
fn Sum(values: ref int[]) int
fn ClearBytes(values: ref mut byte[]) void
fn Consume(values: int[4]) void
fn ConsumeOwned(values: Packet[]) void
```

Slice creation remains explicit at the call site unless another rule
specifically introduces a borrowing conversion.

Returned slices must refer to storage that remains valid after return.

A function must not return a slice into destroyed local storage.

---

# 12. Destruction

## 12.1 Fixed arrays

Destroy live elements in reverse index order.

## 12.2 Dynamic arrays

Destroy live elements in reverse logical index order.

Then:

```text
end the active backing invalidation domain
reclaim backing only through the resolved reclamation authority/plan
```

An Arena-backed dynamic array still owns element object lifetimes while Arena
policy owns raw backing reclamation.

Value ownership and raw backing reclamation are separate concerns.

## 12.3 Slices

Destroying a slice:

```text
destroys no element
reclaims no backing
ends only the reference/borrow value
```

## 12.4 Lists, maps, and sets

Owning collection destruction destroys all still-owned live elements/entries
exactly once according to the collection's defined traversal/destruction plan,
then performs backing reclamation according to its allocation/reclamation
authority.

Backend container implementation must not change source destruction semantics.

---

# 13. `list[T]`

## 13.1 Meaning

`list[T]` is a variable-length ordered linear collection.

Sec 0.1 guarantees contiguous logical element storage for the public list
contract.

This guarantee permits:

```text
indexing
explicit slices
Ptr
SizeOf
ordered iteration
```

`list[T]` is not a linked list.

## 13.2 Dynamic and bounded forms

Dynamic:

```sec
list[T]
```

may grow through an approved allocation strategy.

Bounded:

```sec
list[T, Capacity]
```

has runtime-variable `Len` and compile-time maximum element capacity.

A bounded list:

```text
never exceeds Capacity
performs no hidden growth allocation beyond its resolved bounded backing model
reports capacity exhaustion explicitly
is suitable for no-heap targets
```

`Capacity` must be greater than zero.

The exact physical representation is not source semantics.

## 13.3 Empty default

Both forms are defaultable independently of whether `T` is defaultable.

For dynamic `list[T]`, the empty state has:

```text
Len = 0
Capacity = 0
element storage = none
live elements = none
allocation = none
```

For bounded `list[T, Capacity]`, the empty state has:

```text
Len = 0
maximum capacity = Capacity
initialized elements = none
hidden growth allocation = none
```

Reserved bounded backing does not make any `T` live and does not default-
construct an element.

The canonical explicit empty forms are:

```sec
list[T] {}
list[T, Capacity] {}
```

They are compiler-known collection literals, not struct literals. The parser
and AST must preserve enough information for Sema to resolve that category
without routing it exclusively through named-struct construction.

## 13.4 List properties

Read-only properties:

```text
Len
IsEmpty
Ptr
SizeOf
Capacity
```

For `list[T, Capacity]`, `Capacity` is the compile-time maximum capacity exposed
as a read-only property.

For dynamic `list[T]`, `Capacity` is the currently available logical capacity
according to the list contract.

Unlike `T[]`, list capacity is intentionally source-visible.

Dynamic `list[T]` reserves capacity through `Reserve` and `WithCapacity`
(§ 13.12).

## 13.5 Core list methods

The Sec 0.1 list surface includes:

```text
Append(value)
Insert(index, value)
RemoveAt(index)
Remove(value)
Clear()

Contains(value)
IndexOf(value)

Reverse()
Sort()
SortBy(compare)

ToString()
ToString(format)
```

Higher-level transformation algorithms may be supplied as free library
algorithms.

The standard library does not extend `list[T]` by adding hidden privileged
members.

## 13.6 `RemoveAt`

List `RemoveAt` follows the same order-preserving semantic model as dynamic
array `RemoveAt`:

```text
valid index -> Some(removed T)
invalid index -> None
later elements shift left
Len decrements
no hole remains
```

## 13.7 `Remove`

`Remove(value)` removes one matching value according to the list equality rules.

Its result is:

```text
bool
```

`true` means a value was removed.

`false` means no matching value existed.

Absence is not an Error.

## 13.8 `Contains`

`Contains(value)` returns `bool`.

It requires equality semantics for `T`.

## 13.9 `IndexOf`

`IndexOf(value)` returns:

```text
Option[uint]
```

The first matching logical index is returned.

No match returns `None`.

No Error is produced merely because the value is absent.

## 13.10 `Insert`

Canonical semantic signature:

```text
Insert(index, value) -> Result[bool, CollectionError]
```

`Insert(index, value)` is structural mutation.

Result meaning:

```text
Ok(true)
    insertion succeeded

Ok(false)
    the insertion position is invalid

Err(error)
    a valid insertion could not be completed because of a structural/resource
    failure
```

An invalid insertion position is an ordinary unsuccessful input and does not
become an `IndexError` merely because failure is possible.

Resource/growth failure uses `CollectionError`.


**Amendment MD-135 (2026-11-30, `rules/corrections/applied/MD-135-transactional-collection-ownership-correction-2026-11-30-20261130.md`).** The acceptance-based ownership of § 6.7A(6) applies to list `Insert` and `Append`; result types are unchanged.

## 13.11 Sorting

`Reverse()` mutates in place and does not allocate.

`Sort()` is available when `T` satisfies the required ordering contract.

`SortBy(compare)` accepts the canonical comparison callable form defined by the
function/lambda rules.

Sorting must not silently copy move-only elements merely because an
implementation algorithm was written in copy-oriented form.

## 13.12 Capacity reservation

Dynamic `list[T]` provides (MD-058, 2026-10-12, `rules/corrections/applied/md058-collection-capacity-reservation-correction-20261012.md`):

```sec
fn Reserve(additional: uint) Result[void, CollectionError]
static fn WithCapacity(capacity: uint) Result[list[T], CollectionError]
```

`Reserve` is a mutable instance method and `WithCapacity` a type-associated
factory written `list[T].WithCapacity(n)`. Neither is a constructor named
`New`, a free function, a property setter, or an allocator selection API, and no
`Capacity()` method exists.

On a list with `Len == L`, a successful `Reserve(n)` guarantees:

```text
Capacity >= L + n
```

`n` counts additional future elements beyond `Len`; it is not a byte count and
not an increase over the old `Capacity`. `L + n` and the required storage size
are checked for representability before any state changes.

When the capacity already suffices, `Reserve(n)` is a successful no-op: no
allocator call, no relocation, no change to `Len` or `Capacity`, and no
invalidation of references. `Reserve(0)` is therefore always a successful no-op.

When growth is required, the implementation may reserve more than requested;
growth factor, layout and excess capacity are not source guarantees. The list
remains logically unchanged: same elements, ownership and `Len`, and no
element is constructed because capacity grew. Up to `n` subsequently added
elements are then accommodated without further backing-capacity growth unless
intervening operations change that guarantee; construction, copying, callbacks
or allocations of the elements themselves are not made infallible.

Reservation may relocate backing storage. Ordinary ownership, borrowing and
invalidation rules apply: a reservation is invalid while an active borrow
forbids that structural mutation, and no live owner may refer to a destroyed
backing incarnation.

`Reserve` is transactional. On overflow, capacity limit or allocation failure
the list is unchanged: same elements, `Len`, `Capacity`, ownership and backing
identity, with no partial move, leaked allocation or destroyed element.

`WithCapacity(n)` creates a new empty owning list:

```text
Len == 0
Capacity >= n
```

No element is constructed. On failure no partially constructed owner is
returned and temporary storage is cleaned up. `WithCapacity(0)` produces a valid
empty list without requesting backing allocation. `WithCapacity` uses the
active explicit or implicit allocation context only when it must allocate and
never invents a global allocator; when no allocation context can exist the
allocation rules reject the program at compile time.

`list[T, Capacity]`, `T[]`, `T[N]`, slices and other non-growing views have no
`Reserve` or `WithCapacity`.

```sec
let mut bytes: list[byte]
try bytes.Reserve(1024)

let mut numbers := try list[int].WithCapacity(100)
try numbers.Reserve(20)
```

---

# 14. `map[K, V]`

## 14.1 Meaning

`map[K, V]` stores unique keys associated with values.

It provides:

```text
lookup
insertion
replacement
removal
iteration
owned key/value storage
stable key equality/hash requirements while stored
explicit allocation/capacity semantics
```

Dynamic:

```sec
map[K, V]
```

may grow through an approved allocation strategy.

Bounded:

```sec
map[K, V, Capacity]
```

has a compile-time maximum entry count.

No hidden global heap is assumed.

## 14.2 Representation and ordering

Hash-based behavior is the default semantic implementation family.

The physical representation is not source-visible.

The compiler may choose an implementation that preserves the required map
semantics.

Map iteration order is unspecified.

Programs must not depend on:

```text
insertion order
bucket order
sorted order
target-specific order
```

Ordered associative behavior belongs in a distinct type.

## 14.3 Map properties

Read-only properties:

```text
Len
IsEmpty
Capacity
```

`Len` counts entries. `Capacity` is the number of entries a dynamic map can hold
without growing, and for `map[K, V, Capacity]` its declared maximum entry count;
it never exposes buckets, load factors, control bytes or bytes (MD-058). A
bounded map only observes `Capacity` and never grows beyond its bound.

No required:

```text
Ptr
First
Last
```

`First` and `Last` would make an otherwise unspecified iteration order
observable and are therefore not part of the map base surface.

## 14.4 Indexed lookup

Canonical syntax:

```sec
users[key]
```

means lookup of the entry associated with `key`.

A successful lookup produces the value Place for the existing entry.

Normal read/borrow context then determines whether the value is copied,
borrowed, or mutably borrowed.

A missing key is a checked access failure, handled like an index outside the
bounds of an array (owner decision 2026-11-08):

```sec
let count := users[key]          // missing key: panic (bounds failure)
let found := try users[key]      // missing key: Err(IndexError.OutOfBounds)
```

Without `try` the failure is the ordinary bounds panic. With `try`, according
to the ordinary fallible-access and bodyless-try rules, it is
`IndexError.OutOfBounds`. Maps define no separate key-access error type.

A lookup does not insert.

## 14.5 Indexed assignment

Map mutation uses ordinary indexed assignment syntax.

Do not add a `.Set()` method.

Canonical upsert:

```sec
try users[id] = user
```

Semantics:

```text
existing key:
    replace V

missing key:
    insert K/V entry
```

If the operation requires structural growth and that growth cannot be
performed, it fails with the collection-facing structural failure type.

The operation does not use `:=`.

`:=` remains declaration/initialization syntax.

Explicit move assignment may use the canonical move assignment operator where
the general assignment rules permit it:

```sec
try users[id] <- user
```

The exact move behavior remains governed by the ownership and assignment rules.

An upsert written without `try` is invalid, because inserting a missing key may
need structural growth that can fail:

```sec
users[id] = user                 // error: map upsert requires try
```

A compound assignment such as `users[id] += 1` is not an upsert. It reads and
replaces the existing entry, so a missing key fails like a lookup (§ 14.4).

An existing entry may be borrowed with `ref users[id]` or `ref mut users[id]`
under the ordinary borrowing rules; a missing key fails like a lookup.


**Amendment MD-135 (2026-11-30, `rules/corrections/applied/MD-135-transactional-collection-ownership-correction-2026-11-30-20261130.md`).** The acceptance-based ownership of § 6.7A(6) applies to map indexed upsert value transfer; result types are unchanged.

## 14.6 Map iteration

Map iteration has exactly two logical binding positions, key and value.

Canonical forms include:

```sec
for key, value in users {
    ...
}
```

```sec
for ref key, ref value in users {
    ...
}
```

```sec
for ref key, ref mut value in users {
    ...
}
```

Iteration is over entries.

The iteration order is unspecified.

Plain key or value bindings copy their components and require those component
types to be implicitly copyable. A discarded component does not force a copy
or move merely to discard it. A single-binding map loop is invalid.

Shared key and value references are permitted when the map provides stable
addressable entries. Mutable value references require mutable authority.

`ref mut` map keys are invalid. Stored keys must not be mutated in a way that
changes equality/hash identity while stored.

Structural mutation of the map while a conflicting iteration borrow is active
is invalid.

## 14.7 Core map operations

The core map surface includes:

```text
indexed lookup
indexed upsert assignment
Remove(key)
ContainsKey(key)
Clear()
iteration

ToString()
ToString(format)
```

Canonical removal result:

```text
Remove(key) -> Option[V]
```

`Some(value)` transfers ownership of the removed value.

`None` means the key was absent.

Absence is not an Error.

`ContainsKey(key)` returns:

```text
bool
```

Indexed upsert assignment has the operation-level failure shape:

```text
Result[void, CollectionError]
```

when structural growth/resource failure is possible.

## 14.8 Capacity reservation

Dynamic `map[K, V]` provides (MD-058, 2026-10-12):

```sec
fn Reserve(additional: uint) Result[void, CollectionError]
static fn WithCapacity(capacity: uint) Result[map[K, V], CollectionError]
```

They follow § 13.12 with entries as the unit: a successful `Reserve(n)`
guarantees `Capacity >= Len + n` entries, an already sufficient capacity is a
no-op, and `WithCapacity(n)` creates an empty map with `Capacity >= n`. No key or
value is constructed by reservation. `Reserve` is transactional including any
rehash: on failure the entries, keys, values, `Len`, `Capacity` and backing
identity are unchanged and no partly rehashed table is visible.
`map[K, V, Capacity]` has no `Reserve` or `WithCapacity`.

```text
Existing map: Len = 20, Capacity = 40
Reserve(100) succeeds -> Capacity >= 120
Reserve(10)  succeeds -> no growth required because Capacity >= 30
```

```sec
let mut users := try map[string, int].WithCapacity(100)
try users.Reserve(20)
```

---

# 15. `set[T]`

## 15.1 Meaning

`set[T]` stores unique values.

It provides:

```text
insertion
removal
membership
iteration
set operations
explicit allocation/capacity behavior
```

Dynamic:

```sec
set[T]
```

may grow through an approved allocation strategy.

Bounded:

```sec
set[T, Capacity]
```

has a compile-time maximum value count.

No iteration order is guaranteed unless a separate ordered set type defines it.

## 15.1A Set literals (Sec 0.1.1, MD-137)

Integrated 2026-12-01 from `rules/corrections/applied/MD-137-set-literals-channel-capabilities-v0.1.1-correction-2026-11-24-20261201.md` §§ 3–6 (grammar: `rules/foundations/grammar.md` § 72A).

```sec
let numbers: set[int] := { 1, 2, 3 }
let explicit := set[int] { 1, 2, 3 }
let inferred := { 1, 2, 3 }
let protected := try set[int] { 1, 2, 3 }
```

**§ 15.1A(1) Type.** An explicit `set[T]` or `set[T, Capacity]` selects the dynamic or bounded set identity. Otherwise an expected set type from an ordinary contextual position applies (`rules/types/types.md` § 17.5). Without context, a nonempty literal whose elements all resolve to the same complete type `T` infers dynamic `set[T]`; no bounded capacity is inferred from the element count, and no promotion, nominal conversion, union synthesis or boxing occurs (`{ 1, "a" }` is invalid). An empty untyped literal, also under `try`, has no inferable element type. Element admissibility, equality/hash, sizedness and ownership are those of the set type; the result type does not depend on duplicates, insertion order or `try`.

**§ 15.1A(2) Construction.** Element expressions are evaluated once, left to right, under ordinary evaluation and ownership rules. Each contributes with the membership semantics of `Add`; equal elements form one member and a duplicate is neither an error nor skipped during evaluation. The set owns its live members; a non-retained duplicate is cleaned up exactly once. Move-only sources need the ordinary transfer marker; nothing is copied or deep-copied. No iteration order is introduced.

**§ 15.1A(3) Empty sets.** A dynamic empty set has length and capacity zero and no backing allocation; a bounded empty set has length zero, its declared capacity and no growth allocation. No default `T` is constructed and `T` need not be defaultable.

**§ 15.1A(4) Bounded sets.** Distinct members count against the capacity, not source expressions. A runtime insertion beyond the capacity is never truncated: it is `CollectionError.CapacityExceeded`. No compile-time prediction of duplicate identity or exhaustion is required.

**§ 15.1A(5) Ordinary and protected construction.** Without `try`, construction failures (including allocation failure) panic (`rules/memory/allocation.md` § 10(6)). With `try`, the same construction reports `CollectionError.AllocationFailed`, `CapacityExceeded` or `SizeOverflow` through the ordinary error model with an unchanged success type; no new error type, payload or blanket conversion exists. `try` selects the fallible mode before allocation; it does not catch panics, does not convert nested element failures into `CollectionError`, and does not remove allocation for `@noAlloc`. Protected construction alone does not prove `@noPanic`. A truly allocation-free empty set has no allocation effect merely because its type is dynamic.

**§ 15.1A(6) Failure cleanup.** A failed construction destroys inserted members and caller-owned temporaries according to the actual initialization state, releases temporary backing, stops evaluating later elements and returns no partial set. Completed element effects and committed ownership transfers are not rolled back; this is not a transactional operation (MD-128) and adds no rollback promise.

**§ 15.1A(7) Allocation plans.** An implementation-specific allocation plan must preserve element evaluation, resource and failure semantics: no reordering, skipping, partial exposure, unapproved provider or failure caused by a conservative source-count maximum.

## 15.2 Set properties

Read-only properties:

```text
Len
IsEmpty
Capacity
```

`Len` counts distinct elements. `Capacity` is the number of distinct elements a
dynamic set can hold without growing, and for `set[T, Capacity]` its declared
maximum; it never exposes buckets or bytes (MD-058). A bounded set only observes
`Capacity`.

No required:

```text
Ptr
First
Last
```

## 15.3 Core set methods

The Sec 0.1 set surface includes:

```text
Add(value)
Remove(value)
Contains(value)
Clear()

Union(other)
Intersection(other)
Difference(other)
SymmetricDifference(other)

ToString()
ToString(format)
```

Canonical insertion shape:

```text
Add(value) -> Result[bool, CollectionError]
```

Result meaning:

```text
Ok(true)
    value was inserted

Ok(false)
    value was already present

Err(error)
    a valid insertion could not be completed because of structural/resource
    failure
```

An already present value is not an Error.

`Remove(value)` returns:

```text
bool
```

`false` means the value was absent.

`Contains(value)` returns:

```text
bool
```

The non-mutating set-algebra methods:

```text
Union(other)
Intersection(other)
Difference(other)
SymmetricDifference(other)
```

produce a new owning set and therefore require `T` to support the ordinary
non-consuming copy semantics required to populate the result.

For a move-only `T`, these non-consuming set-algebra members are unavailable;
the programmer must use explicit ownership-moving logic instead.

When result construction is allocation/resource capable, the set-algebra
operation returns its resulting set through:

```text
Result[set[...], CollectionError]
```

with the concrete bounded/dynamic set type preserved as defined by the receiver
and operation rules.

No hidden element copying or hidden allocation is permitted.


**Amendment MD-135 (2026-11-30, `rules/corrections/applied/MD-135-transactional-collection-ownership-correction-2026-11-30-20261130.md`).** The acceptance-based ownership of § 6.7A(6) applies to set `Add`; result types are unchanged.

## 15.4 Set iteration

Canonical forms are:

```sec
for value in activeUsers {
    ...
}
```

```sec
for ref value in activeUsers {
    ...
}
```

Iteration order is unspecified.

Plain iteration copies the stored value and requires an implicitly copyable
element type. Shared-reference iteration is permitted when the set provides a
stable addressable element.

`ref mut` set iteration is invalid because a stored set value participates in
equality and hash identity. Ordinary iteration never moves an owned set element
out of the set.

Structural mutation during a conflicting active iteration borrow is invalid.

## 15.5 Capacity reservation

Dynamic `set[T]` provides (MD-058, 2026-10-12):

```sec
fn Reserve(additional: uint) Result[void, CollectionError]
static fn WithCapacity(capacity: uint) Result[set[T], CollectionError]
```

They follow § 13.12 and § 14.8 with distinct elements as the unit, including
the transactional rehash guarantee. `set[T, Capacity]` has no `Reserve` or
`WithCapacity`.

```sec
let mut names := try set[string].WithCapacity(100)
try names.Reserve(20)
```

---

# 16. Collection errors

Sec does not create an Error merely because an operation can return a normal
negative answer.

General rule:

> If absence, rejection, or "not found" is an ordinary safe outcome, prefer
> `bool` or `Option[T]` over an Error.

Examples:

```text
RemoveAt(invalid index) -> None
Remove(missing value)   -> false
Contains(missing value) -> false
IndexOf(missing value)  -> None
set Add(existing value) -> successful non-insert outcome
```

Errors are reserved for failures that prevent the operation from fulfilling a
valid requested structural/resource action.

Collection-facing structural failures use:

```text
CollectionError
```

Sec 0.1 collection-level cases include at least:

```text
CollectionError.AllocationFailed
CollectionError.CapacityExceeded
CollectionError.SizeOverflow
```

The canonical core declaration (`CollectionError` in the compiler-known core
types) currently has exactly these three cases. `Reserve` and `WithCapacity`
(§§ 13.12, 14.8, 15.5) use them as follows (MD-058):

| Case | When |
|---|---|
| `SizeOverflow` | `Len + additional`, the requested total capacity, or the required storage size is unrepresentable |
| `AllocationFailed` | a required allocation or reallocation fails in a legitimate allocation context |
| `CapacityExceeded` | a hard collection or target capacity limit prevents a representable reservation |

No reservation-specific error type exists.

The allocation subsystem may retain its own lower-level:

```text
AllocationError
```

A collection operation may map an underlying allocation failure to:

```text
CollectionError.AllocationFailed
```

This does not redefine allocation failures globally as collection failures.

Access failures remain in access-specific error families where a checked access
operation actually requires an Error.

Examples:

```text
IndexError        (also a missing map key, § 14.4)
RangeError
```

Do not collapse all error domains into one global collection error merely to
simplify `Result[T, E]`.

Instead, collection APIs should avoid unnecessary Error production for normal
negative outcomes.

---

# 17. Compiler-known `fill`

The compiler-known `fill(...)` initializer is defined by
`compiler_known_members.md`.

This rulebook defines the collection consequences.

Examples:

```sec
let mut values: int[5] := fill(10)
let mut values: int[] := try fill(10, 5)
```

For a fixed target array:

```text
target extent comes from T[N]
no runtime count is required
no dynamic allocation is implied by fixed inline storage
```

For a dynamic owning array:

```text
count is explicit
a non-zero result may require allocation
allocation failure is explicit
the result owns count initialized values
```

A context-shaped `fill(...)` must not use return-type overload guessing.

The target type is part of semantic resolution.

String `fill(...)` behavior belongs to the compiler-known/string rules.

Slice `.Fill(value)` remains the in-place mutation operation defined in this
rulebook and is distinct from constructing a new collection with `fill(...)`.

---

# 18. FFI

Fixed arrays may cross an FFI boundary only when their complete layout is
compatible with the declared foreign ABI.

Dynamic arrays, lists, maps, sets, and slices do not have a general FFI-stable
descriptor guarantee.

A foreign wrapper uses explicit compatible components.

For contiguous data, the common pattern is:

```sec
unsafe {
    ForeignCall(values.Ptr, values.SizeOf)
}
```

`Ptr` provides the data address under raw-pointer rules.

Instance `SizeOf` provides the represented payload byte extent.

Neither operation transfers ownership.

Neither extends storage lifetime.

The FFI contract must still define:

```text
pointer validity
mutability
retention
ownership
element ABI compatibility
byte count meaning
```

For APIs that require element count rather than byte count, use:

```sec
values.Len
```

Do not substitute `Len` when the foreign ABI expects bytes.

---

# 19. Borrowing and structural mutation

Borrow rules apply uniformly across collection operations.

A shared borrow prevents conflicting mutation.

A mutable borrow requires exclusive mutable authority.

Structural operations that may relocate or invalidate storage cannot execute
while a conflicting reference, slice, iterator, or direct element reference is
live.

A `ref mut T[]` cannot originate from immutable storage.

A shared slice may originate from mutable storage but grants no mutation.

A slice never outlives:

```text
its source borrow
its ultimate storage owner
the backing incarnation/epoch on which it depends
```

---

# 20. Analysis requirements

Sema and analysis must model collection operations semantically rather than as
ordinary opaque method calls.

At minimum analysis must understand:

```text
logical Len changes
structural mutation
allocation capability
possible relocation
storage epoch/domain invalidation
borrow conflicts
element destruction
element move/copy requirements
normal absence versus Error
bodyless try propagation from fallible collection mutation
iteration structural-mutation restrictions
map key immutability requirements
```

For:

```sec
while values.Len > 5 {
    let removed := values.RemoveAt(5)
}
```

analysis may prove that `RemoveAt(5)` succeeds on every entered iteration even
though its static return type remains `Option[T]`.

The proof may optimize checks or improve diagnostics but must not change source
type semantics.

---

# 21. Diagnostics

Diagnostics should distinguish:

```text
invalid access
normal unsuccessful removal
borrow conflict
structural mutation during borrow/iteration
allocation failure
bounded capacity exhaustion
move-only element extraction
invalid slice range
invalid mutable slice source
obsolete member spelling
obsolete helper method
```

Migration diagnostics should explicitly identify replaced collection members.

Examples:

```text
`.len` has been replaced by `.Len`

`IsEmpty()` is now the read-only property `.IsEmpty`

`AsSlice()` was removed; use `ref value[..]`

`AsMutableSlice()` was removed; use `ref mut value[..]`

`Slice(...)` was removed; use explicit range slicing with `ref` or `ref mut`
```

---

# 22. Parser, Sema, IR, and lowering boundaries

The compiler must preserve distinct semantic categories for:

```text
FixedArrayType(T, N)
DynamicArrayType(T)
SliceType(T, shared/mutable)
ListType(T, optional bounded capacity)
MapType(K, V, optional bounded capacity)
SetType(T, optional bounded capacity)
```

Do not lower one category as another merely because a backend representation
could be shared.

Indexing must retain Place semantics.

Collection structural operations must remain visible in Semantic IR until:

```text
allocation effects
ownership transfer
destruction
borrow invalidation
storage transitions
error propagation
```

have been verified.

The backend does not choose source semantics.

## 22.1 Required default-construction coverage

Conformance tests must cover:

```text
default numeric fixed array
default struct fixed array
non-defaultable fixed-array element
zero-length fixed array
empty owning dynamic array without allocation
empty dynamic and bounded list literals
empty list whose element type is non-defaultable
safe slice rejection without a valid origin
distinct collection-literal and struct-literal resolution
```

---

# 23. Superseded APIs

The following older collection API spellings are not canonical Sec 0.1 surface:

```text
value.len
value.ptr
IsEmpty()

AsSlice()
AsMutableSlice()
Slice()
Iterator()

Push()
```

Use:

```text
value.Len
value.Ptr
value.IsEmpty

ref value[..]
ref mut value[..]

Append()
```

Iteration uses Sec `for` syntax rather than requiring an explicit public
`Iterator()` member.

`First` and `Last` are not base collection members.

Individual non-collection types may define similarly named members through
their own rulebooks when their semantics justify them.

---

# 24. Related rulebooks

This rulebook must be synchronized with:

```text
types.md
lexical_structure.md
grammar.md
compiler_known_members.md
core-library.md
default_values.md
declarations/spread.md
allocation.md
storage.md
layout.md
reference_model.md
borrowing.md
ownership.md
copy_move.md
destruction.md
errorhandling.md
platform/ffi.md
shaped-types.md
semantic_ir.md
sec_mlir.md
sec_mlir_dialect.md
sec_mlir_lowering.md
```

P18's dynamic-array implementation package remains the implementation substrate
for owning `T[]`, subject to the later public-API correction that references
this rulebook.

---

# 25. Sec 0.1 summary

```text
T[N]
    fixed owning contiguous array
    Len/IsEmpty/Ptr/SizeOf
    indexing/slicing/iteration
    no AsSlice/Slice helpers

T[]
    simple owning growable array
    MoveOnly
    Len/IsEmpty/Ptr/SizeOf
    Append
    Clear
    RemoveAt -> Option[T]
    explicit slices

ref T[]
ref mut T[]
    borrowed contiguous views
    Len/IsEmpty/Ptr/SizeOf
    Reverse and Fill only on ref mut T[]

list[T]
    richer ordered contiguous collection
    sequence operations plus search/sort members
    source-visible Capacity

map[K, V]
    associative collection
    indexed lookup
    indexed upsert assignment
    no Set()
    for key, value in map
    unspecified order

set[T]
    unique associative collection
    insertion/removal/membership/set operations
    unspecified order

Len
    logical entry count

instance SizeOf
    represented payload bytes for contiguous sequences

T.SizeOf
    type/layout size

normal absence
    bool or Option

structural/resource failure
    CollectionError
```

---

# 26. Slice descriptor and validity

The physical descriptor of a slice is owned by `rules/memory/layout.md` §§ 21(6),
21(6a) and 22(7)–(8): `data`, `len` when its validity is proven, with `domain`
and `epoch` added when it is checked dynamically, joined from mixed origins or
stored in a value. Its validity rules are `rules/memory/reference_model.md` § 91.
None of this changes source-level slice behavior.

---

# 27. Element writes into constrained collections

An element write into a value with contracts is a checked partial write
(`rules/types/contracts.md` § 17.1): the candidate is validated before it is
committed, a failed check keeps the old element, and no whole-collection copy or
allocation is introduced. A mutable reference or mutable slice of elements is
rejected when writing through it could break a contract of the constrained value
(§ 17.2); a fixed array with only length contracts still allows it. Collection
operations that mutate the value keep the same contracts.
