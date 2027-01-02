# Sec Core Library

- **Status:** Normative
- **Created:** 2026-07-27
- **Last updated:** 2027-01-02 (§ 30: regex core types); 2026-12-29 (§§ 1.1–1.2 MLIR bodies, § 29 private string slice helper); 2026-12-28 (§§ 1.2–1.4, 3, 5.1–5.3, 7.1: `string.IsEmpty` property, `len` result and receivers, numeric member spellings); 2026-12-13 (P20 primitive float member semantics; MD-150 surface retained); 2026-11-28 (MD-150 float member shapes, named/unit/constrained floats and numeric Unit, §§ 9.3–9.4); 2026-11-27 (MD-109 static string materialization and allocation contract); 2026-11-23 (required byte radix formatting, § 8.4)
- **Document revision:** 1.0
- **Sec language version:** 0.1
- **Canonical path:** `rules/library/core-library.md`
- **Implementation governance:** `governance/core.yaml`
- **Related rulebooks:** `rules/library/stdlib.md`, `rules/compiler/compiler_known_members.md`, `rules/types/types.md`, `rules/types/contracts.md`, `rules/collections/collections.md`, `rules/memory/allocation.md`, `rules/memory/ownership.md`, `rules/foundations/names_scopes_visibility.md`, `rules/foundations/operators.md`, `rules/errors/errorhandling.md`, `rules/compiler/semantic_ir.md`, `rules/platform/platform_model.md`, `rules/library/regex.md`

---

Compiler-known Sec declarations backed by `core` remain real source-visible
declarations and must be specified in complete canonical syntax. Their
compiler-known identity and core declaration resolve to one semantic symbol.
Compiler-internal structures are not Sec declarations and do not use `_` or
`__` as a substitute for an explicit authority boundary. Real core helpers
with those names retain ordinary Sec visibility semantics. The canonical
registry and replacement policy are owned by
`rules/compiler/compiler_known_members.md`.

## Purpose

The Sec core library defines the minimum language-level functionality that is
available without importing the standard library.

The core library is not a complete utility library.

It provides:

- fundamental behavior for built-in types,
- compiler-known intrinsic members,
- ordinary core methods implemented in Sec,
- standard error types required by language operations,
- the bridge between built-in types and normal AST/Sema member resolution.

The standard library may add higher-level collection types and algorithms,
formatting facilities, text processing, operating-system integration, and
platform APIs.

First-class language collections and shaped types are implemented by the
compiler and core library.

The core library must remain:

- small,
- deterministic,
- target-independent in semantics,
- usable without a runtime,
- usable on hosted, freestanding and embedded targets,
- free from hidden allocation unless explicitly stated,
- independent of garbage collection,
- available before ordinary imports are resolved.

This document defines a minimum required surface. It is not intended to be the
complete final list of core members.

**MD-109 allocation principle (2026-10-25).** Core prefers allocation-free
algorithms; it is not allocation-forbidden. Fundamental built-in semantics,
representation-sensitive string materialization and necessary compiler/core
boundaries may allocate when the API makes the allocation context, ownership,
normal failure and target restrictions explicit. This permits no hidden
default heap and does not turn core into a general utilities library.

---

# 1. Core and compiler responsibilities

The compiler and the core library have separate responsibilities.

## 1.1 Compiler-owned functionality

The compiler owns operations that cannot be implemented correctly as ordinary
Sec code because they require knowledge of:

- value representation,
- addressability,
- storage class,
- target layout,
- alignment,
- temporary lifetime,
- volatility,
- register lowering,
- raw pointer creation,
- array and slice layout,
- string literal layout,
- exact builtin type identity.

Compiler-owned operations are exposed as intrinsic members or internal
intrinsic functions when the compiler must own their semantic identity,
availability, analysis facts, or lowering contract independently of core
source.

Examples:

```sec
value.ptr
text.len
array.len
slice.Len
len(text)
len(array)
len(slice)
```

The public syntax behaves like ordinary member access.

The implementation is compiler-defined.

Representation-sensitive physical implementation alone does not require
compiler-owned semantic identity. A small private `__...` helper in privileged
core source may have an MLIR body (`rules/memory/unsafe.md` § 56). This is the
ordinary MLIR function body available to every project, not a Core privilege.

## 1.2 Core-owned functionality

The core library implements ordinary behavior using privileged `impl` blocks on
built-in types.

Example:

```sec
impl string {
    property IsEmpty: bool {
        get {
            return self.SizeOf == 0
        }
    }
}
```

Ordinary user modules may not add `impl` blocks to compiler-owned built-in
types.

The core library may do so because it is compiled as a trusted language module.

A `_...` function declared in trusted core is internal to core; using it requires
trusted core source as well as its ordinary module visibility. A user source
that spells its module `core`, or imitates a core file path, does not acquire
that access. `__...` functions additionally retain their source-file-private
owner boundary. Ordinary user-declared underscore functions keep the usual
module-internal/private visibility rules.


Core may also keep narrow representation-sensitive behavior in private
`__...` helpers. Such a helper may use an MLIR body (`rules/memory/unsafe.md` § 56) when
ordinary Sec cannot express the operation, while the public checked operation remains
ordinary core code. Low-level implementation does not exempt the helper from
ownership, lifetime, effect, unsafe, target, or cleanup validation.

## 1.3 No duplicate wrapper type

A separate `String` type must not be introduced only to provide methods or
associated functions for `string`.

The built-in type itself acts as both:

- the value type,
- the namespace for associated functions.

Examples:

```sec
let text := try string.FromRuneArray(runes)
let empty := text.IsEmpty
```

The implementation must exist only once.

## 1.4 Compiler-known `len`

`len` is a compiler-known core function. It uses ordinary call syntax and is
available without an import:

```sec
/**
 * Returns the Unicode scalar count of a valid UTF-8 string.
 *
 * Returns:
 *   The nonnegative scalar count, as uint.
 */
fn len(value: string) uint

/**
 * Returns the element count of an owning sequence.
 *
 * Parameters:
 *   - value: The array to inspect; no ownership is consumed.
 *
 * Returns:
 *   The nonnegative element count, as uint.
 */
fn len[T](value: T[]) uint

/**
 * Returns the element count of a shared array view.
 *
 * Parameters:
 *   - value: A non-consuming shared array view.
 *
 * Returns:
 *   The nonnegative element count, as uint.
 */
fn len[T](value: ref T[]) uint

/**
 * Returns the element count of a mutable array view.
 *
 * Parameters:
 *   - value: A non-consuming mutable array view.
 *
 * Returns:
 *   The nonnegative element count, as uint.
 */
fn len[T](value: ref mut T[]) uint
```

`len` accepts the same way fixed arrays, `list[T]`, `map[K, V]` and `set[T]`,
including bounded forms; these are one compiler-owned receiver family, not
source overloads.

The compiler infers `T` from the argument. A length is a nonnegative count, so
`len` returns `uint` and denotes exactly the same logical count as `.Len`
(MD-074/MD-088, 2026-10-17,
`rules/corrections/applied/md051-md074-md088-length-numeric-string-correction-20261017.md`).
`len(string)` counts Unicode scalars, never encoded bytes; `string.SizeOf`
remains the UTF-8 payload-byte count.

1. A legitimate `uint` length is never reduced, saturated, wrapped, rejected or
   converted to `int` because `len` was called. Compiler, Semantic IR, Sec
   MLIR, LLVM and other backends preserve the unsigned width and the exact
   value; a target may still enforce its own independently defined
   storage/object-size limits.
2. No implicit `uint` ↔ `int` conversion exists. Code that needs a signed
   offset uses an explicit checked conversion (`try int(len(values))`), which
   fails when the length does not fit.
3. A length and an index are distinct: signed index and offset arithmetic and
   its bounds checks are unchanged; this revision does not broaden the legal
   element index domain or add a panic or error type.
4. `len(values) - 1` on an empty `values` is checked unsigned underflow under
   `rules/foundations/operators.md`; it fails before any indexing and never
   wraps to `uint.Max`. Indexing with a signed `-1` is a separate bounds
   violation. The two are not interchangeable.

```sec
if values.Len > 0 {
    let last := values[len(values) - 1]
    Process(last)
}
```

`len` accepts only `string`, fixed arrays, owning arrays, shared or mutable
slices and `list`, `map` and `set` (bounded forms included). It evaluates its argument once, does not allocate and does
not consume the argument. Its name is compiler-owned and cannot be redeclared
or overloaded by user code.

The intrinsic member properties `.Len` (with the migration spelling `.len`) on
strings, arrays and slices are also `uint`; `len(value)` and `value.Len` always
have the same type and value.

## 1.5 Private representation helpers

A private core helper is distinct from a compiler-known intrinsic:

```text
private core helper
    core owns its declaration and implementation
    low-level body is permitted where defined
    no compiler-known identity is implied

compiler-known operation
    compiler owns semantic identity or analysis/lowering contract
    implementation may still delegate to core
```

For checked string substring extraction, the preferred boundary is:

```text
string ranges text[a..<b] / try text[a..<b] (MD-126, § 5.8)
    validate start and end
    return a borrowed StringView, or RangeError under try

private __StringSliceUnchecked
    constructs the result string descriptor
    performs no check, allocation, or content validation
```

The helper's intended representation operation is `data + start` with length
`end - start`. Its exact body must use the supported privileged-core low-level
syntax and preserve the declared string lifetime and ownership contract.

---

# 2. Built-in member model

Built-in types participate in ordinary member lookup.

A member may be:

- a compiler intrinsic property,
- a compiler intrinsic method,
- a core-defined instance method,
- a core-defined associated function,
- a core-defined property when later supported.

The parser must not encode a separate call syntax for built-in members.

These expressions use the normal AST forms:

```sec
text.len
text.Trim()
string.FromRuneArray(runes)
number.ToString()
```

They are parsed as ordinary member access and call expressions.

Semantic analysis determines the resolved member kind.

---

# 3. `self`

An instance method always has an implicit `self`.

The source declaration does not repeat a receiver parameter.

Valid:

```sec
impl string {
    fn StartsWithSpace() bool {
        return self.StartsWith(" ")
    }
}
```

Invalid boilerplate:

```sec
impl string {
    fn StartsWithSpace(self: string) bool {
    }
}
```

The compiler derives receiver behavior from:

- the method kind,
- whether the method mutates the instance,
- whether it consumes the instance,
- the resolved type,
- ownership and borrowing rules.

Future syntax may explicitly mark mutating or consuming instance methods if
needed, but ordinary instance methods always have `self`.

Associated functions do not have `self`.

Example:

```sec
impl string {
    static fn FromByteArray(data: ref byte[]) Result[string, StringError]
    static fn FromRuneArray(data: ref rune[]) Result[string, StringError]
}
```

---

# 4. Universal pointer member

## 4.1 Syntax

Every addressable value supports:

```sec
value.ptr
```

The result type is:

```sec
RawPtr[T]
```

where `T` is the resolved value type.

For `string`, the pointer refers to its byte storage:

```sec
text.ptr
```

with type:

```sec
RawPtr[byte]
```

## 4.2 Unsafe requirement

Accessing `.ptr` always requires an unsafe context.

Example:

```sec
unsafe {
    let pointer := value.ptr
}
```

This applies even when the pointer is used for:

- FFI,
- system calls,
- hardware access,
- allocator implementation,
- platform code.

## 4.3 Addressability

`.ptr` is valid only for an addressable expression.

Normally addressable:

- local storage,
- parameters with storage,
- fields,
- array elements when their location is stable,
- slice elements when their location is stable,
- static storage,
- addressed register storage,
- compiler-approved string storage.

Normally not addressable:

- pure temporary arithmetic results,
- values that exist only as SSA values,
- temporary conversions,
- temporary function results without materialized storage.

The compiler must not silently allocate or extend a lifetime merely to provide
`.ptr`.

## 4.4 Semantics

`.ptr`:

- does not transfer ownership,
- does not extend lifetime,
- does not create a safe reference,
- does not guarantee non-nullness beyond the source representation,
- does not guarantee continued validity,
- preserves volatile behavior when the source storage is volatile.

---

# 5. String

`string` is a built-in type. Every `string` is valid UTF-8 text, never a
binary buffer (`types.md`, "Valid UTF-8 invariant", MD-050).

The compiler defines:

- string literal construction,
- string representation,
- string lifetime rules,
- equality and comparison primitives when needed,
- Unicode-scalar length (`Len`) and encoded byte length (value-form `SizeOf`),
- raw byte pointer access,
- indexing and slicing primitives where supported.

## 5.1 Intrinsic members

```sec
property Len: uint { get }
property SizeOf: uint { get }
property IsEmpty: bool { get }

unsafe property ptr: RawPtr[byte] {
    get
}
```

`Len` counts Unicode scalar values and the value-form `SizeOf` counts encoded
UTF-8 bytes (MD-058); no public `ByteLen`, `RuneLen` or `CharLen` alias exists.
Both are compiler-owned, read-only properties; privileged core declarations
cannot change their units. Byte pointer arithmetic, byte offsets and byte slices
explicitly use `SizeOf`.

The compatibility lowercase `.len` and compiler-known `len(text)` count runes;
`len(text)` returns `uint`, like `.Len`; both count scalars, never bytes.

`Len` and `SizeOf` are independent facts that Sema, Semantic IR, Sec MLIR, LSP
and runtime helpers carry separately.

## 5.2 Required associated functions

```sec
impl string {
    static fn FromByteArray(data: ref byte[]) Result[string, StringError]
    static fn FromRuneArray(data: ref rune[]) Result[string, StringError]
}
```

Both are public compiler-known **static associated functions** supplied by
trusted core (MD-109, 2026-10-25). They have no string receiver and are called
through the type, never an instance:

```sec
let text := try string.FromByteArray(bytes)
let other := try string.FromRuneArray(runes)
```

The `data: ref ...` parameter borrows the input for this call only. Neither
function consumes, modifies, adopts or retains a mutable alias to the array;
no `<-` argument marker or consuming overload applies. The caller retains the
array on success and error. The result is independently owned and immutable:
changing, moving or destroying the source does not change or invalidate it.
An empty array produces an empty string.

`string.FromByteArray` validates the entire represented byte array as strict,
canonical UTF-8 (MD-050). It accepts only Unicode scalar encodings and rejects
invalid leading/continuation bytes, overlong encodings, surrogates, values above
U+10FFFF and truncated sequences. `0x00` is U+0000, not a terminator; a BOM is
preserved. No normalization, case conversion, replacement, encoding fallback,
truncation or partial valid prefix is permitted. Malformed input returns
`Err(StringError.InvalidUtf8(offset))`, where `offset` is the zero-based start
byte of the first malformed or truncated sequence, including when a later
continuation byte exposes the error.

`string.FromRuneArray` encodes the input scalars in order as canonical UTF-8,
without normalization, case conversion or a terminator. Safe `rune` input is
already valid and cannot produce `InvalidCodePoint`; a forged invalid rune in
broken privileged code violates the representation invariant instead.

Both may materialize storage through the active permitted allocation context.
Storage failure returns the existing `StringError.Allocation(AllocationError)`;
checked size arithmetic and cleanup follow the allocation rules. Failure
preserves the borrowed source and publishes no partial string or leaked storage.
The private `_stringFromUtf8` capability remains restricted to loader-proven
trusted core; ordinary stdlib and user code call the public static functions,
not that intrinsic. There is no `string(bytes)` cast or implicit byte-array to
string conversion.

**Decision history.** MD-072 (2026-10-17) established borrowed rune input and an
independent fallible result. MD-091 (2026-10-18) removed the former public byte
constructor and kept byte-sequence `ToString()` as representational text.
MD-109 supersedes only the public-constructor/allocation restriction: core now
owns both static functions above. MD-091's type-summary behavior and private
core authority remain. Strict decoding is not a competing stdlib operation;
`str.FromByteArrayLossy` remains a distinct explicitly lossy operation under its
own stdlib contract.

`byte`, `char`, and `rune` arrays and slice views additionally provide a
compiler-known materializing method:

```sec
let runes: rune[2] := ['A', 'B']
let text := try runes.ToString()
```

For those three element types, `ToString()` accepts no arguments, has the
universal result `Result[string, StringError]`, and does not mutate or consume
the source. **A byte sequence's `ToString()` never interprets its contents as
text (MD-091):** it is the general representational operation, not decoding.
For the dynamic `byte[]` its result is the type summary `byte[]`
(`let description := try bytes.ToString() // "byte[]"`) whatever the bytes
contain; fixed byte arrays and borrowed byte views keep their collection
fallback formatting and likewise never decode. Producing the summary still
uses the ordinary `ToString` storage/error contract. Decode bytes with
`string.FromByteArray` (or the separately specified lossy stdlib operation); char sequences apply
`char.ToString()` element semantics, which `string.ToCharArray()` (§ 5.3,
MD-073) does not change; rune
sequences encode each Unicode scalar as `string.FromRuneArray` does. Other
concrete values retain the universal compiler-provided fallback described by
`compiler_known_members.md`, but do not use these text-sequence semantics.

## 5.2A `string.Concat`

```sec
impl string {
    static fn Concat(parts: ref string[]) Result[string, StringError]
}
```

`string.Concat` joins the borrowed strings in order, without a separator, and
returns an independently owned string. No parts give the empty string. The total
length is checked and the result is allocated once, whatever the number of parts;
an empty result allocates nothing. A length that cannot be represented and a
storage failure return `StringError.Allocation(AllocationError)`. This is the only
form; `+` and interpolation serve a fixed number of parts. Owner decision
(2026-12-28).

It is a public compiler-known static associated function of trusted core, like
those of § 5.2. Its body calls the private core-only capability `_stringConcat`.

## 5.3 Required instance methods

```sec
impl string {
    fn ToString() Result[string, StringError]

    fn Compare(other: string) int
    fn StartsWith(prefix: string) bool
    fn EndsWith(suffix: string) bool
    fn Contains(value: string) bool

    fn IndexOf(value: string) Option[uint]
    fn IndexOf(value: string, start: uint) Option[uint]
    fn LastIndexOf(value: string) Option[uint]
    // Slice(start, end) removed by MD-126; use text[start..<end] (§ 5.8).

    fn GetRune(index: uint) Result[rune, IndexError]
    fn RuneAt(index: uint) rune
    fn GetByte(index: uint) Result[byte, IndexError]
    fn ByteAt(index: uint) byte
    fn CharAt(index: uint) char

    fn Trim() string
    fn TrimStart() string
    fn TrimEnd() string

    fn Split(separator: string) StringSplitIterator

    fn ToByteArray() Result[byte[], CollectionError]
    fn ToCharArray() Result[char[], CollectionError]
    fn ToRuneArray() Result[rune[], CollectionError]
}
```

This is a minimum surface, not a complete string API. The position units of
the search, slicing and access members are defined in § 5.7. Every public
declaration in trusted core carries a structured documentation comment stating
its position unit, errors and allocation.

`ToByteArray` and `ToRuneArray` (MD-072) materialize owning arrays whose storage
is independent of the source string; callers may mutate or move them without
altering the string, and no mutable alias to the string's UTF-8 storage exists.
`ToByteArray` returns exactly `self.SizeOf` bytes — the UTF-8 encoding already
represented, with no transcoding, terminator or unused capacity. `ToRuneArray`
returns exactly `self.Len` scalar values in order. Neither has an
`InvalidUtf8` path, because the source is valid. Storage failure uses the
existing `CollectionError` family, consistent with array allocation and growth;
a failed materialization is never reported as a successful empty array.

`ToCharArray` (MD-073, 2026-10-31) shares that contract and is byte-preserving:
it returns exactly `self.SizeOf` `char` elements — one per UTF-8 byte, element
`i` numerically equal to `self.ByteAt(i)` — never `self.Len` elements. It
performs no rune-to-`char` range check and no code-page encoding (`"é"` yields
`0xC3t, 0xA9t`), and it has no conversion or Unicode-range failure; only
`CollectionError` storage failure. Byte, char and rune materialization thus
differ in units: `SizeOf` bytes, `SizeOf` chars, `Len` runes.

## 5.4 Bytes and runes

The following names must not duplicate `ToByteArray` or `ToRuneArray`:

```sec
Bytes()
Runes()
```

If added later, they must have distinct non-materializing semantics.

Possible meanings:

```sec
fn Bytes() StringByteIterator
fn Runes() StringRuneIterator
```

or direct language iteration may make them unnecessary.

Materializing conversions use:

```sec
ToByteArray()
ToCharArray()
ToRuneArray()
```

Iteration must use iterator semantics or direct `for` support.

## 5.5 ToString

`string.ToString()` is an identity operation.

It is included for consistency with generic formatting and type interfaces.

```sec
impl string {
    fn ToString() Result[string, StringError] {
        return Ok(self)
    }
}
```

## 5.6 Allocation visibility

Methods that allocate must make failure and allocation policy explicit.

A method must not silently allocate merely because its name resembles a common
operation in another language.

Operations such as these may require later allocating variants:

```sec
Replace
ToUpper
ToLower
Join
Copy
```

They are not mandatory in the minimum core surface.

Whole-string case conversion is not a `string` member: it lives in
`stdlib/str` (`str.ToLower`, `str.ToUpper`, `str.ToTitle`), which makes its
allocation failure explicit (owner decision 2026-11-06). Scalar case mapping
stays on `rune` (`ToLower`, `ToUpper`, `ToTitle`) as the Unicode simple
mappings of the generated tables (§ 11.3).

## 5.7 Rune positions and byte access (MD-071)

The following members accept and return **zero-based Unicode-scalar (rune)
indexes**, not UTF-8 byte offsets:

```text
IndexOf(value)            IndexOf(value, start)     LastIndexOf(value)
GetRune(index)            RuneAt(index)
```

1. Every index in `0..self.Len` denotes a boundary between complete scalars.
2. Removed by MD-126 (2026-11-05): public `Slice(start, end)` no longer
   exists. Its replacement is the string range `text[start..<end]` or
   `try text[start..<end]` (§ 5.8, `collections.md` § 7.10), which uses the
   same rune units and `RangeError` identities but returns a borrowed
   `StringView`.
3. `IndexOf(value, start)` searches from rune index `start` and returns the rune
   index of the first exact match. A `start` beyond `self.Len` returns `None`.
   An empty `value` returns `Some(start)` when `start <= self.Len`.
4. `IndexOf(value)` equals `IndexOf(value, 0)`. `LastIndexOf(value)` returns the
   rune index of the last exact match; an empty `value` returns
   `Some(self.Len)`.
5. Searches are ordinal Unicode-scalar sequence searches with no
   normalization, case folding or locale rules.
6. `GetRune` returns `IndexError.OutOfBounds` and `RuneAt` panics when `index`
   is not below `self.Len`.

The separately named byte-access members `GetByte(index)`, `ByteAt(index)` and
`CharAt(index)` use **UTF-8 byte indexes** below `self.SizeOf` and are
documented as access to encoded bytes. No writable string byte reference
exists.

`CharAt(index)` is a permanent public convenience alias (MD-092, decided
2026-10-27; `rules/corrections/applied/MD-092-string-CharAt-byte-alias-correction-20261028.md`).
For every index it behaves exactly as `char(self.ByteAt(index))`:
- **Result.** It returns one encoded byte as a `char` with value `0..255`. It does not decode a scalar, inspect adjacent bytes or normalize, and its result never converts implicitly to `rune`.
- **Index domain.** Every byte index below `self.SizeOf` is valid, continuation bytes included. `self.Len` is not the bound.
- **Out of range.** An index at or beyond `SizeOf` has exactly `ByteAt`'s panic. There is no second bounds policy and no `Result`.
- **Behavior.** It is read-only, does not allocate and has no special ownership or lifetime behavior.
- **Delegation.** `ByteAt` remains the single authority for byte retrieval, and `CharAt` delegates to it.
- **Callers.** The member is neither deprecated nor scheduled for removal, and calling it raises no diagnostic. Callers that scan encoded ASCII bytes may use it, while callers that scan scalars use the rune members.

Implementations may scan UTF-8 bytes internally, including byte-based
substring matching and lazy iterators that keep byte and rune counters without
allocating, but must translate every externally visible position to rune
coordinates. Private byte-offset helpers such as `__StringSliceUnchecked`
receive only verified byte coordinates on scalar boundaries.

These rules apply to `string` only; array, `vector`, list, binary-view and
`char[]` positions keep the index semantics of their own types.

Hover and diagnostics name the unit of every `uint` position: `IndexOf`
returns rune indexes and `GetByte` takes a byte index.

---

# 6. Boolean

## 5.8 `StringView` (MD-126)

Decided 2026-11-05 (`rules/corrections/applied/MD-126-borrowed-string-ranges-rune-iteration-applied-20261105.md`). `StringView` is the compiler-known result of a
string range (`types.md`, `string`; `collections.md` § 7.10). It is not an
ordinary user `struct` and cannot be redeclared. Its complete required public
surface is:

```sec
impl StringView {
    property Len: uint { get }       // Unicode scalar count within the view
    property SizeOf: uint { get }    // UTF-8 byte count within the view

    fn IsEmpty() bool

    fn GetRune(index: uint) Result[rune, IndexError]
    fn RuneAt(index: uint) rune

    fn GetByte(index: uint) Result[byte, IndexError]
    fn ByteAt(index: uint) byte
    fn CharAt(index: uint) char

    fn StartsWith(prefix: StringView) bool

    fn ToString() Result[string, StringError]
}
```

The declarations state contract shapes, not that the type can be written in
source. Every member is non-consuming and read-only. `Len`, `SizeOf` and every
index are view-relative. `IsEmpty` is true exactly when `Len == 0`.
`GetRune`/`RuneAt` use rune indexes below `Len`; `GetByte`/`ByteAt`/`CharAt`
use UTF-8 byte indexes below `SizeOf` and expose encoded bytes read-only
without turning the view into `byte[]`. The `Get*` forms return
`IndexError.OutOfBounds`; the `*At` forms use the ordinary bounds panic.
`StartsWith` is an ordinal Unicode-scalar prefix comparison without
normalization, case folding or allocation.

Except for `ToString()`, no member allocates or materializes independent text.
`ToString()` is the explicit materialization: it returns the view's **text
content** (not a type summary) as an independently valid `string`, allocating
and copying unless the implementation proves the shared storage outlives the
result; allocation failure is `StringError.Allocation`.

No other `string` member is inherited by name. Bracket ranges apply to views
directly; there is no `.Slice()` member. Iteration yields `rune` by value
(`flowcontrol_for.md` § 19).

## 6.1 Intrinsic member

```sec
unsafe property ptr: RawPtr[bool] {
    get
}
```

## 6.2 Required method

```sec
impl bool {
    fn ToString() Result[string, StringError]
}
```

Logical negation remains an operator:

```sec
!value
```

No `Not()` method is required.

---

# 7. Signed integers

This section applies to:

```text
int
int8
int16
int32
int64
int128
int256
```

## 7.1 Intrinsic associated members

Spelling (decided 2026-10-26): numeric associated properties use the canonical
PascalCase spellings of `compiler_known_members.md` ("Fundamental numeric
associated properties"): `Min`, `Max`, `Bits` here and in § 8.1, and `Min`,
`Max`, `Epsilon`, `Infinity`, `NegativeInfinity`, `NaN` in § 9.1. No lowercase
migration spelling is accepted.

```sec
type property Min: T {
    get
}

type property Max: T {
    get
}

type property Bits: uint {
    get
}
```

Usage:

```sec
let smallest := int32.Min
let largest := int32.Max
let width := int32.Bits
```

## 7.2 Intrinsic instance member

```sec
unsafe property ptr: RawPtr[T] {
    get
}
```

## 7.3 Required methods

```sec
impl T {
    fn ToString() Result[string, StringError]
    fn ToString(format: string) Result[string, StringError]

    fn Abs() Result[T, OverflowError]

    fn Min(other: T) T
    fn Max(other: T) T
    fn Clamp(minimum: T, maximum: T) Result[T, RangeError]

    fn IsEven() bool
    fn IsOdd() bool

    property IsPositive: bool { get }
    property IsNegative: bool { get }

    fn CountOnes() uint
    fn CountZeros() uint
    fn LeadingZeros() uint
    fn TrailingZeros() uint

    fn RotateLeft(amount: uint) T
    fn RotateRight(amount: uint) T

    fn SwapBytes() T
}
```

The actual declarations are generated or instantiated for every signed integer
type.

`IsPositive` and `IsNegative` are read-only properties that compare the value
with zero; zero is neither. Every type that carries a sign has them: the signed
integers, the floats (§ 9.3) and the decimals (§ 10.2), and any signed type
added later. Unsigned integers do not. Owner decision (2026-12-29).

`Abs()` is fallible because the smallest signed value may not have a positive
representation in the same type.

---

# 8. Unsigned integers and byte

This section applies to:

```text
uint
uint8
uint16
uint32
uint64
uint128
uint256
byte
```

## 8.1 Intrinsic associated members

```sec
type property Min: T {
    get
}

type property Max: T {
    get
}

type property Bits: uint {
    get
}
```

## 8.2 Intrinsic instance member

```sec
unsafe property ptr: RawPtr[T] {
    get
}
```

## 8.3 Required methods

```sec
impl T {
    fn ToString() Result[string, StringError]
    fn ToString(format: string) Result[string, StringError]

    fn Min(other: T) T
    fn Max(other: T) T
    fn Clamp(minimum: T, maximum: T) Result[T, RangeError]

    fn IsEven() bool
    fn IsOdd() bool

    fn CountOnes() uint
    fn CountZeros() uint
    fn LeadingZeros() uint
    fn TrailingZeros() uint

    fn RotateLeft(amount: uint) T
    fn RotateRight(amount: uint) T

    fn SwapBytes() T
}
```

Unsigned types do not require `Abs()`.

## 8.4 Required byte radix formatting

**8.4(1)** In addition to the unsigned-integer surface, `byte` declares the
following nested enum and instance-method overload:

```sec
impl byte {
    enum ByteStringFormat {
        Decimal,
        Hexadecimal,
        Octal,
        Binary,
    }

    fn ToString(fmt: byte.ByteStringFormat) Result[string, StringError]
}
```

**8.4(2)** `byte.ByteStringFormat` is a closed format selector. This overload
formats the byte's unsigned numeric value using the selected radix:

| Format | Digits | Width | Zero | Maximum (`255`) |
|---|---|---|---|---|
| `Decimal` | `0`–`9` | 1–3, without leading zeros | `"0"` | `"255"` |
| `Hexadecimal` | `0`–`9`, `A`–`F` | exactly 2, padded with leading zeros | `"00"` | `"FF"` |
| `Octal` | `0`–`7` | exactly 3, padded with leading zeros | `"000"` | `"377"` |
| `Binary` | `0`, `1` | exactly 8, padded with leading zeros | `"00000000"` | `"11111111"` |

**8.4(3)** Digits are ASCII and ordered most significant first. The output has
no sign, radix prefix (`0x`, `0o`, `0b`), separators, whitespace or terminator.
For example, byte value `171` produces `"171"`, `"AB"`, `"253"` or
`"10101011"`, respectively. This enum overload does not interpret a format
string and is distinct from `ToString(format: string)`.

**8.4(4)** The result is an independent string. Materialization follows the
permitted allocation context and reports allocation failure through
`StringError.Allocation(AllocationError)`. The operation does not mutate the
byte. Its generated ASCII digits are valid UTF-8, so they cannot cause an
ordinary `InvalidUtf8` failure. The normal failure/cleanup contract of string
materialization applies; no hidden default allocator is introduced.

**8.4(5)** An implementation that builds a byte buffer of digits materializes
that text through the explicit core string-construction route
`string.FromByteArray` (§ 5.2, MD-109). Calling the buffer's `ToString()` would
format the collection rather than decode its contents (MD-091), and does not
implement this numeric formatting contract.

---

# 9. Floating-point types

This section applies to:

```text
float
float32
float64
```

## 9.1 Intrinsic associated members

```sec
type property Min: T {
    get
}

type property Max: T {
    get
}

type property Epsilon: T {
    get
}

type property Infinity: T {
    get
}

type property NegativeInfinity: T {
    get
}

type property NaN: T {
    get
}
```

For primitive binary floats, `Min` is the most negative finite value, `Max`
the largest positive finite value, and `Epsilon` the next representable value
above one minus one, in the selected format. `Infinity` and `NegativeInfinity`
are the signed infinities; `NaN` is the canonical quiet NaN. These definitions
integrate P20 float synchronization § 6. Named/unit/constrained associated
constants follow § 9.4 and never bypass its restrictions.


## 9.2 Intrinsic instance member

```sec
unsafe property ptr: RawPtr[T] {
    get
}
```

## 9.3 Required methods

```sec
impl T {
    fn ToString() Result[string, StringError]
    fn ToString(format: string) Result[string, StringError]

    // MD-150 (§ 9.4): read-only instance properties, not methods.
    property Abs: T { get }
    property IsFinite: bool { get }
    property IsInfinite: bool { get }
    property IsNaN: bool { get }
    property IsNormal: bool { get }
    property IsSubnormal: bool { get }
    property IsPositive: bool { get }
    property IsNegative: bool { get }
    property Floor: T { get }
    property Ceiling: T { get }
    property Truncate: T { get }
    property Round: T { get }

    fn Min(other: T) T
    fn Max(other: T) T
    fn Clamp(minimum: T, maximum: T) Result[T, RangeError]

    fn SquareRoot() Result[T, MathError]
}
```

The canonical source forms are `value.Abs`, `value.IsFinite`,
`value.IsInfinite`, `value.IsNaN`, `value.IsNormal`, `value.IsSubnormal`,
`value.IsPositive`, `value.IsNegative`,
`value.Floor`, `value.Ceiling`, `value.Truncate` and `value.Round`; the former
zero-argument call spellings are superseded and diagnosed, with no second
public API (MD-150 § 3(2)).

### 9.3.1 Primitive float member semantics

P20 float synchronization §§ 7–10 defines these semantics in the selected
binary format, independently of whether a member is a property or a method:

- `Min` and `Max` propagate NaN. For signed-zero ties `Min(-0,+0)` is `-0`
  and `Max(-0,+0)` is `+0`.
- `Clamp` fails with `RangeError.InvalidRange` if either bound is NaN or the
  minimum exceeds the maximum. A NaN value with valid bounds yields `Ok(NaN)`.
- `IsFinite`, `IsInfinite`, `IsNaN`, `IsNormal` and `IsSubnormal` are total
  format-based classification properties.
- `IsPositive` is `value > 0` and `IsNegative` is `value < 0` in ordinary
  floating comparison: both are false for NaN and for either signed zero, and
  the infinities follow their sign. They are not a test of the sign bit.
- `Floor` rounds toward negative infinity, `Ceiling` toward positive infinity,
  `Truncate` toward zero and `Round` to the nearest integral value with ties
  to even. These properties do not select a dynamic rounding environment.

The source surface and inheritance/contract rules remain §§ 9.3–9.4. This
installation does not supply the separately owned `SquareRoot` math contract.


## 9.4 Named, unit-bearing and constrained floats (MD-150)

Integrated 2026-11-28 from `rules/corrections/applied/md150-float-core-members-correction-20261125-20261128.md` (owner approved 2026-11-25). The correction holds the full text and conformance table; this section is its owning summary.

**§ 9.4(1)** The member family of §§ 9.1–9.3 applies to `float`, `float32`, `float64`, eligible named types over them (chained and concrete generic instantiations included), unit-bearing quantities over them and eligible named types over such quantities, under `compiler_known_members.md` § 14. Inheritance is not nominal equivalence and introduces no implicit conversion.

**§ 9.4(2)** Let `T` be the exact resolved receiver type, with its nominal identity, carrier, unit and all effective contracts. `Abs`, `Min`, `Max`, `Clamp`, `Floor`, `Ceiling`, `Truncate` and `Round` keep `T` as their success type; they never return the underlying primitive or drop a unit or contract. Classification properties return `bool` and examine the original carrier value. Members with their own result types (formatting, pointer access) keep them.

**§ 9.4(3)** The value-producing operations work on the receiver's numeric coordinate in its declared unit: no normalization to a base unit, prefix change or hidden conversion. `Floor` of `1.75<km>` is `1<km>`. Rounding before and after an explicit conversion are distinct operations.

**§ 9.4(4)** A computed value must satisfy every effective contract of `T` before it is a successful `T`. When the operation can violate a declared contract, the getter's public type is `Result[T, ContractError]` (`contracts.md` § 13.1, `ContractError.Violation { Kind, DeclarationIndex }`), read through ordinary Result handling; when the resolved type-level contract makes failure impossible there is no extra channel, and a receiver-specific proof never changes the signature. Classification adds no channel. `Min` and `Max` select a valid operand (P20 NaN and signed-zero rules) and stay total; `Clamp` keeps `Result[T, RangeError]` for invalid bounds. Example: for `type Offset float64 range -100..50`, `try value.Abs` of `-80` fails and never yields an `Offset` of `80`; `float64(value).Abs` is the explicit unconstrained value `80`.

**§ 9.4(5)** Each numeric argument of `Min`, `Max` and `Clamp` must have exactly `T` (carrier, nominal identity and unit). Contextual literal shaping may supply a literal of `T`; a typed argument of another type is rejected even when an implicit unit conversion or compatible dimension would otherwise apply, and two distinct named types over the same carrier are not interchangeable. An explicit conversion is the remedy.

**§ 9.4(6)** The associated properties `Min`, `Max`, `Epsilon`, `Infinity`, `NegativeInfinity` and `NaN` describe `T` and have type `T`. For a constrained type `Min`/`Max` are the least and greatest representable finite values its effective contracts admit; `Epsilon` keeps the P20 carrier value and exists only when that value satisfies the contracts; `Infinity`, `NegativeInfinity` and `NaN` exist only where carrier, unit domain and contracts admit them (a `range` or `finite` contract excludes them). An unavailable constant is a compile-time diagnostic naming the property and the restriction; it is never an `Option`, a runtime failure or a stripped contract. For `Offset`: `Min` is `-100`, `Max` is `50`, `Epsilon` is binary64 epsilon, the other three are unavailable.

**§ 9.4(7)** Every numeric type (integers, decimals and floats, unitless, unit-bearing and named) has the compiler-known associated property `type property Unit: Option[string] { get }`, written `TypeName.Unit`. It is `Some` of the declared unit's identity text (`Some("g")` for grams, never a base unit such as `Some("kg")`) and `None` without a unit (never an empty string). It is a compile-time constant of the resolved type, materialized through the static string and Option representation, with no per-instance field, reflection or allocation. It is distinct from unit metadata `<U>.Symbol`; qualified and structural units reuse the canonical unit-identity rendering, and MD-150 defines no new serialization grammar. There is no instance spelling.

**§ 9.4(8)** A helper for explicit magnitude changes between related units is not part of MD-150 (§ 11 of the correction).

Advanced mathematics such as trigonometric, logarithmic and exponential
functions belongs in a higher-level math module unless later promoted into
core.

---

# 10. Decimal

## 10.1 Intrinsic members

```sec
unsafe property ptr: RawPtr[decimal] {
    get
}

// Observes the signed decimal scale or changes it exactly.
property Scale: int32 {
    get
    try set requestedScale PrecisionError
}
```

`Scale` is the canonical spelling of the `int32` instance property of a
`decimal` value; it is not a static `decimal.Scale` on the type namespace and
not a method. Its domain is the whole signed interval `int32.Min ...
int32.Max`; negative scales are legal (MD-066, 2026-10-28, superseding the
former `uint8` property). The lowercase `scale` is a temporary migration
spelling resolving to the same member (`compiler_known_members.md`, "Legacy
lowercase member spellings"); it is not a second property or field.

The getter is infallible. A successful `try value.Scale = requestedScale`
leaves the mathematical value unchanged and commits exactly the requested
scale, updating the coefficient accordingly. If exact rescaling is impossible
the assignment fails with `PrecisionError` and neither coefficient nor scale
changes. The receiver must be a mutable, assignable place; a read-only `let`
may read `Scale` but not set it, and assignment without `try` is invalid
(`rules/errors/errorhandling.md` § 24). The setter never rounds.

The representation `decimal = { signed i64 coefficient, signed i32 scale }`
is fixed by `rules/memory/layout.md` § 19 and is not target-sized. The
coefficient is nevertheless not public: no `Coefficient` member and no
representation constructors or accessors exist. The universal unsafe `.ptr`
follows the ordinary pointer and addressability rules and is not an API to
bypass the scalar invariant.

## 10.2 Required methods

The following signatures are the complete approved public `decimal` member
family together with § 10.1 (MD-068, 2026-10-28). They are normative
signatures; core source provides valid bodies or the compiler-known intrinsic
boundary, with a documentation comment immediately before every member.

```sec
impl decimal {
    // Reports whether the mathematical value is integral.
    property IsInteger: bool { get }

    // Reports whether the mathematical value is zero.
    property IsZero: bool { get }

    // Reports whether the mathematical value is greater than zero.
    property IsPositive: bool { get }

    // Reports whether the mathematical value is less than zero.
    property IsNegative: bool { get }

    // Returns -1, 0, or 1 according to the mathematical sign.
    property Sign: int { get }

    // Formats the invariant, scale-preserving round-trip representation.
    fn ToString() Result[string, StringError]

    // Formats using an explicit invariant format code.
    fn ToString(format: string) Result[string, StringError]

    // Formats using explicit decimal and grouping separators.
    fn ToString(format: string, decimalSeparator: string, groupSeparator: string) Result[string, StringError]

    // Returns the mathematical absolute value, or an overflow error.
    fn Abs() Result[decimal, OverflowError]

    // Returns the lesser numeric operand, retaining this receiver on a tie.
    fn Min(other: decimal) decimal

    // Returns the greater numeric operand, retaining this receiver on a tie.
    fn Max(other: decimal) decimal

    // Restricts the value to an inclusive, validated numeric interval.
    fn Clamp(minimum: decimal, maximum: decimal) Result[decimal, RangeError]

    // Returns the greatest mathematical integer not exceeding this value.
    fn Floor() decimal

    // Returns the least mathematical integer not below this value.
    fn Ceiling() decimal

    // Returns the whole-number value truncated toward zero.
    fn Truncate() decimal

    // Rounds to a mathematical integer using nearest-even.
    fn Round() decimal

    // Rounds to the exact requested output scale using nearest-even.
    fn RoundTo(scale: int32) Result[decimal, PrecisionError]

    // Rounds once to the exact requested scale using the given mode.
    fn RoundTo(scale: int32, mode: RoundingMode) Result[decimal, PrecisionError]

    // Changes output scale exactly, never rounding.
    fn Rescale(scale: int32) Result[decimal, PrecisionError]

    // Removes exact trailing coefficient zeros without changing the value.
    fn Normalize() decimal

    // Converts to target-sized int without inexact rounding.
    fn ToInt() Result[int, ConversionError]

    // Converts to target-sized int using an explicit rounding policy.
    fn ToInt(mode: RoundingMode) Result[int, ConversionError]

    // Converts to fixed-width int32 without inexact rounding.
    fn ToInt32() Result[int32, ConversionError]

    // Converts to fixed-width int32 using the requested rounding policy.
    fn ToInt32(mode: RoundingMode) Result[int32, ConversionError]

    // Converts to fixed-width int64 without inexact rounding.
    fn ToInt64() Result[int64, ConversionError]

    // Converts to fixed-width int64 using the requested rounding policy.
    fn ToInt64(mode: RoundingMode) Result[int64, ConversionError]

    // Converts to fixed-width int128 without inexact rounding.
    fn ToInt128() Result[int128, ConversionError]

    // Converts to fixed-width int128 using the requested rounding policy.
    fn ToInt128(mode: RoundingMode) Result[int128, ConversionError]

    // Converts to target-sized binary float using nearest-even.
    fn ToFloat() Result[float, ConversionError]

    // Converts to target-sized binary float using an explicit rounding mode.
    fn ToFloat(mode: RoundingMode) Result[float, ConversionError]

    // Converts to binary float32 using nearest-even.
    fn ToFloat32() Result[float32, ConversionError]

    // Converts to binary float32 using an explicit rounding mode.
    fn ToFloat32(mode: RoundingMode) Result[float32, ConversionError]

    // Converts to binary float64 using nearest-even.
    fn ToFloat64() Result[float64, ConversionError]

    // Converts to binary float64 using an explicit rounding mode.
    fn ToFloat64(mode: RoundingMode) Result[float64, ConversionError]
}
```

`IsInteger`, `IsZero`, `IsPositive`, `IsNegative` and `Sign` are read-only
properties, read without parentheses: a parameterless query of value state is
a property, while a transformation is a method even without arguments
(`Normalize()`, `Round()`, `Abs()`). The former method forms `IsInteger()`,
`IsZero()` and `Sign()` are superseded. No `IsEven`/`IsOdd` member exists on
`decimal`, and no `As*` alias of the `To*` conversions exists.

## 10.3 Rounding modes

Numeric core declares the one rounding-policy enumeration
(`sec/core/rounding.sec`, MD-015, 2026-10-13):

```sec
enum RoundingMode {
    NearestEven
    NearestAwayFromZero
    TowardZero
    AwayFromZero
    Ceil
    Floor
}
```

`RoundingMode` belongs to core's numeric API, not to `core/error.sec`, and is
available without importing `stdlib/math`. An explicit conversion that accepts
a rounding policy takes it as a `RoundingMode` argument and applies it exactly
once to the exact mathematical result; no mode is ever selected implicitly.
Numeric and unit conversions (`T(value, mode)`, `T<U>(value, mode)`) are
defined in `rules/types/units.md` "Explicit rounding" (MD-047, 2026-10-13) and
the time-quantity conversion `duration(q, mode)` in
`rules/types/temporal.md` § 5.6. An ordinary `math.Round()` belongs to
`stdlib/math` and consumes this enum; its overload family is specified by the
`stdlib/math` rulebook, not here, and no other rounding enum exists.

## 10.4 `decimal128`

`decimal128` is an independent built-in type, not an alias of `decimal`, not
a binary float and not a silent promotion target. Its representation is
`{ signed i128 coefficient, signed i32 scale }` (`rules/memory/layout.md`
§ 19). Its public core members mirror §§ 10.1–10.2 exactly, with every
receiver, operand and result use of `decimal` replaced by `decimal128`
(MD-068, 2026-10-28). The complete inventory is:

```sec
impl decimal128 {
    // Observes the signed decimal scale or changes it exactly.
    property Scale: int32 {
        get
        try set requestedScale PrecisionError
    }

    // Reports whether the mathematical value is integral.
    property IsInteger: bool { get }

    // Reports whether the mathematical value is zero.
    property IsZero: bool { get }

    // Reports whether the mathematical value is greater than zero.
    property IsPositive: bool { get }

    // Reports whether the mathematical value is less than zero.
    property IsNegative: bool { get }

    // Returns -1, 0, or 1 according to the mathematical sign.
    property Sign: int { get }

    // Formats the invariant, scale-preserving round-trip representation.
    fn ToString() Result[string, StringError]

    // Formats using an explicit invariant format code.
    fn ToString(format: string) Result[string, StringError]

    // Formats using explicit decimal and grouping separators.
    fn ToString(format: string, decimalSeparator: string, groupSeparator: string) Result[string, StringError]

    // Returns the mathematical absolute value, or an overflow error.
    fn Abs() Result[decimal128, OverflowError]

    // Returns the lesser numeric operand, retaining this receiver on a tie.
    fn Min(other: decimal128) decimal128

    // Returns the greater numeric operand, retaining this receiver on a tie.
    fn Max(other: decimal128) decimal128

    // Restricts the value to an inclusive, validated numeric interval.
    fn Clamp(minimum: decimal128, maximum: decimal128) Result[decimal128, RangeError]

    // Returns the greatest mathematical integer not exceeding this value.
    fn Floor() decimal128

    // Returns the least mathematical integer not below this value.
    fn Ceiling() decimal128

    // Returns the whole-number value truncated toward zero.
    fn Truncate() decimal128

    // Rounds to a mathematical integer using nearest-even.
    fn Round() decimal128

    // Rounds to the exact requested output scale using nearest-even.
    fn RoundTo(scale: int32) Result[decimal128, PrecisionError]

    // Rounds once to the exact requested scale using the given mode.
    fn RoundTo(scale: int32, mode: RoundingMode) Result[decimal128, PrecisionError]

    // Changes output scale exactly, never rounding.
    fn Rescale(scale: int32) Result[decimal128, PrecisionError]

    // Removes exact trailing coefficient zeros without changing the value.
    fn Normalize() decimal128

    // Converts to target-sized int without inexact rounding.
    fn ToInt() Result[int, ConversionError]

    // Converts to target-sized int using an explicit rounding policy.
    fn ToInt(mode: RoundingMode) Result[int, ConversionError]

    // Converts to fixed-width int32 without inexact rounding.
    fn ToInt32() Result[int32, ConversionError]

    // Converts to fixed-width int32 using the requested rounding policy.
    fn ToInt32(mode: RoundingMode) Result[int32, ConversionError]

    // Converts to fixed-width int64 without inexact rounding.
    fn ToInt64() Result[int64, ConversionError]

    // Converts to fixed-width int64 using the requested rounding policy.
    fn ToInt64(mode: RoundingMode) Result[int64, ConversionError]

    // Converts to fixed-width int128 without inexact rounding.
    fn ToInt128() Result[int128, ConversionError]

    // Converts to fixed-width int128 using the requested rounding policy.
    fn ToInt128(mode: RoundingMode) Result[int128, ConversionError]

    // Converts to target-sized binary float using nearest-even.
    fn ToFloat() Result[float, ConversionError]

    // Converts to target-sized binary float using an explicit rounding mode.
    fn ToFloat(mode: RoundingMode) Result[float, ConversionError]

    // Converts to binary float32 using nearest-even.
    fn ToFloat32() Result[float32, ConversionError]

    // Converts to binary float32 using an explicit rounding mode.
    fn ToFloat32(mode: RoundingMode) Result[float32, ConversionError]

    // Converts to binary float64 using nearest-even.
    fn ToFloat64() Result[float64, ConversionError]

    // Converts to binary float64 using an explicit rounding mode.
    fn ToFloat64(mode: RoundingMode) Result[float64, ConversionError]
}
```

The declarations belong in the trusted core source (`sec/core/decimal128.sec`)
and the compiler-known registry with the same signatures as `decimal`; no
member may be advertised by tooling without implementation or a gate-aware
diagnostic.

## 10.5 Scale, rounding and value members

(1) `Rescale(scale)` returns a new value with exactly the requested scale and
unchanged mathematical value, or a `PrecisionError`; it never rounds. The
`Scale` setter applies the same exact criterion transactionally to a mutable
receiver.

(2) `RoundTo(scale)` and `RoundTo(scale, mode)` return a new value with exactly
the requested scale, or a `PrecisionError`. The one-argument form uses
`RoundingMode.NearestEven`; the mode is applied once to the original
mathematical value. The receiver is not mutated.

(3) `PrecisionError` keeps its members (§ 20.1):

| Variant | Applies when |
|---|---|
| `PrecisionLoss` | An operation requiring exact scaling would need a non-integer coefficient at the requested scale. |
| `PrecisionExhausted` | The required (exact, or once-rounded) coefficient at the explicitly requested scale does not fit the signed coefficient width. |
| `ScaleOverflow` | An operation requires a representational scale outside the signed `int32` domain; a valid explicit `int32` target scale alone does not cause it. |

`RoundTo` never reports `PrecisionLoss` merely because it rounds. `Rescale`
and the `Scale` setter report `PrecisionLoss` for a non-integral desired
coefficient and `PrecisionExhausted` when the exact integral coefficient would
overflow. Zero can be rescaled or rounded to every legal `int32` scale.

(4) `Floor()`, `Ceiling()`, `Truncate()` and `Round()` return the same decimal
type directly; `Round()` uses nearest-even. Their whole-number result prefers
scale zero and otherwise the nearest valid exact scale.

(5) `Normalize()` is infallible and nonmutating: it removes exact trailing
coefficient zeros while decreasing the scale, stopping at `int32.Min`, without
changing the value. Any zero normalizes to coefficient zero and scale zero.
Normalization is never applied implicitly to a result that should keep its
preferred or requested scale.

(6) `Min(other)` and `Max(other)` compare numeric values and return one
operand's unchanged representation; on mathematical equality the receiver
wins. `Clamp(minimum, maximum)` uses an inclusive interval, returns
`RangeError.InvalidRange` when `minimum > maximum`, returns the receiver
unchanged inside the range (including equality at a bound), and otherwise
returns the selected bound with its own coefficient and scale. Numerically
equal bounds are valid.

(7) `Abs()` preserves the scale and returns `Result[..., OverflowError]`,
because the minimum negative coefficient has no positive counterpart. It never
changes scale to avoid the error. `Min`/`Max` are infallible.

## 10.6 Conversion members

(1) `ToInt*` and `ToFloat*` are the only decimal convenience conversions.
`ToInt()` returns target-sized `int`; `ToInt32`, `ToInt64` and `ToInt128` have
fixed widths. Without a `RoundingMode` they require an exact integral value
and otherwise return `ConversionError.PrecisionLoss` or
`ConversionError.OutOfRange`; with a mode the integer is computed by one
rounding of the exact value and range-checked afterwards.

(2) `ToFloat()` returns target-sized binary `float` (MD-014); `ToFloat32` and
`ToFloat64` have fixed widths. They round with nearest-even by default or the
explicit mode, computed from the exact decimal rational, never from a
truncated intermediate or a host float. An unrepresentable value fails with
`ConversionError` rather than becoming infinity; underflow follows the
selected mode's binary rules.

(3) These members do not redefine the explicit `TargetType(value)` and
`TargetType(value, mode)` conversion grammar (`rules/types/units.md`
"Explicit rounding"), and no implicit conversion is inferred from them.

(4) `Parse()` and unsigned `ToUInt*` conversions are deferred to a separate
decision and are not part of the core surface (MD-066/MD-067/MD-068 § 10(9)).

## 10.7 Formatting

The three `ToString` overloads are deterministic and independent of the host
locale:

| Format | Meaning |
|---|---|
| `R` (and default `ToString()`) | Invariant, exact, scale-preserving round-trip text; exponent notation when needed to avoid pathological size; restoring the value restores `Scale`. |
| `G` | General compact numeric text; redundant trailing zeros need not be kept. |
| `F<n>` | A fixed number of fractional digits for display. |
| `N<n>` | Fixed digits with whole-part grouping in threes. |
| `E<n>` | Scientific notation with the given display precision. |

`ToString(format, decimalSeparator, groupSeparator)` takes explicit separator
strings; the grouping separator may be empty:

```sec
let value := 1234567.50m
let us := try value.ToString("N2", ".", ",")
let eu := try value.ToString("N2", ",", ".")
let spaced := try value.ToString("N2", ",", " ")
// us     == "1,234,567.50"
// eu     == "1.234.567,50"
// spaced == "1 234 567,50"
```

`R` text (MD-146, owner decision 2026-11-20; the Java `BigDecimal.toString`
rule):

(1) Let `adjusted = digitCount(coefficient) - 1 - Scale`. The digit count of
a zero coefficient is 1.

(2) When `Scale >= 0` and `adjusted >= -6`, plain notation is used. Every
coefficient digit is written, with a point before the last `Scale` digits.
Below one, the text starts with `0.` followed by the leading zeros. A
negative value has a leading `-`.

(3) Otherwise the text is `d[.ddd]E<+|-><adjusted>`: the first coefficient
digit, a point and the remaining coefficient digits when there are any, then
`E`, a mandatory sign and the decimal `adjusted` value.

(4) Examples: `1234.456` at `Scale` 4 is `"1234.4560"`; `0.000001` is
`"0.000001"`; `1` at `Scale` 7 is `"1E-7"`; `12` at `Scale` -2 is `"1.2E+3"`.

(5) The mapping is injective. Reading an `R` text restores the coefficient
from its digits and `Scale = fraction digits - exponent`, where a plain text
has exponent 0. Any future text-to-decimal surface (`Parse()` stays deferred
under § 10.6(4)) must read every `R` text this way, so that the round trip
restores both the value and `Scale`.

Display precision may round the rendered text with nearest-even; it never
mutates the value or its `Scale`. `R` never loses value or scale information.
Invalid format strings follow the `StringError`/`FormatError` contract, and
`string(numericValue)` uses the default `ToString()` formatting (MD-051).

---

# 11. Character and rune

The exact distinction between `char` and `rune` is defined by the type rules.

Both are built-in types and support `.ptr` when addressable.

## 11.1 Character

```sec
impl char {
    fn ToString() Result[string, StringError]

    fn IsDigit() bool
    fn IsLetter() bool
    fn IsLetterOrDigit() bool
    fn IsWhitespace() bool
    fn IsControl() bool
}
```

## 11.2 Rune

```sec
impl rune {
    fn ToString() Result[string, StringError]

    property IsDigit: bool { get }
    property IsLetter: bool { get }
    property IsLetterOrDigit: bool { get }
    property IsWhitespace: bool { get }
    property IsControl: bool { get }

    property IsAscii: bool { get }
    property Utf8Length: uint { get }
}
```

Simple one-to-one case conversion may later be added.

Full Unicode case conversion belongs on strings because one rune may map to
multiple runes.


### 11.2.1 Rune case mapping (2026-11-06)

`rune.ToLower()`, `ToUpper()` and `ToTitle()` are the Unicode simple case
mappings (UnicodeData.txt fields 12–14, titlecase falling back to uppercase)
from the generated table `sec/core/unicode_case_generated.sec`. A rune without
a mapping maps to itself.

The full mappings are public so that `stdlib/str` can materialize whole-string
conversion from the canonical lower-layer data (owner decision 2026-11-06;
`stdlib_str.md` § 9.4):

```sec
type RuneCaseMapping struct {
    Count: uint,   // 1, 2 or 3
    First: rune,
    Second: rune,  // U+0000 beyond Count
    Third: rune,
}

impl rune {
    fn FullLowercase() RuneCaseMapping   // unconditional SpecialCasing, else simple
    fn FullUppercase() RuneCaseMapping   // U+00DF -> "SS"
    fn FullTitlecase() RuneCaseMapping   // U+00DF -> "Ss"
    fn FullCaseFold() RuneCaseMapping    // CaseFolding.txt C+F, U+00DF -> "ss"
}
```

None of them allocates. Context-dependent mappings (Final_Sigma) and
language-specific ones (tr, az, lt; Turkic T folding) are not applied by these
members; `str.ToLower` applies Final_Sigma from the surrounding text. The
tables are generated by `go run ./cmd/unicodegen` into
`sec/core/unicode_full_case_generated.sec`.

## 11.3 Generated Unicode scalar classification

Rune classification uses the repository-pinned Unicode Character Database
18.0.0, independent of the Go toolchain. `cmd/unicodegen` validates the SHA-256
of every input before generating immutable tables. Runtime classification
uses shared core data, requires no external Unicode files and allocates nothing.
`go run ./cmd/unicodegen -check` checks all generated artifacts without writing.

1. Generate all 30 General_Category values and the eight aggregate categories
   `L`, `LC`, `M`, `N`, `P`, `S`, `Z`, `C`. Each has a rune property
   `IsCategory<value>` (for example `IsCategoryLu`, `IsCategoryNd`,
   `IsCategoryLC`) and a corresponding `unicode.IsCategory<value>(ch)` function.
   Categories include unassigned (`Cn`) and private-use (`Co`) scalars.
   Surrogates are not runes: `IsCategoryCs` is always false, and no generated
   rune table contains surrogate literals or ranges crossing the surrogate gap.
2. Generate every binary property in the pinned `DerivedCoreProperties.txt`,
   `PropList.txt` and `emoji/emoji-data.txt`. The public spelling is `Is` followed
   by the Unicode property name with underscores removed (for example
   `IsAlphabetic`, `IsCaseIgnorable`, `IsIDStart`, `IsEmojiPresentation`).
   Enumerated `Indic_Conjunct_Break` (`InCB`) values are not binary properties
   and are not exposed as a boolean `IsInCB`.
3. Existing public spellings take precedence: `White_Space` is `IsWhitespace`,
   `Noncharacter_Code_Point` is `IsNoncharacter`, `Hex_Digit` is
   `IsUnicodeHexDigit`, and `ASCII_Hex_Digit` is `IsAsciiHexDigit`.
   `IsLetter`, `IsLowerLetter`, `IsUpperLetter`, `IsTitleLetter`,
   `IsUnicodeDigit`, `IsControl`, `IsPunctuation`, `IsSymbol`,
   `IsCombiningMark`, `IsNumber`, `IsSeparator` select respectively
   `L`, `Ll`, `Lu`, `Lt`, `Nd`, `Cc`, `P`, `S`, `M`, `N`, `Z`.
   The binary `Lowercase`/`Uppercase` properties are distinct from `Ll`/`Lu`.
   Existing `IsDigit` and `IsHexDigit` keep their ASCII-only meanings.
4. `IsEmoji` tests the exact Unicode `Emoji` property, not approximate Unicode
   blocks. It includes keycap bases such as `#`, `*` and ASCII digits.
   `IsEmojiPresentation`, `IsEmojiModifier`, `IsEmojiModifierBase`,
   `IsEmojiComponent` and `IsExtendedPictographic` retain their separate Unicode
   meanings. A scalar predicate does not recognize an emoji sequence, grapheme
   cluster or rendered glyph; no sequence segmentation is implied.
5. Every legal rune is a Unicode scalar, including noncharacters.
   `IsValid` therefore returns true for safe rune values; `IsNoncharacter`
   is an independent classification, including every plane's U+xxFFFE/U+xxFFFF.
6. These tables define classification only. Case mappings, full/contextual
   casing, normalization, grapheme segmentation and sequence recognition require
   their own APIs and behavior contracts. Parsed casing input is not proof of a
   complete public casing API.

Data definitions: [UAX #44](https://www.unicode.org/reports/tr44/) and
[UTS #51](https://www.unicode.org/reports/tr51/). Versioned inputs are kept in
`third_party/unicode/18.0.0/ucd/` and are consumed offline after pinning.

---

# 12. Arrays

This section applies to fixed arrays using the final Sec postfix array syntax.

## 12.1 Compiler-known properties

```sec
property Len: uint {
    get
}

property IsEmpty: bool {
    get
}

unsafe property Ptr: RawPtr[T] {
    get
}

property SizeOf: uint {
    get
}
```

## 12.2 Required methods

```sec
impl T[N] {
    fn ToString() Result[string, StringError]
}
```

Borrowed views are formed with the explicit reference-slicing syntax from
`collections.md`. `AsSlice`, `AsMutableSlice`, `First`, and `Last` are not
universal array members.

Methods requiring equality, ordering, copying or allocation may be added through
generic constraints later.

Examples:

```sec
Contains
IndexOf
Sort
Map
Filter
```

They are not mandatory in the minimum core surface.

---

# 13. Slices

Slices are non-owning views.

## 13.1 Compiler-known properties

```sec
property Len: uint {
    get
}

property IsEmpty: bool {
    get
}

unsafe property Ptr: RawPtr[T] {
    get
}

property SizeOf: uint {
    get
}
```

The `.Len` property and global `len(slice)` are the same exact, non-consuming
`uint` element count (§ 1.4). No signed-length observation or implicit narrowing
is introduced. Shared slices are copyable, mutable slices move-only; both are
trivially destructible and own no elements. Their explicit range construction,
canonical `RangeError` precedence and `IndexError.OutOfBounds` element checks
are specified in `rules/collections/collections.md` §§ 7.1–7.6. Dynamic
reference validity is checked first; spatial `try` handling never catches
`panic.invalid-reference-generation`. Slice `==`/`!=` remain invalid.

## 13.2 Required shared-slice methods

```sec
impl ref T[] {
    fn ToString() Result[string, StringError]
}
```

## 13.3 Required mutable-slice methods

```sec
impl ref mut T[] {
    fn Reverse() void
    fn Fill(value: T) void where T: Copy
}
```

Sub-slices are formed with explicit reference slicing. The core library does
not add `Slice`, iterator-helper, `First`, or `Last` members. Iteration uses the
language's ordinary collection iteration protocol.

`Contains`, `IndexOf`, and similar conveniences are not privileged core
members; they require ordinary library APIs and the corresponding generic
constraints.

---

# 14. RawPtr

`RawPtr[T]` is compiler-known and unsafe.

Minimum operations:

```sec
impl RawPtr[T] {
    unsafe fn Read() T
    unsafe fn Write(value: T) void

    unsafe fn Offset(elements: int) RawPtr[T]
    unsafe fn AddBytes(bytes: int) RawPtr[byte]

    unsafe fn Difference(other: RawPtr[T]) int
}
```

Null-related members are added only when null semantics are finalized.

Raw pointer operations do not create ownership.

---

# 15. ToString and formatting

`ToString()` is part of the minimum core surface for fundamental printable
types.

Required:

```sec
fn ToString() Result[string, StringError]
```

Numeric types also provide:

```sec
fn ToString(format: string) Result[string, StringError]
```

Every `ToString`, including each overload, returns exactly
`Result[string, StringError]` (decision 2026-10-03, MD-035; see
`rules/compiler/compiler_known_members.md` "Uniform `ToString` result").

`.ToString()` is the preferred numeric-to-text spelling. The explicit
conversion `string(numericValue)` is the same operation as the numeric type's
no-argument `ToString()` — same default formatting, same
`Result[string, StringError]` result and failure — and has no format overload
(`types.md`, "Numeric-to-text conversion", MD-051, 2026-10-17).

This primitive `string(number)` convenience is not inherited by named string
types (MD-093, 2026-10-26). For `type Name string`, `Name(number)` is invalid,
including under `try`. Prefer `try Name(number.ToString())`: first materialize
text with its `StringError` channel, then perform the ordinary nominal
conversion and any independently fallible `ConversionError.Contract` checks.
`Name(try number.ToString())` is valid only when the outer conversion is
infallible or is separately protected. General `try` boundaries and declared
error-channel compatibility remain defined by `errorhandling.md` §§ 11–14.

Higher-level formatting with heterogeneous arguments builds on the general
heterogeneous native variadic type packs (`rules/declarations/functions.md`
§ 38A, MD-117); core defines no formatting-only argument rule, and the public
`fmt` surface is decided separately (MD-118).

## 15.1 `StringError`

`StringError` is the one compiler-known failure family of text. Every
`ToString`, every runtime interpolation, and every runtime string concatenation
under `try` fails with it, so all text-producing operations share one error
channel; `+` and `+=` without `try` panic instead (MD-039,
`rules/foundations/operators.md`):

```sec
type StringError union error {
    Allocation(AllocationError),
    Format(FormatError),
    InvalidUtf8(uint),
    InvalidCodePoint,
    OutOfBounds,
}

enum FormatError error {
    InvalidFormat,
    UnsupportedFormat,
    InvalidSpecifier,
    InvalidPrecision,
}
```

`Allocation` carries the `AllocationError` of a failed text materialization.
`Format` carries the `FormatError` of a format overload such as
`ToString(format)` whose format is invalid or unsupported at run time.
`InvalidUtf8`, `InvalidCodePoint`, and `OutOfBounds` remain members of the
shared string error family; they are not all reachable from every conversion.
Strict `string.FromByteArray` decoding reports `InvalidUtf8(offset)` with the
zero-based byte offset of the leading byte of the first malformed or truncated
UTF-8 sequence; strict decoding reports it instead of producing a malformed
string (§ 5.2, MD-050). Safe `FromRuneArray` input cannot produce
`InvalidCodePoint`. `StringError` and `FormatError` are
compiler-known identities; trusted core supplies their source declarations and
ordinary code cannot redeclare them.

The format-string overload allows concise formatting rules.

Format strings must be validated at compile time when the argument is a
compile-time literal and the format grammar is known. A format that is known
only at run time and is invalid or unsupported fails with
`StringError.Format`.

A higher-level strongly typed formatting API may later be added.

Examples may include:

```sec
value.ToString("D")
value.ToString("X")
value.ToString("N2")
value.ToString("E4")
```

The exact format grammar is defined in a separate formatting rule.

The presence of `ToString()` on `string` is intentional even though it returns
`Ok` with the same value.

---

# 16. Named and related types

A named type remains semantically distinct from its underlying type.

Example:

```sec
type Speed decimal
type CustomerID uint64
```

Core behavior may be made available to related named types when the operation is
valid and preserves the named type's semantics.

## 16.1 Related-type inheritance rule

A named type may receive a builtin/core member from its underlying type when all
of the following are true:

- the operation is representation-compatible,
- the operation does not erase nominal identity,
- the operation does not bypass contracts,
- the operation does not bypass unit semantics,
- the operation does not introduce an implicit conversion,
- the result type can be correctly substituted.

Examples:

```sec
Speed.IsZero() -> bool
Speed.Abs() -> Result[Speed, OverflowError]
Speed.Min(other: Speed) -> Speed
CustomerID.ToString() -> Result[string, StringError]
```

Not automatically inherited:

- operations whose parameter uses the raw underlying type,
- operations whose result would silently become the raw underlying type,
- operations that violate a range or unit contract,
- operations that would permit invalid cross-domain arithmetic.

In particular, primitive numeric-to-text conversion into `string` does not
authorize direct conversion into a named string type. Materialization and
nominal validation remain explicit, ordered operations (§ 15; MD-093).

## 16.2 Sema substitution

When resolving an inherited core member:

- `Self` is substituted with the named type,
- parameters using the underlying type as the receiver domain are substituted
  with the named type when the operation is type-preserving,
- return types are substituted with the named type when valid,
- non-type-preserving members retain their declared result type,
- contract checks remain active,
- unit algebra remains active.

The compiler must not treat this as an implicit cast.

---

# 17. Core loading and compilation

The core library is conceptually present in every compilation.

It does not require an explicit import.

## 17.1 Compilation order

Recommended order:

1. Register compiler builtin types.
2. Register compiler intrinsic members.
3. Load and parse the core module.
4. Register privileged `impl` blocks for built-in types.
5. Register core error types.
6. Register core generic types such as `Option` and `Result`.
7. Complete core declaration resolution.
8. Load user modules.
9. Perform ordinary semantic analysis.
10. Instantiate related-type members as required.

Core declarations must be available before user function bodies are checked.

## 17.2 No source injection into user files

The compiler must not prepend core source text to user source files.

The core module is loaded as a separate compiler-owned module.

This preserves:

- source positions,
- diagnostics,
- module boundaries,
- incremental compilation,
- tooling behavior,
- AST integrity.

---

# 18. AST integration

## 18.1 Ordinary AST nodes

Core source uses the same AST nodes as ordinary Sec source:

- `ImplDeclaration`,
- `FunctionDeclaration`,
- `PropertyDeclaration`,
- `TypeDeclaration`,
- `EnumDeclaration`,
- `UnionDeclaration`,
- `InterfaceDeclaration`.

Builtin member use also uses ordinary expressions:

- `MemberExpression`,
- `CallExpression`,
- `AssignmentExpression`,
- `IndexExpression`.

The parser must not create separate syntax nodes for each core method.

## 18.2 Intrinsic declarations

Compiler intrinsics should be represented in the declaration model even when
they have no ordinary source body.

Suggested semantic declaration metadata:

```text
BuiltinMember
    Name
    TargetType
    MemberKind
    ReceiverMode
    Parameters
    ReturnType
    IntrinsicID
    UnsafeRequired
    AddressableRequired
    TypeLevel
```

Possible member kinds:

```text
IntrinsicProperty
IntrinsicMethod
CoreMethod
CoreAssociatedFunction
```

Possible intrinsic IDs:

```text
StringLen
ValuePtr
ArrayLen
SliceLen
IntegerMin
IntegerMax
IntegerBits
FloatNaN
FloatInfinity
```

AST may hold synthetic declaration nodes, but intrinsic identity must be carried
into Semantic IR.

## 18.3 Synthetic source positions

Compiler-generated intrinsic declarations must use a distinct synthetic source
location.

Diagnostics should still point primarily to the user's member access or call.

Core source declarations should point to the actual core source file when
compiler diagnostics refer to their implementation.

---

# 19. Semantic analysis integration

## 19.1 Unified member table

Sema should use one member-resolution system for:

- user-defined methods,
- core methods,
- intrinsic properties,
- intrinsic methods,
- associated functions,
- properties,
- fields,
- register fields.

Suggested structure:

```text
TypeMembers
    Fields
    Properties
    Methods
    AssociatedFunctions
    Intrinsics
```

A lookup for:

```sec
value.Member
```

must consider the resolved type and its related-type rules.

A lookup for:

```sec
Type.Member
```

must consider type-level members and associated functions.

## 19.2 Core registry

The semantic analyzer should maintain a core registry:

```text
CoreRegistry
    BuiltinTypes
    BuiltinMembers
    CoreImpls
    CoreErrors
    RelatedTypeRules
    IntrinsicDefinitions
```

The registry is initialized once per compilation context.

## 19.3 Related type lookup

Member resolution order for a named type should be:

1. Direct members declared on the named type.
2. Direct privileged core members declared for that exact type.
3. Eligible related members from the underlying builtin type.
4. Interface-provided callable surface where applicable.
5. Failure diagnostic.

Direct members must be able to override eligible inherited core behavior where
the language permits overriding.

The compiler must reject ambiguous member surfaces.

## 19.4 Overload resolution

Core methods participate in ordinary overload resolution.

Return type alone must not distinguish overloads.

Example:

```sec
value.ToString()
value.ToString("N2")
```

are distinguished by parameter count and parameter types.

## 19.5 Unsafe checking

Intrinsic metadata must carry whether unsafe context is required.

For:

```sec
value.ptr
```

Sema must check:

- current unsafe context,
- addressability,
- source type,
- resulting `RawPtr` type,
- volatility,
- target restrictions where applicable.

## 19.6 Lowering

After Sema resolves a member, Semantic IR must explicitly record the operation.

Examples:

```text
CoreCall
IntrinsicRead
IntrinsicAddressOf
StringLength
ArrayLength
SliceLength
IntegerIntrinsic
```

LLVM or MLIR must not infer high-level core semantics from source syntax.

---

# 20. Standard core errors

Core defines errors that are required by fundamental language operations and do
not naturally belong to an optional standard-library module.

These errors are always available.

The exact representation may use enums, unions or named error types according to
the final error-type rules.

## 20.1 Required minimum errors

```sec
enum OverflowError {
    Overflow
}

enum DivisionByZeroError {
    DivisionByZero
}

// Failures of checked built-in arithmetic operations.
enum ArithmeticError error {
    // Arithmetic overflow not described by a more specific applicable variant.
    Overflow

    // Division or remainder was attempted with a zero divisor.
    DivisionByZero

    // A shift count is invalid for the selected integer type.
    InvalidShift

    // No valid signed decimal scale can represent the mathematical result.
    ScaleOverflow

    // Exact decimal digits exceed the selected coefficient's capacity.
    PrecisionExhausted
}

enum EnumValueError {
    UndeclaredValue
    OutOfRange
}

enum RangeError {
    InvalidRange
    StartAfterEnd
    OutOfBounds
}

enum IndexError error {
    OutOfBounds
}

enum PrecisionError {
    PrecisionLoss
    ScaleOverflow
    PrecisionExhausted
}

enum FormatError {
    InvalidFormat
    UnsupportedFormat
    InvalidSpecifier
    InvalidPrecision
}

enum EncodingError {
    InvalidEncoding
    InvalidUtf8
    InvalidCodePoint
}

enum MathError {
    DomainError
    Overflow
    Underflow
    NotFinite
}

enum AllocationError {
    OutOfMemory
    Unsupported
    InvalidSize
    InvalidAlignment
}
```

`ArithmeticError` is the one canonical error of checked built-in arithmetic
for integers and decimals (MD-067, 2026-10-28). `ScaleOverflow` and
`PrecisionExhausted` are its decimal-specific variants; no
`DecimalArithmeticError` exists. It stays a closed fieldless enum, not a
payload union. `Overflow` is not a supervariant: it does not match
`ScaleOverflow` or `PrecisionExhausted`, and exhaustive matches must cover all
five variants or use `Err(_)`. Operations that cannot produce a decimal
variant never emit it. `OverflowError`, `DivisionByZeroError`, `RangeError`,
`PrecisionError` and `ConversionError` remain distinct nominal types and are
not aliases of `ArithmeticError`. Variant selection follows the
most-specific-applicable-error rule (`rules/errors/errorhandling.md` § 3.4) and
the decimal mapping in `rules/foundations/operators.md` "Decimal arithmetic".

This is a minimum list.

Additional core errors may be introduced when required by language-level
features.

## 20.2 Core versus standard library errors

An error belongs in core when:

- a builtin operator may produce it,
- a builtin type method requires it,
- allocation semantics require it,
- fundamental indexing or slicing requires it,
- conversion or formatting of builtin types requires it,
- the compiler must recognize it without importing a module.

An error belongs in the standard library or a higher module when it describes:

- files,
- sockets,
- processes,
- operating-system APIs,
- networking,
- parsing of a specific file format,
- database access,
- protocols,
- application domains.

Examples not belonging in core:

```text
IOError
FileNotFoundError
SocketError
HttpError
JsonError
DatabaseError
```

## 20.3 Error identity

Core errors are normal named Sec types.

They must:

- participate in `Result`,
- participate in `match`,
- preserve exact type identity,
- require explicit conversion or mapping to another error type,
- be registered before user semantic analysis.

The compiler must not treat all errors as one universal runtime error value.

## 20.4 No mandatory runtime

Core errors must not require:

- exception objects,
- stack unwinding,
- heap allocation,
- reflection,
- runtime type lookup,
- a global error registry.

They are ordinary statically known values.

---

# 21. Standard core generic types

The following fundamental types should be available from core:

```sec
Option[T]
Result[T, E]
```

They are language-level or core-level generic types and must be available
without standard-library imports.

Their parser and semantic behavior may be compiler-assisted, but their type
identity and member surface should be visible through the core declaration
model.

Possible minimum members:

```sec
impl Option[T] {
    fn IsSome() bool
    fn IsNone() bool
}

impl Result[T, E] {
    fn IsOk() bool
    fn IsErr() bool
}
```

Extraction, transformation and iterator-style helpers may be added later.

---

# 22. Restrictions on core

Core must not:

- depend on the standard library,
- depend on operating-system services,
- silently allocate without an explicit rule,
- require global initialization,
- require global destruction,
- require garbage collection,
- expose compiler-private representation accidentally,
- bypass ownership or borrowing,
- make unsafe operations safe merely by wrapping them,
- duplicate language operators with unnecessary methods,
- introduce a second public type merely to decorate a builtin type.

Core may use:

- privileged impl declarations,
- compiler intrinsics,
- core-only internal declarations,
- target-independent low-level helpers,
- explicitly target-selected implementations where semantics remain identical.

---

# 23. Initial implementation strategy

Recommended implementation phases:

## Phase 1

- core module loading,
- intrinsic member registry,
- privileged `impl` on built-in types,
- `string.len`,
- universal unsafe `.ptr`,
- `ToString()` for fundamental types,
- standard core errors,
- `Option` and `Result` registration.

### Current implementation status

Implemented:

- `sec/core/*.sec` is parsed as a compiler-owned core library by the compiler
  before ordinary import resolution and user semantic analysis.
- The LSP loads the same `sec/core/*.sec` sources before diagnostics and
  completion semantic analysis.
- Core source is loaded as separate parsed source files with their original
  token file paths. It is not prepended as text to user files.
- Privileged `impl` blocks on compiler-known built-in/core types are allowed
  only from files under `sec/core`.
- Ordinary user files still may not add `impl` blocks to compiler-owned
  built-in types such as `string`.
- Core impl bodies on built-in targets are semantically analyzed.
- Compiler-known core function `len(...)` is semantically available without
  imports for strings, owning arrays/sequences and `ref`/`ref mut` slices. It
  returns `uint`, is shown by LSP global completion and rejects user
  redeclaration.
- `string.Len`, array `.Len` and slice `.Len` are intrinsic members returning
  `uint`.
- `byte`, `char`, and `rune` arrays and slice views provide compiler-known
  `ToString()` text materialization, including fixed arrays such as `rune[2]`.
- Impl-method receiver mutability is inferred through evaluated expressions,
  including method calls used as `let` and grouped-`let` initializers, control
  conditions, assignment values, and nested expression operands.
- Universal `.ptr` member resolution exists for addressable values and returns
  `RawPtr[T]`.
- `string.ptr` returns `RawPtr[byte]`.
- `.ptr` access requires an unsafe context.
- The initial addressability check for `.ptr` accepts identifiers, member
  expressions, index expressions and compiler-approved string literals, and
  rejects pure temporary expressions.
- Core errors currently defined in core source:
  `OverflowError`, `DivisionByZeroError`, `RangeError`, `IndexError`,
  `PrecisionError`, `FormatError`, `EncodingError` and `MathError`.
- `AllocationError` remains compiler-known and has the minimum core values
  `OutOfMemory`, `Unsupported`, `InvalidSize` and `InvalidAlignment`.
- `ArithmeticError` is compiler-known, always available and has the exact
  values `Overflow`, `DivisionByZero` and `InvalidShift`. It is used by naked
  `try` over checked integer arithmetic and does not implicitly convert to
  another error or an error union.
- `EnumValueError` is compiler-known, always available and has the exact values
  `UndeclaredValue` and `OutOfRange`. It is used by checked runtime
  integer-to-enum conversion.
- Compiler intrinsic types are registered in semantic-analysis metadata and
  remain compiler-owned rather than declared in core source. This includes
  fundamental builtins (`bool`, integer/float/decimal types, `string`, `void`,
  `never`) and compiler-known generic/runtime-facing types such as `RawPtr[T]`,
  `Option[T]`, `Result[T, E]`, `Task[T]`, `Mutex[T]`, `MutexGuard[T]`,
  `Atomic[T]`, `CompareExchangeResult[T]`, `Event[T]`,
  `EventStorage[T, Capacity]`, `Subscription`, `EventSubscribeResult`, `Arena`
  `AllocationError` and `EnumValueError`.
- `RawPtr[void]` is supported as an extern C/FFI pointer type.
- Minimum core source currently includes `bool.ToString()`, selected `int`
  and `uint` methods, a semantically valid subset of `string` methods
  including `ToString()`, `IsEmpty` and `ToRuneArray()`, plus the minimum
  `rune` method declarations used by bootstrap lexing: `ToString()`, ASCII
  classification methods, `IsAscii()` and `Utf8Length()`.

Partially implemented:

- Intrinsic members are implemented directly in semantic analysis rather than
  through a complete unified `BuiltinMember` declaration table.
- `len(...)` is recognized directly by semantic analysis. Its distinct
  Semantic IR and backend lowering are pending.
- `.ptr` lowering still relies on existing backend member emission and is not
  yet represented as a distinct Semantic IR intrinsic operation.
- `string.ToRuneArray()`, `rune.ToString()` and `rune.Utf8Length()` are
  semantically available deterministic stubs. They do not yet materialize
  source data or provide runtime conversion behavior.
- `rune.IsDigit()`, `IsLetter()`, `IsLetterOrDigit()`, `IsWhitespace()` and
  `IsControl()` currently classify ASCII only. Full Unicode classification is
  still pending.
- Other core method bodies that require allocation, string scanning, Unicode,
  formatting, iterators or owned slices remain deterministic stubs.
- `StringSplitIterator` explicitly implements the compiler-known
  `Iterator[string]` contract. Frontend `for part in text.Split(separator)`
  resolution is implemented; Semantic IR and backend lowering of the resolved
  static `Next()` loop remain pending in `frontend.for-loops-v2`.

Pending:

- Full intrinsic member registry and unified type-member table.
- Type-level numeric members such as `int.Min`, `int.Max` and `int.Bits`.
- Complete integer, unsigned integer, float, decimal, char, rune, array,
  slice and raw-pointer method surfaces.
- Related named-type member inheritance and substitution.
- Compile-time format string validation.
- Complete backend/IR representation for core intrinsics.
- Allocation-aware materialization and runtime lowering for
  `string.ToByteArray()` and `string.ToRuneArray()`.

Current intentional deviation from the desired final surface:

- The rulebook specifies `FromRuneArray(value: rune[])`, `ToByteArray() byte[]` and
  `ToRuneArray() rune[]`. The current core source retains ref-based
  constructors while `ToRuneArray() rune[]` is available as a semantic stub.
  Final ownership, allocation and runtime materialization semantics remain
  pending.

## Phase 2

- integer core methods,
- floating-point classification and rounding,
- decimal methods,
- string search and trim,
- byte/rune array conversion,
- array and slice minimum members.

## Phase 3

- formatting grammar,
- string splitting iterator,
- Unicode-aware iteration,
- related named-type member substitution,
- generic constrained collection methods.

## Phase 4

- optimized intrinsic lowering,
- target-specific intrinsic selection,
- compile-time format validation,
- complete Unicode case and category support where desired.

---

# 24. Shaped compiler/core boundary

`vector`, `matrix`, `tensor`, and `tensor_view` are compiler-known first-class
language type families. Their intrinsic properties and operations exist because
the compiler-owned registry and `shaped-types.md` define them; they do not
require ordinary privileged core or standard-library `impl` declarations.

The compiler-owned shaped surface includes `Rank`, `Shape`, `Len`, `Strides`,
`Layout`, `MemorySpace`, `IsContiguous`, `Ptr`, `SizeOf`, `Reshape`, `ToShape`,
`Materialize`, `TransferTo`, `Relayout`, `Permute`, `Transpose`, `BroadcastTo`,
`Dot`, `Outer`, `Magnitude`, `Normalize`, `Cross`, `Contract`, and contextual
operator `x` semantics.

Core and standard-library source may provide implementation helpers and
additive numerical algorithms, but cannot redefine these semantics. Ordinary
modules cannot monkey-patch compiler-owned shaped types with privileged global
`impl` blocks.

The shaped metadata types `Shape`, `Strides`, `TensorLayout`, `Axes` and
`AxisList` and their `ShapeError` are compiler-known declarations owned by
`shaped-types.md`; their existence never depends on core stub
helpers, and `ShapeError` has exactly one canonical declaration — an error
union with `InitError(StorageError)` since 2026-10-21,
next to the shared `StorageError` enum and the `StorageRequest` /
`ShapedStorageRequest[Rank]` structs of `shaped-types.md` §§ 11, 29.

Legacy lowercase `.len` and `.ptr` examples do not override canonical `.Len`
and `.Ptr` spellings or the existing compatibility migration.

---

# 25. Design summary

The compiler owns representation-sensitive primitives.

The core library owns ordinary behavior.

Built-in types may have privileged core `impl` blocks without introducing
wrapper types.

`self` is implicit in all instance methods.

`.ptr` exists for addressable values and always requires unsafe.

`string` has intrinsic `len` and `ptr`, materializing
`ToByteArray`/`ToRuneArray`, and a minimum ordinary method surface.

`ToString()` exists on fundamental printable types, including `string`.

Named types may use eligible related core members without losing nominal
identity or bypassing contracts.

AST uses ordinary declarations and expressions.

Sema loads a core registry before user modules and resolves core, intrinsic and
user members through one unified member system.

Core contains standard errors required by language-level operations.

This rule defines the minimum required core surface, not the complete final core
library.

# 26. Compiler-known testing context

`testing` is a compiler-known namespace available only while analyzing a
`TestCompilationPlan`. It is not a hidden standard-library import and cannot be
obtained in production source by importing or declaring an unrelated module
named `testing`.

The Sec 0.1 surface—`Pass`, `Fail`, `Skip`, `Log`, `Expect`, `Require`,
`ExpectEqual`, `RequireEqual`, `Run`, and `TestResult`—is defined by
`rules/tooling/testing.md`. The compiler owns the test-context identity and
boundary effects while ordinary value, equality, error, ownership, and cleanup
semantics remain governed by their canonical rulebooks.

# 27. Unit metadata types (MD-062)

The value types of unit metadata reads (`rules/types/units.md`, "Unit
metadata value types") are public `sec/core` declarations
(`rules/corrections/applied/md062-unit-metadata-value-types-correction-20261027-20261121.md`
§§ 3, 7, 12(1)–12(2)). They resolve as ordinary nominal types with ordinary
enum equality, `match` and constant evaluation; the compiler registers exactly
these identities and creates no parallel synthetic symbols for them. Each
variant's documentation comment precedes the variant.

## 27.1 `UnitKind`

Kind of quantity. The catalog grows only through deliberate additions to this
declaration; a `Kind:` value may also be a member of any declared user enum.

```sec
enum UnitKind {
    // Kind has not been supplied or otherwise established.
    Unknown

    // A declared miscellaneous quantity without a narrower standard kind.
    Other

    // SI base quantities.
    Length
    Mass
    Time
    ElectricCurrent
    ThermodynamicTemperature
    AmountOfSubstance
    LuminousIntensity

    // General quantities.
    Count
    Ratio
    Probability
    MonetaryAmount
    InformationAmount
    InformationRate

    // Geometry.
    Area
    Volume
    PlaneAngle
    SolidAngle

    // Motion.
    Speed
    Velocity
    Acceleration
    Jerk
    RotationalFrequency
    AngularVelocity
    AngularAcceleration

    // Mechanics.
    Force
    Pressure
    Stress
    MassDensity
    Energy
    Work
    Heat
    Torque
    Power
    ApparentPower
    ReactivePower

    // Time-dependent quantities.
    Frequency
    MassFlowRate
    VolumeFlowRate

    // Electricity and magnetism.
    ElectricCharge
    ElectricPotential
    ElectromotiveForce
    ElectricFieldStrength
    ElectricalResistance
    ElectricalConductance
    ElectricalImpedance
    ElectricalReactance
    Capacitance
    Inductance
    MagneticFieldStrength
    MagneticFlux
    MagneticFluxDensity

    // Thermodynamics.
    Entropy
    HeatCapacity
    SpecificHeatCapacity
    ThermalConductivity

    // Chemistry.
    Concentration
    AmountConcentration
    CatalyticActivity

    // Photometry.
    LuminousFlux
    Illuminance
    Luminance

    // Radiation.
    Radioactivity
    AbsorbedDose
    DoseEquivalent
}
```

## 27.2 `UnitSystem`

Descriptive system metadata. A shared system never proves convertibility.

```sec
enum UnitSystem {
    // No system was explicitly supplied.
    Unspecified

    // An explicitly miscellaneous system.
    Other

    // International System of Units.
    SI

    // Centimetre-gram-second and its electromagnetic variants.
    CGS
    CGSGaussian
    CGSElectrostatic
    CGSElectromagnetic

    // International Electrotechnical Commission conventions.
    IEC

    // Customary and specialist systems.
    Imperial
    USCustomary
    Nautical
    Astronomical
    Natural
    Planck
    Atomic
    Currency
    Domain

    // Historical systems and regional/period measurements.
    Historical
}
```

## 27.3 `UnitOrigin`

`Zero` and `One` are declared coordinate conventions, not proof of a shared
physical datum.

```sec
enum UnitOrigin {
    // No physical/coordinate origin was supplied.
    None

    // A declared zero-origin coordinate convention.
    Zero

    // A declared one-origin coordinate convention.
    One

    // Absolute zero for compatible thermodynamic point quantities.
    AbsoluteZero
}
```

## 27.4 `UnitTransform`, `UnitCategory` and `UnitStatus`

These three are closed: metadata must use their members, never a user enum.
`UnitCategory` is the type of the implicit `<U>.Category`; it adds no
`Category:` metadata key. Historical provenance is `UnitSystem.Historical`,
not a status.

```sec
enum UnitTransform {
    Linear
    Affine
    Logarithmic
}

enum UnitCategory {
    Physical
    Currency
    Information
    Ratio
    Other
}

enum UnitStatus {
    Active
    Deprecated
    Obsolete
}
```

## 27.5 `UnitDimension`

`UnitDimension` is a compiler-provided opaque nominal value type in `sec/core`,
not a user-writable struct. Its complete public Sec 0.1 surface is:

| Member / operation | Signature | Meaning |
| --- | --- | --- |
| `AxisCount` | read-only property `AxisCount: uint` | number of non-zero axes |
| `IsDimensionless` | read-only property `IsDimensionless: bool` | the normalized axis set is empty |
| `==` | `(UnitDimension, UnitDimension) -> bool` | exact normalized-dimension equality |
| `!=` | `(UnitDimension, UnitDimension) -> bool` | negation of `==` |

It has no constructor, literal, default value, setter, index, iterator,
ordering, arithmetic, implicit conversion or special `ToString`. Its private
representation is not published as source, and no illustrative constructor
bodies are declared. Equality semantics, axis identity and runtime
requirements are defined in `rules/types/units.md`, "Unit metadata value
types" (7).

---

## 10A Fixed-scale named decimal receivers (MD-049)

Integrated 2026-11-22 from `rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md` (MD-049, owner-locked 2026-11-21). The correction holds the full normative text and test vectors T01–T65; this section is its owning summary.

**10A(1)** On a fixed-scale named type `T` (`rules/types/types.md` § 45A), the inherited `Scale` getter returns the type-level scale; the `try set` setter of plain `decimal`/`decimal128` (§ 10.1) is not available, and assigning `Scale` is a compile-time non-writable-member error even for the same value.

**10A(2)** `Normalize()` returns the plain carrier; `Rescale(scale)` and `RoundTo(scale[, mode])` keep `Result[decimal, PrecisionError]` (or the `decimal128` form). None of them mutates or creates a `T`; a checked `T(result)` conversion is needed to obtain `T` again.

**10A(3)** Other inherited methods whose result resolves to `T` (`Floor`, `Ceiling`, `Truncate`, `Round`, `Abs`, `Min`, `Max`, `Clamp`) perform the same exact-grid and contract validation as any construction of `T`; a method that cannot satisfy its declared error contract for that check is not inheritable until its owner specifies a checked path. Read-only observations (`IsZero`, `Sign`, `ToString`) are unchanged.

---

## 28 `BuildInfo` build metadata (MD-143)

Integrated 2026-11-22 from `rules/corrections/applied/MD-143-fix-20261122.md` (MD-143, owner-approved 2026-11-22); this section owns the normative text.

**28(1)** `core` declares one compiler-known build-metadata type:

```sec
module core

type BuildInfo struct {
    ProjectUUID: string,
    ProjectName: string,
    TargetName: string,
    VariantName: string,

    VersionMajor: uint64,
    VersionMinor: uint64,
    VersionRevision: uint64,
    VersionBuild: uint64,
    VersionUserDefined: Option[string],
    VersionRendered: string,

    OperatingSystem: string,
    Architecture: string,
    BuildProfile: string,
    TargetProfile: string,

    SourceRevision: Option[string],
    DirtySourceStatus: Option[bool],
}

impl BuildInfo {
    static fn Current() BuildInfo
}
```

**28(2)** Version components are `uint64`, which covers the `VersionNumber` range `0..9223372036854775807` (`rules/projects/projects.md` § 29). `BuildProfile` (the `[build].profile` compiler-option profile) and `TargetProfile` (the target-profile family of `rules/platform/target_profiles.md` § 41) are distinct; there is no single `Profile` field.

**28(3)** `VersionUserDefined`, `SourceRevision` and `DirtySourceStatus` are `Option` values: `None` means absent, never an empty string or `false`. The two source facts are `None` unless their collection was explicitly requested and the fact is available; they are resolved before evaluation and supplied as explicit compiler inputs (`projects.md` § 33(4)). No metadata configuration syntax is introduced.

**28(4)** `BuildInfo.Current()` is a pure compiler-known operation returning one internally consistent snapshot of the selected `CompilationPlan` (`rules/compiler/compiler_known_members.md` § 113B).

---

## 29. Private owned-string slice helper

The private helper of `sec/core/string.sec` is an actual source-file-private unsafe
function with the resolved signature

```sec
unsafe fn __StringSliceUnchecked(value: string, start: uint, end: uint) string
```

whose body is MLIR (`rules/memory/unsafe.md` § 56). The signature above is its
contract, not a bodyless declaration. The caller establishes
`start <= end <= value.SizeOf` and UTF-8 scalar boundaries at both byte endpoints
(§§ 1.5, 5.7). The helper neither validates, allocates nor scans; the result
represents the byte range `[start, end)` as an owned `string`, not a `StringView`,
with established backing storage and lifetime, including after the source string
is destroyed or moved. Sharing a bare address does not satisfy this contract.
Callers use the ordinary explicit unsafe invocation, and public APIs stay safe.
Required tests cover file-private scope, unsafe calls only after checked
boundaries, empty, full and non-ASCII ranges, lifetime and cleanup, no
allocation and native behavior.

---

## 30. Regular expression core types

**30(1)** Dynamic construction, matching, searching, captures and reusable
matching workspace of regular expressions are core facilities that require no
standard-library import. The types `Regex`, `RegexWorkspace`, `RegexMatch`,
`RegexCaptures`, `RegexFlags`, their option and limit types and their error
types, together with their operations and behavior, are specified by
`rules/library/regex.md` (§§ 8–9 and 12).
