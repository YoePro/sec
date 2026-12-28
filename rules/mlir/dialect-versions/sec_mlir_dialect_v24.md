# P29 Sec MLIR Dialect Amendment — Schema v24

- **Status:** Implemented for package 29 (2026-12-28)
- **Created:** 2026-12-28
- **Last updated:** 2026-12-28
- **Document revision:** 1.0
- **Sec language version:** 0.1
- **Replaces:** None; additive amendment, preserve existing numbered paragraphs
- **Package:** `SEC-MLIR-P29`
- **Source rules:** `rules/declarations/interfaces.md` § 7.2, `rules/compiler/semantic_ir.md` § 63(6)–(7)

---

## § 1. Version

A module that contains an interface type, definition, table or view carries `sec.dialect_version = 24 : i32`. A module without them keeps schema 21. Schemas 22 and 23 are reserved by packages 26 and 27 and are not emitted. An interface type or operation in a module below schema 24 is an error.

## § 2. Type

`!sec.interface<"identity">` names one complete interface instance by its canonical identity, such as `"main::Source[int]"`. It is no value type: it occurs only as the referent of `!sec.ref` and `!sec.ref_mut`. Such a reference is a borrowed view.

## § 3. `sec.interface.definition` and slot declarations

The definition lists the slots of one interface in the order of `interfaces.md` § 7.2(4) and its direct parents in declared order.

```mlir
"sec.interface.definition"() <{interface = !sec.interface<"main::Item">,
  slots = [@item_id, @item_set], slot_names = ["method Id", "method Set"],
  parents = [!sec.interface<"main::Named">]}> : () -> ()
```

Each slot names a private declaration without a body that has `sec.interface_slot = {interface = !sec.interface<...>, slot = n : i32}`. Its signature is the requirement's, with the view as receiver. The receiver follows the hidden allocation context, which the slot takes unless the requirement is `@noAlloc`. A call through a view is a `sec.call.direct` of that declaration, so arguments, borrows, effects and the call ABI plan follow the ordinary rules. There is no separate call operation.

## § 4. `sec.interface.table`

The table of one conformance is a private symbol. It names the implementing function of every slot and the table of the same concrete type for every direct parent.

```mlir
"sec.interface.table"() <{sym_name = "a_item", concrete = !A, interface = !sec.interface<"main::Item">,
  slots = [@a_id, @a_set], parents = [@a_named]}> {sym_visibility = "private"} : () -> ()
```

## § 5. `sec.interface.view`

Makes a view from a reference to a concrete object and the table of its conformance. It has the ordinary reference metadata with a new `borrow_id`, the `source_borrow` it derives from and the policy `proven`. A view over a reference validated for one call keeps the proof `call-bounded-validation` and is used by that call alone.

## § 6. `sec.interface.upcast`

Makes a view of an inherited interface from a view. `path` lists the index of the direct parent to follow at each step and is never empty. Metadata follows § 5.

## § 7. Verification

The dialect rejects:

- a second definition of an interface, or a second table of one conformance;
- a definition that is its own parent, or whose parent the module does not define;
- a slot that names no declaration of that slot, or whose declaration does not take a view of the interface;
- a table without exactly the slots and parents of its interface;
- a table entry that is no Sec function, that has another signature than the requirement, that takes another object, or that needs a mutable receiver where the requirement gives a shared one;
- a parent entry that is not the table of the same concrete type for that parent;
- a view whose table belongs to another conformance, a path that leads nowhere or to another interface, more authority than the source, and a borrow that does not derive from its source.
