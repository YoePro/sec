# MD-167 — mixed reference validity, slice descriptors and stored references

- Date: 2026-12-30
- Revision: 1.0
- Status: Owner-approved decisions D1–D5; normative correction and implementation handover
- Target version: 0.1.1
- Repository baseline: `079c010b0cefc6ca352a1110265e77e2c2749a44`
- Related: BUG-000079; P15, P16, P19, P24, P25, P26; MD-140, MD-168

## § 1. Scope and preserved decisions

This closes the missing representation decisions of MD-167. The existing
source-level reference, borrowing, lifetime, escape, storage invalidation,
Arena and failure semantics remain unchanged. In particular:

- Valid source joins may have a finite set of possible origins
  (Package 15 § 102). The compiler must consider every possible origin
  in static analysis, but runtime validity must concern the actually
  selected reference, not every possible origin.
- A proven reference can omit generation validation. A dynamic
  reference's stale access uses the existing panic/trap semantics,
  not a new recoverable error (reference_model.md §§ 44–45).
- Logical epoch width, ArenaDomain identity and exhaustion retain the
  policies in reference_model.md §§ 33–40, layout.md § 21(8) and MD-140.
  In particular the default logical epoch is 64 bits on both 32- and
  64-bit targets; it is never narrowed to the pointer width.
- The one-call validity proof decided on 2026-12-22 remains applicable
  (reference_model.md § 45(6)–(7)), with the representation qualifications
  below. It is not a permanent validity proof.
- No new source-level reference type, owner, allocation, universal side
  table, global generation manager, or runtime tag identifying a static
  borrow origin is introduced.

Distinguish the logical validity requirement from a physical descriptor's
shape. A value with a wide descriptor is not necessarily dynamically
validated, and a short-lived access proof does not permanently change a
dynamic reference's provenance.

## § 2. D1 — proven and dynamic slice representation

Extend layout.md § 21(6) consistently with the existing direct-reference
layout in § 22(6).

| Reference category | Proven physical representation | Dynamic-epoch physical representation |
| --- | --- | --- |
| Direct reference (ref T / ref mut T) | address | address, domain, epoch |
| Safe slice (ref T[] / ref mut T[]) | data, len | data, len, domain, epoch |

The names in the table are compiler-internal fields, not source-visible
members or public FFI descriptors. Field order is as shown.

- address/data is the referent/first-element address, using the existing
  target data-pointer representation.
- len is the element count at the selected plan's unsigned index width.
- domain is the address of the existing stable invalidation-domain
  record; in the Arena case it is the ArenaDomain record of layout.md
  § 21(8).
- epoch is the expected epoch of that domain at the plan's logical width.

Do not store owner, capacity, byte length or additional element metadata
in a slice descriptor. A zero-length slice retains the existing no-data-
dereference semantics; this does not authorize discarding validity facts
that an operation otherwise requires. Shared and mutable authority are
static properties and do not change these descriptor shapes.

A dynamic slice's domain and epoch are attached to the slice itself;
they must follow derived subranges, reference copies/transfers, reborrows,
projections and lawful escapes under the existing rules. Never look up
the current generation to fabricate a new expected epoch during a copy,
move, join or subrange operation.

A proof that makes the dynamic requirement unnecessary throughout the
relevant use/lifetime permits the existing compact representation.
Creating or converting a descriptor intrinsically allocates nothing.

## § 3. D2 — selected validity at mixed-origin joins

### § 3.1 Logical contract

When continuing paths may produce a proven reference or a dynamically
checked reference of the same source type, a mixed-policy reference
retains a selected validity requirement. This applies equally to slices
and direct references.

Each incoming alternative preserves its own origin, authority, reference
identity, lifetime and validity dependency. The compile-time finite origin
set still serves borrow/alias/escape analysis. The runtime checks concern
the selected alternative alone; checking every potential Arena domain
would wrongly invalidate a selected ordinary reference.

The canonical Semantic IR and Sec MLIR model must represent a selected
proven-or-dynamic validity requirement explicitly. Exact compiler-internal
classification and operation names are implementation details of the
existing package owners. Do not model a mixed join as uniformly proven,
uniformly attached to one Arena, or as unknown unchecked validity.

### § 3.2 Common physical representation

Where a single physical value must represent both alternatives, choose
the wider representation from § 2. Reserve a null domain pointer as the
sentinel of the proven alternative:

| Selected alternative | domain | epoch |
| --- | --- | --- |
| Proven | null | Unused for validation |
| Dynamic epoch | Non-null address of the selected domain record | Original expected epoch |

An implementation may normalize the unused epoch to zero for deterministic
representation; the epoch field is not interpreted when domain is null.
There is no additional policy or origin tag and no second descriptor
lookup.

A non-null domain must be the actual valid domain-record identity of the
selected alternative; it is not an arbitrary pointer. A null domain does
not mean null referent, expired reference, none, uninitialized reference,
or absent backing. It represents the proven alternative only.

At a use requiring validity:

1. If domain is null, use the existing proven-reference path.
2. Otherwise validate the selected domain's current logical epoch
   against the stored expected epoch, subject to the existing lifetime
   and domain-record-accessibility obligations.
3. On failure follow the existing invalid-reference panic/trap path;
   otherwise the permitted access may proceed.

Never read a null domain record. Never validate an unselected domain.
An uninitialized/moved reference holder is still unavailable and cannot
be published as proven using the sentinel.

### § 3.3 Proof and optimization

The compiler may produce the null-domain alternative only when canonical
proof facts authorize it for the reference's actual validity requirements.
A runtime check, an invalidated epoch, missing metadata, an unproved origin
or a raw pointer cannot be relabelled proven.

A uniform proven set may still use the compact form. Uniform dynamic
alternatives retain their original selected metadata, including when
several different Arena domains are possible. Ordinary CFG
specialization, scalar replacement and elimination of redundant checks
are permitted when they preserve the exact selected validity and all
observable semantics; they are not required to avoid mixed descriptors.

The sentinel distinguishes validity representation, not the identity of
the source-level origin. No new runtime origin tag solely for static alias
or borrow analysis is authorized. Do not relax the existing static
finite-origin restrictions or lifetime/escape diagnostics.

## § 4. D3 — canonical layout of stored reference values

(1) A reference value stored in an aggregate has a fixed canonical layout
under its concrete type and CompilationPlan. Use the common wide shape
from §§ 2–3 for stored direct references and stored safe slices,
independently of the proof for any particular value assigned to that slot.

This applies to fields in structs, array/collection elements, union
payloads (including otherwise authorized Option and Result payloads),
nested aggregates and corresponding concrete generic specializations.

For example:

```sec
type Container struct {
    value: ref int
}
```

The canonical layout of Container includes address, domain and epoch for
value. A proven value stored there has a null domain. A dynamic value has
its actual domain and original expected epoch.

(2) The fixed slot layout is not a new right to store, copy, retain, or
escape a reference. Existing lifetime, aggregate-origin, authority,
move/copy, layout, initialization and type rules still determine whether
the value is legal. The enclosing aggregate remains non-owning with
respect to a borrowed referent; its own existing cleanup/ownership
classification is unchanged.

(3) One concrete nominal aggregate type has one canonical physical layout
per compatible CompilationPlan. In particular do not specialize the
source-visible size, alignment, array stride, field offsets, or ABI of a
type merely according to which reference values a particular instance
happens to contain.

(4) A reference to the aggregate itself is a distinct reference value.
It may use the compact ordinary address representation when its own
validity is proven; the shape of the aggregate's stored reference slots
does not determine the outer reference's policy.

(5) An optimizer may eliminate or scalar-replace unused metadata in a
local aggregate when the canonical layout, ABI and all observable
behavior remain unchanged. A source containing only proven references
need not introduce runtime generation support just because some stored
descriptor slots have a constant null domain.

(6) Preserve the selected descriptor's reference metadata across lawful
copy/move, initialization, field/element writes and payload selection.
The domain of a reference field is the referent's domain, not the domain
of the holder or of some other field; normal checks for accessing the
holder itself remain independent. Do not reconstruct provenance by
matching raw addresses.

## § 5. D4 — scope of temporary validation

Retain the already decided call rule in reference_model.md § 45(6)–(7):
a dynamic reference or slice may be validated at the actual call boundary
and used without another validity check for that call when the required
proof excludes invalidation. If later argument evaluation could end its
epoch, validation must hold again when the callee starts.

A call-local proof does not authorize permanently erasing the original
domain and expected epoch. This is especially important when a reference
is stored into an aggregate or another otherwise lawful destination
that may survive the call.

Any reference escaping the call through an authorized return, aggregate
payload, field store or other existing escape mechanism must retain or
soundly recover the original applicable validity metadata. Do not store
a null-domain alternative as a substitute for missing metadata when the
call-local proof expires before the reference's required subsequent uses.

The proof is tied to the actual validated value and its invalidation
dependencies. It is not automatically inherited by a different value
written into the same mutable holder. External/indirect calls, interface
calls, aggregate arguments and Arena effects retain their existing
conservative invalidation and conflict rules.

## § 6. D5 — call transport of selected reference provenance

Consider an otherwise valid function selecting one of two received
references:

```sec
fn Select(a: ref int, b: ref int, first: bool) ref int {
    if first {
        return a
    }
    return b
}
```

The source-level return origin can be a finite set. If the alternatives
have different validity dependencies, the caller cannot in general
recover the selected domain and epoch from the returned address alone.

(1) Select the wide-transport alternative. When narrowing a received
reference or slice would prevent unique recovery of its required
validity metadata on an authorized escaping path, retain the wide
reference/slice representation through the affected call boundary
and preserve the selected metadata through the return or escape.
Do not add a separate runtime origin-selection identity merely to
restore the metadata.

(2) This does not revoke the existing validation-once optimization.
The call may validate a dynamic reference once before invocation
and the callee may use the call-local proof, even when its physical
descriptor must remain wide for later transport.

(3) Preserve the established narrow argument/return path when valid
metadata can be recovered unambiguously from canonical origin facts
—for example the existing direct return whose origin is uniquely
associated with a received reference. Ordinary non-escaping parameters
may continue to use a proven address (or data,len for a slice) at an
eligible call boundary. An already wide aggregate has its fixed canonical
layout from § 4 even if individual contained references were validated
for this call.

(4) The canonical callable ABI remains selected from the resolved callable
contract, applicable origin and escape facts, and CompilationPlan, using
the existing CallABIPlan machinery. It must not depend on an unrecorded
per-invocation choice based on the argument's runtime origin. A callable
is compiled once for its compatible canonical specialization/ABI. An
indirect or interface call must preserve the callable contract's ABI;
use existing permitted adapter mechanisms where required and sound.
Do not speculate about unknown target bodies.

(5) If an otherwise permitted output/escape cannot restore validity
metadata uniquely, the required wide transport is implementation
work, not authority to drop checks or prohibit otherwise valid source.
Retain an explicit unsupported capability boundary until supported.
MD-084's separately recorded Result return-origin transport remainder
is not closed by this decision and must remain tracked.

## § 7. Implementation boundary and conformance

### § 7.1 P19 logical selected-policy work

Complete the existing BUG-000079 point LOWER-000838 in
lowering.sec-mlir-package19. Use Sema's already retained selected origin
sets and preserve reference/slice authority, storage, epoch dependence,
range and lifetime facts across success/recovery paths, reborrows,
holder reads, payload projections and CFG joins.

Semantic IR and the Sec dialect must represent and verify the selected
validity contract without source-name reconstruction. Include guards
that validate only the actually selected dynamic domain, and reject
forged or missing origin/proof/validity metadata. Demonstrate valid
mixed-origin source through the logical IR/dialect boundary; update
the old source-located unsupported boundary only where this logical
implementation actually works.

Do not require full physical lowering execution in order to close P19
logical acceptance. The receiving physical package remains responsible
for actual descriptor layout, storage and executable realization.

### § 7.2 P26 physical work, consuming P24/P25

Complete the existing points MEM-000306 and MEM-000311 in
lowering.reference-model:

- P26-16 / MEM-000311: resolve dynamic, selected and stored slice
  descriptors, target layout and verification from §§ 2–4.
- P26-08 / MEM-000306: realize mixed and stored reference values,
  payload/field/element projections, selected validity checks and
  call-boundary provenance transport from §§ 3–6. Preserve the existing
  independent Result origin-transport remainder.

Use P24 ResolvedLayout for field order, sizes, alignment, stride and
descriptor validity; use P25 CallABIPlan for the frozen compatible ABI.
Preserve existing MD-061 reference optimization safety, descriptor
verifiers, checked accesses and MD-140 logical epoch rules. Do not create
a duplicate layout/ABI package or duplicate P19 obligations.

### § 7.3 Tests

Add positive and negative regression coverage at the correct owning
boundary. At least:

- proven-only references/slices retain compact forms and no unnecessary
  generation runtime; dynamic slices carry selected data/len/domain/epoch;
  correct target size/alignment on maintained 32- and 64-bit plans with
  full logical epoch width;
- mixed local/Arena and different-Arena joins, selecting either path,
  same-domain alternatives, empty slices and subranges; a reset of an
  unselected Arena does not invalidate the selected independent origin;
  selected stale references take the existing panic path when checked;
- preserve Sema's existing rejection of actual conflicting mutation,
  invalidation or escape across any possible origin; guarded runtime
  tests do not legalize source forbidden by static analysis;
- fixed aggregate layout with proven and dynamic field, array-element
  and union-payload values; copy/move/projection and holder-versus-
  referent provenance; target layout and ABI identity do not vary with
  assigned runtime origins;
- reject forged null-domain proven alternatives, invalid/nonmatching
  domain/epoch, missing guards and unproved narrow/escape conversions;
  never validate a null or unselected domain record;
- ordinary single-origin eligible call proof and prior rebase behavior,
  later argument invalidation, impossible reset during a proven call,
  callable returning one of several different origins and otherwise
  lawful transported/stored escaping views, preserving metadata after
  the call-local proof expires;
- semantic and native verification at the corresponding P19/P26
  boundaries including existing package19_discard_mixed_origin.sec,
  existing native Arena reference/return fixtures, and independent
  malformed-IR negatives.

## § 8. Normative and governance integration

1. Amend layout.md §§ 21(5)–(6), 22(6) and applicable aggregate/reference
   layout cross-references; retain existing ArenaDomain and owner layout.
2. Amend reference_model.md §§ 2, 9, 33–45 and relevant lifetime analysis
   and collection-slice sections by the selected-validity and call
   transport corrections. Preserve stable paragraph numbering and
   the already decided source-level rules.
3. Synchronize P15 § 102, the applicable P16 slice rules, P19 §§ 35, 151,
   the P24/P25 layout and ABI consumers and P26 §§ 7–8, 16 and
   relevant verification/documentation. No new implementation package
   is needed.
4. Update the three existing governance-v2 point descriptions in the
   supplied merge supplements. Preserve IDs, state, evidence, historical
   notes, claim ownership and unrelated remaining work. No new point ID
   is allocated by this document. The `yamlstatus point edit` operation
   supports updating the description of an existing point; use the
   actual current repository schema and safely reconcile any concurrent
   edits. Do not blindly replace the full integration or remaining list.
5. Remove MD-167 from missing-decisions.yaml only once the owning normative
   decisions are recorded and affected governance is synchronized.
   Do not mark the three implementation points completed merely because
   the design is now decided. Preserve BUG-000079 until verified fixed,
   as well as independent MD-084/MD-140 and other capability boundaries.
