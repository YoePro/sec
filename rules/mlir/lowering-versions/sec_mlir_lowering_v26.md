# P29 Sec MLIR Lowering Amendment — v26

- **Status:** Implemented for package 29 (2026-12-29)
- **Created:** 2026-12-29
- **Last updated:** 2026-12-29
- **Document revision:** 1.0
- **Sec language version:** 0.1
- **Replaces:** None; additive amendment, preserve existing numbered paragraphs
- **Package:** `SEC-MLIR-P29`
- **Source rules:** `rules/declarations/lambda-functions.md` § 38; `rules/memory/layout.md` § 23A; `rules/mlir/dialect-versions/sec_mlir_dialect_v25.md`

---

## § 1. Version and preconditions

Lowering v26 takes a verified schema-25 module. Every target, capture mode and capture offset is resolved before this stage.

## § 2. Physical value

`sec-lower-references` gives a function value the form `{code address, environment}`, two pointers of the target. A named function type has the same form, so a conversion between a function type and its name changes nothing. A strengthened value is the same two words.

## § 3. Code address

The code address of a value is first a `sec.lowered.code_address` that names its target. `sec-lower-interface-tables` replaces it with the address of the function when every function has its physical signature.

## § 4. Environment

Without `frame`, the second word is the environment itself and not the address of one. Making a closure clears the word and stores each capture at its offset. A borrowed capture is stored as its address. The adapter reads the captures back from the word it receives. Bytes that no capture fills are zero. A function without captures has a zero word.

Copying a value copies its environment. No environment is allocated, promoted or destroyed, and a value may leave the function that made it as far as Sema accepts the escape of its captures.

With `frame`, each operation that makes a closure has one slot in the entry block of its function, with the size and alignment given. Making the closure stores the captures there, and the second word is the address of the slot. A closure made again in a loop reuses the slot: Sema has proven that the earlier one is no longer in use. An `in_place` read is the address of the capture.

A closure that can take neither form is refused in Semantic IR (`rules/memory/layout.md` § 23A(5)).

## § 5. Calls

`sec-lower-interface-dispatch` reads both words of the value at every call of a callable type's declaration. It adds the code address as the first operand and passes the environment in the place of the value. The rest follows lowering v25 § 4. The declaration keeps its call ABI plan, whose second argument is the environment as one address.

## § 6. Adapters

A value never holds the address of a source function. It holds that of a compiler-made function `callable-adapter:<target>`, which has the inputs of the callable type's declaration. The adapter passes the allocation context if the target takes one, reads the captures, calls the target once and returns its result. Each target has one adapter in a module. This is no foreign ABI: a function value cannot be passed as a C function pointer.

## § 7. Absent context

`sec.alloc_context.absent` becomes a null address. No target of such a call reads it.

## § 8. A `free` that allocates

The function of a custom `free` that requires the allocation context takes it as its first argument, before the reference to the value (dialect v25 § 12). `sec-lower-destruction` passes it on: a written destruction function takes the context exactly when its plan reaches such a `free`, and the operation that ends the value passes the ambient context of the function around it. That is the hidden first argument, or the target context an entry root creates first. No destruction operation has an operand for it.
