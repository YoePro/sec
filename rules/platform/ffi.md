# Foreign Function Interface

- **Status:** Normative
- **Created:** 2026-08-16
- **Last updated:** 2027-01-02 (§§ 44, 56(12), 57.4 native dependency metadata); 2026-12-29 (§§ 14, 15, 17 and 23 details of C structs; § 19 representation, default and omitted values of C enums); 2026-12-29 (§ 58 foreign retention and ownership baseline); 2026-12-08 (§ 42, § 57 foreign stack and reentry contracts); 2026-10-27 (MD-117 native type packs are not C varargs, § 26)
- **Document revision:** 2.0
- **Sec language version:** 0.1
- **Canonical path:** `rules/platform/ffi.md`
- **Replaces:** `rules/platform/ffi.txt`
- **Repository baseline reviewed:** `0f92cf4`

## 1. Purpose and scope

The Foreign Function Interface defines how Sec source code describes and interacts with foreign ABI functions and data.

Sec 0.1 FFI is designed primarily to consume existing C-compatible and system libraries such as operating-system APIs, OpenSSL, libc-like libraries, and similar native interfaces.

FFI is an ABI and binding boundary.

It is not a C or C++ source-language subsystem.

The Sec compiler does not:

- parse C or C++ header files;
- run a C preprocessor;
- interpret `#define`, `#if`, `#ifdef`, or other preprocessor constructs;
- parse C typedef declarations;
- compile C inline functions;
- import C source expressions.

A separate optional binding-generation tool may later parse foreign headers and emit ordinary Sec FFI source. Such a tool is outside the Sec language and outside this rulebook.

General export of Sec functions or libraries as named C ABI symbols is not part of Sec 0.1.

Callbacks required to consume foreign APIs are supported separately through C function-pointer adaptation.

## 2. Foreign declarations

An imported foreign function is declared with `extern` and has no Sec body.

Examples:

```sec
extern "C" fn GetVersion() c::int

extern "system" fn GetSystemValue() uint32
```

A body on an imported extern declaration is invalid in Sec 0.1.

```sec
extern "C" fn GetVersion() c::int {
    return 1
}
```

The compiler must reject unknown calling-convention strings.

The canonical calling conventions include:

```text
extern "C"
extern "system"
extern "Sec"
```

`extern "C"` uses the active target C ABI.

`extern "system"` uses the active target system ABI.

`extern "Sec"` uses the Sec ABI for an external declaration where that ABI is explicitly required.

The active `CompilationPlan` and its resolved ABI model are authoritative for physical ABI validation.

## 3. Foreign trust boundary and `unsafe extern`

Every foreign declaration is a compiler-unverified trust boundary.

This fact does not require repetitive `unsafe` syntax at every ordinary call site.

Example:

```sec
extern "C" fn GetProcessId() c::int

let processId := GetProcessId()
```

`unsafe extern` has a stronger meaning.

```sec
unsafe extern "C" fn CopyMemory(
    destination: RawPtr[byte],
    source: RawPtr[byte],
    length: c::stddef::size_t,
) RawPtr[byte]
```

`unsafe extern` means that the caller has additional proof obligations that are not fully expressed or verifiable by the declared Sec signature.

Calling an `unsafe extern` function requires an explicit unsafe context.

```sec
unsafe {
    CopyMemory(destination, source, length)
}
```

Therefore:

```text
extern
    foreign/compiler-unverified implementation boundary

unsafe extern
    foreign boundary plus additional caller proof obligations
```

`unsafe` does not disable ownership, borrowing, effects, cleanup, target validation, or ABI validation.

## 4. FFI declarations describe the foreign ABI, not C source syntax

A binding author writes the Sec representation required by the foreign ABI.

For example, a C header may internally use typedefs or macros, but the Sec binding expresses the resulting ABI directly.

The compiler does not need to know how the foreign header arrived at that representation.

A binding may expose safer or more nominal Sec wrapper names than the original foreign source when doing so does not falsify the raw ABI.

## 5. Fundamental C ABI scalar family

Compiler-known fundamental C ABI scalar types use lowercase `c::` qualification.
`c::` is the only canonical C qualification prefix in Sec 0.1; the former
capitalized `C::` spelling is not Sec 0.1 syntax (MD-020, `rules/corrections/applied/md020-md021-md023-md024-ffi-c-bindings-null-correction-20261008.md` § 2).

Examples include:

```sec
c::char
c::schar
c::uchar

c::short
c::ushort

c::int
c::uint

c::long
c::ulong

c::long_long
c::ulong_long

c::float
c::double
c::long_double

c::bool
```

`c::` is compiler-known foreign type-family qualification.

It is not ordinary member access and does not create a runtime value named `c`.

`::` is one lexical token recognized with longest-match precedence over a single
`:`; `:=` and `:<-` remain separate tokens. A qualification contains no
whitespace inside or adjacent to `::`:

```sec
let a: c::int := 1                // valid
let b: c::stddef::size_t := 2     // valid
let c: C::int := 3                // invalid: removed capitalized prefix
let d: c :: int := 4              // invalid: separated qualification
let e: c: :int := 5               // invalid: split punctuation
```

The same prefix qualifies the C-specific constructions `c::fn(...)`,
`c::flex[T]`, and `c::callback(expression)`. The calling-convention string
remains `extern "C"`; it is distinct from the type qualification and is not
renamed to `extern "c"`.

The physical representation of each type is resolved through the active C ABI model.

For example, `c::long` may have different widths on different targets.

`c::long_double` has the format the target's C compiler gives `long double`: binary64, x87's 80-bit format or IEEE binary128. Literals, compile-time values, arithmetic, comparisons and conversions use that format and round once per operation, to nearest with ties to even. A program must not assume more range or precision than binary64 offers.

## 6. C library and platform binding namespaces

C standard-library, implementation-specific, and platform-specific binding types use the same lowercase hierarchical `c::` qualification.

Example:

```sec
c::stddef::size_t
```

Other binding namespaces may define types such as:

```sec
c::stddef::ptrdiff_t
c::time::time_t
c::stdarg::va_list
c::posix::socklen_t
```

Such names are not automatically fundamental compiler primitives.

Their concrete definitions are supplied by the selected target/library binding environment.

Responsibilities are split as follows (MD-021, `rules/corrections/applied/md020-md021-md023-md024-ffi-c-bindings-null-correction-20261008.md` § 3):

- The compiler owns the semantic meaning of the fundamental C ABI type family,
  the C-specific constructs, ABI representation and legality checks, and
  lowering under the active `CompilationPlan`.
- Platform bindings, normally provided from `sec/platform`, supply
  target-specific C declarations such as `c::stddef::size_t`,
  `c::time::time_t`, `c::stdarg::va_list`, and, where available,
  `c::posix::socklen_t`. These names are not universal fundamental scalars.
- The selected `CompilationPlan` resolves one compatible platform C binding
  environment for the target and makes its standard C binding types available
  under `c::` without a source-level import. The available set is
  target-specific; an unavailable or unresolved name is a compile-time error,
  and host definitions are never substituted.
- Third-party C libraries are ordinary Sec binding packages or modules imported
  through the normal module system. They may carry native link dependencies
  through the existing project/package build metadata and need no compiler
  change to add foreign functions or types.

```sec
import "bindings/sqlite"
```

The path above illustrates an ordinary logical import; it reserves no path and
prescribes no package registry.

Sec defines no second language for C header files, C typedef syntax, C
preprocessor directives, or automatic header parsing. An optional external
binding generator may emit ordinary Sec declarations.

Missing, incompatible, ambiguous, stale, or untrusted binding metadata fails
closed during compilation rather than falling back to the host's C ABI. The
exact serialization and selection mechanism for target-provided binding
declarations belongs to the target, platform, and build rules and is not yet
specified there.

Ordinary local identifiers remain legal even when they use the same spelling.

```sec
let mut c: int := 24
let mut b := c

let size: c::stddef::size_t := 0
```

The local value `c` does not participate in resolving `c::stddef::size_t`.

The `::` mechanism may support additional foreign language families in future language versions, but those families are outside Sec 0.1 FFI scope.

## 7. C scalar types and Sec scalar types remain distinct

Representation equality does not create source-level type identity.

On a target where `c::int` is a signed 32-bit value, `c::int` and `int32` may have identical physical representation while remaining distinct Sec types.

```sec
let foreignValue: c::int := 42
let secValue: int32 := 42
```

Assignment does not become implicit merely because the current ABI gives both types the same representation.

## 8. C-to-Sec and Sec-to-C scalar conversions

Conversions use the ordinary Sec explicit conversion model.

```sec
let foreignValue: c::int := 42
let secValue := int32(foreignValue)

let other: int32 := 42
let foreignOther := c::int(other)
```

If the target type can represent the complete source value domain, the conversion is infallible.

If the conversion may lose range, it is checked and requires `try`.

```sec
let wide: int64 := ReadWideValue()
let narrow := try c::int(wide)
```

A representation-identical conversion may lower to no machine instruction.

Literal shaping remains distinct from runtime conversion.

```sec
let count: c::int := 10
```

is valid when the literal is representable.

An untyped boolean literal `true` or `false` may be shaped to `c::bool` when the
target type is known. This is literal shaping, not an implicit conversion of a
previously typed `bool` value:

```sec
let b: c::bool := true
let source: bool := true
let invalid: c::bool := source    // invalid: different nominal scalar type
let converted := c::bool(source)  // valid explicit conversion
```

A single-quoted character literal defaults to `rune`. In an explicit `c::char`,
`c::schar`, or `c::uchar` target context the literal may instead be shaped to
that C scalar when the decoded Unicode scalar's numeric value is representable
by that target's C ABI integer range. Shaping performs no UTF-8, Latin-1,
locale, platform-codepage, or other text encoding: the scalar's code-point
number is the candidate integer value, and there is no first-byte-of-UTF-8
fallback. The active ABI model determines `c::char` signedness and every C
character scalar limit:

```sec
let a: c::char := 'A'     // valid where 65 is representable
let c: c::uchar := 'é'    // valid where 233 is representable
let d: c::char := 'é'     // invalid on a signed 8-bit c::char
let e: c::uchar := 'π'    // invalid on an 8-bit c::uchar
```

Literal shaping is not a grant of general implicit scalar conversion. A typed
`rune`, `char`, `bool`, or `c::` scalar never implicitly becomes another nominal
`c::` scalar through assignment or argument passing, even when representations
coincide:

```sec
let a: c::int := 42
let invalid: c::long := a
let b := c::long(a)   // explicit; checked if the source domain does not fit
```

Explicit C-to-C, C-to-Sec, and Sec-to-C conversions follow the whole-source-domain
rule above; a runtime-dependent checked conversion uses `ConversionError`, and a
compile-time-known nonrepresentable value is rejected during semantic analysis.
The `char` integer-literal rule is unchanged: `let c: char := 65` is invalid and
`65t` is the numeric `char` literal (MD-022 resolved 2026-10-08;
`rules/corrections/applied/md012-md022-conversion-errors-ffi-literals-correction-20261008.md` § 2).

## 9. ABI-stable Sec numeric scalars in FFI

Fixed-width Sec numeric scalars may appear directly in foreign signatures when they exactly describe the foreign ABI type and the active ABI model verifies compatibility.

Examples include:

```sec
byte
int8
uint8
int16
uint16
int32
uint32
int64
uint64
float32
float64
```

For example, a foreign API defined in terms of an exact 32-bit unsigned integer may use:

```sec
extern "C" fn CRC32(
    data: RawPtr[byte],
    length: uint32,
) uint32
```

When the foreign source type is C ABI-defined rather than fixed-width, the binding uses the appropriate `c::` type.

For a C `int`, use:

```sec
c::int
```

rather than hard-coding `int32` merely because the current target happens to use a 32-bit C `int`.

Sec `bool`, Sec `char`, and Sec `rune` do not automatically represent C `_Bool`, C `char`, or foreign wide-character types.

Use the correct C or binding type.

Target-sized Sec `int` and `uint` are legal in a foreign signature only where
the selected ABI model proves that the resolved Sec type's size, signedness,
alignment, argument/return classification, and every other required property
match the foreign ABI contract in that exact position. Equal size on one host
grants no portable compatibility:

```sec
// Valid only when the selected target ABI proves the declared representation.
extern "C" fn ReadNativeCount() uint
```

`int128`, `uint128`, `int256`, and `uint256` may cross a foreign boundary only
when the Sec compiler and target support the type and the selected foreign ABI
explicitly supports that concrete representation in that call position. Code
generator integer support alone is not evidence of an interoperable foreign ABI.

`int128` and `uint128` represent `__int128` and `unsigned __int128`. The C ABI
models of 64-bit Linux, macOS, FreeBSD and NetBSD and of WebAssembly define
them. The Windows models and the 32-bit Arm and RISC-V models do not, and no
model defines a 256-bit integer.

On an unsupported or unverified target the compiler rejects the foreign
signature before lowering; it never guesses a representation or truncates
silently (MD-023, `rules/corrections/applied/md020-md021-md023-md024-ffi-c-bindings-null-correction-20261008.md` § 4).

## 10. Raw pointers

`RawPtr[T]` is the raw pointer representation used at foreign boundaries where no safe Sec borrow contract is established.

A `RawPtr[T]`:

- may contain a foreign null address;
- does not imply pointee ownership;
- does not establish lifetime;
- does not establish non-nullness;
- does not establish bounds;
- does not establish aliasing guarantees;
- does not establish retention behavior.

Moving or consuming a `RawPtr[T]` never implies ownership transfer of the pointee.

## 11. `null`

`null` is not an ordinary Sec value.

It is an unsafe foreign/raw-pointer sentinel.

The token `null` may be used only lexically inside an unsafe context explicitly permitted by the unsafe/FFI rules.

Valid:

```sec
unsafe {
    if raw is null {
        return None
    }
}
```

Invalid:

```sec
if raw is null {
    return None
}
```

Sec has no general-purpose null value and no nullable ordinary references.
`Option[T]` with `Some`/`None` expresses optional values in ordinary Sec code;
`null` exists solely as the foreign/raw-pointer sentinel. `null` is a reserved
lexical spelling, so a user binding cannot shadow it.

Null testing uses the two symmetric tests `is null` and `is not null`. Both
produce `bool` and may appear in any boolean-expression position inside
`unsafe`, not only in `if` and `while` conditions. The left operand is
evaluated exactly once, and the test performs no dereference:

```sec
unsafe {
    let missing: bool := pointer is null
    let present: bool := pointer is not null

    if pointer is not null {
        UseForeignPointer(pointer)
    }
}
```

`!(pointer is null)` remains valid, and `is not null` is a canonical spelling
that must not be rejected. The operand must have a supported foreign or
raw-pointer type.

Equality comparison with `null` is invalid, as is any comparison or conversion
involving `None`:

```sec
if raw == null {
    ...
}
if raw != null {
    ...
}
```

`null` has no standalone inferred type.

Invalid:

```sec
unsafe {
    let value := null
}
```

A target type may provide the required raw-pointer context.

```sec
unsafe {
    let value: RawPtr[Device] := null
}
```

Constructing a foreign null pointer requires both `unsafe` and an explicit
raw-pointer type context:

```sec
let pointer: RawPtr[byte] := null     // invalid: outside unsafe
let optional: Option[byte] := null    // invalid: use None
```

Ordinary Sec wrappers validate foreign nullable results inside their unsafe
boundary and expose `Option[T]` or an appropriate `Result[T, E]`. A raw pointer
in a signature does not by itself make every call unsafe; the `extern` versus
`unsafe extern` rule still governs calls (MD-024, `rules/corrections/applied/md020-md021-md023-md024-ffi-c-bindings-null-correction-20261008.md` § 5).

A zero-valued character or byte used as a C string terminator is not the `null` sentinel.

## 12. Safe references in foreign parameters

An extern parameter may use `ref T` or `ref mut T` when the foreign contract is a non-null call-bounded borrow.

```sec
extern "C" fn Inspect(value: ref Header) c::int

extern "C" fn Modify(value: ref mut Header) c::int
```

The contracts are:

```text
ref T
    non-null
    shared
    valid for the call
    foreign code must not retain the address

ref mut T
    non-null
    exclusive mutable
    valid for the call
    foreign code must not retain the address
```

A foreign function may still be declared `unsafe extern` when other proof obligations remain.

```sec
unsafe extern "C" fn ProcessBuffer(
    first: ref mut byte,
    length: c::stddef::size_t,
) void
```

The reference proves the first byte's borrow contract, not that `length` bytes are valid.

## 13. Foreign pointer returns

Raw foreign pointer returns use `RawPtr[T]`.

A raw extern declaration must not return `ref T` or `ref mut T`.

```sec
extern "C" fn GetCurrent() RawPtr[Device]
```

A returned foreign pointer does not by itself establish a Sec lifetime.

A wrapper validates nullability, ownership, lifetime, and other foreign invariants before exposing a safe Sec abstraction.

## 14. Stored foreign pointer fields

A stored pointer field in C-compatible data uses `RawPtr[T]`.

```sec
extern "C" type Node struct {
    value: c::int,
    next: RawPtr[Node],
}
```

Stored foreign pointer fields do not use `ref` or `ref mut`.

Their nullability, lifetime, aliasing, retention, and ownership are controlled by the foreign contract rather than by a call-bounded Sec borrow.

A pointer field may point to the struct that holds it, directly or through other structs, as `next` does above. The same holds for ordinary structs and unions.

## 15. C-compatible structs

The canonical C struct declaration is:

```sec
extern "C" type Point struct {
    x: c::int,
    y: c::int,
}
```

This declares a nominal Sec type whose stored representation must match a C struct under the active C ABI.

Source field order is representation-significant and must not be reordered.

Natural C ABI padding and alignment are implicit.

Nested fields must themselves have a valid foreign representation.

Ordinary behavior may be defined separately through `impl`.

An ordinary Sec struct is not C-compatible merely because its fields happen to have the same sizes.

A complete C struct has at least one field, because standard C has no empty struct. It has no type parameters: a C declaration describes one concrete layout.

## 16. C struct initialization

Foreign representation does not imply C initialization semantics.

An `extern "C"` struct is not implicitly Defaultable merely because its fields are individually Defaultable.

Complete explicit construction is required unless an explicit binding/helper provides another valid initialization path.

```sec
let point := Point {
    x: 10,
    y: 20,
}
```

Omitting a foreign field is invalid unless a separate rule for that declaration explicitly provides initialization semantics.

## 17. Incomplete C structs

A bodyless C struct declaration represents an incomplete/opaque C struct.

```sec
extern "C" type Context struct
```

The type has no known concrete size or stored layout in Sec.

Valid uses include:

```sec
RawPtr[Context]
ref Context
ref mut Context
```

Invalid uses include by-value parameters, by-value returns, direct construction, and operations requiring a known size.

Operations requiring a known size include local and stored values, array elements, `SizeOf`, type arguments, and `Read`, `Write`, `Offset` and `Difference` on a `RawPtr` to the type. Diagnostic `S1319` names the type and the use.

No separate `opaque` keyword is required.

## 18. C-compatible unions

The canonical C union declaration is:

```sec
extern "C" type Value union {
    integer: c::int,
    real: c::double,
}
```

An `extern "C"` union is not an ordinary Sec tagged union.

It has:

- overlapping C storage;
- no hidden Sec tag;
- no compiler-tracked active variant;
- layout determined by the active C ABI.

Direct member access is semantically foreign-unsafe because Sec does not know which member is active.

The explicit foreign type declaration already marks this representation boundary; Sec does not require repetitive explicit `unsafe` syntax solely for each member access.

Analysis and diagnostics must still identify such access as foreign union access.

The members are all at the start of the storage. The union is as large as its largest member, rounded up to the strictest alignment among them. Every member needs a C representation, and a union has at least one.

A union literal writes exactly one member; diagnostic `S1320` reports none, several, or a spread. The bytes that member does not cover are zero.

```sec
let value := Value { real: 1.5 }
```

A union has no default value, no derived `==`, and no compile-time value. Copying a union copies its whole storage.

Different members are the same storage. A borrow of one member therefore conflicts with a borrow of or a write to any other, and a write to one ends what was known about the others.

Safe wrappers should hide raw union-member selection when the foreign protocol provides a tag or other discriminator.

## 19. C-compatible enums

The canonical C enum declaration is:

```sec
extern "C" type Color enum {
    Red = 1,
    Green = 2,
    Blue = 3,
}
```

An `extern "C"` enum uses the representation selected by the active C ABI.

A C enum is open over values representable by its resolved foreign representation.

Foreign code may provide a value that is not one of the declared symbolic members.

Code that interprets a foreign C enum must therefore account for unknown values where exhaustiveness is required.

```sec
match color {
    Color.Red => HandleRed()
    Color.Green => HandleGreen()
    Color.Blue => HandleBlue()
    _ => HandleUnknownColor()
}
```

This differs from ordinary closed Sec enums.

An ordinary closed Sec enum is not FFI-legal merely because it has an
integer-backed representation, and the compiler never reinterprets it as an
open C enum. A C enum with C ABI and open-value behavior is declared as an
`extern "C"` enum (MD-023).

The header names no underlying type, no type parameters and no `error` marker. The representation follows from the values and the C ABI of the target:

- the Unix ABIs use `unsigned int`; `int` when a value is negative; and the 64-bit integer of the same signedness when a value needs it;
- the Windows ABIs always use `int`;
- bare-metal Arm has no fixed answer, because its C compilers disagree, and a C enum is rejected there.

Values that no such integer holds are rejected. Conversions use this integer: a value of an integer type converts without a check when its whole range fits, otherwise the conversion returns `Result[T, EnumValueError]` and fails only with `OutOfRange`.

C counts on from the previous value where a member omits its own, while an omitted value in Sec repeats the previous expression (`rules/declarations/enums.md` § 6.2). An omission is accepted only where both give the same value; elsewhere the value is written out.

A C enum has no implicit default value (compare § 16). A member marked `default` gives it one.

## 20. C bitfields

A C bitfield in an `extern "C"` data declaration uses the C base type followed by a bitfield width declarator.

```sec
extern "C" type Flags struct {
    enabled: c::uint bit[1],
    mode: c::uint bit[3],
    reserved: c::uint bit[28],
}
```

Inside this context, `bit[N]` is a C bitfield width declarator, not a standalone type.

The active C ABI determines:

- allocation unit;
- bitfield placement;
- ordering;
- packing;
- alignment effects.

Sec register `lsb-first`/`msb-first` semantics do not control C bitfield layout.

The C bitfield base type must be classified as bitfield-capable by the active ABI model.

Unnamed bitfields use `_`.

```sec
_: c::uint bit[4],
```

A zero-width bitfield is permitted only in an unnamed C bitfield position.

```sec
_: c::uint bit[0],
```

Its layout effect is defined by the active C ABI.

Diagnostic `S1321` reports an invalid bitfield declaration:

- the type is not declared `extern "C"`;
- the base type is not a C integer, a fixed-width integer of at most 64 bits, or `c::bool`;
- the width is missing, negative, not a compile-time integer, or more than the base type holds; `c::bool` holds one bit;
- a named bitfield has zero width;
- the field has a layout modifier (§ 23);
- the selected C ABI model cannot place the bitfields (`rules/platform/abi.md` § 20).

A `_` field is not a member: a literal does not write it, and it cannot be read. Its bits are zero in a value that Sec builds. A type with only unnamed bitfields has no C meaning and is rejected.

C bitfields are not independently addressable.

The following operations are invalid:

```sec
ref flags.mode
ref mut flags.mode
flags.mode.Ptr
```

Bitfield assignment uses Sec checked-range semantics and must not silently inherit C truncation/wrapping behavior.

A bitfield reads as its base type. An unsigned bitfield of `N` bits holds `0` to `2^N - 1`, a signed one `-2^(N-1)` to `2^(N-1) - 1`. A value stored in it, by assignment or in a literal, must be proven at compile time to lie there, as for a register field (`rules/declarations/registers.md` § 12):

```sec
flags.mode = 5                          // valid: the constant fits
if value <= 7 { flags.mode = value }    // valid: the condition proves it
flags.mode = c::uint(bit[3](value))     // valid: keeps the low three bits
flags.mode = value                      // invalid: not proven
flags.mode += 1                         // invalid: the result is not proven
```

Diagnostic `S1322` reports a value that is not proven to fit, a compound assignment, and a reference to or pointer to a bitfield.

A write changes only the bits of that bitfield. It reads and writes the bytes that hold it, which other bitfields may share.

C bitfields do not imply atomic, volatile, MMIO, or thread-safe semantics.

## 21. Fixed C arrays

A fixed C array stored inside C-compatible data maps to Sec fixed inline array storage.

```sec
extern "C" type Address struct {
    bytes: byte[16],
}
```

The array is inline storage.

It does not contain a Sec slice/list descriptor.

C array parameters are represented by their actual ABI pointer form rather than by-value Sec fixed arrays.

## 22. C flexible-array members

A C flexible-array member uses:

```sec
c::flex[T]
```

Example:

```sec
extern "C" type Packet struct {
    length: c::stddef::size_t,
    data: c::flex[byte],
}
```

A flexible-array member:

- is valid only in an `extern "C"` struct;
- must be the final stored field;
- has no Sec descriptor;
- has no implicit runtime length;
- does not automatically produce a safe Sec slice or view;
- obtains its usable extent from the foreign allocation/protocol contract.

`Packet.SizeOf` describes the fixed C struct portion according to the active C ABI and does not include runtime trailing elements.

The wrapper must establish the actual extent before creating any safe view over the trailing storage.

Diagnostic `S1323` reports `c::flex[T]` anywhere else than as the final field of an `extern "C"` struct, after at least one named field, and an element type without a C representation as a stored field (§ 45).

The elements exist only in the C allocation. A Sec value of the struct holds the fields before them, so a copy, a literal and `RawPtr.Read` have no elements, and a literal does not write the member.

The only use of the member is its address, `.Ptr`, which is a `RawPtr[T]` to the first element (`rules/memory/raw_pointers.md` § 17). It is taken through a reference to the struct:

```sec
unsafe {
    let packet := receive().AsRef
    let first := packet.data.Ptr
    let last := first.Offset(packet.length - 1).Read()
}
```

Diagnostic `S1324` reports every other use: reading, borrowing, indexing or assigning the member, its `Len`, writing it in a literal, and taking its address in a value that is not reached through a reference. The compiler does not check element offsets, because the declaration does not say how many elements there are.

C may place the first elements in the padding at the end of the fixed portion. Storing a whole struct value over the C allocation may write that padding. Store the fields one by one, or write the elements after it.

A struct with a flexible-array member is used across the C boundary only through its address. It is not a parameter or result by value, because the C compilers of one target pass it differently, and it is not a field or an array element of other C data, which C forbids. Two such values cannot be compared.

## 23. Explicit packing and alignment

`extern "C"` selects ordinary layout under the active C ABI.

Packed, over-aligned, explicitly offset, or otherwise overridden layouts use Sec's canonical explicit-layout mechanism: the struct modifiers `pack(N)`, `minAlign(N)` and `byteOffset(N)` (MD-019; `rules/declarations/struct.md` § 15A).

FFI does not introduce a second packing/alignment syntax, and there is no `repr(C)`/`@repr(C)`.

Modifiers on a complete `extern "C"` struct are checked against the foreign contract of the selected target. If the actual C ABI places a field at an offset that violates an explicit Sec `minAlign` or `byteOffset`, or the combination is otherwise unrealizable, the layout is incompatible and rejected; the compiler never assumes compiler-specific packing extensions, reorders fields or claims ABI equivalence from syntax alone. A bodyless incomplete foreign struct (§ 17) has no stored layout and cannot carry layout modifiers. `byteOffset` is never a C bitfield placement mechanism (§ 20).

A modifier describes what the C declaration has; it never moves a field away from it. An explicit `byteOffset` is therefore accepted only where it equals the offset the C ABI gives the field. A `pack` that would place a nested type below that type's own `minAlign` is contradictory and rejected.

A packed or otherwise misaligned field may be read or written through compiler-supported unaligned operations when permitted by the target.

A `ref` or `ref mut` to a misaligned field is invalid unless the required alignment is proven.

## 24. C function-pointer types

A C ABI function-pointer type uses:

```sec
c::fn(ParameterTypes) ReturnType
```

Examples:

```sec
c::fn(c::int) void
c::fn(RawPtr[Context], c::int) c::bool
```

A `c::fn(...) R` value is not a native Sec callable type.

Compare:

```sec
fn(c::int) void
c::fn(c::int) void
```

The first is a native Sec callable.

The second is a C ABI function pointer.

A C function pointer may be null when obtained from foreign data.

Null testing follows the normal unsafe-only `is null` rule.

Two C function pointers are not compared with `==` or `!=`; only `is null` and
`is not null` apply (owner decision 2026-12-22).

A call through a possibly-null C function pointer is valid only when non-nullness has been established.

## 25. C callbacks

Sec 0.1 supports callbacks required to consume foreign C APIs.

The explicit adapter is:

```sec
c::callback(callable)
```

`c::callback` produces a non-null `c::fn(...) R` value with the corresponding C ABI signature.

Example:

```sec
fn OnValue(value: c::int) void {
    ProcessValue(int32(value))
}

let callback := c::callback(OnValue)
```

The source callable must be:

- reusable;
- environment-free;
- non-capturing;
- compatible with the exact foreign-facing parameter and return types;
- free of every need for an ambient allocation context, itself and through its synchronous callees.

A C caller provides no Sec execution context. A callable that needs an ambient
allocation context (runtime string building, growth of an owning collection,
creation of an owned Arena) is therefore a compile-time error at
`c::callback`; no temporary Arena is created per call (owner decision
2026-12-22). A callback that must allocate reaches an explicit Arena through the
C API's userdata pointer.

A callback parameter may not have type `ref T` or `ref mut T`, although an
ordinary `extern "C"` declaration may take them (§ 12): in a callback the C code
supplies the address, so nothing guarantees that it is valid. The callback takes
`RawPtr[T]` and validates it (owner decision 2026-12-22).

Where a declared type names a C function-pointer type with exactly the adapted
signature, `c::callback(callable)` may be written directly as a value of that
type. An already stored `c::fn(...)` value still needs the explicit conversion
(owner decision 2026-12-22):

```sec
type Handler c::fn(c::int) c::int

Run(c::callback(OnValue))
Run(Handler(stored))
```

Capturing closures are not directly adaptable to C callbacks in Sec 0.1.

`mut fn` and `-> fn` callables are not directly adaptable.

The compiler may generate a private C ABI thunk/entry point required to implement `c::callback`.

This is callback interoperation, not general Sec-to-C symbol export.

No user-selected exported C symbol is created by `c::callback`.

`c::fn(...)` is not a native Sec `fn(...)` value and does not become one by implicit conversion; `extern "C"`, `extern "system"` and other foreign calling conventions remain distinct, and `c::fn` does not imply that system-ABI indirect calls use the C ABI.

`c::callback(UnsafeSecFunction)` is rejected. An unsafe Sec callable may be adapted only where an existing or separately specified FFI contract form represents and validates every caller obligation on every possible invocation — ABI, callback lifetime, thread attachment/affinity, argument validity, ownership, retained pointers, effects and failure handling. Sec 0.1 adds no source syntax or implicit acceptance for this; a safe adapter that genuinely discharges the obligations remains possible. The binding-language encoding of callback-specific trusted facts is an FFI integration detail tracked as an open decision (MD-059, 2026-10-16, `rules/corrections/applied/md059-ffi-unsafe-callables-correction-20261016.md` §§ 4, 6).

A safe callback may call unsafe native or foreign operations internally only after all their caller obligations are established by the wrapper and/or a valid trusted foreign contract. Foreign contract facts — buffer lifetime and extent, allowed callback threads, exclusivity, retention, invocation sequencing — are trusted assumptions, not compiler proofs; they keep their provenance through binding, callback adaptation, Semantic IR, lowering and tooling, and a missing, conflicting or unrepresentable required fact fails closed (MD-059 § 5).

When a C API provides an explicit userdata/context pointer, that pointer is the canonical state-transport mechanism for Sec 0.1 callbacks.

A generated callback wrapper that enters on an unattached foreign physical
thread may establish a Sec `ThreadAttachment` when the selected target/runtime
supports it and the callback requires attached execution. The wrapper owns and
destroys only an attachment it created. A nested callback on an already
attached thread reuses that attachment and must not detach it on return. User
`ThreadLocal[T]` factories remain lazy and are not executed merely by callback
attachment.

## 26. C variadic functions

C varargs are distinct from native Sec typed variadics.

Native Sec:

```sec
fn Sum(values: ...int) int {
    ...
}
```

C varargs:

```sec
unsafe extern "C" fn Printf(
    format: RawPtr[c::char],
    ...
) c::int
```

A bare final `...` is permitted only for C foreign variadic signatures and C function-pointer types.

A C variadic declaration must be `unsafe extern` because the fixed signature cannot express all caller obligations.

The bare `...` marker must be final. A fixed parameter before it is not
required (C23), neither in a declaration `unsafe extern "C" fn F(...) c::int` nor
in the type `c::fn(...) c::int` (owner decision 2026-12-22).

Native heterogeneous variadic type packs (`fn F[...Types](values: ...Types)`,
`rules/declarations/functions.md` § 38A, MD-117) are native Sec packs, not C
varargs: they have no `va_list`, no C default promotions and no foreign ABI,
and no Sec spread reaches a C vararg. A direct foreign variadic call keeps every
unsafe, ABI-compatibility and promotion requirement of §§ 26–27; no `fmt`
usage relaxes them.

## 27. C variadic arguments

Additional C variadic arguments must already be C-ABI-representable values.

An ordinary Sec scalar must be explicitly converted to the intended C type before being passed through a C vararg position.

The compiler applies the active C ABI's default argument promotions to already-C-typed values.

Examples include the required promotion of:

- C floating types such as `c::float` to the appropriate promoted C type;
- small C integer types to the appropriate promoted integer type.

The exact promotions are determined by the active C ABI model.

`ref` and `ref mut` are not passed directly through C varargs.

Use the correct raw foreign pointer representation where the foreign protocol expects a pointer.

C-compatible aggregates may be passed through C varargs only when the active ABI model defines and supports their variadic classification.

Sec spread does not apply to C varargs.

An untyped `null` cannot be passed as a C variadic argument because no target pointer type is available.

`va_list` is a target C binding type, for example under `c::stdarg`, and is never a native Sec variadic pack.

Format-string checking belongs to compiler analysis or known binding contracts rather than to core C varargs semantics.

## 28. Sec `string` is not a C string

Sec `string` has no direct C ABI representation.

The following is invalid as a raw FFI signature:

```sec
extern "C" fn Open(path: string) c::int
```

A C character pointer is represented by the corresponding pointer type, for example:

```sec
RawPtr[c::char]
```

Such a pointer does not by itself imply:

- text;
- encoding;
- NUL termination;
- ownership;
- length;
- mutability;
- non-nullness.

## 29. String encoding and termination

FFI defines no universal encoding for C `char*`.

A binding or wrapper must explicitly establish the foreign text encoding.

Possible foreign contracts include:

- UTF-8;
- ASCII;
- locale/code-page text;
- filesystem bytes;
- protocol-specific bytes;
- non-text binary data.

Conversion from Sec `string` to NUL-terminated foreign character storage must define:

- encoding;
- element type;
- terminator rules;
- embedded-zero behavior;
- ownership;
- allocation/storage;
- lifetime.

A generic encoding-agnostic `ToCString()` is not a complete FFI contract.

A helper library may provide C-string wrapper types, but their encoding/lifetime semantics must be explicit.

## 30. Embedded zero and C string terminators

A C string terminator is a numeric zero code unit in character storage.

It is not the FFI `null` pointer sentinel.

When converting Sec text to a NUL-terminated foreign string, an embedded zero that would terminate the foreign string early must be handled explicitly.

A conversion that rejects embedded zero is fallible.

The binding must not silently truncate Sec text at an embedded zero.

## 31. Length-delimited text and binary buffers

A pointer-plus-length foreign API is distinct from a NUL-terminated string API.

```sec
extern "C" fn ConsumeText(
    data: RawPtr[c::char],
    length: c::stddef::size_t,
) c::int
```

The wrapper must know what the length counts.

Possible units include:

- bytes;
- C character elements;
- UTF-16 code units;
- other protocol-defined units;
- capacity including or excluding a terminator.

Sec must not assume that a foreign length equals `string.Len`.

For binary buffers, raw declarations use the actual pointer and length parameters.

A safe wrapper may accept a Sec slice/view and explicitly provide the pointer and length.

Sec performs no hidden slice-to-pointer-plus-length decomposition in raw extern signatures.

## 32. Incoming foreign strings

A foreign pointer returned as character data remains a raw pointer.

The wrapper must establish:

- nullability;
- readable extent;
- termination or explicit length;
- lifetime;
- ownership;
- encoding.

Decoding invalid foreign text may be fallible.

A binding may define replacement semantics only when that behavior is explicit.

Wide-character representations are binding-specific.

FFI does not universally equate `wchar_t*` with UTF-16, UTF-32, or Sec `string`.

## 33. Fixed and flexible character arrays

A fixed foreign character array remains an array.

```sec
extern "C" type User struct {
    name: c::char[64],
}
```

It is not automatically a Sec `string`.

A flexible foreign character array also remains foreign character storage.

```sec
extern "C" type Message struct {
    length: c::stddef::size_t,
    data: c::flex[c::char],
}
```

The wrapper decides whether such storage represents text and which encoding/protocol applies.

## 34. Pointer-to-pointer data

Foreign pointer nesting is represented explicitly.

```sec
RawPtr[RawPtr[c::char]]
```

does not automatically become `string[]`.

The wrapper must know count/sentinel rules, element nullability, lifetime, encoding, and ownership before exposing a safe Sec collection.

## 35. Foreign resource ownership

Raw pointer and scalar-handle representations never imply resource ownership.

An owning foreign resource is represented by an ordinary nominal Sec wrapper type.

Example:

```sec
extern "C" type SSLContextRaw struct

type SSLContext struct {
    raw: RawPtr[SSLContextRaw],
}

impl SSLContext {
    free {
        SSLContextFreeRaw(self.raw)
    }
}
```

The safe wrapper may construct an owning Sec value only when the foreign contract establishes ownership.

A borrowed or library-owned foreign pointer must not be silently upgraded to an owning wrapper.

## 36. Ownership transfer to foreign code

Ownership transfer to foreign code uses ordinary Sec ownership semantics on the owning wrapper.

It is not expressed by consuming a `RawPtr[T]` and pretending that the pointee became owned by foreign code.

A wrapper that consumes an owning Sec resource is responsible for implementing the foreign success/failure transfer contract.

If the foreign operation accepts ownership only on success, the wrapper retains responsibility for the resource until success is established.

On failure, the wrapper must clean up, return an explicit owner, or otherwise follow its declared Sec API contract.

## 37. Foreign reference counting

A foreign object being reference-counted does not make its Sec wrapper implicitly Copyable.

An ordinary Sec copy must not hide a foreign retain/up-ref call.

Foreign retain/clone operations are explicit operations.

They may have effects or failure behavior and are modeled accordingly.

A resource-owning wrapper with lifecycle cleanup is move-only by default unless ordinary Sec copy semantics explicitly define an independent safe copy.

## 38. Foreign cleanup and fallible close

Lifecycle `free` performs mandatory cleanup and does not propagate user-visible errors.

When a foreign resource has a meaningful fallible close/shutdown/commit operation, the wrapper exposes an explicit Result-returning operation.

The wrapper must prevent double release after successful explicit close/transfer.

Foreign invalid/sentinel values are binding-specific.

`null` is only one possible foreign sentinel.

## 39. Foreign failure conventions

Raw extern declarations expose the actual foreign failure convention.

FFI does not automatically convert:

- negative results;
- status values;
- null pointers;
- errno-style state;
- Windows-style last-error state;
- OpenSSL-style error queues;
- out-parameter protocols

into `Result` or `Option`.

A Sec wrapper performs explicit normalization.

`try` does not apply to a raw foreign failure convention unless the declared Sec return type itself uses ordinary Sec fallible semantics.

## 40. Auxiliary foreign error state

Auxiliary error state is binding-specific.

A wrapper must retrieve foreign error state according to that API's contract before another operation may invalidate it.

Compiler/LSP analyses may use explicit binding contracts to diagnose invalid error-state sequencing.

They must not guess such semantics from names such as `errno`, `GetLastError`, or similar identifiers.

## 41. No unwind across FFI

No unwind or non-local control transfer may cross an active FFI boundary in either direction in Sec 0.1.

This includes:

- foreign exceptions crossing Sec frames;
- `longjmp` or equivalent non-local transfer across active Sec frames;
- Sec unwind crossing a C callback boundary.

`unsafe` does not make such control transfer legal.

A foreign library that may throw must use a foreign-side shim or equivalent boundary that translates the failure into an ordinary foreign status/error protocol before returning to Sec.

A Sec callback must explicitly translate fallible Sec behavior into the C callback protocol.

## 42. Foreign effects

Existing Sec effect-guarantee attributes may be applied to extern declarations when the attribute's target rules permit functions.

For ordinary Sec implementations, guarantees are compiler-verified.

For extern declarations, the same guarantee is a trusted foreign contract.

The compiler must preserve provenance showing that the fact came from a trusted foreign declaration.

Unknown foreign effects are treated conservatively.

`unsafe` does not erase or override effect analysis.

An unsafe callback or trusted ABI boundary does not waive borrow checking, ownership, object lifetime, nullability, pointer extent and alignment, synchronization, target validation or effect constraints, and a trusted effect claim is not proof of unrelated pointer or lifetime conditions (MD-059 §§ 7, 9(4)).

Stack and reentry guarantees on extern declarations (`@stackBound`, `@noReentry`) follow § 57.

## 43. Foreign symbol names

When the foreign symbol differs from the Sec declaration name, use:

```sec
@link_name("foreign_symbol")
extern "C" fn SecName(...) c::int
```

`@link_name` affects the foreign/link symbol only.

It does not alter:

- the Sec declaration name;
- calling convention;
- safety;
- ownership;
- effects;
- library dependency;
- ABI compatibility.

## 44. Native library and object dependencies

Native library, import-library, framework, object-file, search-path, or equivalent dependencies belong to project/package/build metadata.

They are not repeated as ordinary per-function FFI annotations in Sec 0.1.

The `CompilationPlan` resolves logical native dependencies into the concrete linker inputs required by the selected target.

A reusable binding package may carry native dependency metadata through the package/build system.

The precise package-manifest syntax is owned by the build/package rules, not by FFI: the logical dependency and provider schema is `rules/projects/projects.md` § 55 and its resolution is `rules/compiler/linking.md` § 73.

Dynamic runtime lookup APIs such as `dlopen`, `dlsym`, `LoadLibrary`, or `GetProcAddress` are ordinary foreign APIs, not special compile-time FFI linking syntax.

## 45. FFI-legal types

The compiler must distinguish:

```text
FFI-representable
    the ABI model can describe the physical representation

FFI-legal in this position
    Sec FFI rules permit the type in this exact source position
```

Types commonly legal in appropriate foreign positions include:

- fundamental `c::` scalar types;
- resolved `c::` binding scalar/ABI types;
- ABI-stable fixed-width Sec numeric scalars;
- target-sized `int` and `uint`, and `int128`/`uint128`/`int256`/`uint256`,
  only where the selected ABI proves the representation in that exact position;
- `RawPtr[T]`;
- call-bounded `ref T` and `ref mut T` parameters;
- `c::fn(...) R`;
- complete `extern "C"` structs;
- `extern "C"` enums;
- `extern "C"` unions;
- fixed arrays in C data;
- `c::flex[T]` in its restricted final-field position.

## 46. Types forbidden from direct raw FFI use

The following do not cross a C/system ABI directly unless another explicit foreign representation has been defined:

- Sec `string`;
- native Sec dynamic collections;
- `list[T]`;
- `map[K, V]`;
- `set[T]`;
- vector/matrix/tensor ownership descriptors;
- `Option[T]`;
- `Result[T, E]`;
- interface values;
- ordinary Sec tagged unions;
- ordinary Sec structs without explicit foreign representation;
- native Sec callable values;
- capturing closures;
- unresolved generic templates;
- types with hidden Sec ownership/runtime state that has no declared foreign ABI representation.

Sec `bool`, `char`, and `rune` do not automatically substitute for C boolean/character representations.

## 47. Incomplete and position-restricted types

An incomplete foreign type may appear behind `RawPtr`, `ref`, or `ref mut` where the foreign contract permits it.

It may not be passed or returned by value.

`ref` and `ref mut` may appear as call-bounded foreign parameters.

They do not appear as raw foreign returns or stored C pointer fields.

Fixed arrays may represent inline C data fields but do not represent C array parameters by value.

A struct with a flexible-array member has a known size but is used only through its address (§ 22).

## 48. Generics

An unresolved generic extern declaration is invalid.

```sec
extern "C" fn Process[T](value: T) void
```

Only concrete monomorphized types may acquire a concrete ABI.

A concrete generic Sec type is not automatically FFI-compatible.

It must independently satisfy the foreign representation rules applicable to its use.

## 49. Target and ABI validation

FFI validation occurs before target code generation.

The compiler must reject a declaration or use when:

- the calling convention is unavailable;
- the foreign representation is not supported by the selected ABI;
- an incomplete type is used by value;
- a required foreign data layout cannot be represented;
- a C bitfield layout is unsupported by the selected C ABI model;
- a variadic aggregate has no valid target classification;
- a C function-pointer signature is unsupported;
- required target/native dependency metadata cannot be resolved.

Frontend semantic rules must not hard-code one target's register or aggregate classification.

The active ABI model owns physical parameter/return classification.

## 50. Compiler representation

The AST/Semantic IR must preserve enough information to distinguish:

- calling convention;
- `unsafe extern` caller obligations;
- foreign symbol name;
- foreign type family/namespace identity;
- C struct/union/enum/incomplete type kind;
- C bitfield width and base type;
- flexible-array membership;
- C function-pointer type;
- C callback adaptation;
- C varargs marker;
- raw pointer versus call-bounded reference;
- trusted foreign effect provenance;
- target/native dependency references;
- source location for diagnostics.

Semantic IR must preserve these semantics until ABI-aware lowering can legally choose a physical representation.

## 51. Parser requirements

The parser must support at least:

```text
extern "C" fn ...
unsafe extern "C" fn ...
extern "system" fn ...
extern "Sec" fn ...

extern "C" type Name struct { ... }
extern "C" type Name struct
extern "C" type Name union { ... }
extern "C" type Name enum { ... }

c::name
c::namespace::name

expression is null
expression is not null

c::fn(...) R
c::callback(...)

field: C-type bit[N]
field: c::flex[T]

fixed-parameters, ...
```

The parser must reject:

- extern functions with Sec bodies in Sec 0.1;
- malformed or unknown calling-convention strings;
- C varargs on non-C foreign declarations;
- the removed capitalized `C::` prefix and whitespace inside or around `::`;
- `== null` and `!= null`;
- non-final C varargs markers;
- invalid flexible-array positions;
- zero-width named bitfields;
- unsupported foreign declaration forms.

## 52. Sema requirements

Sema must:

- resolve the selected calling convention;
- resolve `c::` fundamental types through the active C ABI model;
- resolve `c::` binding types through the selected target/library environment;
- validate C-to-Sec and Sec-to-C conversions;
- validate FFI legality per position;
- distinguish raw pointer semantics from call-bounded reference semantics;
- enforce null lexical restrictions: `null`, `is null`, and `is not null` only
  inside `unsafe`, only with a raw-pointer operand or explicit raw-pointer target
  type, and with the tested operand evaluated once;
- reject foreign `int`/`uint` and 128/256-bit integers unless the selected ABI
  proves the position, and reject ordinary closed enums at foreign boundaries;
- resolve target binding names under `c::` without an import and without host
  fallback;
- validate complete/incomplete foreign data usage;
- validate C struct, union, enum, bitfield, fixed-array, and flexible-array rules;
- validate C function-pointer types and non-null call proofs;
- validate `c::callback` environment-free reusable callable requirements;
- validate C varargs and default promotions;
- validate trusted foreign effect declarations;
- validate foreign symbol and target metadata;
- reject unresolved generic ABI forms;
- produce target-aware diagnostics.

## 53. Diagnostics

FFI diagnostics should identify the foreign declaration, exact parameter/field/return position, calling convention, and selected target/ABI when relevant.

Required diagnostic classes include at least:

```text
unknown foreign calling convention
```

```text
extern function declarations may not have a Sec body
```

```text
calling unsafe extern function requires unsafe context
```

```text
null may be used only inside unsafe foreign/raw-pointer context
```

```text
null is tested with `is`, not equality
```

```text
Sec string has no direct C ABI representation
```

```text
ordinary Sec struct Point is not C-compatible; declare an explicit extern "C" representation
```

```text
incomplete foreign type Context cannot be passed by value
```

```text
foreign references may not be returned as ref; use RawPtr[T] and establish lifetime in a wrapper
```

```text
stored foreign pointer fields must use RawPtr[T], not ref/ref mut
```

```text
C bitfield is not independently addressable
```

```text
flexible-array member must be the final field of an extern "C" struct
```

```text
native Sec callable cannot be used as a C function pointer; use c::fn or c::callback
```

```text
capturing callable cannot be adapted with c::callback in Sec 0.1
```

```text
C variadic declaration must be unsafe extern
```

```text
C variadic argument is not ABI-representable
```

```text
foreign unwind across Sec frames is not permitted
```

```text
foreign representation is unsupported by the selected ABI
```

Diagnostics should recommend a safe Sec wrapper when raw foreign semantics are exposed into ordinary application code.

## 54. Best practice

Bindings should separate raw ABI declarations from safe/domain-oriented Sec APIs.

Prefer:

```text
raw extern declaration
    exact foreign ABI representation

ordinary Sec wrapper
    null normalization
    encoding conversion
    ownership
    cleanup
    error translation
    domain types
    safe references/views
```

Use `ref`/`ref mut` in foreign parameters when the foreign contract truly is a non-null call-bounded borrow.

Use `RawPtr[T]` when nullability, retention, ownership, or lifetime cannot be expressed as a call-bounded borrow.

Keep raw foreign handles encapsulated inside nominal owning wrappers.

Do not make foreign ref-count operations implicit copies.

Do not assume C character pointers are text.

Do not hard-code `c::int`/`c::long` widths.

Do not make ordinary Sec representation accidentally ABI-significant.

Do not hide dynamic allocation, foreign retention, or unsafe caller obligations behind ordinary type conversion.

## 55. Cross-rulebook ownership

This rulebook owns:

- source-level foreign declarations;
- `unsafe extern` semantics;
- FFI legality rules;
- C ABI type-family syntax;
- C-compatible data declaration forms;
- C function-pointer and callback adaptation semantics;
- C varargs source semantics;
- FFI null boundary rules;
- foreign string/buffer boundary semantics;
- foreign resource wrapper requirements;
- foreign error normalization requirements;
- trusted extern effect claims;
- foreign symbol-name semantics.

Other rulebooks own:

- physical ABI register/stack/aggregate classification: `rules/platform/abi.md`;
- target/ABI selection and `CompilationPlan`: platform model;
- general storage layout, explicit packing/alignment, and layout queries: layout rules;
- `RawPtr[T]` primitive operations: raw-pointer rules;
- ownership/copy/move/destruction: memory/lifecycle rules;
- `ref`/`ref mut` borrow semantics: borrowing/reference rules;
- `Result`, `Option`, and `try`: error-handling/type rules;
- ordinary function/callable semantics: functions/lambda rules;
- effect lattice and guarantee verification: analysis/attribute rules;
- package/build native dependency syntax: build/package rules;
- general Sec-to-C exported symbols: outside Sec 0.1.

## 56. Target C binding environments (MD-021)

Integrated 2026-11-20 from `rules/corrections/applied/MD-021-c-binding-environment-complete-proposal-20261120-20261121.md` (owner accepted 2026-11-20). The correction holds the full normative text; this section is its owning summary.

**§ 56(1)** TOML metadata (`.sec/platform/c-bindings.toml`) states binding-package identity, environment compatibility and module membership; Sec source states foreign declarations and transparent C aliases. TOML is never a type-declaration language.

**§ 56(2)** A selected, verified binding environment supplies additional canonical `c::...` names without a source import. Compiler-owned fundamental C types and pre-existing canonical `c::` definitions cannot be redefined by any package or project. Third-party C libraries stay ordinary imported Sec modules and never extend the platform environment.

**§ 56(3)** `@cAlias(name: "c::...", target: TypeReference)` declares a transparent alias in an authorized binding module (`rules/foundations/attributes.md` § 95). Alias chains must be acyclic and end in a legal FFI-representable type under the selected plan; an alias never bypasses ABI legality checks and introduces no nominal identity.

**§ 56(4)** Common and environment modules are two semantic layers: for `@cAlias` only, one environment-layer definition replaces one common-layer definition of the same name; duplicates on one layer are errors. Other declarations keep their ordinary duplicate and FFI rules.

**§ 56(5)** Binding declarations are collected in a declaration-only pre-freeze phase that runs no user code and cannot change target identity; ordinary Sema consumes the frozen binding surface.

**§ 56(6)** Diagnostics: an `@cAlias` outside a file of the selected binding surface is S1248 `ffi.c-alias-outside-binding-module`; a name that is not `c::` followed by at least two identifier segments is S1249 `ffi.c-alias-invalid-name`; two definitions of one name on one layer are S1250 `ffi.c-alias-duplicate`; a circular chain is S1251 `ffi.c-alias-cycle`; a target that cannot cross a C ABI boundary in any foreign position is S1252 `ffi.c-alias-illegal-target`. A use of an alias that failed reports no further error; a `c::namespace::name` no selected alias defines remains S1078.

**§ 56(7)** The fingerprint of a selected environment covers its identity, the target facts it was selected for and the declarations of every selected module with its layer; the resolved alias surface follows from these and the C ABI model. Comments, layout, file names, file times and the order of modules do not count. The fingerprint joins the layout, ABI and plan fingerprints of the `CompilationPlan` (`rules/platform/platform_model.md` § 23), so no result computed for one binding surface is reused for another. `sec platform c-bindings validate --variant` and `resolve --variant` report the same fingerprint and reject a selected module that cannot be read.

**§ 56(8)** `c::namespace::name(value)` converts to the alias's target, under the rules for a conversion that names the target itself (§ 8).

**§ 56(9)** The packages that ship with the compiler lie in `sec/platform/c-bindings/ID/VERSION/` below the compiler's own source root, each with its metadata in `c-bindings.toml` and its modules below `bindings.source_root`. The two directory names are the package's identity; metadata that states another one is malformed. The root is the one the running compiler belongs to, never a directory of the project. A selected package records its origin, `compiler` or `project`. A project package with the identity of a shipped one is a conflict when its metadata or the declarations of its modules differ, and otherwise the shipped one stands.

**§ 56(10)** `sec.hosted-c` ships with the compiler and defines the C types below `c::stddef`, `c::stdint`, `c::signal`, `c::wchar`, `c::time` and, except on Windows, `c::posix`, for `c_runtime` `glibc` and `musl` (Linux), `libsystem` (macOS), `freebsd-libc` (FreeBSD) and `ucrt` (Windows). `freebsd-libc` needs `c_runtime_version` 12.0 or later, and `musl` on 32-bit Arm 1.2 or later. `c::stdarg::va_list` is not among them: it is an array type on some targets, which an alias cannot name.

**§ 56(11)** A Variant without `c_bindings` for which no single environment fits is no error until a source uses a binding name. S1078 then states the reason, such as the environments that fit equally well.

**§ 56(12)** A `c-bindings.toml` descriptor may declare native dependencies and default providers, for the package and per environment (`environments.<environment>.native.<name>`), with the schema and composition rules of `rules/projects/projects.md` § 55. The strict metadata reader accepts these tables; descriptors without them keep their meaning. They apply only when the package and environment are selected.

## 57. Foreign stack and reentry contracts

### 57.1 Source declaration

An otherwise legal extern function declaration may carry `@stackBound` and
`@noReentry` (`rules/foundations/attributes.md` §§ 96–98):

```sec
@stackBound(bytes: 2048, measurement: "machine")
@noReentry
unsafe extern "C" fn ProcessData() void
```

The same spelling as for Sec code is used; no foreign-specific attribute
exists. `unsafe` keeps its caller-obligation meaning: it is not proof, not
authorization and not a prerequisite for such claims on an otherwise legal
ordinary extern declaration.

The source declaration is the authoritative statement of the claimed
guarantees. A matching metadata record attests to that exact normalized
declaration and binds it to the native implementation, versions, target, ABI
and provenance; metadata never adds, replaces or strengthens a source
guarantee. Both must match before the fact is published to analysis. A
textual annotation alone, a selected C binding environment or a native
library import does not authorize a stack or reentry claim.

These claims supply no callback lifetime, argument-validity, retention,
affinity or ownership facts (§ 25), and they never permit unwinding across the
boundary (§ 41).

### 57.2 Runtime and platform operations

A compiler-generated runtime operation or platform operation without a Sec
declaration may have its complete stack and reentry claims supplied by its
owning runtime or platform definition under a unique canonical operation
identity. A runtime or platform helper with a source declaration uses that
declaration as the authoritative claim and binds metadata to it; there are
never competing numeric authorities. A project may choose an eligible custom
runtime under the platform rules but never overrides its analysis facts
through `[analysis.stack]` or other project policy.

### 57.3 Provenance

Each fact is classified as `Verified` (derived by compiler verification),
`CompilerTrusted` (from an explicitly trusted compiler, runtime or platform
definition) or `ExternalTrusted` (from an explicitly authorized external
contract source). These describe evidence origin, not severity, visibility or
ownership; a result may carry several origins through its dependencies.
External metadata cannot declare itself `Verified` or `CompilerTrusted`, and
compiler distribution or platform selection alone does not elevate a
user-provided package to compiler trust. Trust is established by the owning
resolver and the compiler trust configuration, never by an input string.

### 57.4 Implementation coverage

An external contract is valid only for a canonical linked implementation and
for every implementation that can be selected at execution. The binding
package version is distinct from the native library or runtime version. An
explicitly attested version interval may cover several native versions only
when the provider warrants the claims for every permitted version and
relevant implementation in that interval; version compatibility alone is not
evidence that a specific build, vendor fork, interposed symbol or replacement
implementation satisfies the claim. Exact identity or an attested
implementation family must be established.

A hard proof that uses a dynamically linked guarantee requires an established
constraint on every implementation that can actually be loaded, including
symbol resolution and substitution, under the execution or deployment
contract; checking the currently installed library at compile time is not
enough. When permitted replacement, interposition or deployment behavior is
not covered, the guarantee is unavailable and no hard budget or declared bound
may rely on it. Static linking or an independently established deployment
constraint may supply the fact. Sec defines no runtime loader enforcement, and
a guarantee is never extended automatically to later versions.

A `load_contract` reference of a native provider (`rules/projects/projects.md`
§ 55.6) points to evidence for such a load constraint. Only the evidence itself,
resolved, authorized and covering every implementation that may execute, can
take part in a proof; the selected evidence and its fingerprint then belong to the
proof's CompilationPlan dependencies. The resolved provider's identity, version
and artifact fingerprints (projects.md § 55.5) are the facts against which
`library` and `library_versions` are matched.

### 57.5 Contract metadata, schema 1

A contract package has one authoritative `analysis-contracts.toml` at its
package root. The active binding, runtime, platform or package resolver finds
eligible descriptors through explicitly selected dependencies or registered
definition sources, never by searching host directories; import or discovery
is not authorization. The resolved package instance is identified by its
canonical package ID, exact version and normalized content fingerprint. No
package fetching, dependency solving or package-manager behavior follows from
this schema (`rules/projects/projects.md` § 46).

For a C binding package that the CompilationPlan selected, the file is read
from the root of the package that contains the selected
`.sec/platform/c-bindings.toml`. The file of a package that the plan did not
select is not read.

A foreign-source attestation (angle-bracket values are illustrative
placeholders generated by compiler tooling, not valid identities):

```toml
schema_version = 1

[package]
id = "vendor.crypto-bindings"
version = "1.2.0"

[[contracts]]
kind = "foreign"
id = "<compiler-generated-contract-id>"
library = "libcrypto"
library_versions = ">=3.0, <4.0"
os = "linux"
arch = "amd64"
abi = "gnu"
contract_fingerprint = "<compiler-generated-declaration-contract-fingerprint>"
provenance = "vendor-verified-stack-analysis"
```

| Field | Meaning |
| --- | --- |
| `schema_version` | TOML integer; exactly `1`. |
| `package.id` | Canonical nonempty, case-sensitive package identity from the owning resolver. |
| `package.version` | Exact package version `MAJOR.MINOR.PATCH`. |
| `contracts` | Zero or more array-of-table records; an empty package supplies no facts. |
| `contracts[].kind` | `"foreign"`, `"runtime"` or `"platform"`; selects the owner and identity namespace. |
| `contracts[].id` | Canonical compiler-generated identity, not a display name or a raw address. |
| `contracts[].library` | Canonical native library or runtime/platform implementation-component identity; must resolve to the covered implementation. |
| `contracts[].library_versions` | Required nonempty native version constraint using the exact (`=`) or comparator-conjunction grammar and numeric `MAJOR.MINOR[.PATCH]` normalization of `rules/projects/projects.md` § 19(16); no implicit `latest`, wildcard, unbounded-by-omission or host fallback. |
| `contracts[].os`, `.arch`, `.abi` | Required canonical resolved platform selectors, compared after target normalization; freestanding values use the target registry's canonical identities. |
| `contracts[].contract_fingerprint` | Required on source-backed records: canonical fingerprint of the exact normalized declaration and guarantee set. Forbidden on records without a source declaration. |
| `contracts[].provenance` | Nonempty evidence reference to the provider's attestation or report or to the owning verified definition; not an authorization token or self-asserted trust classification. |

A record for an operation without a source declaration supplies its claims:

```toml
[[contracts]]
kind = "runtime"
id = "<compiler-generated-runtime-operation-id>"
library = "sec.runtime"
library_versions = "=1.2.0"
os = "linux"
arch = "amd64"
abi = "gnu"
provenance = "runtime-frame-verification-report"
no_reentry = true

[contracts.stack]
semantic = 128
machine = 256
```

`no_reentry` is an optional Boolean; omission or `false` supplies no exclusion.
`stack` is an optional table with at most `semantic` and `machine`, each a
nonnegative TOML integer byte count; zero is finite. A claim-producing record
needs at least one affirmative guarantee. A source-backed record must not
contain `no_reentry` or `stack`. A record without a declaration is permitted
only for a canonical runtime or platform operation owned by the selected
definition, never as an alternative FFI declaration mechanism. Values outside
the serialized TOML integer domain are rejected, never truncated; the
compiler's internal byte model is nonnegative and arbitrary precision.

### 57.6 Identity and selection

The resolver distinguishes source-backed records from source-less runtime and
platform records by their canonical registry declarations, never by the
presence of a field. A source-backed record resolves to a declared guarantee
set; a source-less record resolves to a defined canonical operation and its
actual implementation. The foreign contract ID binds the module, the full
normalized signature (including generic specialization), the foreign symbol,
the ABI, the native library identity and the contract-package identity;
runtime and platform IDs bind the owner, the operation and the implementation
identity. The declaration fingerprint additionally binds the normalized
guarantee values and relevant declaration semantics. Users never assemble
these IDs, and a changed declaration, symbol, ABI or implementation cannot
reuse a prior attestation.

A contract ID is written `<kind>:sha256:<64 lowercase hexadecimal digits>`,
where `<kind>` is the record's `kind`. A declaration fingerprint is written
`sha256:<64 lowercase hexadecimal digits>`. Any other spelling is an invalid
identity.

Selection validates the canonical identity, the source fingerprint where
applicable, the actual library or component, the attested version coverage,
the target selectors, runtime and ABI facts and relevant plan dependencies.
Exact `os`/`arch`/`abi` agreement is necessary but not sufficient: every other
dependency that affects a claim (backend, runtime configuration, link
resolution, target capabilities) must be covered by the attestation and by
independently resolved compatibility evidence. An absent dependency fact is
not a wildcard, an attestation that covers a narrower configuration is
unusable outside it, and applicability is never inferred from the
`provenance` text. Schema 1 establishes these dependencies from canonical
owning-definition and resolver facts, with no implicit selectors or executable
validation hooks. On publication every normalized fact carries the frozen
CompilationPlan identity and the relevant dependency fingerprints (package
version and fingerprint, library or runtime identity and verified version
coverage, declaration fingerprint or operation identity, transitive evidence
dependencies); a package author never writes a CompilationPlan hash. When the
resolver cannot establish the required coverage, no fact is published.

Unknown schema versions, unknown semantic fields, invalid types, malformed or
unsupported version constraints, invalid identities, duplicate records with an
identical selector identity, conflicting declarations and ambiguous compatible
records are rejected. Several records for one contract may describe distinct,
non-overlapping implementation or target scopes; when more than one eligible
record matches the selected implementation and plan, selection fails closed,
with no ordering, highest-version, last-wins or stronger-bound choice. A
record for another platform or native version simply does not apply, a missing
compatible record yields no trusted guarantee, and invalid selected input is
never treated as an empty package.

The canonical semantic fingerprint covers every normalized field that affects
claim meaning, identity, scope, provenance and compatibility, plus the bound
source claim or source-less operation facts. It excludes TOML table order,
whitespace, comments, display-only paths and file timestamps. The import
schema version and applicable compiler model versions take part in
compatibility; file-byte digests for safe editing are separate. A change
invalidates dependent trust and proof facts, and a frozen plan is never
retargeted to a changed package.

### 57.7 Authorization and tooling

External contract packages are usable only when authorized by the project
(`rules/projects/projects.md` § 54). The `sec contracts generate` and
`sec contracts validate` commands (`rules/tooling/cli.md` § 11) produce and
check this metadata; generation never fabricates proof or grants trust.

### 57.8 Required tests

Required test intentions include: `unsafe extern` and ordinary extern
declarations with the same attestation obligations; a foreign annotation
without compatible metadata; metadata that tries to override a source
guarantee; a valid source-less runtime or platform record; a runtime record
never supplying an opaque callee body bound; ID, signature, symbol or
fingerprint mismatch; ABI, architecture or runtime incompatibility; package
versus native version checked independently; an attested version interval
with an established load constraint; a replaceable or interposed
implementation; a native version outside the attested range; unestablished
implementation identity or dependencies; self-declared `Verified` or compiler
trust; unknown fields, malformed versions and duplicate or ambiguous records;
a record for another plan; a source-less record for a source-backed
declaration; site, caller and target mismatches; semantic-fingerprint
stability under TOML reordering; a callback stack guarantee that establishes no
callback safety facts.

---

## 58. Foreign retention, lifetime and ownership in Sec 0.1.1

### 58.1 Baseline

Sec 0.1.1 has no declarative contract language and no additional trusted metadata
payload for foreign retention, pointer lifetime, ownership transfer, release or
callback-specific safety facts. Foreign interaction uses extern declarations,
`RawPtr[T]`, explicit unsafe boundaries and ordinary Sec resource-owning wrappers.
A later language version may add compiler-readable contracts as an additive
extension that does not replace any of these.

### 58.2 Borrows and pointers

A safe reference passed to an otherwise legal extern parameter is call-bounded and
must not be retained beyond the call; there is no source or metadata exception. A
pointer that may be retained, is nullable or has unproven foreign lifetime or
aliasing requirements uses `RawPtr[T]`, which conveys no ownership and no proven
retention or lifetime guarantee. Safe-reference validity is never silently relaxed
and an opaque raw-pointer operation is never inferred to be non-retaining.

### 58.3 Returns and wrappers

An extern pointer return is `RawPtr[T]`; no implicit conversion to a safe reference
or owning value exists. Safe ownership and lifetime abstractions are ordinary Sec
wrappers with explicit responsibility for allocation, validation, retention,
successful transfer, failure and release. A wrapper establishes the invariants it
exposes and does not merely hide an unchecked operation inside `unsafe`.

### 58.4 Release

A foreign release operation gains no compiler-known consume or release effect from
its name, opaque body or raw-pointer argument. Double release is still rejected where
existing facts prove it (`rules/memory/destruction.md` § 15.4), and an owning
wrapper prevents duplicate release. An unknown foreign release proves neither release
nor non-release.

### 58.5 Callbacks and trusted claims

`c::callback(UnsafeSecFunction)` stays rejected (§ 25). A safe adapter that
establishes the obligations for every allowed invocation remains possible, callback
pointer parameters stay `RawPtr[T]`, and the rules for state, attachment, allocation
context, ABI validation and the no-unwind boundary are unchanged. The stack and
reentry claims of § 57 establish no pointer validity, lifetime, retention, ownership,
affinity or release facts.

### 58.6 Required tests

Call-bounded extern references; raw foreign pointer returns and retention; wrapper
cleanup and ownership transfer; rejection of direct unsafe callback adaptation; no
inferred foreign release or retention guarantee; no regression of ABI and safe
wrapper behavior.
