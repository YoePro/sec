# Sec MLIR Dialect

- **Status:** Normative
- **Created:** 2026-08-08
- **Last updated:** 2026-12-29 (embedded MLIR body operations); 2026-12-27 (run-time ownership state); 2026-12-17 (P21-40: v17 decimal module incorporated); 2026-12-13 (P20 reconciliation; ordered normative modules v13–v16); 2026-12-06 (v11.41.8: `sec.own.semantic_copy` retired); 2026-11-21 (metadata header)
- **Document revision:** 1.0
- **Sec language version:** 0.1
- **Canonical path:** `rules/mlir/sec_mlir_dialect.md`
- **Implementation governance:** `governance/lowering.yaml`
- **Related rulebooks:** `rules/mlir/sec_mlir.md`, `rules/mlir/sec_mlir_lowering.md`, `rules/compiler/semantic_ir.md`, `rules/compiler/compiler_pipeline.md`, `rules/types/types.md`, `rules/memory/ownership.md`, `rules/memory/borrowing.md`, `rules/platform/platform_model.md`

---

## Status

Normative detailed representation specification.

Current Sec MLIR dialect specification version: `17`

Schema version 7 adds canonical high-level enum and tagged-union semantic value
representation.

It also migrates enum-shaped core errors, including ArithmeticError, to the
ordinary enum representation.

Schema version 8 additionally defines verified explicit match CFG and the
synthesized `sec.unreachable` terminator. Physical union layout remains deferred.

Schema version 9 adds canonical high-level struct semantic values. Physical
struct layout remains deferred.

Schema version 10 adds canonical high-level fixed-array semantic values,
compact construction/defaults, bounds predicates, guarded element operations
and the ordinary bounds-failure endpoint (SEC-MLIR-P14). Physical array
representation remains deferred.

Schema version 11 introduces compiler-internal semantic places and direct safe
reference values (SEC-MLIR-P15). The schema does not select one physical
pointer/reference representation.

---

# 1. Version history

```text
v1  dialect foundation
v2  Semantic IR bridge
v3  scalar/target coverage
v4  checked integer operations
v5  typed arithmetic failure and high-level Result construction
v6  Result branching and local try handlers
v7  enum and tagged-union semantic value representation
v8  verified match CFG support and synthesized unreachable
v9  canonical high-level struct semantic values
v10 fixed-array semantic values
v11 places and direct safe references
v12 borrowed shared/mutable slice semantic values
v13 ownership, destruction and cleanup
v14 owning dynamic arrays and storage transitions
v15 Arena and allocation contexts
v16 strict binary floating-point operations and numeric conversions
v17 exact decimal semantic operations
```

Version 12 adds high-level borrowed shared/mutable slice values and their
range/index operations (SEC-MLIR-P16), without choosing a physical descriptor.
The complete v12 contract is installed below from
`rules/mlir/dialect-versions/sec_mlir_dialect_v12.md`; that input remains a
historical version snapshot, interpreted with the applied corrections.

Specification version and compiler capability are separate. The v13–v17
modules are incorporated normatively in the ordered registry at the end of
this book. Schema-12 sections retain their version-local meaning. Compiler
schema selection, implemented operation support and physical representation are
tracked in governance; no document update silently upgrades emitted modules.
A schema-12 module declares:

```mlir
sec.dialect_version = 12 : i32
```

Schemas 1–11 remain readable regression inputs with their compatibility
promises. Schema 12 inherits the schema-11 early admissions listed in v11.41;
installation neither removes those operations nor completes their owning
packages. No new compilation route or automatic default promotion is created.

The schema-v10/v11 parts below were installed on 2026-10-11; v12 was installed
on 2026-10-19. Version snapshots preserve their original numbering and history.

---

# 2. Enum case attribute

Canonical conceptual syntax:

```text
#sec.enum_case<ordinal, "name", "value">
```

Fields:

```text
ordinal
name
arbitrary-precision base-10 numeric value
```

Rules:

```text
ordinal >= 0
name non-empty
value parses exactly as arbitrary-precision integer
```

Duplicate numeric values are allowed.

---

# 3. Enum representation kind

Canonical values:

```text
integer
bit-backed
```

---

# 4. `!sec.enum`

Canonical conceptual syntax:

```text
!sec.enum<
    "type-id",
    underlying-type,
    representation-kind,
    bit-width,
    [cases]
>
```

Example:

```text
!sec.enum<
    "main::Color",
    si32,
    integer,
    0,
    [
        #sec.enum_case<0, "Red", "0">,
        #sec.enum_case<1, "Green", "1">
    ]
>
```

Rules:

```text
type-id non-empty
underlying type integer-compatible
integer representation bit-width = 0
bit-backed width in 1..256
cases in contiguous ordinal order
case names unique
case numeric values representable
duplicate numeric values legal
```

---

# 5. Enum identity

Two `!sec.enum` values with different type IDs are different Sec types even when
all representation data is otherwise identical.

No implicit conversion exists.

---

# 6. Enum aliases

Cases may share numeric values.

Case ordinal/name remain declaration provenance.

Runtime equality is based on the semantic enum numeric value, not case ordinal.

---

# 7. `sec.enum.constant`

No operands.

Result:

```text
!sec.enum
```

Required attribute:

```text
case ordinal
```

Verifier confirms the ordinal exists in the result enum type.

---

# 8. `sec.enum.from_integer`

Operand:

```text
integer semantic value
```

Result:

```text
!sec.enum
```

It represents an explicit conversion already validated by Sema.

The value need not correspond to a declared case.

No truncation is implied.

**Amendment 2026-12-22 (`rules/declarations/enums.md` §§ 12.3–12.4).** `sec.enum.is_declared` takes one integer of the carrier of a closed enum and names that enum with the inherent `enum_type` TypeAttr. It returns `i1`: true when the operand equals a declared value. It is pure, and an alias adds no value. A `sec.enum.from_integer` to a closed enum is lowered only when its operand is a constant, or when the true edge of an `is_declared` of the same operand and enum dominates it. Otherwise `sec-check-lowering-support` rejects it. An open `bit[N]` enum needs no such test, because its producer has already compared the operand with `2^N-1`. Semantic IR spells the operation `enum.is-declared`.

**Amendment 2026-12-22 (`rules/declarations/enums.md` §§ 12.5–12.6, 13, 19).** A string-backed enum has representation `string` and bit width 0, and its physical value is the string itself. `sec.enum.from_string` admits a string that is a declared constant or stands on the true edge of a `sec.enum.is_declared` of the same operand; `sec.enum.to_string` returns the string unchanged. `is_declared` on a string compares the text with each distinct declared value. From 2026-12-25 `from_string` may instead carry `proven`, the non-empty list of every value the frontend proved the string can have; the verifier requires each one to be declared by the enum, and no runtime test is emitted.

**Amendment 2026-12-22 (`rules/types/default_values.md`; `rules/memory/destruction.md` § 20).** Union storage that may lack a value on some path is marked with `sec.storage.init_empty` and tested with `sec.storage.is_empty`. Below Sec MLIR the empty state is the tag value one past the last variant. It is storage state only: it is not a variant, it is never loaded as a value of the union, and a union whose tag has no value left for it is rejected.

---

# 9. `sec.enum.to_integer`

Operand:

```text
!sec.enum
```

Result:

```text
resolved integer conversion target
```

It is an explicit enum conversion.

It is not an implicit underlying-type extraction.

---

# 10. `sec.enum.cmp`

Operands:

```text
same !sec.enum type
```

Predicate:

```text
eq
ne
```

Result:

```text
i1
```

No ordering predicate.

---

# 11. Union field attribute

Canonical conceptual syntax:

```text
#sec.union_field<"name", type>
```

Field name is non-empty.

---

# 12. Union variant attribute

Canonical conceptual forms:

```text
#sec.union_variant<index, "Name", empty>

#sec.union_variant<index, "Name", single<type>>

#sec.union_variant<
    index,
    "Name",
    fields<[
        #sec.union_field<"x", type>,
        #sec.union_field<"y", type>
    ]>
>
```

Rules:

```text
index non-negative
name non-empty
empty has no payload
single has exactly one payload type
fields has one or more uniquely named fields
```

---

# 13. `!sec.union`

Canonical conceptual syntax:

```text
!sec.union<
    "type-id",
    [type-arguments],
    [variants]
>
```

Example:

```text
!sec.union<
    "main::Option",
    [i32],
    [
        #sec.union_variant<0, "Some", single<i32>>,
        #sec.union_variant<1, "None", empty>
    ]
>
```

Rules:

```text
type-id non-empty
runtime type arguments concrete
at least one variant
indices contiguous from zero
variant names unique
payload types valid
```

---

# 14. Union identity

Type identity includes:

```text
declaration identity
concrete type arguments
```

It is not the physical tag.

---

# 15. `sec.union.construct`

Operands:

```text
zero or more payload values
```

Result:

```text
one !sec.union
```

Required:

```text
variant index
payload actions
```

Struct-like variant additionally carries:

```text
field names
```

P11 compiler-generated payload action:

```text
copy-trivial
```

only.

---

# 16. Construction verifier

For the selected variant:

```text
empty:
    zero operands

single:
    one operand
    operand type equals payload type

fields:
    operand count equals field count
    field names exactly declaration order
    operand types equal field types
```

Payload action count matches operand count.

---

# 17. `sec.union.is_variant`

Operand:

```text
!sec.union
```

Required:

```text
variant index
```

Result:

```text
i1
```

Total semantic variant test.

---

# 18. `sec.union.unwrap_payload`

Operand:

```text
!sec.union
```

Required:

```text
single-payload variant index
payload action
```

Result:

```text
declared payload type
```

Control-flow validity is checked by the union guard verifier.

---

# 19. `sec.union.unwrap_field`

Operand:

```text
!sec.union
```

Required:

```text
struct-like variant index
field name
payload action
```

Result:

```text
declared field type
```

---

# 20. Union guard verifier

Register:

```bash
--sec-verify-union-guards
```

It verifies canonical guarded union projections.

Required:

```text
same union SSA for test and projection
projection is on true/matching path
variant identity matches
projection kind matches variant shape
field exists
result type matches
dominance is valid
```

---

# 21. Enum target-sized underlying

Package 6 scalar resolution may recurse one level into `!sec.enum` solely to
resolve:

```text
!sec.int
!sec.uint
!sec.char
!sec.rune
```

where such types are valid underlying representations according to source rules.

The enum wrapper and case metadata remain.

For ordinary default enum:

```text
!sec.int -> si32 or si64
```

by active CompilationPlan.

---

# 22. P8 signless boundary

Package 8 must not normalize the underlying signedness inside `!sec.enum`.

It must not recursively normalize `!sec.union`.

Dedicated representation lowering owns that transition later.

---

# 23. ArithmeticError

Schema-v7 compiler output represents ArithmeticError as:

```text
ordinary !sec.enum
```

with cases:

```text
Overflow
DivisionByZero
InvalidShift
```

The default underlying source type follows the core enum declaration.

If no explicit underlying is declared, it is `int`.

---

# 24. `!sec.core_error` compatibility

Schema-v6 `!sec.core_error<...>` remains parseable for regression fixtures.

Schema-v7 compiler-generated output must not use it for an enum-shaped core
error.

It is not the canonical enum representation.

---

# 25. Arithmetic error conversion

`sec.arithmetic_error.from_reason` in schema v7 returns the canonical
ArithmeticError `!sec.enum`.

No physical enum integer lowering is implied.

---

# 26. P10 enum handlers

Schema-v7 compiler-generated local enum-error dispatch uses:

```text
sec.enum.constant
sec.enum.cmp eq
```

rather than:

```text
sec.core_error.is_variant
```

Catch-all binds the complete enum value.

Every schema-v7 branch that reaches a local enum-error handler merge carries:

```text
sec.try_handler_exhaustive = true
```

This boolean records Sema's exhaustiveness proof. The MLIR verifier consumes
that proof instead of inferring a closed error domain from hard-coded enum case
names. Schema-v6 compatibility input retains its legacy ArithmeticError check.

---

# 27. Result with enum error

Valid:

```text
!sec.result<T, !sec.enum<...>>
```

Result guard/unwrapping operations from schema v6 remain unchanged.

---

# 28. Result remains specialized high-level form

`!sec.result<T,E>` is retained because high-level error-flow operations benefit
from the semantic abstraction.

Its future physical representation must obey the canonical Result tagged-union
semantics.

P11 does not lower Result to `!sec.union`.

---

# 29. Option

Concrete Option values may use `!sec.union` with:

```text
Some(T)
None
```

No dedicated new Option type is required.

---

# 30. Layout boundary

`!sec.union` does not encode:

```text
tag physical type
tag offset
payload offset
payload size
payload alignment
total size
total alignment
```

Those properties belong to resolved layout metadata and representation lowering.

---

# 31. No tag exposure

`UnionVariantAttr.index` is not a source numeric value.

No schema-v7 operation converts it to an integer.

---

# 32. Effects

Enum and union semantic construction/test/projection operations introduced here
have no memory effect by themselves.

This does not mean payload ownership effects are absent.

P11 compiler output permits only trivial-copy payload actions.

Future ownership-aware forms may require stronger effects/traits.

---

# 33. No speculatable invalid projection

`sec.union.unwrap_payload` and `sec.union.unwrap_field` must not be marked
speculatable across variant guards.

They rely on a proven active-variant path.

---

# 34. Schema-v7 completion

Schema v7 is complete when:

```text
enum attrs/type/ops parse, print and verify
aliases remain valid
wide/bit-backed enums verify
union attrs/type/ops parse, print and verify
generic concrete unions verify
guarded union projection verifier works
ArithmeticError uses ordinary enum output
P10 enum handlers use ordinary enum operations
schema-v6 regression fixtures remain valid
no physical union layout is selected
```

## 34.1 Generic concreteness

Compiler-generated executable Sec MLIR follows the generic-concreteness
boundary in `rules/compiler/generics_lowering.md`. Generic-dependent nominal
types preserve declaration identity and complete ordered concrete arguments;
generic enum instances use ordinary `!sec.enum` semantics with distinct
concrete nominal identities. The executable dialect does not require runtime
generic parameters, dictionaries, type descriptors, or generic call
operations. Generic provenance may remain as non-runtime metadata.

---

# 35. Schema-v8 match CFG

Schema v8 intentionally adds no monolithic match operation. Match lowering uses
`cf.cond_br`, `cf.br`, block arguments and ordinary function returns.

`sec.unreachable` is a no-operand, no-result, no-successor terminator requiring
`sec.synthesized = true` and a non-empty `reason`. Exhaustive match residuals
use reason `exhaustive-match-fallthrough`.

Compiler-generated CFG may carry positive `sec.match_id`, non-negative
`sec.match_arm_index`, `sec.match_stage` (`pattern`, `guard`, `body-exit`,
`merge`, `residual`) and `sec.match_pattern_kind` provenance. Provenance aids
verification but does not define semantics. `--sec-verify-match-cfg` validates
source order, false/true edges, guarded projections, merge types and exhaustive
residual termination.

---

# 36. Schema-v9 struct attributes

`#sec.struct_tag<key, value>` preserves open, source-order field metadata and
does not affect type compatibility. `#sec.struct_field<ordinal, name, type,
tags>` identifies one stored field. Ordinals are non-negative and contiguous
from zero, names are non-empty and unique, types are valid non-void types, and
every tag is a `StructTagAttr`. Properties, methods and other non-storage
members must not appear as fields.

# 37. `!sec.struct`

The canonical form is:

```text
!sec.struct<identity, [concrete-type-arguments], [stored-fields]>
```

Identity is non-empty and nominal. Empty field lists are valid. Runtime type
arguments are concrete. Stored fields remain in declaration order; names,
ordinals and tags are semantic metadata, not physical byte offsets. Nested
structs and wide active builtins (`int128`, `int256`, `uint128`, `uint256`,
`decimal128`) are valid field types. Compiler-internal identities derived from
union identity plus variant index may represent struct-like union payloads and
are not separately source-nameable.

# 38. `sec.struct.construct`

The operation consumes exactly one value per stored field and produces one
`!sec.struct`. Required `field_origins` entries are `explicit`, `spread` or
`default`; required schema-v9 `field_actions` entries are `construct-direct` or
`copy-trivial`. Counts must equal the field count and operand types must match
the declaration-order field types exactly. It always represents a fully
initialized semantic value; `undef`, poison and omitted operands are invalid.

# 39. `sec.struct.spread_fields`

The operation consumes one already evaluated `!sec.struct` and produces one
result per stored field in declaration order. Its `actions` count equals the
result count, every schema-v9 compiler action is `copy-trivial`, and result
types exactly match field types. The operation never re-evaluates its source.

# 40. Field projection and replacement

`sec.struct.extract` consumes a struct plus a valid field ordinal and
`copy-trivial` action, and returns the exact selected field type.
`sec.struct.replace_field` consumes a source struct and replacement value and
returns the exact same struct type. The replacement type must match the
selected field. Replacement is functional semantic aggregation; it does not
imply an offset, store, destruction, `insertvalue` or `memcpy`.

# 41. Effects and ownership boundary

Schema-v9 construct, spread, extract and replacement forms are pure because
their executable transfer subset is limited to `construct-direct` and
`copy-trivial`. This purity must not be generalized to later move or
ownership-aware forms. Properties never lower through these
field operations merely because their source syntax is member access.

# 42. Storage and pass compatibility

High-level `!sec.storage<!sec.struct<...>>` is legal for the P13 trivial subset.
`--sec-lower-trivial-core` must leave it high-level. Target-sized scalar
resolution recurses through struct type arguments and fields while preserving
the struct wrapper, identity, field ordinals, names and tags, including nested
structs. Checked-integer signless normalization must not recurse through the
wrapper.

# 43. Layout and schema-v9 completion

An optional `sec.layout_ref` may name separately resolved layout information,
but schema 9 embeds no field offsets, size, alignment, padding, packing, LLVM
struct body or ABI classification. Completion requires tag/field/type
parse-print-verify, empty/nested/concrete-generic/wide types, all four struct
operation verifiers, scalar-wrapper preservation, high-level struct storage,
synthetic union payload structs, schema-8 regression compatibility and no
physical layout selection.

---

# Schema version 10 — fixed-array semantic values

## v10.2 `!sec.array`

Canonical conceptual syntax:

```text
!sec.array<element-type, "length">
```

Examples:

```text
!sec.array<i32, "4">
!sec.array<i128, "2">
!sec.array<!sec.struct<...>, "0">
```

---

## v10.3 Length syntax

The length parameter is a StringAttr containing canonical base-10
arbitrary-precision unsigned text.

Valid:

```text
"0"
"1"
"4294967295"
"18446744073709551615"
```

Invalid:

```text
"-1"
"+1"
"00"
"01"
" 4 "
```

---

## v10.4 Why the length is textual

The semantic length is not assigned an arbitrary MLIR integer bit width.

Canonical decimal text:

```text
preserves arbitrary precision
prints deterministically
avoids host-width dependence
remains independent of physical index type
```

---

## v10.5 Array type identity

Type identity includes:

```text
element type
exact length
```

`!sec.array<i32,"4">` differs from:

```text
!sec.array<i32,"5">
!sec.array<ui32,"4">
```

---

## v10.6 No dynamic-array use

`!sec.array` in schema v10 means only:

```text
fixed T[N]
```

It never means:

```text
dynamic T[]
slice
```

Those receive separate future representations.

---

## v10.7 `sec.array.construct`

Variadic operands represent compact literal segments.

Required arrays:

```text
segment_kinds
segment_lengths
segment_actions
```

Each array length equals operand count.

Allowed segment kinds:

```text
element
spread
```

---

## v10.8 Element segment

For an element segment:

```text
operand type == result element type
segment length == "1"
segment action == "construct-direct"
```

---

## v10.9 Spread segment

For a spread segment:

```text
operand type == !sec.array<T,"M">
segment length == "M"
segment action == "copy-trivial"
```

P14 compiler output does not emit move spread.

---

## v10.10 Construct result

Result:

```text
!sec.array<T,"N">
```

Verifier performs arbitrary-precision checked sum:

```text
sum(segment_lengths) == N
```

No expansion into N operands.

---

## v10.11 `sec.array.default`

No operands.

Result:

```text
!sec.array<T,"N">
```

Meaning:

```text
fully initialized canonical array default
```

For `N == 0` no element default is constructed.

Builder/Semantic IR verification owns defaultability and ownership checks.

---

## v10.12 `sec.array.len`

Operand:

```text
!sec.array<T,"N">
```

Result:

```text
!sec.uint
```

before scalar target resolution, or the plan-resolved unsigned scalar after
P6.

The semantic value is exactly N.

Pure and foldable.

---

## v10.13 `sec.array.index_in_bounds`

Operands:

```text
array: !sec.array<T,"N">
index: integer semantic value
```

Required:

```text
index_signed: BoolAttr
```

Result:

```text
i1
```

Total operation.

No physical address computation.

---

## v10.14 `sec.array.extract`

Operands:

```text
array
index
```

Result:

```text
T
```

Required:

```text
bounds_kind
bounds_proof
action
```

Allowed P14 values:

```text
bounds_kind:
    proven-safe
    runtime-check

action:
    copy-trivial
```

---

## v10.15 `sec.array.replace`

Operands:

```text
array
index
new_value
```

Result:

```text
same !sec.array<T,"N">
```

Required:

```text
bounds_kind
bounds_proof
```

The new value type must exactly equal T.

P14 generator separately requires trivial safe replacement semantics.

---

## v10.16 Proven bounds metadata

Canonical proof strings:

```text
constant
range
branch
contract
analysis
```

For runtime-guarded operations:

```text
bounds_proof = "guarded"
```

These strings are compiler provenance.

They are not source promises.

---

## v10.17 `sec.fail.bounds`

No operands.

No results.

No successors.

Terminator.

Required:

```text
operation = "fixed-array-index"
```

Semantic panic reason:

```text
panic.bounds
```

It does not select the physical panic endpoint.

---

## v10.18 Index guard verifier

Register:

```text
--sec-verify-array-index-guards
```

Runtime-check extract/replace requires:

```text
dominating sec.array.index_in_bounds
same array SSA
same index SSA
true-edge dominance
```

Proven-safe operations require valid proof provenance.

---

## v10.19 Ordinary runtime check shape

Canonical:

```text
index_in_bounds
cf.cond_br

false:
    sec.fail.bounds

true:
    sec.array.extract or sec.array.replace
```

No direct backend trap.

---

## v10.20 Fallible check shape

Fallible indexing:

```text
index_in_bounds
cf.cond_br

false:
    canonical IndexError.OutOfBounds enum value
    Result/handler flow

true:
    sec.array.extract / replacement path
```

No `sec.fail.bounds` on the handled failure path.

---

## v10.21 Array storage

High-level:

```text
!sec.storage<!sec.array<T,"N">>
```

may exist for the P14 trivial subset.

Schema v10 does not define a physical MemRef/LLVM aggregate representation.

---

## v10.22 P5 boundary

`sec-lower-trivial-core` does not lower struct or fixed-array aggregate storage
to MemRef.

Scalar storage behavior remains unchanged.

---

## v10.23 P6 target resolution

P6 may resolve target-sized scalar types recursively inside the array element
type while preserving:

```text
array wrapper
exact length
nested shape
```

It also resolves `sec.array.len` result representation.

---

## v10.24 P8 boundary

P8 does not recursively erase integer signedness inside `!sec.array`.

Dedicated aggregate representation lowering owns that transition later.

---

## v10.25 P13 integration

`!sec.struct` fields may contain `!sec.array`.

`!sec.array` elements may contain `!sec.struct`.

Both wrappers remain high-level.

---

## v10.26 Zero length

Schema v10 permits:

```text
!sec.array<T,"0">
```

It has no element value.

`sec.array.default` is valid for zero length without requiring one T default.

`sec.array.extract` still requires a proof/guard; no valid safe proof can exist
for any actual index into length zero.

---

## v10.27 No physical layout

Schema v10 does not define:

```text
element stride
byte size
alignment
element pointer
LLVM array
MemRef
GEP
```

---

## v10.28 Schema-v10 completion

Schema v10 is complete when:

```text
array type parses/prints/verifies
large exact lengths round-trip
construct segments verify without expansion
default/len operations verify
index predicate verifies
guarded extract/replace verify
ordinary bounds endpoint verifies
schema-v9 regressions remain valid
no dynamic/slice type is represented as !sec.array
no physical array layout is selected
```

---

# Schema version 11 — places and direct safe references

## v11.2 `!sec.place`

Conceptual syntax:

```text
!sec.place<T, "ro">
!sec.place<T, "rw">
```

`!sec.place` is compiler-internal.

It is not a source-visible type.

---

## v11.3 Place authority

Allowed:

```text
ro
rw
```

A place derivation may preserve or reduce authority.

It may not increase authority.

---

## v11.4 `!sec.ref<T>`

High-level source safe shared reference.

Guarantees:

```text
non-null
typed
non-owning
shared read authority
```

The type does not encode physical generation bits.

---

## v11.5 `!sec.ref_mut<T>`

High-level source safe mutable reference.

Guarantees:

```text
non-null
typed
non-owning referent
exclusive mutable authority
```

The reference value is move-only by semantic classification.

---

## v11.6 Place root metadata

Root place operations carry canonical semantic metadata such as:

```text
sec.place_root_id
sec.storage_identity
sec.address_space
sec.source_name
```

`sec.source_name` is provenance only.

---

## v11.7 Reference metadata

Reference-producing operations carry:

```text
sec.borrow_id
sec.lifetime_id
sec.validity_policy
sec.validity_proof
sec.epoch_dependency
sec.relocation_class   (superseded by address_stability + pinned; MD-084 amendment below)
sec.reference_origin
```

where applicable.

These attributes are semantic.

They do not force physical fields.

**Amendment MD-084 (2026-10-21; `rules/corrections/applied/md084-schema11-reference-metadata-correction-20261021.md`).** The canonical schema-11 serialization of resolved reference facts is shared unchanged by schema 12:

- **`sec.reference` dictionary.** It sits on a `func.func` argument of type `!sec.ref<T>` / `!sec.ref_mut<T>`, and on a direct call that produces a single reference result, where it describes that result. Its exact keys are `borrow_id`, `lifetime_id`, `validity_policy` (`proven` | `dynamic-epoch`), `validity_proof`, `invalidation_domain`, `epoch_dependency`, `address_stability`, `provenance`, `source_borrow`, `origin_storages`, `pinned` and `address_space`.
  - No placeholder IDs, fabricated proofs or made-up provenance are allowed.
  - `source_borrow` may be omitted only on a copy or move where it equals `borrow_id`.
  - An empty `origin_storages`, `pinned = false` and the ordinary address space may be omitted only where the verifier reconstructs exactly that default.
- **Operation properties.** Reference-producing operations keep their operation properties. These must agree with any dictionary that states the same fact; neither form replaces the other.
- **`sec.relocation_class` (listed above).** It is superseded for current emission by `address_stability` (`Movable` | `Stable` | `Fixed` | `Unknown`). Pinning is a separate fact, and no `pinned == Fixed` inference is permitted. A reader that accepts the legacy name needs an explicit compatibility path; emitters never write it.
- **Discardable attributes.** `sec.origin_storages`, `sec.pinned` and `sec.reference_address_space` appear only on operations defining exactly one reference result.
- **`sec.return_origins`.** A `func.func` attribute, required and non-empty on a function with a reference result and absent otherwise. It is a set of strings in the canonical grammar:

  ```text
  origin := root projection*;  root := "param#" N | "receiver" | "static@" N
  projection := ".field#" N | "[" N "]" | "[*]";  N := "0" | [1-9][0-9]*
  ```

  The grammar is case-sensitive and whitespace-free, and allows no duplicates. Malformed entries are rejected, never normalized. `param#N` is the zero-based source parameter ordinal. `receiver` requires a real receiver. `static@N` names a resolved static root and does not by itself authorize the return. The order is deterministic, following the Semantic IR origin summary. New root or projection kinds need a schema amendment.
- **`sec.address_taken = true`.** A boolean `true` on `sec.storage.declare` for reference-addressable storage.
- **Calls and dynamic indices.** Reference call operands carry the argument actions `shared-reference` / `mutable-reference`. Dynamic Place-index identity is the SSA index operand.
- **Names and address spaces.** `sec.source_name` is emitted only for a real source binding: compiler-materialized storage has an empty name plus `sec.synthesized = true`. Target-defined `target:` address spaces are rejected as an unsupported lowering.

---

## v11.8 `sec.place.value`

Operand:

```text
T
```

Result:

```text
!sec.place<T,"ro">
```

Required root/storage identity metadata.

Logical place materialization only.

---

## v11.9 `sec.place.storage`

Operand:

```text
!sec.storage<T>
```

Result:

```text
!sec.place<T,"ro">
or
!sec.place<T,"rw">
```

Authority must match the storage mutability contract.

---

## v11.10 `sec.place.field`

Operand:

```text
!sec.place<!sec.struct<...>, A>
```

Required:

```text
field ordinal
```

Result:

```text
!sec.place<FieldType, A-or-narrower>
```

The field must be a stored field.

---

## v11.11 `sec.place.array_index_in_bounds`

Operands:

```text
array place
integer index
```

Result:

```text
i1
```

The array place referent is fixed:

```text
!sec.array<T,N>
```

Required:

```text
index_signed
```

No physical address computation.

---

## v11.12 `sec.place.array_element`

Operands:

```text
array place
index
```

Result:

```text
!sec.place<T, same authority>
```

Required:

```text
bounds_kind
bounds_proof
```

Runtime-check form must be dominated by the matching place bounds predicate.

---

## v11.13 `sec.place.union_payload`

Operand:

```text
union place
```

Required:

```text
variant index
```

Result:

```text
payload place
```

Only valid on a matching active-variant path.

---

## v11.14 `sec.place.deref`

Operand:

```text
!sec.ref<T>
```

returns:

```text
!sec.place<T,"ro">
```

Operand:

```text
!sec.ref_mut<T>
```

returns:

```text
!sec.place<T,"rw">
```

Dynamic-validity reference requires a dominating valid branch.

---

## v11.15 `sec.place.read`

Operand:

```text
!sec.place<T,A>
```

Result:

```text
T
```

Required action:

```text
copy-trivial
```

for schema-v11 compiler output.

---

## v11.16 `sec.place.write`

Operands:

```text
!sec.place<T,"rw">
T
```

No result.

The compiler-generation layer enforces trivial replacement safety.

---

## v11.17 `sec.ref.borrow_shared`

Operand:

```text
!sec.place<T,"ro|rw">
```

Result:

```text
!sec.ref<T>
```

Required reference semantic metadata.

---

## v11.18 `sec.ref.borrow_mut`

Operand:

```text
!sec.place<T,"rw">
```

Result:

```text
!sec.ref_mut<T>
```

Required reference semantic metadata.

---

## v11.19 `sec.ref.copy_shared`

Operand/result:

```text
!sec.ref<T> -> !sec.ref<T>
```

No ownership transfer of the referent.

No mutable authority.

---

## v11.20 `sec.ref.move`

Operand/result:

```text
!sec.ref_mut<T> -> !sec.ref_mut<T>
```

The operation represents semantic reference-value move.

It does not move referent storage.

---

## v11.21 `sec.ref.reborrow_shared`

Produces a new shared direct reference whose authority/lifetime/extent do not
exceed the source grant.

The source may be:

```text
shared
mutable
```

according to verified Sema facts.

---

## v11.22 `sec.ref.reborrow_mut`

Produces a constrained mutable reborrow.

Source authority must be mutable.

No shared-to-mutable reborrow.

---

## v11.23 `sec.ref.is_valid`

Operand:

```text
direct safe reference
```

Result:

```text
i1
```

Total abstract runtime-validity predicate.

No physical validation strategy is selected.

---

## v11.24 `sec.ref.compare`

Operands:

```text
compatible direct safe references
```

Predicate:

```text
eq
ne
```

Result:

```text
i1
```

Semantic equality is live storage identity + referenced location.

---

## v11.25 `sec.ref.end_borrow`

No results.

Required:

```text
borrow_id
lifetime_id
```

Compile-time semantic lifetime marker.

---

## v11.26 `sec.fail.reference_generation`

No operands.

No results.

No successors.

Terminator.

Canonical panic reason:

```text
panic.invalid-reference-generation
```

No Result value is constructed.

---

## v11.27 Reference validity policy

Allowed compiler-generated policy values:

```text
proven
dynamic-epoch
```

A proven policy requires proof provenance.

A dynamic policy requires reference-guard validation at protected uses.

---

## v11.28 Epoch width is not a type parameter

Do not define:

```text
!sec.ref<T, epoch=64>
```

or equivalent source type identity.

Epoch width belongs to CompilationPlan representation policy.

---

## v11.29 Place escape rule

A `!sec.place` value may not be:

```text
returned
stored as ordinary data
placed in Result
placed in union/array/struct
passed as ordinary user function argument
```

Only recognized place/reference operations may consume it.

---

## v11.30 Reference function signatures

`!sec.ref<T>` and `!sec.ref_mut<T>` may appear in high-level function
parameters/results.

This does not select ABI representation.

---

## v11.31 P5 storage interaction

Storage that participates in a live place/reference identity remains high-level.

P5 must not lower it to MemRef before reference representation has been
discharged.

**Amendment MD-087 (2026-10-21; `rules/corrections/applied/md087-p5-p6-p8-reference-boundaries-correction-20261021.md`).** The single authoritative query is `sec::isReferenceDependentStorage`: a declaration carrying `sec.address_taken = true` or consumed by `sec.place.storage`. `--sec-lower-trivial-core` keeps such storage as `sec.storage`, and `--sec-resolve-scalar-layout` resolves only its element type (for example `!sec.storage<i1>`). Storage without a reference dependency lowers as before. No competing predicate may be introduced.

---

## v11.32 P6 interaction

Target scalar type resolution may recurse through the referent type while
preserving:

```text
place/ref wrapper
borrow metadata
reference semantics
```

**Amendment MD-087 (2026-10-21).** A `sec.call.direct` whose operands or results contain `!sec.place`, `!sec.ref` or `!sec.ref_mut` stays a Sec call until a representation-aware lowering transports its argument actions, `sec.reference` and origin metadata losslessly. Other calls lower as before, and P6 preserves applicable discardable call attributes.

---

## v11.33 P8 interaction

Signless normalization must not recursively erase semantic integer distinction
inside reference/place wrappers.

**Amendment MD-087 (2026-10-21).** P8 must accept modules containing Places and references. Rejecting a whole module only because they appear is nonconforming, and supersedes the P15-60 blanket rejection.
- P8 lowers every integer computation whose representations are known. It never signless-normalizes or erases referent identity inside `!sec.place` / `!sec.ref` / `!sec.ref_mut`, and preserves their metadata.
- At `sec.place.read` / `sec.place.write`, calls, storage, block arguments and checked-operation results, the semantic `siN`/`uiN` contract is kept. A legal, verified representation transition to signless `iN` is materialized: exact width and bit pattern, signedness from the Sema-resolved operation, and overflow paths intact. `arith.bitcast` between signed and signless integers is not legal MLIR. `builtin.unrealized_conversion_cast` may serve only as a temporary bridge that must be reconciled before the LLVM boundary.
- Widths come from the `CompilationPlan`.
- A failed boundary conversion leaves no partially rewritten published IR.
- A specific unsupported conversion is diagnosed with its operation; it is never reported as a module-wide prohibition.

---

## v11.34 Verifiers

Schema v11 registers:

```text
--sec-verify-places
--sec-verify-reference-guards
--sec-verify-borrow-semantics
```

They verify emitted semantic structure.

They do not replace Sema source analysis.

---

## v11.35 `--sec-verify-places`

Checks:

```text
root/place type consistency
authority
field identity
array bounds guard
union active-variant guard
deref authority
place non-escape
```

---

## v11.36 `--sec-verify-reference-guards`

Checks dynamic-validity protected use:

```text
same reference SSA
true-edge dominance
false edge reaches invalid-generation failure
```

Proven uses require proof metadata.

---

## v11.37 `--sec-verify-borrow-semantics`

Checks:

```text
no ref-mut copy
reborrow authority
borrow/lifetime IDs
reference move structure
end-borrow use ordering
returned origin metadata
```

**Amendment MD-085 (2026-10-21; `rules/corrections/applied/md085-return-origin-verification-correction-20261021.md`).** "Returned origin metadata" is verified structurally and path-aware; this supersedes P15-56's root-only depth and its "every reference argument of a call" fallback.
- **Summary.** Every function with a reference result carries a valid MD-084 `sec.return_origins`. Each root names an eligible reference parameter, a real receiver, or a permitted static root, and each projection is type-compatible.
- **Tracing.** Each reachable reference return is traced through copies, moves, reborrows, dereferences, Place projections, block arguments and joins, using deterministic fixed-point or visited-state logic. Field steps add `.field#N`, constant elements `[K]` and dynamic elements `[*]`.
- **Calls.** A direct call contributes only the callee's own `sec.return_origins`, instantiated against the caller's actual operands. The caller prefix is followed by the callee suffix. A missing, malformed or uninstantiable callee summary fails verification.
- **Inclusion.** The observed origin set must be included in the declared set. Conservative summaries may be broader, but never omit a possible origin or name a non-existent one. A bare root does not cover projected paths unless that abstraction is defined, and distinct fields never match.
- **Local origins.** Local storage and value origins are rejected.
- **Boundaries.** The verifier never patches IR, never guesses origins, and runs no second source-level borrow or lifetime analysis. A failure in compiler-generated IR is a compiler defect, not a user error.

---

## v11.38 No physical representation

Schema v11 does not define:

```text
pointer field
epoch field
side-table key
capability bits
fat-reference struct
slot identity
physical address-space number
```

---

## v11.39 Schema-v11 completion

Schema v11 is complete when:

```text
place/ref types parse/print/verify
root/subplace operations verify
shared/mutable borrowing verifies
reference copy/move/reborrow verifies
dynamic validity guard verifies
invalid-generation endpoint verifies
reference equality remains semantic
place escape is rejected
schema-v10 regression remains valid
no physical representation is selected
```

## v11.40 Exact integer conversion contract transport

The schema-11 integer admission of `sec.numeric.convert_exact` and
`sec.enum.to_integer` carries the verified Semantic IR exactness contract
(`rules/compiler/semantic_ir.md` § 124), using the discardable attribute:

```mlir
{sec.conversion_proof = {
    basis = "closed-enum-domain",
    plan_pointer_width = 0 : i32
}}
```

The closed basis set is `constant`, `source-domain`,
`closed-enum-domain`, `open-enum-domain`, `compiler-widening`, `identity` and
`value-interval`. The last is the proven value interval of the operand at this
conversion (`rules/types/types.md` § 25(7)).
The dictionary contains exactly these two fields. A zero plan width denotes
a plan-independent proof. A nonzero width is 32 or 64 and must equal the
selected module's explicit index data-layout width. Missing, malformed,
unknown-basis or incompatible-plan contracts are invalid.

The operand and result types remain the conversion's source and target
contract. This attribute transports the Sema-established proof; it is not
permission for a later pass to independently classify an unproven conversion
as exact. Scalar type resolution preserves the contract. Enum representation
lowering consumes it without recomputing case-domain exactness and preserves
it on any resulting `sec.numeric.convert_exact`. The contract may be removed
once its conversion semantics have been discharged.

Schemas 7–10 remain readable without this newly transported enum metadata.
Binary enum-conversion lowering still requires the explicit contract and
fails closed without it. Checked conversions remain separate fallible
operations; absence of a proof never authorizes truncation.


## v11.41 Early admissions on the single native track


Schema 11 is the executable schema of the one native track while schemas 12–15
(P16–P19) are still predecessor work. The following operations were admitted
into schema 11 ahead of their owning package so the track can build programs.
Each keeps the owning package's semantics; the owning package's schema
installation re-homes or confirms them rather than redefining them, and no
other operation may be used in schema 11 without being recorded here.

| Operation(s) | Owning package / decision | Admitted |
|---|---|---|
| `sec.numeric.convert_exact` (integer operands only), `sec.enum.to_integer` proof transport | P20 § 70; MD-104; § 40 above | 2026-10-17/18 |
| `sec.int.cmp` over `!sec.char` / `!sec.rune` | P7 amendment; MD-105 | 2026-10-17 |
| `sec.fail.panic` (reason, optional message) | panic.md §§ 8.1, 12(2) | 2026-10-18 |
| `sec.static.global`, `sec.static.load`, `sec.static.store` | static storage (P15 places, `rules/declarations/static.md`) | 2026-10-18 |
| `sec.const.float {bits}`, `sec.float.neg`, `sec.float.binary`, `sec.float.cmp` | P20 §§ 20–26, 63–65, 73–77 (`lowering.sec-mlir-package20`) | 2026-10-18 |
| `!sec.register<T>`, `!sec.hw_instance<T>`, `sec.register.extract`, `sec.register.update`, `sec.hw.bind`, `sec.hw.observe`, `sec.hw.request_write`, `sec.hw.shadow_observe`, `sec.hw.shadow_intent`, `sec.hw.shadow_invalidate`, `sec.hw.commit` | MD-077 § 19 (v11.41.1 below); P15-42/42a | 2026-10-22 (specification; implementation tracked in governance) |
| `sec.registers` (`#sec.register_def`, `#sec.register_field`), `sec.field_path`, `sec.write_proof` (`#sec.register_write_proof`) | MD-114 (v11.41.1a below); P15-42 | 2026-10-27 (specification; implementation tracked in governance) |
| `sec.write_action` (`#sec.register_write_action`) on `sec.hw.request_write` / `sec.hw.shadow_intent` | MD-112 (v11.41.1b below); P15-42 | 2026-10-30 (specification; implementation tracked in governance) |
| `sec.hw.shadow_known` (with `sec.shadow_fact`) | MD-113 (v11.41.1c below); P15-42 | 2026-10-30 (specification; implementation tracked in governance) |
| `sec.register.fits_bits`, `sec.register.from_bits`, `sec.register.to_bits` | MD-110 § 8 (v11.41.2 below); P15-42 | 2026-10-25 (specification; implementation tracked in governance) |
| `sec.int.bit_extract`; `register_type` on `sec.register.fits_bits`; `guarded` and `bit-extraction` bases | MD-110 § 8 (v11.41.2 amendment below); MD-046/MD-056 | 2026-10-30 |
| `sec.place.static`; `sec.static_id` and `sec.address_taken = true` on `sec.static.global` | MD-116 (v11.41.3 below); P15-42/42a/47 | 2026-10-27 (specification; implementation tracked in governance) |
| `sec.match_pattern_kind = "result-err-variant"`; `sec.unreachable` reason `exhaustive-try-fallthrough` | MD-008/MD-029 (v11.41.4 below) | 2026-10-30 |
| `sec.hw.binding` (module-level `register.hw.bind` record) | MD-077 § 19(5), MD-111 (v11.41.5 below); P15-42 | 2026-10-31 |
| `sec.try_handler_kind` values `none` and `residual`; `sec.try_handler_guarded`, `sec.try_handler_residual` | MD-031 (v11.41.6 below) | 2026-11-04 |
| `sec.named.convert`; named integer operands of `sec.int.*` | semantic_ir.md §§ 7(4)–(5), 59(6) (v11.41.7 below) | 2026-11-04 |
| `!sec.string_view`, `sec.string.rune_len`, `sec.string.view_borrow`, `sec.string_view.byte_len`, `sec.string_view.decode_next` | MD-126 (dialect v13 § 36A) | 2026-11-06 |
| `sec.string_view.text`; `sec.fail.bounds` operation `string-view-index` | core-library.md § 5.8 (dialect v21 § 18) | 2026-12-25 |
| equal-identity `sec.own.replace_place`; `unless_active` on `sec.cleanup.track_owned` | MD-125 (dialect v13 §§ 10, 15) | 2026-11-06 |
| retired: `sec.own.semantic_copy` (dialect v13 § 5) | v11.41.8 below; copy_move.md § 3.3(1) | 2026-12-06 |

Schemas 7–10 remain readable without these operations. Lowering of each one is
listed in `sec-check-lowering-support`; a module using any of them outside
schema 11 or later is rejected by the version gate of the installing package.

### v11.41.1 Register values and hardware operations (MD-077 early admission)

Installed 2026-10-22 from `rules/corrections/applied/md077-register-semantic-ir-final-decision-20261022.md` § 19. Schema 12 inherits this subsection verbatim. Schemas 1–10 reject every construct in it. The default emitted schema is unchanged.

**Types.**
- `!sec.register<"module::TypeName">` is a detached nominal register value.
- `!sec.hw_instance<"module::TypeName">` is a software implementation-instance and authority descriptor.

Neither is equivalent to the other or to an integer. The quoted name must resolve to the same canonical nominal register type in the module's verified register-definition table, and neither spelling implies an instance-state layout or an endpoint representation.

**Operations.** The Semantic IR → MLIR mapping is:
- `register.value.extract` → `sec.register.extract`
- `register.value.update` → `sec.register.update`
- `register.hw.bind` → `sec.hw.bind`
- `register.hw.observe` → `sec.hw.observe`
- `register.hw.request_write` → `sec.hw.request_write`
- `register.hw.shadow_observe` → `sec.hw.shadow_observe`
- `register.hw.shadow_intent` → `sec.hw.shadow_intent`
- `register.hw.shadow_invalidate` → `sec.hw.shadow_invalidate`
- `register.hw.commit` → `sec.hw.commit`

**Value operations.**
- `sec.register.extract` consumes `!sec.register<T>` and a validated `sec.field_path`, and produces the exact resolved field value type.
- `sec.register.update` consumes `!sec.register<T>`, one value of the field's carrier or nominal enum type, and the same `sec.field_path`, and produces `!sec.register<T>`.
- Both are pure and verified against range, layout, reserved bits and field type.
- The module-level register definition lists ordered field names and IDs, bit widths and offsets, representation modes, effective access contracts and nominal identity.

**Hardware operations.**
- `sec.hw.bind` yields `!sec.hw_instance<T>`. It carries the canonical instance, binding and resource IDs, the endpoint kind, the implementation identity and target-plan applicability. A runtime-mapped resource takes its mapping as an explicit operand. The operation performs no physical I/O and rejects a binding without the mandatory `impl T`.
- `sec.hw.observe` and `sec.hw.request_write` take a compatible instance, a validated projection or path (and a request value for writes) and an immutable verified plan reference. Observation returns a detached value on its success path, and failures use the resolved Result/failure CFG. Both are forbidden outside validated `impl T` access paths.
- The shadow operations and `sec.hw.commit` act on identified per-instance shadow groups. They keep `Unknown` / `Known(value)` knowledge separate from pending logical intents.
- `sec.hw.commit` may have no physical effect when no intents are pending, and is never synthesized at destruction or at a borrow end.

**Mandatory metadata** on hardware operations:
- `sec.register_type_id`, `sec.impl_instance_id`, `sec.hardware_binding_id`, `sec.hardware_resource_id`, `sec.endpoint_id`;
- `sec.field_path` or an explicit whole-register projection;
- `sec.access_behavior`, `sec.effect_contract`, `sec.verified_plan_id`, `sec.compilation_plan_identity`, `sec.source_provenance`;
- the physical width, alignment and footprint, shadow, ordering, completion, privilege or access-context, and fault-plan facts.

These may reference immutable module-scoped plan records, which must exist and satisfy every constraint. Free-form descriptive strings never substitute for canonical IDs or typed lists. Definition tables, identities and plan records are module-scoped, unique, deterministically ordered and resolved during verification.

**Amendment MD-111 (2026-10-30, `rules/corrections/applied/MD-111-hardware-facts-approved-decision-20261030-20261121.md` §§ 2, 11, 13(1)).** `sec.hardware_resource_id`, `sec.endpoint_id`, `sec.hardware_binding_id` and `sec.verified_plan_id` carry the canonical `HardwareResourceIdentity`, `HardwareEndpointIdentity`, `HardwareBindingIdentity` and `VerifiedOperationPlanIdentity` of the frozen `CompilationPlan`'s hardware facts, never a raw address, register name or binding spelling. The typed module-scoped plan-record spelling for the first executable subset (one whole-register `MemoryMapped` non-destructive read or replacement write) is specified together with its implementation; until then every `sec.hw.*` physical lowering fails closed.

**References.**
- `!sec.ref<!sec.hw_instance<T>>` and `!sec.ref_mut<!sec.hw_instance<T>>` are ordinary reference categories over a referable software instance Place.
- `!sec.ref<!sec.register<T>>` references a detached register value.
- The verifier rejects `sec.place.read`, `sec.place.write` or `sec.ref.borrow_*` applied directly to a physical resource or endpoint.

**Effects and verification.**
- Hardware operations carry memory/effect information that prevents elimination, duplication, speculation, movement, coalescing and reordering, even when their result is unused.
- The verifier checks preservation of the established contracts: operand and result types, required attributes, field width, range and enum facts, instance and resource bindings, plan and target eligibility, fault edges and effect declarations. A missing plan or capability is a fail-closed diagnostic.
- `emit-sec-mlir` may emit these operations only once their complete parse, print and verify contract is implemented. Physical lowering stays capability-gated per endpoint kind.

#### v11.41.1a MD-114 amendment — register table, field paths and write proofs

Installed 2026-10-27 from `rules/corrections/applied/MD-114-canonical-register-value-mlir-contract-correction-20261030.md`. It spells the module register-definition table, `sec.field_path` and the update proof that v11.41.1 requires. This amendment covers only the detached value operations and the MD-110 width lookup. It is an explicit schema-11 early admission: schema 12 inherits it unchanged, and schemas 1–10 reject these constructs. It adds no source syntax, physical layout, ABI, byte swap or hardware access. Hardware records, endpoints and access plans stay with MD-111, and a register table never makes a `sec.hw.*` operation acceptable.

**Module table `sec.registers`.** A module that uses any register type has exactly one module attribute `sec.registers`: an `ArrayAttr` of the typed attribute `#sec.register_def<...>`. A module without register types may omit it, and `sec.registers = []` is an explicit empty table. A module that uses register types may not omit it, and no table is ever assembled from operation names.
- **Record fields.** `#sec.register_def<identity = ..., width = ..., order = ..., byte_order = ..., fields = [...]>`:
  - `identity`: the nonempty, complete nominal identity used in `!sec.register<"...">`;
  - `width`: the positive logical bit width;
  - `order`: `"lsb-first"` or `"msb-first"`, always emitted explicitly;
  - `byte_order`: `"little-endian"` or `"big-endian"`, present only when explicitly resolved. It is omitted when byte order is contextual and is never a host guess;
  - `fields`: every declared field, including reserved ones, in declaration order.
- **Uniqueness and order.** Each identity occurs once, even if it is used in several functions or nested in several registers. Identities are case-sensitive and nominal, so equal layout never means equal identity. The table follows the deterministic first-use order of the Semantic IR register table, never hash or alphabetical order.
- **Rejection.** Duplicate or conflicting definitions, a referenced type without a definition, missing mandatory keys and unknown keys are all rejected.

**Field records `#sec.register_field<ordinal, name, offset, width, type, access, shadow, unit, reserved>`.** Keys are printed in that order, and `unit` is present only when applicable.
- **`ordinal`.** A nonnegative i32. Ordinals are contiguous `0..count-1` in declaration order, reserved fields included.
- **`name`.** The declared name, or `"_"` for a reserved field. `reserved` is `true` exactly for those fields. Nonreserved names are unique within a register, and a reserved field is never addressable.
- **Layout.** `offset` is the lowest logical bit, with bit 0 the LSB, and `width` is positive. The intervals `[offset, offset + width)` lie inside the register, never overlap, and together cover its whole width. They must agree with the declaration-order allocation for the register's `order`, and an offset is never read as MSB-relative.
- **`type`.** The resolved value type:
  - a one-bit `bit` field is `i1`;
  - a `bit[N]` field with `N >= 2` uses the smallest standard unsigned carrier (8 to 256 bits), with the field's `N`-bit range as its contract;
  - a bit-backed enum keeps its nominal enum type;
  - a nested register is `!sec.register<"...">`, with its own definition in the table and exactly matching width.

  No serializer replaces any of these with an arbitrary same-width integer. Nested layouts that are cyclic or inconsistent are rejected. A nested register keeps its own `order` and `byte_order`, with no implicit byte swap.
- **`access` and `shadow`.** `access` is the effective access spelling of `registers.md` § 11: `read-write`, `read-only`, `write-only`, `read-clear`, `read-set` or `write-one/zero-{clear,set,toggle}`. `shadow` is the effective boolean policy after defaults are applied. Unknown spellings are rejected. On detached values both are layout metadata and have no side effects.
- **`unit`.** The canonical unit identity resolved by Sema, never a display abbreviation. A type, unit or enum identity that the schema cannot represent fails with an unsupported-lowering diagnostic instead of being erased.

**`sec.field_path`.** This is a required, nonempty `ArrayAttr` of i32 ordinals on `sec.register.extract` and `sec.register.update`. The first ordinal selects a field of the operand's register, and each later ordinal selects a field of the nested register selected by the previous step. A step into a scalar field, an unknown ordinal, a reserved field or a missing nested definition is rejected. The verifier composes the effective slice from the table. Bit offsets, source names and addresses never stand in for ordinals, and equal-width slices are never interchangeable. Whole-register conversions, copies and moves carry no field path. An empty path is never used as a stand-in for them.

**Operation typing.**
- **`sec.register.extract`** takes one `!sec.register<T>` operand and produces the leaf field's exact type. It has no `sec.write_proof`.
- **`sec.register.update`** takes the original register and a replacement of the leaf field's exact type, and returns the same `!sec.register<T>`. Only the selected slice changes; every other bit, including reserved bits, is preserved.
- **Purity.** Both operations are pure: they never bind, read, write, observe or commit hardware. A field's hardware access contract does not forbid a detached operation. Ordinary value mutability and the field-write fit rules still apply.
- **Nested fields.** A nested path, or the equivalent sequence of one-level typed operations, keeps every intermediate nominal identity and the evaluation order.

**`sec.write_proof`.** This attribute is required on `sec.register.update` and is the typed `#sec.register_write_proof<basis = ..., low = ..., high = ...>`, which serializes Semantic IR `RegisterWriteProof`:
- `basis = "typed"` has no bounds. It is allowed only when the replacement already has the exact `bool`, bit-backed enum or nested register type. A plain unsigned carrier never qualifies: `uint8` does not prove that a `bit[3]` value fits.
- `basis = "constant"` requires `low == high`, equal to the proven constant of the replacement and within the field's interval. The verifier checks it against the represented constant and never accepts the text alone.
- `basis = "interval"` requires the certified inclusive range `0 <= low <= high <= 2^width - 1` that the producer transported from Sema. It adds no runtime check or failure edge.
- Bounds are canonical arbitrary-precision decimal strings: no sign, whitespace or redundant leading zeros, compared without truncation. Missing or extra bounds, an unknown basis, reversed or out-of-field bounds, and a proof that belongs to another field, operand, register or unit are all rejected.
- This proof is distinct from MD-110's `sec.register_fit_proof`, and the two are never interchanged.

**MD-110 lookup.** `sec.register.fits_bits`, `sec.register.from_bits` and `sec.register.to_bits` resolve their register identity and width through the same `sec.registers` table and never through a guessed integer type. Their names, bases (`constant`, `source-domain`, `guarded`) and semantics are unchanged. The Semantic IR basis `bit-extraction` is transported by the 2026-10-30 amendment of v11.41.2 (`sec.int.bit_extract` plus the fourth basis `bit-extraction`).

**Verification and preservation.**
- **Attributes.** Both attributes are registered TableGen attributes with exact key names, omission of optional keys and canonical print order. A dictionary that merely looks similar is not accepted.
- **Module verifier.** It checks identities, definition presence, widths, field layout, allocation and byte order, field types, policy spellings and nesting.
- **Operation verifiers.** They check arity, types, the path, reserved-field exclusion, effects and the shape and value of the proof.
- **Passes.** Passes keep register nominal identity and never strip a table that is still referenced. A table may be regenerated only if it is derived deterministically and completely from the verified semantic identities, with no reordering, renumbering or reserved-bit loss. Layout and proof facts are removed only after a verified lowering has discharged them.
- **Failure.** A failed verification or an unsupported register operation publishes no partial output and never falls back to plain integer operations.

#### v11.41.1b MD-112 amendment — specialized write actions

Installed 2026-10-30 from `rules/corrections/applied/MD-112-specialized-register-write-non-trigger-and-multibit-correction-20261030.md` § 7 and `rules/compiler/semantic_ir.md` § 21(8). It spells the resolved per-bit action of a `write-one-*` / `write-zero-*` hardware field request, which v11.41.1 left implicit. Like v11.41.1a it is an explicit schema-11 early admission: schema 12 inherits it unchanged, schemas 1–10 reject it, and the default emitted schema is unchanged. It adds no operation family, no source syntax and no physical plan; endpoints, footprints and plans stay with MD-111.

**Attribute `sec.write_action`.** A required attribute of the registered typed form `#sec.register_write_action<action = ..., trigger = ..., width = ..., kind = ..., mask = ...>`, with keys printed in that order:
- `action`: `"clear"`, `"set"` or `"toggle"`;
- `trigger`: `"one"` or `"zero"`, the triggering bit value;
- `width`: the positive field width `N`, as i32;
- `kind`: `"constant"` or `"value-dependent"`;
- `mask`: present exactly when `kind = "constant"`; the width-`N` logical action mask as a canonical arbitrary-precision decimal string (no sign, whitespace or redundant leading zeros) with `1 <= mask <= 2^N - 1`.

**Placement.**
- `sec.write_action` is required on every `sec.hw.request_write` and `sec.hw.shadow_intent` whose `sec.field_path` leaf has an effective `write-one-*` / `write-zero-*` access in the `sec.registers` table (v11.41.1a), and forbidden on every other request, intent, `sec.hw.commit` and whole-register write.
- `action` and `trigger` must equal that effective access (`write-one-clear` is `action = "clear", trigger = "one"`, `write-zero-toggle` is `action = "toggle", trigger = "zero"`, and so on), and `width` must equal the leaf's table width. A record belonging to another field, register or access is rejected.

**Constant requests.** The mask is the resolved action mask. A mask of zero is rejected: an all-neutral request is a logical no-op and is never emitted as a request or intent. The verifier checks the mask against a represented constant request value when one is present and never accepts the text alone; it does not derive a mask from the register width.

**Value-dependent requests.** The request value operand is the action mask itself, of the leaf's exact field type (`i1` for one bit, otherwise the field's unsigned carrier with the `N`-bit contract). Semantic IR computes it before the request in source order: the written value for `trigger = "one"`, and for `trigger = "zero"` the `sec.int.bitwise` exclusive or of the written value with the constant `2^N - 1`. The request must be dominated on every path by the true successor of a `cf.cond_br` whose condition is `sec.int.cmp ne` of that same mask SSA value against a constant zero of the same type, and the false successor performs no request or intent for this field. The verifier checks this dominance as it checks the MD-110 `guarded` basis; it does not re-run the trigger formula.

**Preservation.**
- Pending intents keep one `sec.write_action` each. Passes may not merge, reorder, cancel or drop clear, set or toggle intents, or remove a request because shadow knowledge suggests its bits already hold the target state, unless a verified plan proves that semantics, order, effects, failure behavior and observability are preserved.
- `sec.hw.commit` with no pending intent stays a physical no-op. An explicit whole-register `Write(value)` and an ordinary `read-write` field write never carry `sec.write_action` and are never reclassified as neutral.
- The attribute is discharged only by a verified physical plan (MD-111) that realizes the mask without forbidden collateral effects; until such a plan exists, lowering fails closed with no partial output.

**Admission.** As for v11.41.1a and v11.41.2, C++ registration and round trips, the verifier, the Go emitter, the version gate and the lowering-support manifest must agree on this spelling before it is claimed. Because `sec.hw.request_write` and `sec.hw.shadow_intent` themselves await their MD-077 implementation, this amendment specifies their MD-112 payload in advance.

#### v11.41.1c MD-113 amendment — shadow status query

Installed 2026-10-30 from `rules/corrections/applied/MD-113-shadow-knowledge-across-calls-decision-20261030.md` § 10 and `rules/compiler/semantic_ir.md` § 21(9). MD-113 § 10(6) delegates the spelling to this document. It is an explicit schema-11 early admission: schema 12 inherits it unchanged, schemas 1–10 reject it, and the default emitted schema is unchanged. It adds no physical plan.

**Mapping.** `register.hw.shadow_known` → `sec.hw.shadow_known`.

**Operation `sec.hw.shadow_known`.**
- **Operands and result.** One `!sec.hw_instance<T>` operand; result `i1`.
- **Attributes.** The required `sec.field_path` (v11.41.1a ordinals rooted in `T`), the mandatory hardware identities of v11.41.1 that name the instance and binding (`sec.register_type_id`, `sec.impl_instance_id`, `sec.hardware_binding_id`), `sec.source_provenance`, and the required `sec.shadow_fact = "known" | "unknown" | "runtime"` transporting Sema's availability fact.
- **Verifier.** The path must reach a declared, non-reserved field whose effective `shadow` policy in `sec.registers` is true; a `noshadow` or reserved leaf, a path rooted in another register type and a detached `!sec.register<T>` operand are rejected. A `write-only` leaf is accepted, because the result is status only. `sec.verified_plan_id`, endpoint and footprint attributes are forbidden: the query needs no physical plan.
- **Effects.** The operation reads only the compiler-managed shadow-availability state of the instance's shadow group. It has no hardware read or write effect, no allocation, and does not change observed knowledge or pending intents. It is not `sec.hw.observe` and must never be rewritten into one.
- **Folding.** It may be folded to a constant only when `sec.shadow_fact` is `known` or `unknown` and no intervening operation on the same shadow group can change availability; otherwise it stays a test of bounded per-instance metadata such as a known mask.
- **Shadow reads.** A hardware field read that is served from shadow carries the same `sec.shadow_fact` and must be `known` on its path; `unknown` is rejected and `runtime` must be dominated by the true successor of a `sec.hw.shadow_known` on the same instance and field path with no intervening shadow transition, call or invalidation on that shadow group.

**Admission.** C++ registration and round trips, the verifier, the Go emitter, the version gate and the lowering-support manifest must agree on this spelling before it is claimed, together with the MD-077 `sec.hw.*` operations.

### v11.41.2 Register bit-pattern conversions (MD-110 early admission)

Installed 2026-10-25 from `rules/corrections/applied/md110-register-bit-pattern-conversion-ir-20261025.md` § 8, after v11.41.1. Schema 12 inherits it verbatim, schemas 1–10 reject it, and the default emitted schema is unchanged. The register type remains MD-077's `!sec.register<"module::TypeName">`.

**Mapping.**
- `register.value.fits-bits` → `sec.register.fits_bits`
- `register.value.from-bits` → `sec.register.from_bits`
- `register.value.to-bits` → `sec.register.to_bits`

**Operations.**
- **`sec.register.fits_bits`** takes one resolved scalar-integer operand and a canonical destination register type-identity attribute, and returns `i1`. Its predicate is exactly the bit-pattern fit rule (`registers.md` § 12.3): `0 <= x <= 2^N-1` for unsigned or non-negative sources, and `-2^(N-1) <= x` for negative signed sources. It is never a plain unsigned range test, and it has no side effects.
- **`sec.register.from_bits`** takes one resolved primitive-integer operand and produces `!sec.register<T>`, resolving `T` and its `N` in the module register-definition table. It performs no byte-order or endian transform. It carries the mandatory discardable `sec.register_fit_proof = {basis = "constant" | "source-domain" | "guarded"}`, with exactly that one field:
  - `constant`: the operand is a verifiable constant that fits;
  - `source-domain`: every value of the operand's resolved type fits;
  - `guarded`: the true edge of a `sec.register.fits_bits` on the same SSA value and register type dominates the conversion on every path, and its false edge reaches the resolved checked-conversion failure.

  The verifier rejects a missing or unknown basis, mismatched operands, absent evidence, wrong control flow and an unresolved target integer width. The attribute transports proof; it cannot create it.
- **`sec.register.to_bits`** takes one `!sec.register<T>` and produces a signed or unsigned integer of width `W >= N`: zero-extended for an unsigned result, sign-extended from bit `N-1` for a signed one. It is pure and total, with no proof and no error successor. A narrower or non-integer result is rejected.

**Shared rules.**
- **Representation.** The Sec dialect boundary uses the public `siW` / `uiW` scalar representations. Later signless lowering preserves the bits and carries the signed interpretation; it must not infer the interpretation from a bare `iW`.
- **What these operations are not.** They are detached, effect-free value computations: never byte serialization, native-memory copies, hardware loads or stores, or an illegal signed-to-signless `arith.bitcast`.
- **Admission.** C++ registration, round trips, verifiers, the Go emitter, the version gate and the lowering-support manifest must agree on these spellings before any of them is claimed. `from_bits` resolves its register type and width through the MD-114 `sec.registers` table (v11.41.1a, decided 2026-10-27).

**Amendment 2026-10-30 — destination identity and bit-extraction transport.** This closes the two spellings MD-110 § 8 left open. Schema 12 inherits it; schemas 1–10 reject both new forms.
- **`sec.register.fits_bits` destination.** The canonical destination register type-identity attribute is the inherent `register_type`, a `TypeAttr` holding `!sec.register<"module::TypeName">`: `"sec.register.fits_bits"(%x) <{register_type = !sec.register<"m::T">}> : (si32) -> i1`. The verifier resolves it in `sec.registers` and reads `N` from that definition; a missing, non-register or undefined type is rejected, and `sec.register_type_id` (v11.41.1 hardware metadata) is never accepted in its place.
- **`guarded` basis.** A `from_bits` with `basis = "guarded"` must be dominated by the true successor of a `cf.cond_br` whose condition is a `sec.register.fits_bits` of the same SSA operand with the same `register_type` as the result; the verifier checks the operand, the type and the dominance, and the false successor is the resolved checked-conversion failure.
- **Operation `sec.int.bit_extract`.** The MLIR form of Semantic IR `int.bit-extract` (`semantic_ir.md` § 59): `"sec.int.bit_extract"(%x) <{width = N : i32}> : (si32) -> ui8`. It is pure and total. The operand is a builtin signed or unsigned Sec integer of standard width `W`; `1 <= N <= W`; the result is the unsigned builtin integer of the smallest standard width `K >= N` (8, 16, 32, 64, 128 or 256 bits), and its value is the non-negative `x mod 2^N` of the operand's two's-complement bits, independent of the operand's signedness. It is lowered with the scalar integer operations: truncate to `K` when `K < W`, then mask with `2^N - 1` when `N < K`.
- **`bit-extraction` basis.** `sec.register_fit_proof = {basis = "bit-extraction"}` is the fourth basis. It requires the `from_bits` operand to be the direct result of a `sec.int.bit_extract` whose `width` is at most the destination register's width; the verifier never accepts the basis text alone, and no other operation, mask or constant establishes it.
- **Effects and lowering.** `fits_bits` and `from_bits` keep the detached register family's high-level form as before; `sec.int.bit_extract` is admitted by `sec-check-lowering-support` and lowered by the integer core pass on the native track.

### v11.41.3 Static Place roots and static identity (MD-116)

Installed 2026-10-27 from `rules/corrections/applied/MD-116-static-place-root-mlir-correction-20261027.md`, after v11.41.2. Schema 12 inherits it unchanged, schemas 1–10 reject it, and the default emitted schema is unchanged. It is the MLIR form of the Semantic IR `place.static-root` (`semantic_ir.md` §§ 10(12), 28(6)). It adds no source syntax, initialization policy, TLS rule, pointer layout or static ABI.

**Three identities.** They are independent and never derived from one another:
- the module-local `StaticID` selects one `Static` in the Semantic IR module (module-level or function-local `static let`);
- the Place's `PlaceRootID` and `StorageIdentityID` keep their P15 meaning;
- the `sec.static.global` symbol (for example `@sec_static_1`) is only a name. No verifier parses its suffix or `sec.source_name` to infer an identity.

**Declaration attributes.**
- Every `sec.static.global` emitted in schema 11 or later carries the discardable `sec.static_id = N : i32`, where `N` is the nonzero Semantic IR `StaticID` read as an unsigned 32-bit identity. IDs and symbols are unique in a module and deterministic for one verified Semantic IR module.
- A static that is reference-addressable carries the MD-084 marker `sec.address_taken = true`, mirroring `Static.AddressTaken`. Every global targeted by a `sec.place.static` must carry it; an explicit `false` does not satisfy the requirement.
- A legacy scalar-only global without `sec.static_id` is accepted only through a documented compatibility path, and no `sec.place.static` or `static@N` may refer to it. A missing, zero, duplicated, truncated or mismatched ID on a referenced static is an error, never a default.
- `StaticID` is module-scoped. Equal IDs in different modules never denote the same storage, and an imported static origin that cannot be linked to its owning module's verified declaration fails closed. No cross-module ABI is introduced.

**`sec.place.static`.**

```mlir
%place = "sec.place.static"() <{
  global = @sec_static_1,
  place_root_id = 12 : i32,
  storage_identity = 7 : i32,
  address_space = "ordinary"
}> : () -> !sec.place<si32, "ro">
```

- No SSA operands and one result, `!sec.place<T, "ro" | "rw">`. `T` is exactly the element type of the selected global at the same stage; P6 resolves both together.
- `global` is a `FlatSymbolRefAttr` that resolves to exactly one `sec.static.global`. `place_root_id`, `storage_identity` and `address_space` use the existing P15 representation and vocabulary, and are independent of the static ID.
- `"rw"` requires `is_mutable = true`. A mutable static may also yield `"ro"` under a Sema-granted shared borrow, and `"ro"` establishes no thread safety.
- It denotes the existing storage that `sec.static.load` / `store` name by the same symbol and ID. It creates no initialization, backing store, temporary, pointer, allocation or indirection, does not load the value and performs no I/O.
- Function-local statics are lowered to one module-level global and are never reinitialized per call. Places rooted at the same static keep the same storage identity, and conflicting root or storage claims are rejected.
- A nonordinary or `target:` address space is admitted only when the CompilationPlan and the schema can represent and verify it, and is never mapped to `ordinary`. MMIO and hardware endpoints stay with MD-111 / MD-114.

**Returned static origins.** `static@N` (MD-084 grammar, unchanged) names `StaticID` N. The MD-085 tracer recognizes `sec.place.static` as a root, resolves `global`, reads the explicit `sec.static_id` and records `static@N`; projections, borrows, reborrows, copies, moves, block arguments and verified calls follow v11.37. A `static@N` string without a traceable static root, an absent ID or a foreign module's ID is rejected. A static origin is provenance only, never permission for a borrow Sema did not grant. A `!sec.place` never escapes as a returned value.

**Verification and passes.**
- The operation verifier checks operand and result counts, the Place type, symbol resolution and kind, type equality, mutability, root metadata types, the address space and the address-taken marker. The module verifier checks `sec.static_id` presence and uniqueness for identity-bearing statics.
- `--sec-verify-places` accepts the operation as a legal zero-operand Place root. `--sec-verify-borrow-semantics` applies static return-origin tracing, and `--sec-verify-reference-guards` keeps its guard requirements; static lifetime is never blanket `proven` validity.
- P5 never discharges an address-taken static, P6 resolves its scalar types consistently and P8 keeps its Place and reference wrappers (MD-087). `sec-lower-static-storage` keeps lowering scalar-only statics and rejects a reference-dependent static it cannot represent instead of erasing the Place.
- Failed verification or unsupported emission publishes no partial MLIR.


### v11.41.4 Concrete error-variant patterns (MD-008, MD-029)

Installed 2026-10-30 together with the Semantic IR lowering of `Err(E.Variant...)` match arms and try handlers on a closed concrete error channel (`semantic_ir.md` § 71(6); `rules/corrections/applied/md029-md042-md102-pattern-reachability-some-correction-20261028.md` §§ 6, 15). It adds no operation; the arms use existing operations only.

- `sec.match_pattern_kind` admits the eighth value `result-err-variant` (§ 10 of the v8 snapshot lists the other seven). Such an arm's `pattern` stage is a `sec.result.is_err` whose true edge reaches a block that unwraps the error with `sec.result.unwrap_err` and tests the variant with `sec.enum` case comparison (enum error) or `sec.union.is_variant` (union error); both false edges reach the next arm. Payload and named-field bindings are `sec.union.unwrap_payload` / `sec.union.unwrap_field` with the `copy-trivial` action on the dedicated true edge of that variant test, exactly as for an ordinary union arm.
- A try handler list whose last, unconditional handler binds a union error payload or fields still tests its variant, so that the projection sits on a guarded edge; the impossible false edge ends in `sec.unreachable` with `sec.synthesized = true` and reason `exhaustive-try-fallthrough`.
- Only trivially copyable error types and `copy-trivial` bindings are emitted. Borrowed payloads, ownership-sensitive transfers, open-`error` narrowing and guarded try handlers remain unsupported lowerings and publish no partial MLIR.
- The attribute verifier accepts the value independently of the schema; emitters produce it only for schema 11 and later, and schema 12 inherits it unchanged.

### v11.41.5 Hardware binding records (MD-077 § 19(5), MD-111)

Installed 2026-10-31 together with the Semantic IR `hardware` table (`semantic_ir.md` § 21(11)). The v11.41.1 MLIR form of `register.hw.bind` is split into the module-scoped record and the instance-yielding use, so that the binding root exists before any function uses it.

- **`sec.hw.binding`** is a module-level `Symbol` operation, a direct child of the module, with no operands and no results. Its inherent attributes are `sym_name` (the binding symbol, `module::name`), `hardware_binding_id` (positive `i32`, unique in the module), `instance_type` (`!sec.hw_instance<T>`; `T` must have a definition in `sec.registers`), `is_mutable`, `alias`, `endpoint_id`, `hardware_resource_id` and `region_id` (the resolver-owned MD-111 identities `root:path::name`), `endpoint_kind` (only `"MemoryMapped"` is admitted in 0.1), `domain`, `address`, `size` and `alignment` (exact canonical decimal strings, so a domain address beyond 64 bits survives), and `read_widths`/`write_widths` (positive `i64` arrays, each at most the extent in bits).
- It establishes the authority association only. It performs no read, write or initialization, and it is never a Place or a static.
- **`sec.hw.bind @binding`** is reserved as the in-function operation that yields `!sec.hw_instance<T>` from a `sec.hw.binding`, carrying the v11.41.1 identities. It is admitted together with the first `sec.hw.observe`/`sec.hw.request_write` lowering. Until then, a function that uses a bound instance fails in Semantic IR with an explicit `register.hw.*` boundary.
- The verifier checks schema 11 or later, the module parentage, the instance type and its register definition, non-empty identities, the endpoint kind, decimal extents, a positive size and alignment, the widths and identity uniqueness. Schema 12 inherits the record unchanged.
- `--sec-check-lowering-support` and `--sec-lower-to-llvm` reject the record (`does not lower 'sec.hw.binding' yet`, together with its `!sec.hw_instance` type): selecting a physical representation still needs a verified target plan.


### v11.41.6 Guarded, partial and Option try handlers (MD-031)

Installed 2026-11-04. It decides MD-031, the Sec MLIR spelling that the owner delegated, and lets the emitter publish the guarded, partial and Option `None` handler plans that Semantic IR already lowered (`errorhandling.md` §§ 16, 19, 35). It adds no operation: the handler CFG is explicit, and only the handler provenance grows.

- `sec.try_handler_kind` admits two more values. `none` marks the edge of an Option `None` handler into the try merge, distinct from Err handlers (§ 35). `residual` marks the `func.return` that propagates the failures a partial list leaves unmatched; its `sec.try_handler_index` is `-1`.
- `sec.try_handler_guarded = true` marks a handler edge that is taken only after its `where` guard holds. On a false guard, control continues with the next handler test.
- `sec.try_handler_residual = true` marks the handler edges of a partial list whose unmatched failures leave through a `residual` return.
- `--sec-verify-try-handlers` groups handler edges by their merge block:
  - A guarded handler neither covers its variant nor ends the list.
  - An unguarded `err-catch-all` or `none` ends the list. A later handler, guarded or not, is rejected.
  - At schema 7 and later, a group needs exhaustive Sema provenance. The exception is a group whose edges carry `sec.try_handler_residual`, which instead needs a `residual` return in the function.
  - `residual` is admitted only on `func.return` with index `-1`.
- Both flags are optional booleans, valid at every schema; emitters produce them only from Semantic IR handler facts. Native lowering consumes the existing CFG unchanged (`testdata/build/native/try_handler_forms.sec`).

### v11.41.7 Named integers (semantic_ir.md §§ 7(4)–(5), 59(6))

Installed 2026-11-04. The owner decided that a named integer keeps its identity through Semantic IR and Sec MLIR, and is erased only in physical lowering.

- `sec.int.unary_plus`, `neg_checked`, `binary_checked`, `bit_not`, `bitwise`, `shift_checked` and `cmp` accept operands of `!sec.named<identity, base>` whose base chain ends in a builtin Sec integer. Operands and results keep the same named type exactly. Signedness and width come from the carrier, and a named and an unnamed operand never mix.
- **`sec.named.convert`** (`Pure`, one operand, one result) changes only the nominal identity: between a named integer and its carrier, or between two named types over the same carrier. The verifier rejects an unchanged type, a pair without a named type, and different carriers. No check exists because the value is unchanged. A conversion that changes the carrier, involves units or validates contracts keeps its own operation.
- *Aggregates (2026-12-27).* A named struct or union is a struct or union of its own identity, so `sec.named.convert` also takes two different struct or union types with the same fields or variants in the same order (types.md § 22.1); any other pair with one of them is rejected. `sec-lower-tagged-values` erases it. A Place of a named fixed array is a valid base of `sec.place.array_element` and `sec.place.array_index_in_bounds`; its layout record carries the element count and stride of its array.
- *Other scalars (2026-12-27).* The carrier of `sec.named.convert` may also be `i1`, `!sec.char` or `!sec.rune` (types.md § 26). Comparisons and conditions take the carrier, so Semantic IR reads a named value first; the integer lowering erases the identity as it does for integers.
- **Volatile access (2026-12-27).** `sec.volatile.read` and `sec.volatile.write` (schema 20) move a whole raw pointee in one machine access of `access_bytes`. Both declare a read and a write effect, so no pass merges, removes, hoists or reorders them (volatile.md §§ 14-15, 20-25).
- `sec-lower-integer-core` erases the identity. A named integer becomes its carrier's signless integer, `sec.named.convert` becomes its operand, and bridges at storage boundaries follow the carrier's rule.
- Native lowering of mutable storage whose element type is a named integer is not implemented yet. `sec-finalize-for-llvm` rejects it explicitly.


### v11.41.8 Retired semantic copy (copy_move.md § 3.3(1))

Installed 2026-12-06 (rules/corrections/applied/copy-semantic-removal-correction-2026-12-06-20261206.md). Sec has no semantically copyable classification, so every implicit copy is a trivial copy.

- **`sec.own.semantic_copy`** (dialect v13 § 5) is retired. No schema emits it and the verifier rejects it. A copy is `sec.own.copy`, or `copy-trivial` in transfer-action attributes; the `semantic-copy` transfer action is retired with it.
- Fallible or type-defined duplication remains an ordinary call with its own result flow.
- Semantic IR retires `own.semantic-copy` and its `SemanticCopyPlan` fact correspondingly (`sec_semantic_ir_ownership_destruction_v1.md` § 7). Lowering never produces the retired operation (`sec_mlir_lowering.md`).

---

# Schema version 12 — borrowed slices

## v12.1 Version history

Schema 12 inherits the MD-077 register and hardware admission of v11.41.1 verbatim (2026-10-22). It likewise inherits the MD-110 register bit-pattern conversions of v11.41.2 (2026-10-25).

```text
v1   dialect foundation
v2   Semantic IR bridge
v3   scalar/target coverage
v4   checked integer operations
v5   typed arithmetic failure and Result construction
v6   Result branching/local try handlers
v7   enum and union values
v8   verified match CFG
v9   struct semantic values
v10  fixed-array semantic values
v11  places and direct references
v12  slice semantic values
```

Compiler-generated v12 modules carry:

```mlir
sec.dialect_version = 12 : i32
```

---

## v12.2 `!sec.slice<T>`

Shared safe slice.

High-level semantics:

```text
bounded
runtime-length
non-owning
shared
copyable
trivially destructible
```

No length/origin/epoch type parameter.

---

## v12.3 `!sec.slice_mut<T>`

Mutable safe slice.

High-level semantics:

```text
bounded
runtime-length
non-owning
exclusive mutable
move-only
trivially destructible
```

No length/origin/epoch type parameter.

---

## v12.4 No owning sequence conflation

Neither slice type represents:

```text
T[]
```

owning dynamic sequence values.

---

## v12.5 Reference metadata

Slice-producing operations retain the same semantic metadata family as direct
references (existing names below identify facts, not new serialization choices):

```text
sec.borrow_id
sec.lifetime_id
sec.validity_policy
sec.validity_proof
sec.storage_identity
sec.epoch_dependency
address stability (storage.md § 14)
separate pin dependency (storage.md § 24)
sec.address_space
sec.reference_origin
```

Address stability uses `Movable`, `Stable`, `Fixed` or `Unknown`; pinning is
separate, as required by P15 § 28 (revised 2026-10-03). These are semantic facts,
not prescribed physical fields. The legacy snapshot's `sec.relocation_class`
is withdrawn. The concrete schema-11 metadata spellings for parameters, calls,
returned origins and optional facts were decided by MD-084 (2026-10-21; v11.7
amendment) and are inherited unchanged by schema 12. Slices reuse the same P15
metadata family rather than defining a parallel one.

---

## v12.6 Range provenance metadata

Optional canonical metadata:

```text
sec.slice_range_id
sec.slice_static_start
sec.slice_static_end_exclusive
```

Static values use canonical arbitrary-precision decimal representation.

---

## v12.7 `sec.slice.range_normalize`

Operands:

```text
source_length
optional start
optional end
```

Results:

```text
start: uint
length: uint
```

Required attrs identify:

```text
start present
end present
endpoint signedness
upper-bound kind
proof kind
```

Valid only for Sema-proven-safe range.

---

## v12.8 `sec.slice.range_check`

Operands:

```text
source_length
optional start
optional end
```

Results:

```text
normalized_start: uint
normalized_length: uint
failed: i1
error: canonical RangeError enum
```

Total high-level checked range operation.

---

## v12.9 Range error mapping

Canonical runtime mapping:

```text
InvalidRange
StartAfterEnd
OutOfBounds
```

according to the synchronized P16 range rules.

---

## v12.10 Range check branch convention

Compiler-generated runtime form:

```text
failed == true  -> failure path
failed == false -> success path
```

Same convention as other checked Sec operations.

---

## v12.11 `sec.slice.borrow_shared`

Operands:

```text
compatible contiguous source Place
normalized start
normalized length
```

Result:

```text
!sec.slice<T>
```

No allocation.

---

## v12.12 `sec.slice.borrow_mut`

Requires writable compatible contiguous source Place.

Result:

```text
!sec.slice_mut<T>
```

---

## v12.13 `sec.slice.reborrow_shared`

Source:

```text
!sec.slice<T>
or
!sec.slice_mut<T>
```

plus normalized subrange.

Result:

```text
!sec.slice<T>
```

No range/lifetime/authority widening.

---

## v12.14 `sec.slice.reborrow_mut`

Source:

```text
!sec.slice_mut<T>
```

Result:

```text
!sec.slice_mut<T>
```

No mutable reborrow from shared slice.

---

## v12.15 `sec.slice.copy_shared`

```text
!sec.slice<T> -> !sec.slice<T>
```

Copies descriptor/reference semantics only.

---

## v12.16 `sec.slice.move_mut`

```text
!sec.slice_mut<T> -> !sec.slice_mut<T>
```

Move-only holder transfer.

---

## v12.17 `sec.slice.len`

Operand:

```text
shared or mutable slice
```

Result:

```text
!sec.uint
```

before P6 target scalar resolution.

---

## v12.18 Unsigned length compatibility

Source `.Len` and `len(slice)` both use `sec.slice.len` with result `!sec.uint`.
The historical `sec.slice.len_int` proposal is superseded by MD-074/MD-088
(`rules/corrections/applied/md051-md074-md088-length-numeric-string-correction-20261017.md`
§§ 1–3). It is not an admitted schema-12 operation. No signed representability
proof, truncation, wrapping, saturation or implicit conversion is introduced.
A signed offset uses a separate explicit checked conversion.

---

## v12.19 `sec.slice.index_in_bounds`

Operands:

```text
slice
integer index
```

Result:

```text
i1
```

Required:

```text
index_signed
```

Total spatial bounds predicate.

---

## v12.20 `sec.slice.element_place`

Operands:

```text
slice
index
```

Result:

```text
!sec.place<T,"ro">
```

for shared source or:

```text
!sec.place<T,"rw">
```

for mutable source.

Required:

```text
bounds_kind
bounds_proof
```

---

## v12.21 `sec.ref.is_valid` extension

Schema v12 extends direct-reference validity operand support to:

```text
!sec.slice<T>
!sec.slice_mut<T>
```

No new slice generation-check operation is introduced.

---

## v12.22 `sec.ref.end_borrow` extension

Borrow IDs associated with direct slices may use the same canonical borrow-end
marker.

No slice-specific duplicate lifetime op.

---

## v12.23 `sec.fail.bounds` extension

Allowed operation provenance includes:

```text
fixed-array-index
slice-index
slice-range
```

Semantic panic reason remains:

```text
panic.bounds
```

---

## v12.24 Slice guard verifier

Register:

```text
--sec-verify-slice-guards
```

It validates:

```text
range checked CFG
range normalized output use
RangeError failure use
reborrow narrowing
index guard
element-place guard
slice identity
mutable authority
dynamic reference-validity dominance
```

---

## v12.25 Reference verifier integration

Existing:

```text
--sec-verify-reference-guards
--sec-verify-borrow-semantics
--sec-verify-places
```

are extended for slice direct-reference values and slice element Places.

---

## v12.26 No slice equality

Schema v12 defines no:

```text
sec.slice.cmp
```

Source slice equality remains unsupported.

---

## v12.27 No physical descriptor

Schema v12 does not define:

```text
base pointer
physical length field
epoch field
capability bounds
handle representation
FFI layout
```

---

## v12.28 No default slice op

There is no:

```text
sec.slice.default
```

Safe slices require a valid explicit origin.

---

## v12.29 Empty slice

An empty slice is represented by the same semantic slice type and runtime length
zero.

No special nullable slice type exists.

---

## v12.30 P6 compatibility

Target scalar resolution may recurse into element types while preserving slice
wrappers and metadata.

It also resolves:

```text
sec.slice.len -> uint width
```

---

## v12.31 P8 compatibility

Signless normalization does not recurse through slice wrappers.

---

## v12.32 Place integration

`sec.slice.element_place` creates canonical P15 Place values.

Value read/write/reference borrowing uses P15 operations rather than duplicate
slice memory ops.

---

## v12.33 Schema-v12 completion

Schema v12 is complete when:

```text
slice types parse/print/verify
range ops parse/print/verify
borrow/reborrow ops verify
copy/move classification is enforced
length ops verify
index/place ops verify
reference guard integration works
empty slices are valid
owning T[] is not represented as slice
schema-v11 regressions remain valid
no physical descriptor layout is selected
```

---

## v12.34 Returned slice range origins (MD-115)

Installed 2026-10-27 from `rules/corrections/applied/MD-115-returned-slice-origin-projections-correction-20261027.md`. This is a schema-12 amendment to the MD-084 `sec.return_origins` grammar (v11.7 amendment). Schemas 1–11 must reject the two new projections, and existing root and element projections stay valid in schema 12. It adds no source syntax, runtime slice tag, descriptor layout, ABI or error kind.

**Grammar.** In schema 12 the projection rule gains exactly two alternatives:

```ebnf
projection := ".field#" unsigned32 | "[" unsigned32 "]" | "[*]"
            | "[" natural "..<" natural "]"
            | "[?]"
natural    := "0" | nonzero_digit digit*   // arbitrary precision
```

- **`[A..<B]`** is an exact half-open range `[A, B)` relative to the immediately preceding origin's current view, with `0 <= A <= B`. The endpoints are arbitrary-precision decimals with no sign, whitespace, leading zeros or separators. The parser keeps their exact values (for example as APInt) and never narrows them to the `uint32_t` used for legacy IDs and indexes. It may reject resource-exhausting input with an explicit diagnostic, but never truncates.
- **`[?]`** is some valid sub-range of the preceding view whose bounds are not statically expressible. It may be empty or whole and proves no disjointness or narrower bound. It keeps the origin and its containment and is a statement about spatial precision only.
- **Not synonyms.** `[..]` is not a metadata projection: an unprojected root such as `param#0` already means the unchanged whole current view. `[*]` stays a single element at an unknown index. A range projection keeps a sequence or view, while an element projection yields an element; neither substitutes for the other, and no parser rewrites `[?]` as `[*]` or as a bare root.
- The MD-084 rules on case, whitespace, duplicates, deterministic order and rejecting malformed entries all apply. There is no second attribute such as `sec.slice_return_origins`.

**Typing and composition.**
- A range applies only to a fixed-array or slice view that admits narrowing, and yields a slice view of the same element type. A following element projection must keep the range and its verified bounds, and may fail closed until the whole chain is supported.
- Authority may be kept or reduced but never increased.
- An exact empty range such as `[2..<2]` keeps all storage, lifetime, epoch and pin dependencies.
- Exact nested ranges compose by source-relative addition with arbitrary precision: `[10..<20]` then `[2..<5]` gives `[12..<15]`. The summary records the normalized range relative to the original origin.
- A full-open reborrow keeps the current origin: `param#0` stays `param#0`, and `param#0[12..<15]` stays narrowed.
- A genuinely dynamic bound becomes `[?]`. An implementation or verifier gap is not permission to weaken a range Sema established exactly; that path stays unsupported.
- Distinct candidate origins, such as one exact and one unknown, remain distinct.

**Verification (extends v11.37 / MD-085).**
- For `sec.slice.borrow_shared` / `borrow_mut` / `reborrow_shared` / `reborrow_mut`, the tracer reads the normalized start and length operands and the source. An exact claim must be proved from the represented SSA range operations, never from the attribute text.
- `[?]` is accepted only when the represented operations prove containment within an eligible source and the return is otherwise permitted. It never hides a local origin, a missing guard, forged storage or escalated authority.
- An outer full-open operation never erases an inner narrowing.
- Direct calls substitute the caller's actual input path and compose ranges. A callee's `param#0[?]` is never treated as exact, and callee and caller statics are never conflated.
- Unsupported CFG relations, unvalidated callee summaries and unrepresentable projections fail closed. A local-array slice is rejected whatever its annotation.

Reference validity, lifetime, storage identity, address stability, epoch, pin and address space stay in `sec.reference` and slice metadata, and are not duplicated in the range suffix. Range checks, `RangeError`, `try` and evaluation order are unchanged; the metadata performs no check of its own. Emitting a returned sub-range requires schema 12 through explicit schema selection, or the emission is rejected. The schema is never upgraded silently, and schema-12 suffixes are never embedded in schema 11.

---

# 44. Signed decimal scale precedence (MD-049)

Integrated 2026-11-22 from `rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md` (MD-049, owner-locked 2026-11-21). The correction holds the full normative text and test vectors T01–T65; this section is its owning summary.

**44(1)** `!sec.decimal` and `!sec.decimal128` keep a signed coefficient and a signed `int32` scale; `sec.const.decimal` carries `coefficient`, signed `scale` and `lexeme`, and the lexeme never replaces the typed pair. The historical non-negative scale of schema v2 (`dialect-versions/sec_mlir_dialect_v2.md` § 21) is schema-local: it may still govern reading legacy v2 input but never overrides the current source language or forces a current module into v2.

**44(2)** A fixed-scale nominal value keeps its nominal identity and contract obligation through the existing named-type and contract metadata. Verifiers reject a value whose coefficient/scale violates its resolved contract and contract checks with missing or mismatched provenance, width or reason. A schema or lowering path that cannot verify this fails closed; no standalone fixed-decimal primitive or unchecked nominal cast is introduced.

*Implemented 2026-12-17 (P21, MD-049 MLIR scale fidelity):* the obligation of § 44(2) travels as the module attribute `sec.decimal_fixed_scales = {"<nominal identity>" = S : i32, ...}`, written for every fixed-scale named decimal type; `!sec.named` keeps only its identity. `--sec-verify-decimal-values` checks against that table that constants and static initializer leaves (also inside aggregates) of such a type have scale S, that the operands of a `fixed_scale = S` operation are proved at S, and that every `sec.named.convert` into the type is proved at S by a constant, a fixed-scale operation, a rescale or `round_to` to the constant S, a scale-preserving operation (`abs`, `widen`, `convert`, non-fixed `neg`), an integer source at S = 0, or a join of such values; any other nominal conversion is rejected as unchecked. The compiler runs the three decimal verifiers before lowering. The § 44(1) schema-v2 non-negative scale is checked only in modules declaring schema 2. MLIR has no decimal folder, so canonicalization keeps the observed scale.

**44(3) Decimal static initializer transport.** In schema 11 and later, a
`sec.static.global` with a decimal scalar type uses `initial = "decimal"`
and `sec.static_initializer = {decimal = {coefficient = "120", scale = 2 : i32}}`.
The outer dictionary has exactly `decimal`; its pair has exactly `coefficient`
and `scale`. The coefficient is a canonical signed base-10 integer string
(no plus sign, leading zeroes or negative zero), in the signed 64- or 128-bit
carrier range. Scale is a signless `i32` attribute interpreted as a signed
value over the whole int32 domain. No lexeme, floating conversion, exponent
expansion, normalization or rescaling substitutes for this pair. The same leaf
appears recursively in struct, fixed-array and active-variant initializer trees.
The declared nominal type is retained; source fixed-grid and other contract
obligations are established before emission, not inferred from the symbol name.

Physical scalar static lowering uses the § 19 layout.md carrier, with ordinary
target padding/alignment, and a constant LLVM initializer region. Mutable stores
replace the whole pair; local statics initialize once. Accesses must resolve to
an existing same-type static, and stores require mutable storage.

Since 2026-12-26 a static struct, fixed array, Result or union with decimal
leaves is lowered as well: `sec-lower-decimals` gives the global, its loads and
its stores the carrier type of each decimal and leaves the exact pairs in the
initializer tree, and `sec-lower-tagged-values` writes them into the constant
global of the aggregate's plan layout. A static quantity is the static of its
carrier: its unit has no bits. A static `UnitDimension` is
`initial = "dimension"` with the leaf `{dimension = axes}`, the canonical axis
list of `sec.unit_dimension.constant`; `sec-lower-unit-dimensions` gives every
stored dimension its value struct (`rules/memory/layout.md` § 20(10)) and the
leaf `{axis_count, bytes, literal}` over the descriptor global. This transport does not authorize a
reference-dependent scalar decimal static; unsupported
physical forms fail closed on the single track.

# Schema versions 13–18 — normative module incorporation

Installed 2026-12-13 for P20-03; v17 added 2026-12-17 for P21-40; v18 added 2026-12-18 for P22-21. The following existing normative modules are
incorporated into this canonical book in version order. They are maintained as
separate files to preserve their stable section numbers and version history;
these are normative inclusions, not optional implementation notes. A reference
to `vN.§M` refers to § M of the corresponding module. Earlier modules remain
applicable unless a later module or an applied language correction supersedes
them. A module's own version header identifies that module, not a second global
current-version choice.

| Version | Incorporated contract | Responsibility |
|---|---|---|
| 13 | [sec_mlir_dialect_v13.md](dialect-versions/sec_mlir_dialect_v13.md) | ownership, destruction and cleanup |
| 14 | [sec_mlir_dialect_v14.md](dialect-versions/sec_mlir_dialect_v14.md) | owning dynamic arrays and storage transitions |
| 15 | [sec_mlir_dialect_v15.md](dialect-versions/sec_mlir_dialect_v15.md) | Arena and allocation contexts |
| 16 | [sec_mlir_dialect_v16.md](dialect-versions/sec_mlir_dialect_v16.md) | binary floats and checked numeric conversions |
| 17 | [sec_mlir_dialect_v17.md](dialect-versions/sec_mlir_dialect_v17.md) | exact decimal semantic operations |
| 18 | [sec_mlir_dialect_v18.md](dialect-versions/sec_mlir_dialect_v18.md) | named-type contract checks and validated construction |

## Float synchronization and precedence

The P20 float synchronization and float Semantic IR amendment are installed in
`rules/types/types.md` §§ 11, 25.3, `rules/foundations/operators.md` §§ 24–26,
44, `rules/library/core-library.md` § 9, `rules/errors/runtime_checks.md` § 28
and `rules/compiler/semantic_ir.md` §§ 58–59, 124. Read the incorporated v16
module with these existing superseding decisions:

1. MD-014: `!sec.float` resolves to binary32 on a 32-bit CompilationPlan and
   binary64 on a 64-bit plan; explicit float32/float64 identities remain distinct.
   The August fixed-binary64 plain-float statements are historical.
2. MD-012: checked conversion uses the existing `ConversionError`; the old
   proposed `NumericConversionError.NotFinite` maps to `ConversionError.NonFinite`.
   Other conversion/contract cases and their source order remain authoritative.
3. MD-047: exact-only checks are the no-mode default. An explicit `RoundingMode`
   remains in the resolved plan and follows `units.md` § 30. Literal shaping and
   arithmetic rounding are separate contracts.
4. MD-101: there is one compilation track. P20's standard-MLIR boundary does
   not forbid the track's later LLVM stages or create a separate legacy route.
5. MD-150: the current core instance forms Abs/classification/rounding are
   properties. Old zero-argument method examples do not create a second API;
   named/unit/contract identities follow core-library § 9.4.

Canonical literal bits, strict IEEE policies, conversion checks and success-only
candidate use are mandatory regardless of lowering strategy. A preserving
implementation may use guarded integer/Arith/CF operations rather than a runtime
math call; it may not weaken NaNs, signed zero, subnormals, truncation remainder
or conversion checks. The versioned operation/metadata contracts remain
version-scoped; documented early admissions or representation deviations are
recorded in the P20 implementation report and do not imply completion of every
source form. No numeric-conversion reason is a new public error type.

## Decimal synchronization and precedence (v17)

Read the incorporated v17 module with the applied decisions MD-066 (int32
public scale, preferred-scale/nearest-exact results, nearest-even division),
MD-067 (`ArithmeticError.ScaleOverflow`/`PrecisionExhausted`, no
`DecimalArithmeticError`), MD-068 (decimal128 mirrors the decimal member
family) and MD-049 (§ 44 above, signed scale). The implemented operation
spellings are listed in v17 § 13. Schemas 11–16 keep admitting the decimal
operations early (v17 § 13(5)). Installing schema 17 does not change the
default emitted schema. P20 was accepted on 2026-12-22 (P20-35).

## Named-contract synchronization and precedence (v18)

Read the incorporated v18 module with package22 and `rules/types/contracts.md`
§§ 12–13.1. The implemented spellings are listed in v18 § 12.
- Contract identity (kind, declaring type, declaration index, plan ordinal) is
  compiler metadata; the user-visible payload stays
  `ContractError.Violation { Kind, DeclarationIndex }`.
- Installing schema 18 does not change the default emitted schema.
- Schemas 11–17 keep lowering a Semantic IR contract check through a block
  argument and a validated construction through `sec.named.convert`.

## UTC wall clock (2026-12-26)

`sec.clock.read_utc` is the MLIR form of the Semantic IR operation
`clock.read-utc`, one evaluation of the core-only `_now` value
(`rules/types/temporal.md` § 3). It has no operands and two results: the epoch
day (`si32`) and the nanoseconds since that UTC midnight (`ui64`). It is
admitted from schema 11.

- It both reads and writes memory, so no pass may fold, remove or merge it.
- `sec-lower-clock` lowers it for every hosted target. Linux, macOS, FreeBSD and
  OpenBSD call `clock_gettime(CLOCK_REALTIME)`; 32-bit Linux calls
  `__clock_gettime64` and NetBSD `__clock_gettime50`, the names of the form with
  a 64-bit `time_t`. A refused read traps. Windows calls
  `GetSystemTimePreciseAsFileTime`, whose 100 ns units count from 1601-01-01 and
  which cannot fail (2026-12-29).
- Any other plan stops at the support check. The compiler host's clock never
  takes its place.

No specification installation selects physical aggregate/reference/Arena layout,
an allocator, a new source conversion, schema emission or an executable ABI.

## Unit transform into another carrier (2026-12-26)

`sec.unit.round` is the MLIR form of the Semantic IR operation `unit.round`
(`rules/types/units.md` § 30): `value * factor + offset`, computed exactly and
rounded once.

- `factor` is an exact nonzero rational and `offset` an exact rational. `mode`
  is one of the six rounding kinds, or `exact`.
- The candidate is a plain decimal or binary float. From a binary float it may
  also be a builtin integer.
- `failures = []` states that the conversion was proven; the candidate is then
  the only result. Otherwise the results are the candidate, `failed`, and one
  flag for each reason, in this order: `NonFinite` (a binary float to another
  kind of carrier), `OutOfRange` (not for an `exact` decimal candidate),
  `PrecisionLoss` (`exact` only).
- `sec-lower-decimals` lowers it to integer arithmetic wide enough for the exact
  quotient. No floating-point operation computes the candidate.

## Run-time ownership state (2026-12-27)

The MLIR forms of `rules/compiler/semantic_ir.md` §§ 38(5) and 44(4a). Both
operations require schema 13 or later.

- `sec.own.is_available` takes one or more `i1` states and, optionally, the
  tested Place or value as its last operand. Its `i1` result is the conjunction
  of the states. The last operand is for the verifiers only and is never read.
  The ownership verifier takes the true edge of the result as proof that the
  Place holds its value, and the false edge as proof that it does not.
- `sec.cleanup.restore` takes `cleanup_action_id`, a non-zero registration of
  the enclosing invocation, and is valid only inside a `sec.cleanup.defer_register`
  body. That registration becomes responsible again, in its original position.
- `sec.array.extract` and `sec.struct.extract` admit the action `observe` beside
  `copy-trivial`. The result is a view of an element or field that owns something.
  It may be compared or observed further, but never consumed, stored or destroyed.
- `sec-lower-cleanups` lowers the two operations to `i1` values and to the
  registration's live flag. It first lowers the owned locals that a defer body
  declares, as an invocation of their own, and then each run of the body.

---

# 45. Embedded MLIR body operations

The operations, types, attributes and verifiers for the boundary of an authored
MLIR body (representation transitions, typed target queries and selection, semantic
calls, ownership transitions) are specified in a versioned dialect module before
they are implemented, reusing existing canonical operations where they satisfy the
contract (`rules/memory/unsafe.md` §§ 56.3–56.6). Generic parameters are bound as
typed values and types.

## Selected processor preservation (2027-01-01)

The current module contract incorporates the processor metadata defined in
[schema v20 § 1](dialect-versions/sec_mlir_dialect_v20.md#processor-metadata).
The facts retain the frozen plan's instruction requirements and independent
tuning choice through final lowering into LLVM per-definition attributes, so
inlining and LTO preserve the target legality required by
`rules/platform/inline_assembly.md` §§ 110–117. This metadata selects neither
another CompilationPlan nor a source-visible execution context, and does not
permit premature physical call-ABI attributes in high-level Sec IR.
