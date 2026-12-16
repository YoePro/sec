# Sec MLIR Dialect

## Status

Normative detailed representation specification.

Current Sec MLIR dialect schema version: `15`

Schema version 15 introduces high-level Arena and allocation-context semantics.

It does not define a universal Arena descriptor or allocator ABI.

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
v15  allocation context and Arena semantics
```

Compiler-generated v15 modules carry:

```mlir
sec.dialect_version = 15 : i32
```

---

# 2. `!sec.arena`

High-level Arena builtin type.

Properties:

```text
move-only
non-trivially destructible
owns ArenaDomain
backing policy is value metadata
```

No backing/growth/profile type parameters.

---

# 3. `!sec.alloc_context`

Compiler-internal allocation context.

Not source-visible.

Not ordinary user-storable data.

---

# 4. Arena metadata

Arena-producing/mutating ops carry/reference typed metadata equivalent to:

```text
sec.arena_domain
sec.arena_state_before
sec.arena_state_after
sec.arena_backing_kind
sec.arena_growth_kind
sec.provider_plan
sec.capacity_plan
sec.validity_epoch_dependency
sec.storage_identity
sec.memory_space
```

---

# 5. Backing kinds

Canonical:

```text
owned
borrowed
static
target-provided
```

---

# 6. Growth kinds

Canonical:

```text
fixed
growable
```

Growable semantics guarantee stable existing allocation addresses.

---

# 7. `sec.arena.create_borrowed`

Operand:

```text
!sec.slice_mut<byte>
```

Result:

```text
!sec.arena
```

Infallible.

Fresh ArenaDomain.

---

# 8. Borrowed creation verifier

Require:

```text
mutable byte slice
contiguous source
fresh ArenaDomain
fixed growth policy
borrowed backing facts
parent storage dependency
initial live epoch
```

---

# 9. `sec.arena.create_owned_fixed`

Operand:

```text
capacity: !sec.uint or plan-resolved uint
```

Results:

```text
!sec.arena
i1
!sec.core_error<"core::AllocationError">
```

Result order:

```text
arena
failed
error
```

---

# 10. Owned fixed create semantics

`failed == false`:

```text
arena valid
fresh domain established
error ignored
```

`failed == true`:

```text
arena not consumed as valid owner
no domain established
error consumed
```

---

# 11. `sec.arena.create_growable`

Checked result shape identical to owned fixed.

Growth policy must preserve existing allocation addresses.

---

# 12. `sec.arena.new`

Operand:

```text
!sec.place<!sec.arena,"rw">
```

Result:

```text
!sec.ref_mut<T>
i1 failed
AllocationError
```

T carried as result type/type parameter metadata.

---

# 13. `sec.arena.alloc`

Operands:

```text
!sec.place<!sec.arena,"rw">
count
```

Result:

```text
!sec.slice_mut<T>
i1 failed
AllocationError
```

---

# 14. New/Alloc verifier

Require:

```text
T sized
complete target-plan layout available
valid alignment
valid canonical default
trivially destructible
count uint for Alloc
same ArenaDomain state on failure
state version advances only on success
epoch preserved
```

---

# 15. `sec.arena.reset`

Operand:

```text
!sec.place<!sec.arena,"rw">
```

No result.

Required metadata:

```text
ArenaDomain
state before/after
epoch strategy
```

Semantically includes `AdvanceEpoch`.

The epoch strategy is the MD-140 epoch-advance form; see § 11 below.

---

# 16. `sec.arena.release`

Operand:

```text
!sec.arena
```

No result.

Consumes owner.

Semantically includes `EndDomain` and backing release/end-borrow behavior.

---

# 17. `sec.arena.destroy`

Operand:

```text
!sec.arena
```

No result.

Consumes owner under implicit P17 destruction.

Terminal Release semantics.

---

# 18. `sec.alloc_context.from_arena`

Input is resolved Arena mutable authority.

Result:

```text
!sec.alloc_context
```

Only for explicit Arena-selected allocation contract.

---

# 19. `sec.alloc_context.target`

Produces a target-provided context at an allowed Sec entry root.

Required CompilationPlan provider metadata.

---

# 20. `sec.alloc_context.compiler_local`

Produces a compiler-managed context after proof.

Required metadata includes:

```text
backing strategy
lifetime proof
non-escape proof
failure policy
```

---

# 20A. `sec.array.default_each` — fresh Arena-bearing defaults

MD-136 (`arena.md` § 131(3)–(4), (15), `default_values.md` § 65B(3))
requires a fresh default evaluation for each owning array element. This
schema-15 operation preserves that rule without expanding an element list or
copying one constructed Arena template:

```mlir
%values = "sec.array.default_each"() <{callee = @element_default}>
  : () -> !sec.array<!sec.arena, "5000">
```

The result is one owned nonempty fixed array, optionally wrapped in its
nominal type. The element contains an owned Arena, directly or through
stored aggregate fields, active variant payloads or nested fixed arrays. Borrowed referents do not
count as owned Arena subobjects. Empty arrays retain `sec.array.default` and
invoke no element constructor.

`callee` is a private compiler-generated `func.func` marked
`sec.default_factory = true` and `sec.may_allocate = "allocation-free"`.
It takes no arguments or hidden context and returns exactly the element type.
It has one block containing only canonical default-value construction,
nested `sec.array.default_each`, fresh `sec.arena.create_default`, and return.
Foreign/imported or unsafe functions, callbacks, backing allocation and
recursive constructor graphs are rejected. The marker alone grants no proof.
Normal scalar/aggregate, ownership, Arena and destruction verifiers still apply.

The operation evaluates this constructor once per index, in increasing order,
transferring each fresh result into that element. It does not evaluate a first
element outside the repetition and does not copy an Arena, including through
an aggregate. Each execution of an Arena creation site establishes a fresh
runtime domain, just as when the site executes repeatedly in a source loop;
its static domain ID is a creation-site identity, not a shared runtime instance.
A nested repeat retains the same per-evaluation rule.

The operation carries Allocate and Write effects on the Sec Arena resource.
Equal callee/extent pairs are not CSE-equivalent and may not be erased or
reordered as pure array fills. These are domain-creation effects, not backing
allocation. The frozen default policy remains on each Arena creation in the
constructor. P17 owns the resulting array's normal per-element destruction
and whole-owner transfers. No descriptor layout, allocator ABI or LLVM Arena
lowering is selected by this representation.

---

# 21. Hidden function context argument

A Sec-internal `func.func` with ambient requirement carries one hidden argument:

```text
!sec.alloc_context
```

with:

```text
sec.hidden_allocation_context = true
```

This argument is compiler ABI only.

---

# 22. Source function identity

The hidden argument:

```text
does not participate in source overload resolution
does not appear in source function type
does not appear in user reflection/module source signature
```

Module compiler metadata separately records the requirement.

---

# 23. Direct calls

A direct Sec call to a context-requiring function passes exactly one compatible
context operand.

Calls to functions without the requirement do not invent one.

---

# 24. Foreign calls/exports

Ordinary foreign ABI operations/signatures reject hidden allocation-context
arguments unless the call/wrapper contract is Sec-aware.

---

# 25. Arena effects

Schema v15 Arena ops implement a Sec-specific ordered Arena effect interface.

Conceptual effects:

```text
Create(domain)
Allocate(domain)
Reset(domain)
Release(domain)
```

Provider effects remain additionally visible.

---

# 26. Arena effect resource

Conceptual custom resource:

```text
ArenaResource(ArenaDomain)
```

Different ArenaDomains are independent when storage/provider facts permit.

---

# 27. CSE

Arena allocation/create operations are not CSE-safe.

Zero-element allocation may be eliminated only after proving its result and all
observable Arena state/effect consequences are unused/equivalent.

---

# 28. Reset/Release barriers

Optimization may not move dependent Arena operations across:

```text
reset
release
```

unless proof establishes semantic equivalence.

---

# 29. P18 storage transitions

Schema v15 reuses:

```text
sec.storage.establish_domain
sec.storage.advance_epoch
sec.storage.end_domain
sec.storage.reclaim
```

Arena ops may either contain equivalent typed effects or be canonically expanded
to these operations in a later pass.

Do not duplicate domain state.

---

# 30. P17 destruction plan

Add/use:

```text
DestroyArena
```

as a valid destruction-plan kind.

It invokes `sec.arena.destroy`.

---

# 31. P15/P16 outputs

`sec.arena.new` returns normal:

```text
!sec.ref_mut<T>
```

`sec.arena.alloc` returns normal:

```text
!sec.slice_mut<T>
```

No Arena-specific reference type.

---

# 32. Domain/epoch propagation

Returned reference/slice metadata identifies:

```text
ArenaDomain
current epoch
allocation bounds
storage identity
```

Ordinary allocation does not change the epoch.

---

# 33. Arena verifier

Register:

```text
--sec-verify-arenas
```

---

# 34. Allocation-context verifier

Register:

```text
--sec-verify-allocation-contexts
```

---

# 35. Arena verifier checks

```text
move-only classification
fresh domain creation
backing/growth policy
safe T restrictions
state-version flow
atomic failure
ordinary allocation epoch preservation
reset epoch advance
release domain end
owner consumption
no double terminal action
nested dependency
result ref/slice facts
```

---

# 36. Allocation-context verifier checks

```text
one hidden context when required
none when not required
call propagation
origin selection
no lexical guessing
compiler-local proof metadata
target root validity
spawn/thread no inheritance fact
foreign boundary
```

---

## 36A. Effective allocation-free guarantees

A schema-15 function carrying an effective source `@noAlloc` guarantee records
`sec.no_alloc = true` (a boolean). Its `sec.may_allocate` summary must be
`"allocation-free"`, and it must not require a hidden allocation context.
Absent or false `sec.no_alloc` does not assert that source guarantee.
This compile-time metadata changes neither source signatures nor the ABI.

`--sec-verify-allocation-contexts` verifies the guarantee over reachable blocks,
synchronous call targets, deferred bodies and the custom free functions reached
through the canonical destruction-plan graph. Every called function needs a
positive allocation-free contract; missing or unknown effects do not prove the
guarantee. Recursive call graphs are checked without unbounded traversal. A
foreign or imported declaration's positive contract remains its declared trust
boundary; the verifier does not infer a foreign body. Empty fixed arrays execute
no element destructor.

Arena `New`/`Alloc` remain allocation effects with previously acquired backing,
as do owned/growable Arena creation, dynamic-array allocation/growth and runtime
string materialization. Borrowed `Arena.FromBuffer`, empty Arena construction,
Reset and Release do not become allocation effects merely because an Arena
exists. This preserves P19 §§51–62 and attributes.md §§55–59, rather than
identifying `@noAlloc` with absence of an ambient context.


## 36B. Owning-array context and Arena dependency

P18 `sec.dynamic_array.allocate` and `sec.dynamic_array.grow_backing` may
carry one selected `!sec.alloc_context` operand in schema 15 and later.
It is the final operand: the only operand of `allocate`, or the operand after
`grow_backing`'s writable owner Place. Schema 14 retains its original shapes.
The numeric `allocation_context` property remains the resolved Sema identity;
it does not substitute for the selected SSA capability.

A function with a hidden context or a context producer must supply a selected
capability to these allocation operations. It follows the existing capability
origin and dominance rules; this adds no source parameter or allocator ABI.

When `sec.alloc_context.from_arena` selects the authority, the array domain
must be distinct from that Arena's domain and carry `origin = "Arena"` and
`authority = "Arena"`. Repeated growth retains the same parent authority.
The dependency becomes live only on allocation/growth success. A failure
preserves any existing dependency without creating one for absent backing.

The context verifier follows owning moves, joins and loops, explicit array
destruction and active P17 automatic cleanup. A raw storage-domain-end
marker alone does not establish that the elements were destroyed. Array
destruction executes its P18 plan: reverse element destruction, domain end,
then reclamation according to authority. Arena-backed bytes are not
individually reclaimed. `Clear` alone retains backing and its dependency.
Reset, Release or terminal Arena destruction while an array still depends
on its storage is invalid (P19 §§104,160); Arena never becomes an element
destructor registry. This is the logical integration contract, independent
of a physical descriptor or provider implementation.

---

# 37. Existing verifier integration

Extend:

```text
sec-verify-ownership
sec-verify-destruction-plans
sec-verify-cleanups
sec-verify-places
sec-verify-reference-guards
sec-verify-slice-guards
sec-verify-storage-transitions
```

for Arena facts where relevant.

---

# 38. No physical Arena type

Schema v15 does not define:

```text
base pointer
capacity field
cursor field
segment list
provider pointer
epoch storage field
```

---

# 39. No universal provider ABI

Schema v15 keeps provider plan abstract.

No direct `malloc`, OS allocator or runtime helper signature is canonical here.

---

# 40. Schema-v15 completion

Schema v15 is complete when:

```text
Arena/context types parse/print/verify
constructors and New/Alloc verify
Reset/Release verify
hidden context propagation verifies
Arena effects/resources verify
P15/P16 result types integrate
P17 cleanup integrates
P18 storage transitions integrate
schema-v14 regressions remain valid
no physical descriptor/provider ABI is selected
```

## 7. Source producers (2026-11-23)

`Arena.FromBuffer`, `Reset` of a locally created borrowed Arena and implicit
destruction (the `compiler-known-resource` destruction plan with resource
`Arena`, admitted for `!sec.arena`) lower from source. Their state versions
are `1 + epoch generation`; Reset's `dependency_proof` is
`sema-dependency-check`. The epoch-exhaustion strategy of package 19 § 42
belongs to the physical epoch representation: schema-15 epochs are logical
identities without a counter.

## 8. Context propagation from source (2026-11-23)

From package 19 a function whose Sema § 77 summary requires ambient context
(an ambient allocation effect — collection growth, owned Arena creation —
or a synchronous/deferred call to such a function) takes the hidden
context; spawned executions do not inherit it. Direct calls forward it; a
program or test entry produces `sec.alloc_context.target` with origin plan
`target-provided:<profile>`. Task/thread entries and foreign-ABI functions
requiring context are compile-time boundaries.

## 9. Typed allocation from source (2026-11-23)

`New[T]()` and `Alloc[T](count)` on a borrowed `FromBuffer` Arena created in
the same function lower to the checked `sec.arena.new` and `sec.arena.alloc`
ops. Each one carries:
- `layout_plan`, written as `resolved:<type identity>:size=<S>:align=<A>:plan=<key>`.
  It comes from the one canonical layout resolver over the plan's verified
  scalar alignments (MD-141/MD-142, `layout.md` § 47.5).
- `default_plan = "canonical-default"`, which is Sema's infallible default of
  a trivially destructible `T`.
- `capacity_plan = "borrowed-fixed-bytes"`.

The candidate is a dynamic-epoch `ref mut T` or `ref mut T[]` of the current
domain epoch, with provenance `arena`. It is published only on the success
edge as `Ok`; the failure edge builds `Err(AllocationError)`.

Owner state versions are numbered by the Semantic IR builder per domain, in
build (source) order, for every mutation of an Arena created in the function:
- creation is 1;
- each New, Alloc and Reset takes the current version as `state_before` and
  its successor as `state_after`.

Within a block the chain is exact, which is what `--sec-verify-arenas`
checks. Across a control-flow join, `state_before` is the version of the
latest mutation in build order, which is the same maximum approximation the
epoch flow uses at joins. A state version orders mutations; it is never an
epoch, a cursor or a count of executed allocations, which a loop could not
bound.

Owned creation (`WithCapacity`/`Growable`) stays a named boundary until the
`sec.system-heap.v1` provider that MD-151 decided on 2026-11-24
(`target_profiles.md` § 41A) is implemented. An Arena that was not created in the same
function, such as a parameter, also stays a named boundary.

## 10. Arena demand summary (2026-11-23)

A function that creates a `FromBuffer` Arena carries
`sec.arena_demand_summary`. This is an array with one dictionary per created
domain:
- `domain`, an i32;
- `kind`, which is `"constant"`, `"unknown"` or `"unbounded"` (amended
  2026-11-24, P19 § 81: `"unbounded"` when the Arena is passed to an
  allocating callee in a recursive component);
- `bytes`, a decimal string present exactly for constant demand;
- `expression`, the symbolic derivation using constant, sum, maximum,
  constant-multiply, range-upper-bound, unknown and unbounded;
- `capacity_bytes`, the fixed backing, when known.
- `proven_payload_bytes`, an optional nonnegative decimal string carrying an
  independently established payload floor that exceeds known capacity
  (MD-152, `arena.md` §114A(3),(8),(11), synchronized 2026-12-14);
- `allocation_sites`, present with that floor, a nonempty array of dictionaries
  `{file = "source.sec", line = 4 : i64, column = 9 : i64}`. Positions are
  positive and distinct; an empty file string denotes unavailable file provenance.

The optional floor and sites travel together. The floor must exceed
`capacity_bytes` and must not exceed `bytes` when a finite upper bound exists.
Unknown/unbounded total demand may retain a proven overflowing prefix. Repeated
execution of a source allocation keeps one source location. These are negative
capacity witnesses supplied by Sema, not a reconstruction of source reachability
or a successful strict-capacity certificate. The verifier checks consistency;
it never derives a violation merely from an upper bound larger than capacity.


The demand is an upper bound on the peak, over the Reset windows, of
`count * size + (align - 1)` for each New/Alloc. This is compile-time
metadata (P19 § 130), never a runtime value.

A call that receives the Arena (by value, move or reference) contributes
nothing when the callee and everything it calls has no allocation effect.
An allocating callee in a recursive component makes the demand
`unbounded(recursion through F)`. Any other allocating callee, and an
indirect, interface or foreign target, makes it unknown: callee summaries
do not bound demand on an Arena parameter (P19 § 81).

`--sec-verify-arenas` checks its
shape and that every summarized domain is created by the function.

## 11. Arena Reset epoch advance (MD-140, 2026-11-26)

`sec.arena.reset` carries the epoch-advance facts Sema resolved
(`rules/memory/arena.md` § 39; `rules/compiler/semantic_ir.md` § 51(6)-(8)):
- `epoch_advance`: `"checked"`, `"proven-bounded"` or `"metadata-eliminated"`;
- `epoch_width`: the logical epoch width, an i32 of 8, 16, 32 or 64,
  independent of pointer width (64 by default);
- `exhaustion_reason`: always `"panic.arena-epoch-exhaustion"`;
- `epoch_proof`: the proof provenance, present exactly for the two
  elimination forms.

The op verifier rejects any other form, a checked advance with a proof, an
elimination without one, another width and any other reason. There is no
rekey, fallible or unchecked form.

In schema 15 the epoch is still a logical attribute without a runtime
counter, so a checked advance's exhaustion test and its `sec.fail.panic`
edge are not materialized here. Physical Arena lowering materializes them
before every part of the Reset transition, with no normal successor from the
failing edge. Until that lowering exists, no conversion pattern accepts
`sec.arena.reset`, so lowering toward LLVM rejects it instead of emitting an
unchecked Reset.

## 12. Arena reset headroom observation (MD-153, 2026-11-28)

`sec.arena.has_reset_headroom` is the read-only observation of
`Arena.HasResetHeadroom` (`rules/memory/arena.md` § 132(11);
`rules/corrections/applied/MD-153-arena-reset-headroom-correction-2026-11-27-20261128.md` § 8).
Semantic IR spells it `arena.has-reset-headroom` with an `ArenaHeadroomFacts`
record. It takes one readable Arena Place (`"ro"` or `"rw"`) and produces one `i1`.
It carries the common Arena facts with `state_before = state_after`,
`epoch_before = epoch_after` and `transition = "none"`, plus:
- `headroom_query`: `"runtime-predicate"`, the predicate `E < MaxEpoch` at the
  full logical width (a verified constant form needs elimination or bound
  proofs and is not defined yet);
- `epoch_width`: the logical epoch width, an i32 of 8, 16, 32 or 64;
- `headroom_proof`: the `has-reset-headroom@file:line:col` identity that a
  guarded `sec.arena.reset` cites as its `epoch_proof`.

It declares only a Read effect on the Arena resource, so it is never moved
across a Reset, and it has no dependency proof. The op verifier rejects any
transition, another query or width and a missing proof identity.
`--sec-verify-arenas` keeps it in the domain's state/epoch chain. It rejects a
`proven-bounded` Reset whose `has-reset-headroom@` proof is not established
by a dominating observation of the same domain at the Reset's `epoch_before`:
a forged proof, a proof for another domain or a proof that crosses an advance.
Like `sec.arena.reset`, no conversion pattern accepts the observation yet;
its physical predicate belongs to physical Arena lowering.

## 13. Caller-supplied Arena and whole-slice nested backing (P19-20, 2026-11-30)

A function that reaches an Arena through a `ref mut Arena` parameter does not
know how its caller created it (P19 § 106). `sec.arena.new`,
`sec.arena.alloc`, `sec.arena.reset` and `sec.arena.has_reset_headroom` on such
an Arena operate on the parameter's referent Place (`sec.place.deref` of the
parameter reference) and carry:
- `backing_kind = "caller-supplied"` and `growth_kind = "caller-supplied"`: the
  caller's policy, observed only at run time;
- `relation = "Borrowed"`, no `retained_borrow` and no `provider_plan`: the
  callee borrows the domain and never holds the backing loan or a provider;
- `capacity_plan = "caller-supplied"` on New and Alloc: capacity is checked at
  run time, and a failure is the ordinary atomic `AllocationError`.

The domain's state-version chain starts at the function entry (state 1). The op
verifier rejects `caller-supplied` on a creation, a Release or a Destroy, with
another growth kind or relation, with a retained loan or with a provider plan.
Any other backing spelling outside `borrowed`, `owned`, `none` and
`caller-supplied` is still rejected. Callers apply the callee's Reset summary
to their own domain in Sema (`rules/memory/arena.md` § 68(3)-(4)).

A nested `sec.arena.create_borrowed` whose backing is a whole reborrow of a
parent allocation (`ref mut bytes[..]`) carries `parent_storage`,
`parent_domain` and `parent_epoch` like a ranged backing. In Semantic IR its
parent dependency is marked `parent-range=whole`: it has no range of its own and
keeps the runtime extent of the borrowed slice.

## 14. Arena owner copies and element destruction (P19-40, 2026-11-30)

`--sec-verify-ownership` rejects `sec.own.copy` and a `copy-trivial`
`sec.place.read` whose type is `!sec.arena`: an Arena owner is move-only for
every backing (P19 §§ 6, 84). `--sec-verify-arenas` rejects `sec.arena.new` and
`sec.arena.alloc` whose element type needs destruction according to the
module's `sec.destruction_plans`, or is an Arena, because an Arena never runs
element destructors (P19 §§ 21-22, 158).
