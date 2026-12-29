# P29 Sec MLIR Lowering Amendment — v25

- **Status:** Implemented for package 29 (2026-12-28)
- **Created:** 2026-12-28
- **Last updated:** 2026-12-28
- **Document revision:** 1.0
- **Sec language version:** 0.1
- **Replaces:** None; additive amendment, preserve existing numbered paragraphs
- **Package:** `SEC-MLIR-P29`
- **Source rules:** `rules/declarations/interfaces.md` § 7.2; `rules/mlir/dialect-versions/sec_mlir_dialect_v24.md`

---

## § 1. Version and preconditions

Lowering v25 takes a verified schema-24 module. Versions v22 to v24 are reserved by packages 26 to 28. Resolution of conformances and slots has ended before this stage; no pass looks up a method or interface by name.

## § 2. Physical view

`sec-lower-references` gives a view the form `{object address, table address}`, two pointers of the target. A view over a call-bounded reference takes the bare object address its validation produced. Domain and epoch stay with the source reference in the caller (`rules/memory/reference_model.md` § 45(6)).

## § 3. Upcast

An upcast loads the parent's table address from the entry after the slots, one load for each step of the path. The object address is unchanged. Both paths through a diamond reach tables with the same content.

## § 4. Dispatch

`sec-lower-interface-dispatch` runs directly after `sec-lower-references`. For every call of a slot declaration it loads the code address from the table, adds it as the first operand and passes the object's address instead of the view. The load is invariant. The declaration keeps its call ABI plan and is marked `sec.dispatched_callee`; the callee operand is an input and no argument of the plan. `sec-bind-foreign-symbols` turns the call into an indirect one after the plan has been applied.

## § 5. Tables

`sec-lower-interface-tables` writes each table as an internal constant array of pointers: the slots, then the parents. The table belongs to the conformance (`interfaces.md` § 7.2(5)), but every module that forms a view may hold its own physical copy. Nothing compares table addresses, so copies cannot be observed. There is no registry, no initialization at run time and no allocation.

## § 6. Call ABI and adapters

A slot's plan is made from the requirement, with the receiver as one address. An implementing method that takes the same inputs stands in the table itself. A method that takes no allocation context, where its requirement carries one, stands behind a compiler-made function `interface-adapter:<method>`. The adapter drops the context, calls the method once and returns its result. It checks no type and allocates nothing. A method that needs a context its requirement rules out is refused.

## § 7. Diagnostics

A backend refusal in this stage is an unsupported lowering with the source location of the call or view.
