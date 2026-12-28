# Sec MLIR Dialect

## Status

Normative detailed representation specification.

Current Sec MLIR dialect schema version: `14`

Schema version 14 adds owning dynamic-array semantic values and the general
storage-domain transitions required by allocator-backed/collection storage.

It does not define physical dynamic-array descriptor layout.

---

# 1. Version history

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
v13  ownership transfer and deterministic destruction
v14  owning dynamic arrays and storage transitions
```

Compiler-generated v14 modules carry:

```mlir
sec.dialect_version = 14 : i32
```

---

# 2. `!sec.dynamic_array<T>`

High-level source type:

```text
T[]
```

Semantic properties:

```text
owned
move-only
runtime length
compiler-internal capacity
possibly separate backing storage
non-trivial destruction
```

No length/capacity/allocator field is part of type identity.

---

# 3. No copy op for dynamic arrays

`sec.own.copy` and `sec.own.semantic_copy` are invalid for:

```text
!sec.dynamic_array<T>
```

unless a later explicit named duplication operation produces a separate owner
through explicit allocation semantics.

---

# 4. `sec.dynamic_array.empty`

No operands.

Result:

```text
!sec.dynamic_array<T>
```

Canonical facts:

```text
length = 0
capacity = 0
backing = none
```

No allocation effect.

---

# 5. `sec.dynamic_array.allocate`

Operands include:

```text
minimum capacity
```

and compiler-selected allocation-plan/context metadata.

Results:

```text
!sec.dynamic_array<T>
i1 failed
AllocationError
```

High-level total checked allocation.

---

# 6. Allocation success rule

On success:

```text
length = 0
capacity >= requested minimum
backing domain is established
```

The array result is consumed only on success.

---

# 7. Allocation failure rule

On failure:

```text
no backing domain is established
error is consumed on failure path
array result is not consumed as a valid owner
```

---

# 8. `sec.dynamic_array.len`

```text
!sec.dynamic_array<T> -> !sec.uint
```

before P6 target scalar resolution.

---

# 9. `sec.dynamic_array.len_int`

```text
!sec.dynamic_array<T> -> !sec.int
```

Compiler generation requires proven representability until the core length rule
is synchronized.

---

# 10. `sec.dynamic_array.capacity_internal`

```text
!sec.dynamic_array<T> -> !sec.uint
```

Compiler/core-internal only.

Ordinary source member resolution must not target this operation. The one
source observation is `Capacity` of a dynamic `list[T]`
(`rules/collections/collections.md` § 13.4, 2026-12-28): a list shares the
owner descriptor of `T[]` (`rules/memory/layout.md` § 21(7a)), and its
`Capacity` lowers to this operation. `T[]` still has no such member.

---

# 11. `sec.dynamic_array.index_in_bounds`

Operands:

```text
dynamic array value/place
integer index
```

Result:

```text
i1
```

Meaning:

```text
0 <= index < runtime length
```

with ordinary signed/unsigned rules.

---

# 12. `sec.dynamic_array.element_place`

Operands:

```text
!sec.place<!sec.dynamic_array<T>, A>
index
```

Result:

```text
!sec.place<T, A>
```

Required:

```text
bounds_kind
bounds_proof
backing dependency
```

Runtime form requires matching bounds guard.

Proven form (P18 § 41, 2026-11-23): `bounds_kind = "proven-safe"` with
`bounds_proof = "branch"` or `"analysis"` needs no guard. Sema emits it only
for an owner held directly in a local or by-value parameter (no reference,
field path or static) under a dominating `index < values.Len` /
`index < len(values)` branch or assertion with no intervening event that may
change the length: an assignment, a loop iteration boundary, a mutable borrow
of a value containing an owning `T[]`, or a member call on the owner other
than `Len`, `IsEmpty` and `SizeOf`. A `try` keeps the runtime form. Constant
and range proofs are invalid because the length is runtime state.

---

# 13. `sec.dynamic_array.append_prepared`

Operands:

```text
writable dynamic-array Place
owned T
```

No ordinary result.

Requires:

```text
length < capacity
no conflicting direct borrow
resolved P17 ownership transfer
```

No allocation.

## 13A. `sec.dynamic_array.append_range_prepared` (P18-17, 2026-11-23)

Range-segment `Append(lower..upper)` (`rules/collections/collections.md`
§ 6.7) appends `count` consecutive values `lower, lower + 1, ...` as one
compact operation, never one `append_prepared` per value (the P14 compact
range-segment rule).

Operands and properties:

```text
writable dynamic-array Place
lower bound of the element type (built-in integer or rune)
count: positive canonical decimal string
```

No ordinary result. No allocation.

Requires the same entry as `append_prepared`: the operation opens a block
entered only after capacity is ensured, and the ensured capacity (the
`has_capacity` count or the `grow_backing` count of the growth whose
transition opens the predecessor) equals `count`. `--sec-verify-dynamic-arrays`
checks that count for both append forms (`append_prepared` appends 1). An
empty segment emits no growth and no append. Range segments of non-trivial
elements do not exist (Sema admits integer and rune segments only).

## 13B. `sec.dynamic_array.clear` (2026-11-27)

`Clear()` (`rules/collections/collections.md` § 6.8; package 18 § 15) destroys
every live element in reverse logical index order, sets `Len` to zero and
retains the backing.

Operands:

```text
writable dynamic-array Place
```

Optional property:

```text
destruction_plan: the element type's destruction plan
```

No result and no backing transition: the backing domain and its epoch are
unchanged and the retained storage stays live. No allocation and no failure
path.

When the element type needs destruction, `destruction_plan` is required and
names the element plan (the same plan the array's own
`destroy-elements-reverse` step uses); `clear` runs it over the initialized
prefix in reverse logical index order before setting `Len` to zero. A trivially
destructible element carries no plan. `--sec-verify-destruction-plans` checks
the plan exists, destroys the element type, and is present exactly when the
element needs destruction.

## 13C. `sec.dynamic_array.remove_at` (2026-11-27)

`RemoveAt(index) -> Option[T]` (`rules/collections/collections.md` § 6.9;
package 18 § 15) is explicit owning extraction.

Operands, properties and result:

```text
writable dynamic-array Place
built-in integer index
index_signed: bool
bounds_kind = "runtime-check", bounds_proof = "guarded"
result: the extracted element of the array's element type
```

The operation is entered only on the true edge of
`sec.dynamic_array.index_in_bounds` for the same owner and index. It moves the
element out, shifts later live elements left, decrements `Len` and leaves the
former final slot uninitialized; the backing domain and its epoch are
unchanged. No allocation and no failure path. The false edge builds `None`
without mutation; the true edge wraps the element in `Some`.

For a trivially copyable, trivially destructible element the result is an
immediate value copied into `Some`. Any other element is owning extraction:
the result is an owned value that `Some` constructs directly, and the shifted
suffix relocates within the backing and stays owned by the array (no copy,
no hole). An unused `RemoveAt` result is implicitly discarded with the
Option's destruction plan (`rules/control-flow/discard.md` § 10).

---

## 13D. `sec.dynamic_array.payload_size` (2026-11-27)

Instance `SizeOf` of an owning dynamic array (`rules/collections/collections.md`
§ 3.4) is the represented payload byte count `Len * stride`:

```text
dynamic-array Place (read-only suffices)
stride: canonical non-negative decimal string, the element's layout stride
result: target-sized uint
```

The stride is the element's canonical layout stride under the target plan
(`rules/memory/layout.md` § 9), resolved by Sema; the product is not
revalidated, because growth already established a representable payload
extent. No allocation and no state change. An element whose layout is
incomplete (a descriptor type before P24) stays a named Semantic IR boundary.
Type-form `T.SizeOf` and value-form `SizeOf` of a statically sized value are
not this operation: Semantic IR emits their layout size as a uint constant.

---

## 13E. Run-time element counts of a reservation (2026-12-28)

`Reserve(n)` and `list[T].WithCapacity(n)` of a dynamic list
(`rules/collections/collections.md` § 13.12) ask for a number of further
elements that is known only at run time:

```text
sec.dynamic_array.has_capacity: owner Place [, additional: uint]
sec.dynamic_array.grow_backing: owner Place [, allocation context] [, additional: uint]
```

Exactly one of the constant `count` and the operand `additional` is present.
Everything else of the growth protocol is unchanged: the count grown for is
the count tested, a failure leaves the owner unchanged, and success opens with
the storage transition. A reservation appends nothing, so no prepared append
follows. A request for zero elements never reaches these operations. Schema-14
text with a constant count keeps its form and meaning.

---

## 13F. `sec.dynamic_array.move_last` (2026-12-28)

List `Insert(index, value)` (`rules/collections/collections.md` § 13.10)
appends the value through the ordinary growth protocol and then places it:

```text
writable dynamic-array Place
index: built-in integer, with the runtime index_in_bounds guard of § 13C
no result
```

The last live element moves to the index, and the elements that were there and
after it shift one step right, in their order. Elements relocate within the
backing: nothing is copied, constructed or destroyed, and neither the length
nor the backing epoch changes. The position is tested against the length
before growth; a rejected position reaches neither growth nor this operation,
so the list and an offered value keep their state (§ 6.7A(6)).

---

# 14. `sec.dynamic_array.grow_backing`

Operands:

```text
writable dynamic-array Place
minimum capacity
```

Results:

```text
i1 failed
AllocationError
backing transition
```

Compiler/core-internal.

Failure preserves original owner.

---

# 15. Backing transition enum

Canonical values:

```text
none
advance-epoch
replace-domain
```

Use a typed enum/custom attribute or type.

---

# 16. `sec.storage.establish_domain`

High-level general storage transition.

Represents:

```text
Absent -> Live(initial epoch)
```

Carries/reference canonical storage facts.

---

# 17. `sec.storage.advance_epoch`

Represents:

```text
Live(old) -> Live(new)
```

Logical domain identity preserved.

Old dependencies become stale.

---

# 18. `sec.storage.end_domain`

Represents:

```text
Live(epoch) -> Ended
```

No physical reclamation implied.

---

# 19. `sec.storage.reclaim`

High-level physical reclamation semantic operation.

Requires a resolved reclamation plan.

It is distinct from:

```text
value destruction
domain end
```

---

# 20. Dynamic-array storage metadata

Relevant ops may carry:

```text
sec.storage_identity
sec.allocation_identity
sec.allocation_context
sec.reclamation_authority
sec.reclamation_plan
sec.invalidation_domain
sec.epoch_dependency
sec.address_stability
(sec.relocation_class withdrawn; sec.address_stability above, MD-084)
sec.memory_space
```

These remain semantic metadata.

---

# 21. P17 destruction plan

Schema v14 accepts:

```text
DestroyDynamicArray
```

as a destruction-plan kind.

It may remain one compact operation/plan over runtime length.

---

# 22. P17 ownership

Whole dynamic-array transfer uses:

```text
sec.own.move
sec.own.move_from_place
sec.own.initialize_place
sec.own.replace_place
sec.own.destroy_value
sec.own.destroy_place
```

No dynamic-array-specific copy/move semantics.

---

# 23. P16 slice borrow extension

`sec.slice.borrow_shared` and `sec.slice.borrow_mut` accept a compatible:

```text
!sec.place<!sec.dynamic_array<T>, A>
```

as contiguous source.

The range must be valid against runtime dynamic-array length.

---

# 24. Direct backing dependency

Slices/references derived from a dynamic array carry the backing invalidation
dependency, not merely the outer owner variable identity.

---

# 25. Storage transition verifier

Register:

```text
--sec-verify-storage-transitions
```

---

# 26. Dynamic-array verifier

Register:

```text
--sec-verify-dynamic-arrays
```

---

# 27. Dynamic-array verifier rules

Check:

```text
MoveOnly use
length <= capacity
allocated capacity/result flow
append capacity guard/fact
index guard
element-place type/authority
growth transactional failure
borrow exclusion metadata
slice origin
destruction plan
no source use of capacity_internal other than list Capacity (§ 10)
```

---

# 28. Storage transition verifier rules

Check:

```text
establish only for absent/new domain incarnation
advance only for live domain
end only for live domain
no dependent access after end
reclaim plan matches provider/allocation facts
reclaim after element destruction
Arena authority does not use owner individual reclaim
```

---

# 29. No physical descriptor

Schema v14 does not define:

```text
pointer field
length field offset
capacity field offset
allocator pointer
epoch field
inline small-buffer layout
LLVM struct body
```

---

# 30. No allocator ABI

Schema v14 does not choose:

```text
malloc
free
new
delete
mmap
specific Arena implementation
```

---

# 31. Schema-v14 completion

Schema v14 is complete when:

```text
dynamic-array type parses/prints/verifies
empty/allocate/len/index/place ops verify
internal append/grow verify
storage transitions verify
P17 ownership/destruction integration verifies
P16 slice borrowing verifies
schema-v13 regressions remain valid
no public capacity/growth API is added
no physical descriptor/allocator ABI is selected
```
