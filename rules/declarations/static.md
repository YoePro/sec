# Sec Static Declarations and Members

- **Status:** Normative
- **Created:** 2026-08-13
- **Last updated:** 2026-11-30 (§ 5A MD-130 static storage availability invariant)
- **Document revision:** 2.2
- **Language version:** Sec 0.1 and Sec 0.1.1
- **Supersedes:** document revision 1.0
- **Canonical path:** `rules/declarations/static.md`

## 1. Purpose

`static` declares storage or members that belong to a program, function, or type rather than to one ordinary instance.

`static` is a declaration modifier.

It is not a type modifier.

Valid:

```sec
static let State: ApplicationState
```

Invalid:

```sec
let State: static ApplicationState
```

`static` has two related meanings:

1. static storage duration;
2. type-associated membership.

These meanings are related but distinct.

## 2. Immutable and mutable static storage

Sec has no `const` keyword.

Immutable static storage uses:

```sec
static let Maximum: int := 100
```

Mutable static storage uses:

```sec
static let mut Total: int := 0
```

`static let` is immutable after initialization.

`static let mut` permits mutation subject to the ordinary ownership, borrowing, effect, and concurrency rules.

Mutability never implies thread safety.

## 3. Module-level storage

Module-level bindings already have static storage duration.

```sec
let Configuration: ApplicationConfiguration
let mut State: ApplicationState
```

Writing `static` explicitly at module scope is accepted but semantically redundant.

```sec
static let Configuration: ApplicationConfiguration
static let mut State: ApplicationState
```

The formatter should remove redundant module-level `static`.

Formatted form:

```sec
let Configuration: ApplicationConfiguration
let mut State: ApplicationState
```

A compiler or LSP may emit an informational diagnostic.

```text
static is redundant on module-level declaration State
```

This is not normally a warning or error.

## 4. Function-local static storage

A function-local declaration may use `static` when one storage location must persist across calls.

```sec
fn NextID() int {
    static let mut value: int := 0

    value += 1
    return value
}
```

The static local:

- is visible only in the declaring lexical scope;
- is initialized once from a compile-time-valid initializer;
- retains its value across function invocations;
- is shared by all executions that reach the same declaration;
- has static storage duration;
- is not allocated separately for each invocation.

Function-local static storage is not thread-local storage.

Sec 0.1 defines no thread-local static syntax. A module-level declaration such
as `static let Counter := ThreadLocal[int](0)` instead owns a stable TLS key and
its initializer description in static storage. It does not eagerly construct
one `int` per physical thread; `thread_local.md` owns lazy per-thread value
initialization.

## 5. References to static storage

Static lifetime may make a reference lifetime-valid.

```sec
fn State() ref ApplicationState {
    static let state: ApplicationState := ApplicationState {
        running: false
    }

    return ref state
}
```

Lifetime validity does not imply synchronization safety.

A mutable reference to shared mutable static storage must not bypass required synchronization.

Invalid unless exclusive access can be proven:

```sec
static let mut State: ApplicationState

fn GetState() ref mut ApplicationState {
    return ref mut State
}
```

**Amendment MD-081 (2026-10-30, `rules/corrections/applied/MD-081-static-reference-initializers-approved-20261030.md` §§ 2–7).** A static may be initialized with an explicit reference to static storage:

```sec
let Configuration: int := 42
let ConfigurationRef: ref int := ref Configuration
let ConfigurationRef2 := ref Configuration

let mut Counter: int := 0
let CounterAccess := ref mut Counter

let Table: int[3] := [1, 2, 3]
let SecondEntry := ref Table[1]
```

- **Spelling and type.** The reference is always written `ref place` or `ref mut place`; an owned Place supplied where a reference is expected stays `S1169` (MD-080). The destination type is optional and inferred as `ref T` or `ref mut T`, never erasing authority, origin or mutability.
- **Roots.** The root is existing static storage with one canonical identity: a module-level declaration (static whether or not `static` is written), a type-owned `static let` (reached as `Owner.Name`), or a function-local `static let`. An automatic local, parameter, call temporary, computed value, runtime-mapped resource or evaluator allocation is not a valid root. A cross-module root needs ordinary visibility and its module-qualified identity, and a stage that cannot preserve that linkage rejects it.
- **Sub-Places.** A field path or fixed-array element is allowed when the whole Place path resolves to static storage during compilation: every index is a compile-time value proven in bounds, and the root's identity and the complete projection are kept, never a spelling or numeric offset. A runtime index, an out-of-bounds index, an unknown or overlapping projection, a non-address-stable backing collection or an invalid union projection is rejected, and a projection never launders an invalid origin.
- **Authority.** `ref` of an immutable static grants no mutation; `ref mut` needs mutable static storage and a proven exclusive borrow over every use reachable through the holder. A mutable borrow held by a static does not end when its initializer finishes; overlapping exclusive borrows (for example two `ref mut Counter` statics) and shared/exclusive conflicts are errors, while provably disjoint fields or elements may have separate mutable references. When exclusivity cannot be proven, compilation fails closed. A static reference is never a synchronization mechanism (§ 17).
- **Object validity.** Static storage duration proves only that the Place exists. The referenced object must also stay initialized and valid, and may not be moved, replaced or destroyed while a usable reference holder can reach it (§ 20).

A call may write a mutable static that is borrowed. `rules/memory/borrowing.md`
§ 28(7)–(11) says which calls are then rejected (MD-158).

## 5A. Static storage stays valid (MD-130)

**Amendment MD-130 (2026-11-30, Sec 0.1 and 0.1.1, `rules/corrections/applied/MD-130-static-storage-ownership-correction-2026-11-30-20261130.md` §§ 1–5).**

**§ 5A(1)** Static storage must remain initialized and contain a valid value throughout its active lifetime: from successful initialization (§ 15) until the canonical static shutdown (§ 20). Initialization, the internal steps of a valid replacement and destruction authorized by the end of the static lifetime are not exceptions to this. No new shutdown guarantee is imposed on a target (§ 21).

**§ 5A(2)** The rule applies to module-level storage, with or without an explicit `static` (§ 3), function-local static storage (§ 4), type-associated static storage (§ 6) and each concrete specialization of generic static storage (§ 14). It also applies to every owned projection of such storage, such as a field or a fixed-array element. Lexical privacy and the absence of concurrency create no exception.

**§ 5A(3)** A program shall not move an owned value out of static storage, explicitly or implicitly, nor `discard` it or an owned projection of it. This holds in every transfer context: calls, bindings, returns, construction, closure capture, consuming receivers, spawn input and transactional collection operations (`rules/memory/ownership.md` §§ 10, 14; `rules/memory/copy_move.md` §§ 9.2(5), 9.4(3)). Reinitializing immediately afterwards, holding a lock, or being in an unsafe context does not legalize the move.

**§ 5A(4)** Reading a copyable value, borrowing with the ordinary authority and synchronization proofs, and replacing a mutable static destination (`Global <- replacement`) remain valid; immutable static storage stays immutable (§ 2). Replacement follows the ordinary replacement protocol (`rules/memory/ownership.md` §§ 24.2–24.3). A reference, property, method or separate owning abstraction is not automatically the static Place: it keeps its own contract.

**§ 5A(5)** Represent absence with a valid value, for example `static let mut Active: Option[Device] := None`. `None` is an initialized value, not the ownership state `Unavailable`. No extraction, `Take`, `Swap` or `Replace` API is introduced. Future linear types must uphold the same invariant under their own contract.

## 6. Static declarations in implementations

Type-associated storage and values belong in `impl`.

```sec
type Counter struct {
    value: int
}

impl Counter {
    static let Maximum: int := 100
    static let mut Total: int := 0
}
```

A `static let` directly inside an `impl` declares a type-owned immutable
member. It has no instance receiver and is accessed as `Type.Name`.

A `let` without `static` declares an instance-owned member. It exists for each
instance and requires an instance receiver (`instance.Name` or `self.Name`).
It is not accessible as `Type.Name` and must never be registered as static
storage. Its initializer belongs to instance construction, not static startup.

```sec
impl Program {
    static let SharedName: string := "shared"
    let InstanceName: string := "per instance"
}
```

`static` is semantically significant even when the member is immutable. The
compiler and formatter must not remove or add it. `let mut` declares mutable
instance storage; `static let mut` declares mutable type-owned storage.

Primary and same-module extended implementations contribute to one combined
member namespace. Duplicate names remain invalid even when one declaration is
static and the other is instance-bound. Instance members must participate in
per-instance representation, initialization, ownership, and destruction; a
compiler lacking this support must reject them explicitly rather than treating
them as static members.

## 7. Static members never change instance representation

Static members are not instance fields.

```sec
type Counter struct {
    value: int
}

impl Counter {
    static let mut Total: int := 0
}
```

`Counter.Total` does not change:

- `Counter.SizeOf`;
- alignment of `Counter`;
- instance field offsets;
- ABI layout of `Counter`;
- construction or destruction of one ordinary `Counter` instance.

Stored instance representation is defined by the type declaration.

Static state is separate storage.

## 8. Static member access

Static members are accessed through the type.

Valid:

```sec
Counter.Total
Counter.Create()
Counter.Count
```

Invalid:

```sec
counter.Total
counter.Create()
counter.Count
```

The compiler must require type-qualified access to make shared type-level state explicit.

Suggested diagnostic:

```text
static member Total must be accessed through type Counter
```

## 9. Static methods

A type-level method is declared explicitly with `static fn`.

```sec
impl Counter {
    static fn Create() Counter {
        return Counter {
            value: 0
        }
    }
}
```

`static fn` has no instance receiver and may not use `self`.

Invalid:

```sec
impl Counter {
    static fn Reset() void {
        self.value = 0
    }
}
```

Expected diagnostic:

```text
self cannot be used in static method Reset
```

### 9.1 Ordinary instance methods

An ordinary method is declared with `fn`.

```sec
impl Counter {
    fn Increment() void {
        self.value += 1
    }
}
```

Instance methods have implicit `self`.

The programmer does not declare `self`, `ref self`, or `ref mut self`.

Sema infers receiver requirements from the method body.

The absence of explicit `self` in the parameter list does not make a method static.

Only `static fn` declares a static method.

## 10. Static functions and lifecycle construction

A static function may act as a named factory or helper.

```sec
impl Counter {
    static fn Zero() Counter {
        return Counter {
            value: 0
        }
    }
}
```

A static function is not a lifecycle `init` member.

Lifecycle construction through `init` is selected explicitly with `new`.

```sec
let counter := new Counter(...)
```

`new` does not imply heap allocation.

The lifecycle rules are defined by `impl.md`.

## 11. Static properties

A type-level property is declared with `static property`.

```sec
impl Counter {
    static let mut Total: int := 0

    static property Count: int {
        get {
            return Counter.Total
        }
    }
}
```

A static property:

- has no instance receiver;
- may not use `self`;
- is accessed through the type;
- follows the ordinary property accessor rules.

## 12. Static property setters

Static property setters always declare their incoming value parameter explicitly.

```sec
impl Application {
    static let mut _mode: Mode := Mode.Normal

    static property Mode: Mode {
        get {
            return Application._mode
        }

        set mode {
            Application._mode = mode
        }
    }
}
```

Fallible form:

```sec
static property Mode: Mode {
    try set mode {
        ...
    }
}
```

The parameter name is programmer-chosen.

There is no implicit setter variable.

Invalid:

```sec
static property Mode: Mode {
    set {
        Application._mode = value
    }
}
```

The detailed property rules are defined by `properties.md`.

## 13. Static members on nominal types

Any eligible nominal `impl` target may own static members.

This includes, where permitted by the corresponding type rules:

- structs;
- enums;
- unions;
- registers;
- named scalar types;
- generic nominal types;
- other valid implementation targets.

Example:

```sec
type UserID int

impl UserID {
    let Invalid: UserID := UserID(-1)

    static fn Parse(value: string) Result[UserID, ParseError] {
        ...
    }
}
```

Ordinary `impl` ownership remains restricted to the type's defining module.

## 14. Generic static members

Generic implementations may declare static members.

```sec
impl Cache[T] {
    static let mut Count: int := 0
}
```

Static storage in a generic implementation is specialized per concrete generic instantiation.

Therefore:

```sec
Cache[int].Count
Cache[string].Count
```

refer to distinct static storage locations.

The same rule applies to function-local static storage inside monomorphized generic functions unless a more specific generic rule says otherwise.

No implicit storage is shared across all generic instantiations merely because the source declaration is shared.

## 15. Static initialization

Static initialization must be deterministic and visible to semantic analysis.

A static initializer is a `SemanticCompileTimeRequiredContext` under
`rules/compiler/compile_time_evaluation.md`. It may execute ordinary
user-defined Sec functions allowed by semantic CTE.

The compile-time initializer value is distinct from the mutable runtime static
storage it initializes. Successful materialization creates a new ordinary
program-storage identity; failure cannot be repaired with hidden runtime
initialization.

Valid:

```sec
static let mut Count: int := 0
```

A runtime operation must not be hidden inside static initialization.

Invalid when `LoadConfiguration()` requires runtime execution:

```sec
static let Configuration := LoadConfiguration()
```

Runtime setup must occur explicitly in ordinary program flow.

```sec
let mut Configuration: Option[ApplicationConfiguration] := None

fn main() Result[void, StartupError] {
    Configuration = Some(try LoadConfiguration())
    return Ok()
}
```

Normative rule:

> Static declarations must not cause hidden runtime startup initialization. Runtime initialization occurs only through explicit program flow.

This rule is unrelated to lifecycle `init` members. `init` constructs an explicitly requested instance; it is not an implicit static-startup mechanism.

**Amendment MD-081 (2026-10-30, `rules/corrections/applied/MD-081-static-reference-initializers-approved-20261030.md` §§ 2(1), 8).** `ref S` and `ref mut S` of verified static storage are compile-time initializer expressions (§ 5 amendment). Forming such a reference computes a static storage identity; it never reads the runtime contents of a mutable static, adds a runtime startup action or makes a computed temporary static. The dependency and cycle rules of § 16 apply unchanged: an edge that takes an address is still a dependency and no exception allows a cyclic initializer graph.

## 16. Static initialization dependency order

Static initialization order must not depend on source-file discovery order.

Compile-time static initializers may depend on other compile-time static values.

The compiler must resolve initialization dependencies.

Dependency cycles are invalid.

```sec
static let A: int := B
static let B: int := A
```

Expected diagnostic:

```text
cyclic static initialization: A -> B -> A
```

Because runtime static initialization is forbidden, there is no hidden runtime initialization-order model.

## 17. Static mutability and concurrency

Static lifetime solves lifetime duration.

It does not solve synchronization.

Unsynchronized shared mutation is invalid when concurrent access is possible.

```sec
static let mut Total: int := 0

fn Increment() void {
    Total += 1
}
```

If multiple tasks or threads may execute `Increment()` concurrently, the access requires a synchronization strategy.

Examples include:

- `Mutex[T]`;
- `Atomic[T]`;
- ownership transfer through a channel;
- another compiler-approved synchronization primitive.

The compiler should diagnose statically provable unsynchronized shared mutation.

## 18. Static synchronized storage

An immutable binding to a synchronization primitive is normally preferred over replacing the primitive itself.

```sec
static let State: Mutex[ApplicationState] := Mutex(
    ApplicationState {
        running: false
    }
)
```

Mutation then occurs through the primitive's access mechanism.

```sec
let mut state := State.Lock()
state.running = true
```

Static storage does not weaken the concurrency memory model.

## 19. Detached execution and static storage

Detached tasks or threads may use static storage only when:

- the storage outlives the execution;
- access obeys synchronization requirements;
- shutdown ordering remains valid;
- destruction cannot occur while the storage is still in use.

Static lifetime alone never authorizes unsynchronized mutable references.

## 20. Static destruction

Static values normally live until program shutdown.

Deterministic destruction, when supported by the selected target profile, must follow dependency and use relationships rather than arbitrary source order.

A static value must not be destroyed while:

- a live reference still depends on it;
- a detached task or thread may still access it;
- a synchronization guard remains active;
- another static destruction path still depends on it.

Forced termination does not guarantee static destruction.

Examples include:

- process termination that bypasses cleanup;
- power loss;
- hardware reset;
- kernel or runtime failure.

Static destruction follows the general destruction rules.

Canonical static teardown is the only path that ends a static value without a replacement; a user-level move-out or `discard` is not an early teardown (§ 5A).

**Amendment MD-081 (2026-10-30, `rules/corrections/applied/MD-081-static-reference-initializers-approved-20261030.md` § 7(3)).** A static reference holder and its referent are destroyed in an order validated against their dependency and use relationships, so a referent is never destroyed while a live reference can still use it. Existing shutdown and target termination rules are unchanged.

## 21. Target profiles

Hosted targets may place static storage in ordinary process data sections.

Embedded and bare-metal targets may place static storage in target-defined regions such as:

- initialized writable data;
- zero-initialized storage;
- ROM;
- flash;
- explicitly selected target storage.

A target profile may restrict:

- total static storage size;
- writable static storage;
- supported placement;
- destruction support;
- concurrency behavior.

These restrictions must not change source-level ownership semantics.

## 22. Physical placement is separate from `static`

`static` defines lifetime and association.

It does not by itself define:

- a linker section;
- an absolute address;
- a memory space;
- an MMIO binding;
- a target-specific placement class.

Physical placement is governed by the canonical attribute, storage, ABI, or platform rules when such a mechanism is defined.

Sec 0.1 uses a closed set of compiler-known attributes. A placement syntax must not be assumed merely because a conceptual attribute name would be convenient.

## 23. Shadowing

Ordinary visibility and shadowing rules apply.

A local declaration may shadow a module static when normal scope rules permit it.

```sec
let State: int := 1

fn Example() void {
    let State: int := 2
}
```

The compiler or analysis layer may diagnose confusing shadowing.

Type-qualified static members remain unambiguous.

```sec
Application.State
```

## 24. Visibility

`static` does not change visibility.

Static members follow the ordinary visibility rules for:

- public names;
- module visibility;
- implementation visibility;
- underscore-prefixed names;
- other visibility categories defined by the language.

## 25. Formatter behavior

The formatter must:

- preserve required `static`;
- remove redundant module-level `static`;
- preserve `static fn`;
- preserve `static property`;
- preserve `static let` inside implementations; removing `static` changes ownership and receiver requirements;
- preserve `static let mut`;
- preserve explicit static-property setter parameters;
- never rewrite an instance `fn` into `static fn` merely because `self` is not textually referenced.

## 26. Semantic analysis

The compiler must determine at least:

- whether `static` is valid in the declaration context;
- whether module-level `static` is redundant;
- whether a member is static or instance-bound;
- whether instance `let` and `let mut` have per-instance storage and initialization;
- whether static and instance member accesses use the correct receiver category;
- whether `self` use is invalid in a static member;
- whether a static initializer is compile-time evaluable;
- whether initialization dependencies contain a cycle;
- whether mutable static access is concurrency-safe;
- whether references remain valid through static destruction;
- whether generic static storage is specialized per concrete instantiation;
- whether a static member is accessed through the type;
- whether static declarations affect instance layout;
- whether duplicate members exist across primary and extended implementation fragments.

## 27. Semantic IR

Semantic IR must preserve static semantics explicitly.

At minimum it must represent or make unambiguously derivable:

```text
StaticStorage
StaticLoad
StaticStore
StaticMethod
StaticProperty
StaticInitialize
StaticDestroy
```

Static IR metadata must include, where applicable:

- owner module or type;
- concrete value type;
- mutability;
- visibility;
- initialization dependency;
- generic specialization;
- concurrency requirements;
- source location.

Static members must never be lowered as instance fields.

`StaticInitialize` represents compile-time-resolved static initialization semantics. It must not imply a hidden runtime startup call.

**Amendment MD-081 (2026-10-30, `rules/corrections/applied/MD-081-static-reference-initializers-approved-20261030.md` §§ 9, 10).** Semantic analysis records each static reference initializer's canonical static origin, exact field/element projection and shared or mutable authority, and Semantic IR carries them through the MD-116 static root (`place.static-root`, `sec.place.static`, `sec.static_id`, `sec.address_taken`) with ordinary projections and borrows; no second static-root mechanism exists, and an unsupported projection or cross-module linkage is rejected rather than approximated. An invalid static reference receives the most specific diagnostic: `S1169`, reference origin (for example a non-static root or a runtime index), immutability, borrow overlap, bounds, lifetime or materialization, never only the generic runtime-initializer error. Diagnostics name the static root and projected Place and, for borrow conflicts, the conflicting holder.

## 28. Diagnostics

Required diagnostics include at least:

```text
static is redundant on module-level declaration State
```

```text
instance member Maximum requires an instance receiver
```

```text
instance storage and initialization are not implemented yet
```

```text
self cannot be used in static method Reset
```

```text
self cannot be used in static property Count
```

```text
static member Total must be accessed through type Counter
```

```text
runtime call LoadConfiguration is not permitted in static initializer
```

```text
cyclic static initialization: A -> B -> A
```

```text
shared mutable access to static State requires synchronization
```

```text
cannot return mutable reference to shared static State
```

```text
cannot move an owned value out of static storage Resource
```

```text
cannot discard the value of static storage Resource
```

The two static storage messages are the mandatory `S1269` / `ownership.static-storage-consumption` (§ 5A; `rules/tooling/diagnostics.md` § 24(4m)).

Diagnostics must identify the relevant declaration and violated rule.

## 29. Restrictions

`static` must not:

- be used as a type modifier;
- silently make access thread-safe;
- add hidden runtime startup initialization;
- add hidden lazy initialization;
- add hidden locking;
- change instance layout;
- permit `self` inside a static member;
- bypass ownership or borrowing;
- bypass shutdown ordering;
- imply physical address or linker-section placement.

## 30. Best practice

- Use module-level bindings directly instead of redundant `static`.
- Use function-local `static` only when one persistent storage location is genuinely part of the function's semantics.
- Prefer immutable bindings whenever possible; retain `static` for type-owned values in `impl`.
- Prefer synchronization objects over exposing mutable references to shared static state.
- Keep type-associated API close to the type's primary behavior; use `impl extends` when splitting a large implementation improves readability.
- Use `static fn` only for genuinely type-level behavior.
- Do not use a static factory where lifecycle `new Type(...)` better expresses actual construction through `init`.
- Keep runtime setup explicit in ordinary program flow.
- Do not invent placement conventions in source; use only placement mechanisms defined by the canonical platform/attribute rules.

## 31. Cross-rulebook ownership

This rulebook owns static storage duration and static type-associated member semantics.

Related semantics are owned elsewhere:

- implementation structure, `impl extends`, `init`, `free`, and `new`: `rules/declarations/impl.md`;
- properties and explicit setter parameters: `rules/declarations/properties.md`;
- interfaces and `static fn` requirements in contracts: `rules/declarations/interfaces.md`;
- generics and monomorphization: generics rulebook;
- ownership and borrowing: memory rulebooks;
- concurrency: concurrency rulebooks;
- destruction: destruction rulebook;
- attributes and physical placement annotations: `rules/foundations/attributes.md`;
- ABI-visible layout and storage representation: platform ABI rulebook;
- Semantic IR and MLIR lowering: compiler and MLIR rulebooks.
