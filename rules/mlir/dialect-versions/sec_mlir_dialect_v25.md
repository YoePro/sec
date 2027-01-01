# P29 Sec MLIR Dialect Amendment — Schema v25

- **Status:** Implemented for package 29 (2026-12-29)
- **Created:** 2026-12-29
- **Last updated:** 2026-12-29
- **Document revision:** 1.0
- **Sec language version:** 0.1
- **Replaces:** None; additive amendment, preserve existing numbered paragraphs
- **Package:** `SEC-MLIR-P29`
- **Source rules:** `rules/declarations/lambda-functions.md` §§ 7–28 and 38, `rules/compiler/semantic_ir.md` §§ 62 and 74

---

## § 1. Version

A module that contains a callable type, an operation of §§ 4–6, an absent allocation context (§ 7), a pointer view (§ 9), an open C enum (§ 10), a C union (§ 11), a return origin behind a stored reference (§ 13), a mutable slice moved out of its aggregate (§ 14), C data facts (§ 15), the address of a dynamic array's or slice's elements (§ 16) or a wide float (§ 17) carries `sec.dialect_version = 25 : i32`. A module without them keeps the schema it had. A callable type or one of these operations in a module below schema 25 is an error.

## § 2. Type

`!sec.callable<"identity">` is the type of a function value. The identity is the canonical spelling of the function type, such as `"fn(int) int"`, `"mut fn(int) int"` or `"-> fn(-> string) void"`. The type says nothing about captures: a named function and a closure of the same function type have the same type.

## § 3. The declaration of a callable type

Every callable type that a module calls or makes a value of has one private declaration without a body. It carries `sec.callable_slot = "identity"`. Its inputs are the hidden allocation context, the function value and the parameters of the function type, in that order. Its results are those of the function type.

```mlir
func.func private @slot(!sec.alloc_context {sec.hidden_allocation_context = true}, !sec.callable<"fn(int) int">, !sec.int) -> !sec.int
  attributes {sec.callable_slot = "fn(int) int", ...}
```

A call through a value is a `sec.call.direct` of that declaration. Arguments, borrows, ownership, effects and the call ABI plan therefore follow the ordinary rules, and there is no separate call operation. The declaration promises neither absence of allocation nor absence of panic, because its target may be any function of the type.

## § 4. `sec.callable.function`

Makes the value of a function that needs no environment: a named function, a concrete generic instance or a lambda without captures.

```mlir
%f = "sec.callable.function"() <{target = @adapter}> : () -> !sec.callable<"fn(int) int">
```

The target is a compiler-made adapter with the inputs of § 3, except that its second input is the environment as `!sec.raw_ptr<ui8>`.

## § 5. `sec.callable.strengthen`

Gives a value a type that asks more of its caller: from `fn` to `mut fn` or `-> fn`, or from `mut fn` to `-> fn`. The signature is unchanged.

## § 6. `sec.callable.closure` and `sec.callable.capture`

`sec.callable.closure` makes the value of a lambda with captures. It has one mode and one offset for each capture, in source order. The modes are `copy-capture`, `move-capture`, `shared-borrow` and `mutable-borrow`. A borrow mode means that the closure borrowed the captured place itself. A reference, slice or view that is itself the captured value has `copy-capture` or `move-capture`; one with exclusive access is only moved. The offsets are the places of the captures in the environment (`rules/memory/layout.md` § 23A).

`sec.callable.capture` reads one capture. It occurs in the adapter of the lambda and takes the adapter's environment input. A borrowed capture is read with reference metadata.

```mlir
%c = "sec.callable.closure"(%small, %on) <{target = @adapter, modes = ["copy-capture", "copy-capture"],
  offsets = array<i64: 0, 2>}> : (si16, i1) -> !sec.callable<"fn(int) int">
%on = "sec.callable.capture"(%environment) <{index = 1 : i32, offset = 2 : i64}> : (!sec.raw_ptr<ui8>) -> i1
```

With `frame = array<i64: size, align>` on both operations, the environment lies in the frame of the function that makes the closure; without it, the environment is part of the value. `in_place` on a capture read yields a `!sec.ref_mut` to the capture where the frame holds it, for a capture that calls of the closure change. Neither operation allocates.

## § 7. `sec.alloc_context.absent`

States that the caller has no allocation context to pass. It is an operand only of a call of a callable type's declaration, in a function where Sema has established that no target of the call needs a context (`rules/memory/allocation.md` § 6(4a)).

## § 8. Verification

The dialect rejects:

- a target that has no body, or that is itself a declaration of a callable type or an interface slot;
- a value whose callable type has no declaration in the module, or whose target has other inputs or results than that declaration;
- `sec.callable.function` of a target that reads captures;
- a closure without captures, or without exactly one mode and one offset for each capture;
- a mode that the type of the capture does not allow;
- a closure whose captures differ in number, type or offset from those its target reads;
- a closure and a target that disagree about `frame`, or a frame without a size and a power of two as alignment;
- `in_place` without a frame or with another result than a mutable reference to the capture's type;
- a capture read outside a function called with an environment, or at a negative offset;
- a strengthening that changes the signature or does not ask more of the caller;
- a pointer view that does not change between a pointer with and one without a pointee;
- a C union built from a member of another type than the selected one;
- an overlapping member at another offset than zero, or larger than its union.

## § 9. `sec.raw_ptr.view`

A struct type is spelled with the types of its fields, and a union type with those of its variants. A raw pointer whose pointee holds the same pointer type, such as `next: RawPtr[Node]` in `Node`, would have no finite spelling. Such a pointer has the type `!sec.raw_ptr<none>` wherever it is stored, passed or compared.

An operation that needs the pointee takes a view with the pointee's type. The struct type in that view spells its own pointer field as `!sec.raw_ptr<none>`.

```mlir
%p0 = "sec.raw_ptr.view"(%next) : (!sec.raw_ptr<none>) -> !sec.raw_ptr<!sec.struct<...>>
```

The view keeps the address and its provenance, and it leaves no machine instruction. An operation that yields such a pointer is followed by the opposite view.

## § 10. Open C enums

The type of an `extern "C"` enum has the representation `"open-integer"`. It has the form of an `"integer"` enum: the underlying type is the integer the C ABI selected, `bitWidth` is 0 and the cases are the declared members. Every value of the underlying type is a value of the enum.

`sec.enum.from_integer` therefore needs no preceding test, and `sec.enum.is_declared` does not accept the type.

## § 11. C unions

An `extern "C"` union has the type `!sec.struct`, whose fields are the members in declaration order. Its layout record carries `placement = "overlap"` and `field_offsets` that are all 0, so the module always has a layout table.

```mlir
%u = "sec.foreign_union.construct"(%member) <{field = 1 : i32}> : (f64) -> !sec.struct<...>
```

The value holds the member at byte 0 and zero in every byte the member does not cover. `sec.struct.construct` and `sec.struct.spread_fields` do not accept a union. `sec.struct.extract`, `sec.struct.replace_field` and `sec.place.field` select one member and read or write the shared storage as that member's type.

The native value is one storage area without padding, so a copy keeps the bytes of whichever member was stored. Its elements are integers as wide as the union's alignment, or bytes in a packed struct where the target has no such integer.

## § 12. A `free` that allocates

The `free_function` of a destruction plan takes a mutable reference to the destroyed type, after `!sec.alloc_context` when it requires the allocation context. `sec-verify-allocation-contexts` refuses an operation that ends a value under a plan that reaches such a `free`, also through a field, variant or element, in a function without an allocation context. `sec.cleanup.track_owned` is exempt: a tracked owner may always move away. The static teardown function creates its own `sec.alloc_context.target`, since it runs after the command entry.

## § 13. Return origins behind a stored reference

The projection `.deref` joins the `sec.return_origins` grammar of v11.7 and v12.34. It goes from a stored reference, slice or `StringView` to what that value refers to:

```mlir
// fn Items(view: ref View) ref int[] { return view.items }
sec.return_origins = ["param#0.field#0.deref"]
```

- **Path.** The place before `.deref` has a reference, slice or view type. After it the path continues in the referent: a slice continues as its element sequence, so `param#0.field#0.deref[1..<3]` is a range of the stored slice. Ranges on the two sides of a `.deref` are never joined.
- **Root.** A path with `.deref` may start at a parameter that is itself no reference, such as a struct passed by value. A path without it still needs a reference parameter, the receiver or a static.
- **Authority.** A mutable result needs a mutable reference at every `.deref` and at a root that is a reference.
- **Trace.** `sec.place.read` and `sec.struct.extract` of a reference add the step. While the path holds a `.deref`, a `sec.place.value` and a `sec.struct.construct` are followed to the value the field was built from; the local storage in between is not the origin. A path without `.deref` that ends in local storage stays an error.

## § 14. A mutable slice moved out of its aggregate

`sec.slice.move_mut` may take the result of a `sec.place.read` with `action = "holder"`. The read then observes a field, reached only by `sec.place.field`, of a `sec.place.value`: the function holds the aggregate as a value, and no other place names it.

```mlir
// fn Take(->m: M) ref mut int[] { return m.cells }
%root  = "sec.place.value"(%m) <{...}> : (!sec.struct<...>) -> !sec.place<!sec.struct<...>, "ro">
%field = "sec.place.field"(%root) <{field = 0 : i32}> : (...) -> !sec.place<!sec.slice_mut<!sec.int>, "ro">
%held  = "sec.place.read"(%field) <{action = "holder"}> {sec.reference = {...}} : (...) -> !sec.slice_mut<!sec.int>
%moved = "sec.slice.move_mut"(%held) <{...}> : (!sec.slice_mut<!sec.int>) -> !sec.slice_mut<!sec.int>
```

A holder read from storage, a reference, a capture or an element is not moved out. That the field is not used again is a source rule that Sema checks.

## § 15. C data facts

The layout record of a C struct or union may carry `c_data`, a nonempty dictionary with these facts:

- **`bitfields`.** One entry per named C bitfield, `{field, first_bit, storage, width}`, all `i64`. `storage` is the field whose bytes hold it, never a later field than itself, and `first_bit` counts from the least significant bit of those bytes in little-endian order. The storage field has a register type; a bitfield that is not a storage field has the type `!sec.array<ui8, "0">`. Entries of one storage field do not overlap.
- **`flexible`.** The `i64` index of the flexible-array member. It is the final field, follows another one, and is an array of length 0.

```mlir
sec.layouts = {L2 = {c_data = {flexible = 2 : i64}, field_offsets = [0 : i64, 4 : i64, 5 : i64], ...}}
```

`sec.incomplete_types` is a module array with the identities of the incomplete C structs, sorted. Such a type has no fields and no layout record with a size. Without the mark it would look like a complete struct without fields.

The facts describe the C declaration. Lowering takes the placement from the record's offsets and sizes, and register operations read and write the bitfields.

## § 16. The address of the elements of a dynamic array or slice

`sec.dynamic_array.data_ptr` and `sec.slice.data_ptr` are the unsafe `.Ptr` of a dynamic array and of a slice. The first takes the owner Place, read-only or writable. The second takes the slice itself, and a slice with a dynamic epoch needs the same validity guard as for `sec.slice.len`. Both yield a raw pointer to the element type.

```mlir
%p = "sec.dynamic_array.data_ptr"(%owner) : (!sec.place<!sec.dynamic_array<ui8>, "rw">) -> !sec.raw_ptr<ui8>
%q = "sec.slice.data_ptr"(%view) : (!sec.slice<ui8>) -> !sec.raw_ptr<ui8>
```

They read no element, allocate nothing and are no borrow: growth, reclamation or a move of the array leaves the pointer dangling, and the caller of `unsafe` answers for that. The address of an empty sequence is unspecified and must not be read. Lowering takes the address from the descriptor.

## § 17. `f80` and `f128`

`c::long_double` has the format of the selected C ABI. Where that is binary64 its type is `f64`. Where it is x87's 80-bit format or IEEE binary128, no Sec float has it, and its type is `f80` or `f128`: a wide float. The operations on binary floats, numeric conversions, storage, static globals and call plans accept them like `f32` and `f64`, with the same rules for rounding, NaN, signed zero and subnormals.

A wide constant is wider than the attribute `bits`. It has `wide_bits` instead: its pattern in hexadecimal, with the sign bit highest. An `f80` pattern stores the leading one of its significand.

```mlir
%c = "sec.const.float"() <{lexeme = "0.1", wide_bits = "0x3ffbcccccccccccccccd"}> : () -> f80
```

`wide_bits` on another type, `bits` on a wide float or a pattern beyond the format is an error. A static wide float keeps the form `bits:<decimal>`.

The textual form of an MLIR module writes a float in decimal and reads it back through a double. The last lowering pass, `sec-keep-wide-float-constants`, therefore writes each wide constant that a double cannot hold as the `llvm.bitcast` of an integer with the same bits.

A target without instructions for a wide float calls the routines of its compiler runtime, as its C compiler does. That holds for all arithmetic on `f128` and for conversions between a wide float and a 128-bit integer. The remainder and the rounding operations are expanded in place.

Conversions between a wide float and a decimal, the text form of a wide float and contracts of a named wide float are not lowered yet, and each is reported as an unsupported feature.

## § 18. Forbidden ownership bookkeeping

A module of a plan with `ownership_bookkeeping = "forbidden"` (`rules/platform/target_profiles.md` § 41C) carries this module attribute:

```mlir
module attributes {sec.ownership_bookkeeping = "forbidden"} {}
```

No other value exists, and without the attribute the policy is `allowed`. The attribute is legal only on the module.

The cleanup lowering first resolves every ownership flag that control flow decides (`rules/memory/destruction.md` § 11.1(3)). The tag of an unchanged union, `Option` or `Result` value is program data and no ownership state: where a test of it leaves only variants with nothing to destroy, the owner is empty, as on a path that moved its payload. With the attribute it then reports an error for a flag that remains, at the owner's position. Registration state is not ownership state and may remain: the flag that says whether a `defer` statement ran, and the list of registrations that a loop makes.

This check is the last line of defence. The source error is `S1325`, and Semantic IR is checked before emission. An error here in a program that Sema accepted is a compiler fault.

## § 19. A range step of zero

A `for` range whose step the compiler does not prove nonzero tests it once, after the bounds and the step are evaluated and before the first iteration (`rules/control-flow/flowcontrol_for.md` § 26). A zero step fails through `sec.fail.bounds` with the operation `range-step`.
