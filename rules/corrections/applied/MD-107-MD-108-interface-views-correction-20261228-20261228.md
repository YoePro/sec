# MD-107 and MD-108 — borrowed interface values and dynamic dispatch

- Date: 2026-12-28
- Revision: 1.0
- Status: Owner-approved decisions; correction and implementation handover
- Target version: 0.1.1
- Repository baseline: `7111032587b9388a1886d52132f26d0ba380bf3a`
- Decisions: MD-107, MD-108
- Related decisions: MD-053, MD-057, MD-120; Packages 24, 25 and 26

## 1. Purpose and scope

MD-107 closes the source-language distinction between a borrowed interface
view and a concrete value constrained by an interface. MD-108 closes the
representation, dispatch and lowering design of the borrowed interface view
within the scope already established by MD-057.

This correction extends the existing interface rules; it is not a replacement
for them. Existing declaration, explicit conformance, inheritance, generic
constraint resolution, borrowing, member and property validation remain
authoritative. No general owned existential value, automatic boxing, or new
interface storage/lifetime category is introduced.

The implementation tasks are supplied separately for the existing interface
frontend integration and a new lowering integration. The latter is a separate
implementation package whose number and dialect schema revision must be
assigned through the existing package process.

## 2. MD-107 — interface types in parameter positions

An interface denotes a behavioral contract, not an ordinary owned concrete
value type. The following parameter forms are distinct:

```sec
fn Inspect(value: ref Reader) void
fn Update(value: ref mut Reader) void
fn InspectStatic[T: Reader](value: T) void
fn BorrowStatic[T: Reader](value: ref T) void
```

1. A function or method may accept a borrowed interface view through
   `ref Interface` or `ref mut Interface` in the scope of
   `interfaces.md` § 7.1. The underlying concrete argument must explicitly
   conform to the complete interface instantiation.
2. An unqualified interface type in an owned value parameter position
   (for example, `value: Reader`) is invalid. The same applies to a fully
   instantiated generic interface used in that position. Do not silently
   treat it as a borrowed view, an anonymous type parameter, a boxed
   value, or a dynamic owner.
3. The existing named generic constraint form is how a callable accepts a
   concrete type by value subject to an interface contract. Its specialization
   and ownership semantics do not change.
4. Independent borrowed interface parameters may refer to different concrete
   implementing types. Repeated occurrences of the same named generic type
   parameter denote the same concrete type for that specialization.
5. Existing ordinary borrowing, implicit borrowing where already authorized,
   reborrowing, receiver permissions, ownership transfer and explicit
   conformance rules remain unchanged.
6. This decision does not expand the MD-057 parameter scope into general
   interface-valued returns, stored fields, containers or owning interface
   objects. It also does not change statically resolved consuming or static
   interface requirements.

### 2.1 Diagnostics

Generalize the existing interface-by-value parameter diagnostic, including
the existing Iterator-specific rejection in
`internal/sema/interface_views.go`. Use the actual interface identity and
explain the relevant alternatives: a shared/mutable borrowed view or a named
generic constraint when a concrete owned value is intended.

Reject the invalid declaration in frontend checking; it must not survive
until native lowering. Do not produce a misleading allocation, unknown-size
or backend-not-implemented diagnostic for this source-language error.

Preserve unrelated restrictions, including fully instantiated interface
arguments (MD-120), explicit conformance, visibility, and receiver authority.
Any correction of existing library signatures must respect the intended
ownership contract rather than mechanically inserting `ref`.

## 3. MD-108 D1 — view representation and reference validity

The canonical logical representation is a data reference and an immutable
dispatch-table reference:

```text
InterfaceView {
    reference
    dispatchTable
}
```

The reference is the existing Sec reference abstraction, not an erased raw
pointer or an untracked owner. Its physical representation follows the
existing reference model and the selected CompilationPlan.

For an ordinary proven reference the physical view consists of the object
address and dispatch-table pointer. If the existing reference model requires
the dynamic epoch representation at a legal use boundary, its physical
components are the object address, reference domain and epoch, followed by
the dispatch-table pointer. Preserve the existing logical epoch width and
target representation requirements. Do not invent a separate interface epoch
or reference-validation regime.

In particular, preserve the already decided call-boundary rule in
`reference_model.md` § 45(6)–(7): a dynamically validated reference passed
as an argument or receiver may be checked at the actual call boundary and
presented to the callee as a proven ordinary reference for that invocation.
The proof is limited to the call. If a later argument evaluation could
invalidate an earlier check, a fresh check is required before invocation.
The established restrictions on invalidating the epoch during the proven
call continue to apply, including conservative invalidation effects of
unknown callees. Where valid under these existing rules, the callee's view
therefore uses the ordinary two-pointer representation. A reference returned
by an independently authorized operation retains its required original
domain and epoch provenance; the call-local proof cannot extend its lifetime.

The dynamic representation is not permission to introduce unrestricted
interface fields, returns, local storage, mixed-policy storage or escaping
values. Those matters remain governed by their own existing rules and open
decisions. A representation that cannot currently be lowered must retain an
explicit capability boundary rather than silently dropping validity metadata.

No view creation, dispatch-table lookup or ordinary dispatch intrinsically
allocates on the heap. This does not imply that an implementing method is
allocation-free.

## 4. MD-108 D2–D3 — table identity and entries

For each canonical pair (concrete implementing type, fully instantiated
interface), define one logical immutable dispatch table. The table belongs
to that conformance, not to an individual object or borrow.

Shared and mutable views of the same pair use the same table. Receiver
authority is a statically enforced property of the view and callable
requirement; it is not an alternate mutable table or runtime permission bit.

The callable portion contains slots for runtime-dispatchable instance
method requirements and instance property accessors. A readable/writable
property has distinct getter and setter slots. An accessor's declared
fallibility and receiver capability remain part of the exact contract.

Do not create runtime method slots for static/type-level requirements,
consuming receivers that require ownership of concrete Self, method-level
generic methods, statically resolved Self-dependent requirements, nested
types or non-callable declarations. Neither destruction, object size, an
ownership descriptor, RTTI nor an allocation entry is implicitly added.
Existing restrictions on method-level generics remain unchanged. Other
member categories, including events, retain their separately governed
semantics; this correction does not introduce an event-dispatch protocol.

## 5. MD-108 D4 — deterministic callable slot order

Flatten dispatchable inherited requirements first in the declared parent
interface order, recursively applying the same rule to every parent.
Then append the interface's own dispatchable requirements in their declaration
order. Within a property, the getter precedes the setter, when present.

A semantically identical inherited requirement occupies one logical callable
slot in the derived interface. Deduplicate using resolved requirement
identity/equivalence under the existing inheritance and conformance rules,
not spelling alone. Preserve overload distinctions, generic substitutions,
accessor identity, receiver authority and callable contracts. Conflicting
requirements remain subject to the existing interface conflict diagnostics;
slot construction must not resolve a semantic conflict arbitrarily.

Slots and their signatures must be reproducible for a canonical interface
instantiation within a compatible target/CompilationPlan and ABI. Source
layout of the implementing type does not determine interface slot order.

## 6. MD-108 D5 — ownership, creation and linkage of tables

The explicit conformance declaration determines the logical owning module
for the table. Use canonical type, interface-instantiation and conformance
identities; include the existing target/CompilationPlan ABI compatibility
requirements in physical symbol and artifact handling.

Materialize a table when needed by a reachable dynamic view (including
parent-table references). A constraint used only for static specialization
does not by itself need a table. Reachability, separate compilation,
monomorphization, symbol linkage and permitted deduplication follow the
existing compiler infrastructure. Logical ownership does not prohibit
physical coalescing or otherwise permitted emission strategies.

Tables are immutable compiler-generated data. Passing an interface view
does not build a table at runtime. There is no runtime registry, type search
or implicit object allocation.

## 7. MD-108 D6 — slot signatures and adapters

A callable table slot has the ABI signature of the resolved interface
requirement under the selected CompilationPlan, independent of concrete
implementing type. Use the existing CallABIPlan machinery (Package 25).

A matching concrete callable may be referenced directly if it is ABI
compatible. Otherwise use a compiler-generated adapter that receives the
validated object reference in the interface receiver ABI and invokes the
correct concrete implementation. This is a typed compiler-internal
operation, not a user-visible raw-pointer cast or new unsafe conversion.

The adapter must preserve receiver authority, all parameter and result
representations, ownership and borrow transitions, any implicit context,
error/failure channels, and the callable's declared contract. It must not
introduce an independent runtime type check or implicit allocation. It cannot
use the adapter to make a source-level invalid conformance valid.

Calls through abstract requirements may rely only on the contract guarantees
already declared by the requirement, including effects, stack and reentry
guarantees. Preserve existing statically proved devirtualization and analysis
rules; compilation of one implementing type does not close an open interface's
possible target set. Evaluate arguments, dispatch and cleanup under their
own applicable analysis requirements.

## 8. MD-108 D7 — interface inheritance and upcasting

For each direct parent interface use a reference to the table for the same
concrete type and the exact instantiated parent interface. These parent table
references supply the necessary projection for a derived-to-parent view
conversion. A transitive upcast follows the resolved inheritance path; no
runtime search or new conformance lookup is needed.

An upcast preserves the object reference, reference validity/lifetime facts
and the applicable borrow authority. Shared-to-mutable escalation is invalid;
mutable-to-shared reborrowing follows the ordinary rules. A diamond
inheritance path to the same parent instantiation must denote the same
logical parent conformance/table. A projected parent table uses the parent's
own slot numbering and contract.

This decision introduces no dynamic downcasting, runtime interface query,
RTTI or automatically inferred structural conformance.

## 9. MD-108 D8 — Semantic IR and Sec MLIR

Distinguish these three logical operations in Semantic IR and the Sec dialect:

| Operation | Purpose |
| --- | --- |
| `interface.view` | Form a borrowed view from a valid implementing object reference and resolved conformance/table identity. |
| `interface.upcast` | Project a view to an authorized parent interface, preserving reference and borrow facts. |
| `interface.call` | Invoke a resolved method or property accessor through the canonical dispatch slot. |

The analogous Sec MLIR operations are `sec.interface.view`,
`sec.interface.upcast` and `sec.interface.call`; finalize exact operation
and type schemas in the implementation package under the existing dialect
version discipline.

Carry the resolved interface instantiation and conformance witness, concrete
identity where statically known, member/accessor identity and stable slot
mapping, reference and receiver authority, validity and lifetime provenance,
callable contract, argument/result ABI and ownership/cleanup facts as
applicable. A dynamic parameter does not require the concrete identity to be
statically known at its interface call. Do not reconstruct these facts by
looking up source spelling during lowering.

Verify operation/type/conformance consistency, inherited slot and table
projection, compatible physical representation and CallABIPlan, validity
proofs and absence of receiver escalation. A missing proof, invalid slot,
incompatible signature, or forged/inconsistent conformance/table identity
must fail verification, not reach a speculative native dispatch.

Static generic constraint dispatch continues to resolve to the concrete
specialized callable; it does not intrinsically use these dynamic operations.

For a borrowed `Iterator[T]` view, the existing resolved iterator plan uses
the ordinary interface call to `Next` through its dispatch slot, with the
existing Some/None control flow, yielding, ownership, failure and cleanup
semantics. No separate iterator-specific dispatch machinery is needed.
Retain existing static iterator lowering. The control-flow integration
consumes the interface mechanism rather than implementing a second one.

## 10. MD-108 D9 — implementation package and dependencies

Implement the dynamic-view mechanism as a separate lowering package,
including Semantic IR, Sec MLIR, verification, physical lowering and native
conformance tests. Reuse the existing compiler pipeline and the contracts
established in:

- Package 24: target-sensitive physical layout.
- Package 25: callable ABI, CallABIPlan and linkage.
- Package 26: reference validity, epoch/domain tracking and proof boundaries,
  including its expressly recorded interface-view capability boundary.
- Existing Semantic IR, ownership, borrowing, cleanup, effect, call-graph and
  iterator integrations.

Completion of a boundary in an earlier package is not evidence that native
interface dispatch is implemented. Remove/replace the corresponding named
unsupported boundary only when the executable vertical slice exists and
passes verification. Keep unrelated capability boundaries and independent
decisions intact.

Assign a new available package number and any required dialect schema
revision as part of package registration. Neither is assigned by this
correction.

## 11. MD-108 D10 — physical dispatch-table layout

The target layout of the immutable table is an ordered callable-pointer
sequence followed by the direct parent-table-pointer sequence:

```text
methodPointer[0]
...
methodPointer[N-1]
parentTablePointer[0]
...
parentTablePointer[P-1]
```

The first sequence includes property accessor pointers in the canonical
callable slot order defined in § 5 of this correction. The second follows the
direct parent list in declaration order. Parent entries are separate from
the callable slot namespace. The target's function-pointer and data-pointer
representations, alignment, address spaces and ABI rules determine the
actual layout and offsets; do not assume they are identical on every target.

This is a compiler-internal representation under a compatible CompilationPlan
and ABI revision, not a public layout of a Sec source object, a stable
external FFI contract or a language-level promise about a particular pointer
size. No runtime header, type tag or extra ownership field is required by
this decision.

## 12. Normative and governance integration

1. Amend `rules/declarations/interfaces.md` § 7.1 (and the relevant
   parameter, conformance, inheritance and property cross-references) for
   MD-107 and MD-108. Replace the illustrative representation freedom with
   this resolved logical representation and existing physical reference
   policy. Preserve stable paragraph numbering and existing normative text
   wherever no correction is needed.
2. Cross-reference the resolved construction/upcast/call semantics and
   iterator dispatch in `rules/control-flow/flowcontrol_for.md` § 37–37.1
   and the existing Semantic IR §§ 62–64. Amend the applicable layout,
   reference model, ABI and Sec MLIR/package documents by cross-reference
   or correction, not by defining a second reference policy or ABI.
3. Merge the declaration supplement into the existing
   `frontend.interfaces` integration in `governance/declarations.yaml`.
   Keep its prior evidence, remaining unrelated work and partial status.
4. Register the new lowering integration in `governance/lowering.yaml`;
   reconcile overlapping interface-specific remaining items in the existing
   frontend, Semantic IR, iterator/control-flow and package integrations.
   Retain cross-owner dependencies and historical boundary evidence.
   Do not register the same implementation task twice.
5. The supplied fragments use the repository's schema v1 at the verified
   baseline. Respect the current schema at integration time, especially
   if schema v2 has since landed. Target version is 0.1.1.
6. Close MD-107 and MD-108 in `missing-decisions.yaml` after these
   normative decisions are integrated and the remaining implementation
   commitments are registered under their proper owners. A resolved design
   decision is not evidence of completed executable support.
   Do not close independent missing decisions or mark unimplemented work
   as implemented.

## 13. Acceptance and regression coverage

- Source checks: reject bare interface parameters for ordinary and generic
  interfaces; accept valid shared/mutable views and named generic constraints.
  Check explicit conformance, fully instantiated types, independent concrete
  view arguments and repeated concrete generic parameter identity.
- Authority and lifetime: reject mutating through shared views, escape, invalid
  reborrow, invalidated references and authority escalation. Verify pre-call
  validation, later argument invalidation and correct epoch/domain preservation.
- Canonical identity: test repeated uses, multiple concrete implementations,
  distinct generic instantiations, inherited duplicate requirements, conflict
  diagnostics, properties, direct/transitive/diamond upcasts and separate
  compilation.
- IR verification: reject inconsistent or forged table/slot identities,
  incompatible ABI, wrong accessors, invalid reference validity/provenance
  and invalid projections. Check static constraint dispatch separately.
- Native execution: dispatch shared/mutable methods, multiple implementations,
  property getters/setters including fallible setters, direct and adapted
  call targets, inherited views, and runtime Next through Iterator[T].
  Preserve the existing error, ownership and cleanup behavior, including
  early loop termination. Test maintained 32-bit and 64-bit target plans as
  applicable, including target-sensitive table layout.
- Analysis and tooling: keep LSP/diagnostics consistent with source validation,
  demonstrate correct declared guarantees and open target-set behavior,
  and demonstrate that view/table mechanics introduce no allocation.

Treat existing frontend tests and native capability-boundary tests as
regressions. Only change a boundary expectation when its corresponding
feature is actually supported end-to-end.
