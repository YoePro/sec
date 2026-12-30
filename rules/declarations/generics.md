# Sec Generics

- **Status:** Normative
- **Created:** 2026-08-14
- **Last updated:** 2026-12-30 (§ 39 callable copy classification); 2026-12-29 (§ 38 generic MLIR bodies); 2026-12-01 (§ 14 interface member effect guarantees, MD-053); 2026-11-01 (§ 15 universal `ToString()`, MD-122; §§ 11–15, 15A, 18, 22–23, 31 error parameters, MD-120); 2026-10-28 (§ 18.1 `Some(value)` payload inference, MD-102); 2026-10-27 (MD-117 heterogeneous type packs, § 16A)
- **Document revision:** 2.4
- **Language version:** Sec 0.1
- **Replaces:** `rules/declarations/generics.txt`
- **Canonical path:** `rules/declarations/generics.md`
- **Implementation governance:** `governance/generics.yaml`

## 1. Purpose

Generics allow declarations to be written once and instantiated with concrete types during compilation.

Generics are a compile-time language feature.

Generic type parameters do not exist as runtime values.

Sec generics are monomorphized. Every demanded canonical concrete argument
combination produces or reuses one concrete semantic specialization according
to `rules/compiler/monomorphization.md`. Distinct semantic specializations may
share a physical backend implementation when that rulebook permits it.

`rules/compiler/monomorphization.md` owns canonical concrete specialization and
substitution application. `rules/compiler/generics_lowering.md` owns the
verified boundary from those concrete specializations into
representation-dependent lowering. This rulebook remains authoritative for
source syntax, inference, constraints, and template validity.

The generic model preserves:

- static typing;
- nominal type identity;
- explicit interface constraints;
- no runtime generic dispatch;
- no type erasure;
- no implicit boxing;
- no hidden allocation;
- no runtime reflection requirement;
- no runtime representation of generic type parameters;
- predictable concrete layout;
- deterministic symbol identity;
- understandable diagnostics.

## 2. Generic parameter syntax

Generic parameters use square brackets after the declaration name.

```sec
type Pair[A, B] struct {
    first: A,
    second: B,
}
```

```sec
fn Identity[T](value: T) T {
    return value
}
```

Parameter names are type names within the generic declaration's scope.

Generic parameter names must be unique within one parameter list.

Parameter order is significant.

Trailing commas are permitted where ordinary generic-list grammar permits them.

## 3. Generic arguments

Generic arguments also use square brackets.

```sec
Pair[string, int]
Option[User]
Identity[int](10)
```

Generic arguments are types.

Generic arguments are not arbitrary runtime expressions.

A generic type reference must provide the complete generic argument list.

```sec
Pair[string, int]
```

A generic function or method call may infer missing generic arguments according to the inference rules in this rulebook.

## 4. Type identity

Generic instantiations preserve ordinary Sec type identity.

These refer to the same concrete type:

```sec
Pair[string, int]
Pair[string, int]
```

These refer to different concrete types:

```sec
Pair[string, int]
Pair[int, string]
```

Nominal generic declarations remain nominal.

Two unrelated declarations do not become the same type merely because their substituted representations match.

Named types, units, structs, unions, interfaces and other valid concrete Sec types preserve their normal identity when used as generic arguments.

## 5. Supported generic declaration families

Sec 0.1 supports generic parameters on:

- structs;
- unions;
- enums;
- named types;
- interfaces;
- functions;
- methods;
- eligible implementation targets through their generic type;
- nested declarations where the owning declaration and normal scope rules permit them.

### 5.1 Generic struct

```sec
type Stack[T] struct {
    items: list[T],
}
```

### 5.2 Generic union

```sec
type Option[T] union {
    Some(T)
    None
}
```

### 5.3 Generic named type

```sec
type ID[T] int
```

For example:

```sec
ID[User]
ID[Product]
```

are distinct concrete nominal types.

Normal named-type conversion, contract, copy/move and representation rules apply after substitution.

A generic named type may also use its type parameter as the represented type when permitted by the ordinary type rules.

```sec
type Wrapped[T] T
```

### 5.4 Generic interface

```sec
interface Repository[T] {
    fn Get(id: ID[T]) Option[T]
}
```

A concrete generic interface instantiation is a distinct interface type.

```sec
Repository[User]
Repository[Product]
```

### 5.5 Generic function

```sec
fn Convert[From, To](value: From) To {
    ...
}
```

### 5.6 Generic method

Methods may declare additional generic parameters.

```sec
impl Stack[T] {
    fn Map[U](mapper: fn(T) U) Stack[U] {
        ...
    }
}
```

The method sees both the generic parameters of the owning generic type and its own method-level parameters.

Method-level generics are part of Sec 0.1 and are not postponed.

## 6. Generic enums

A generic enum is a compile-time generic nominal enum template. It uses the
ordinary generic-parameter grammar.

```sec
enum State[T] {
    Ready
    Busy
}
```

Each complete argument list identifies a concrete nominal enum type. Therefore
`State[Connection]` and `State[Socket]` are different Sec types even when their
physical representations are identical.

A generic parameter contributes to this identity and is semantically used even
when it does not occur in the enum's physical representation. Such a phantom
storage parameter is valid:

```sec
enum Permission[T] {
    Read
    Write
}
```

An implementation associated with a generic enum receives the owning generic
scope in the ordinary way:

```sec
impl Permission[T] {
    fn Check(value: T) void {
        ...
    }
}
```

Generic parameters do not add payloads to enum members. Use a union when
different alternatives carry payload values.

After substitution, a generic enum follows all ordinary enum rules. If a
generic parameter affects the underlying representation, that declaration is
valid only when the generic constraints and enum rules prove a valid concrete
representation for every permitted instantiation. No unresolved generic
parameter may reach representation-dependent lowering.

## 7. Generic registers

This rulebook does not by itself authorize arbitrary generic register declarations.

Register representation must always have a statically determined fixed width and valid field layout.

A register-specific rule may permit a generic register form only when every concrete instantiation has a representation that can be proven valid under the register rules.

Generic parameters must never make register width, field boundaries, bit allocation or byte representation indeterminate at layout time.

## 8. Generic impl blocks

A generic nominal type uses its type parameters in the target of its implementation.

```sec
type Stack[T] struct {
    items: list[T],
}

impl Stack[T] {
    fn Push(value: T) void {
        self.items.Append(value)
    }
}
```

The parameters in the impl target correspond to the parameters declared by the target type.

They are not unrelated implicit generic parameters.

Invalid:

```sec
type Stack[T] struct {
}

impl Stack[U] {
}
```

if `U` is not the corresponding declared target parameter.

The primary implementation follows the ordinary `impl` rules.

Additional same-module behavior may be declared through `impl extends`.

```sec
impl extends Stack[T] {
    fn IsEmpty() bool {
        return self.items.IsEmpty
    }
}
```

Generic primary and extended implementation fragments contribute to the same concrete implementation surface after substitution.

## 9. Method-level generic parameters

A method may introduce generic parameters independently of the owning type.

```sec
impl Converter {
    fn Convert[T, U](value: T) U {
        ...
    }
}
```

A method inside a generic implementation may combine outer and method-level parameters.

```sec
impl Box[T] {
    fn Transform[U](transform: fn(T) U) Box[U] {
        ...
    }
}
```

The scopes are nested:

- `T` belongs to the generic type/impl;
- `U` belongs to the method.

A method-level parameter may not redeclare a visible generic parameter name from an enclosing generic scope.

Static methods may also declare method-level generic parameters.

## 10. Generic methods in interface contracts

A generic interface may use the interface's own generic parameters in ordinary method requirements.

```sec
interface Sink[T] {
    mut fn Write(value: T) void
}
```

An interface method requirement does not introduce additional method-level generic parameters.

Invalid:

```sec
interface Mapper[T] {
    fn Map[U](value: T) U
}
```

Reason: interface values may require runtime dispatch, while Sec explicitly has no runtime generic dispatch. The dispatch surface of an interface must therefore be finite after the interface itself is concretely instantiated.

Use a generic interface parameter, another interface, or a generic concrete helper when the operation itself must vary by another type.

## 11. Constraints

Generic constraints are compile-time requirements expressed after `:`.

```sec
fn Save[T: Serializable](value: T) Result[void, IOError] {
    return value.Serialize()
}
```

`T: Serializable` does not declare interface implementation.

It states that any concrete type substituted for `T` must already satisfy the `Serializable` interface constraint.

Explicit interface conformance remains declared separately on the concrete type's primary implementation.

```sec
impl User implements Serializable {
    fn Serialize() byte[] {
        ...
    }
}
```

A matching method name without valid explicit conformance is not sufficient.

A constrained generic type parameter is statically specialized: each
substitution resolves its members to the concrete type's implementation. An
ordinary borrowed interface parameter such as `ref Reader` or
`ref mut Iterator[int]` is a distinct runtime interface view that dispatches
through the view (`rules/declarations/interfaces.md` § 7.1). Neither form is
shorthand for the other; Sec has no `dyn` keyword and no implicit anonymous
generic parameter (MD-057).

A generic parameter may also carry the compiler-known error-category requirement `error` (MD-120, 2026-10-31, `rules/corrections/applied/MD-120-generic-error-parameters-approved-20261031-20261101.md`):

```sec
interface FormatSink[E: error] {
    mut fn WriteText(text: string) Result[void, E]
}
```

`error` here is a category requirement, neither an interface nor a request for `implements error`. It supplies only the guarantees of § 15A. Parameter names such as `E` have no special meaning, the form `[E error]` does not exist, and using a parameter in `Result[T, E]` never infers the requirement.

## 12. Multiple constraints

Multiple interface constraints use `&`.

```sec
fn Save[T: Serializable & Comparable](value: T) void {
    ...
}
```

All listed constraints must be satisfied.

More than two constraints compose in the same way.

```sec
fn Process[T: Serializable & Comparable & Printable](value: T) void {
    ...
}
```

`&` means logical conjunction of generic constraints.

It does not create a runtime intersection type.

Comma separates generic parameters, not constraints.

```sec
fn Convert[
    T: Serializable & Comparable,
    U: Printable,
](value: T) U {
    ...
}
```

The category requirement combines with interfaces in the same way: `[E: error & Printable]` needs every conjunct satisfied by its own rule (MD-120).

## 13. Constraint resolution

Each constraint must resolve to an interface type, a valid concrete generic interface instantiation, or the compiler-known error category `error` (MD-120).

Valid:

```sec
fn Save[T: Serializable](value: T) void {
    ...
}
```

Valid:

```sec
fn Compare[T: Comparable[T]](left: T, right: T) int {
    ...
}
```

Invalid:

```sec
fn Save[T: int](value: T) void {
    ...
}
```

Expected diagnostic:

```text
generic constraint int is not an interface
```

`int` remains invalid after MD-120: it is an ordinary concrete type, and no numeric-family or conversion-based constraint exists.

Unknown constraints are invalid.

```text
unknown generic constraint Missing for T
```

## 14. Constraint satisfaction

A concrete type satisfies a generic interface constraint only through valid interface conformance.

```sec
interface Serializable {
    fn Serialize() byte[]
}

type User struct {
    ...
}

impl User implements Serializable {
    fn Serialize() byte[] {
        ...
    }
}
```

Then:

```sec
Save[User](user)
```

may satisfy `T: Serializable`.

Constraints do not:

- create runtime interface values;
- imply dynamic dispatch;
- automatically implement interfaces;
- infer structural conformance from matching member names.

**Amendment MD-053 (2026-12-01, `rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md` §§ 3(5), 5).** Satisfying an interface constraint includes the conformance's verified effect guarantees (`rules/declarations/interfaces.md` § 6). Inside a generic template, a call to a constraint member may use exactly the `@noAlloc`, `@noPanic` and `@noBlock` guarantees declared on the resolved requirement; an undeclared guarantee is not assumed, and proof for one concrete specialization never repairs a missing template guarantee. With several constraints, the existing member resolution and ambiguity rules of §§ 11–13 apply; effect guarantees never disambiguate members.

An argument satisfies `E: error` exactly when it is eligible as the error argument of `Result`: the compiler-known root `error` or a declared Sec error type (`rules/errors/errorhandling.md` §§ 2–4). `FormatSink[string]` is invalid, and the diagnostic names the argument, the parameter and the failed requirement. `FormatSink[IOError]` and `FormatSink[error]` are distinct instantiations: widening an individual error value adds no generic variance, conversion or view substitution (MD-120).

## 15. Operations available on generic parameters

A generic declaration is checked against the guarantees provided by its parameters and constraints.

An unconstrained parameter supports only operations that are valid without assuming additional capabilities. Every parameter has `ToString()`, which exists for every concrete argument and resolves per specialization (MD-122, `rules/compiler/compiler_known_members.md` "Generic lookup").

A constrained parameter may use members guaranteed by its constraints.

```sec
fn Encode[T: Serializable](value: T) byte[] {
    return value.Serialize()
}
```

The generic body must not use extra members merely because one concrete instantiation happens to provide them.

This keeps generic semantics independent of accidental properties of particular call sites.

Concrete-dependent checks such as final layout, defaultability and copy/move classification are still performed after substitution where required.

### 15A. Error parameters (MD-120)

A parameter `E: error` has the error-category guarantee, any explicitly added interface guarantees, `ToString()` as every parameter does (§ 15), and nothing more. The template is checked under these guarantees before specialization (`rules/compiler/monomorphization.md` § 5.1).

(1) `E` may appear in `Result[T, E]`, `Option[E]`, `ref E`, `ref mut E` where ordinarily lawful, in generic payloads and in other positions that admit a type argument.

(2) With the expected channel `Result[T, E]`, `Err(value)` accepts a value assignable to `E`; `Ok(value)` and `Ok()` follow the normal rules. No particular variant of `E` can be constructed.

(3) Naked `try` propagates `Result[U, E]` through an enclosing `Result[T, E]`, and a value of `E` into an enclosing `Result[T, error]` through the existing error widening, preserving identity and payload. No other channel conversion, `Result` covariance or hidden wrapper exists.

(4) `Err(e)` binds the whole value of type `E`. `Err(_)` is valid only where discarding the payload is legal and provable (`rules/errors/errorhandling.md` § 17); `E: error` alone does not establish that.

(5) A template cannot use a variant pattern of an unknown `E`, including `Err(E.Variant)` and contextual `Err(.Variant)`, cannot assume members, construct a variant, narrow `E` to a concrete error type, or compare `E` values without an additional constraint. Known outer variants of a declared generic error union stay matchable when a payload has type `E` (`errorhandling.md` § 3.5).

(6) `E: error` does not imply copyability, discardability, defaultability or trivial destruction. Instantiations add no implicit copying.

(7) A match on `Result[T, E]` is exhaustive with `Ok(...)` and a whole-channel `Err(...)` arm. Variants of `E` are never inferred from possible instantiations.

## 16. Ownership, copying and borrowing

Generic parameters do not imply copyability.

```sec
fn Duplicate[T](value: T) Pair[T, T] {
    return Pair[T, T] {
        first: value,
        second: value,
    }
}
```

This operation is not valid unless the generic contract guarantees that using `value` twice is legal.

Generic code follows the normal:

- ownership rules;
- move rules;
- copy rules;
- borrowing rules;
- mutability rules;
- destruction rules.

The compiler must never implement generic operations by blindly copying runtime bytes.

Concrete instantiations receive their final copy/move/destruction classification after substitution.

Generic functions may use ordinary, borrowed, forced-consuming, and native
typed variadic parameters:

```sec
fn Store[T](-> value: T) void {
    ...
}

fn Count[T](values: ...T) int {
    return values.Len
}
```

The consuming contract remains unconditional after substitution, including
when the concrete `T` is copyable. Each variadic instantiation has one concrete
element type. `-> values: ...T` is invalid. Monomorphization preserves both
parameter ownership mode and variadic shape in the concrete callable identity.

The one-concrete-element statement applies to ordinary `[T]`-based homogeneous
variadics; a heterogeneous type pack `[...Types]` is the distinct model of
§ 16A (MD-117).

### 16A. Heterogeneous type packs (MD-117)

Decided 2026-10-26 (`rules/corrections/applied/md117-heterogeneous-variadic-type-packs-correction-20261121.md`; normative call, ownership and lifetime rules in `rules/declarations/functions.md` § 38A).

(1) A generic parameter written `[...Types]` is a type pack: an ordered sequence of zero or more concrete types inferred from ordinary concrete call arguments and statically known pack spreads. `Types` is an ordinary identifier, not a keyword.

(2) A function or method declares at most one type pack, at the end of its generic parameter list, used by at most one native variadic parameter `...Types`, `...ref Types` or `...ref mut Types` at the end of its value-parameter list. Packs in fields, return-type packs, nested generic argument lists and explicit pack literals are not introduced.

(3) The ordered concrete type sequence, with nominal identities and the parameter mode, is part of the concrete callable identity: `(string, int)`, `(int, string)` and the empty pack are distinct specializations.

(4) Each operation applied to a pack element must be valid for that concrete element through an existing operation, method, overload or satisfied constraint; there is no implicit structural interface such as `FormatArg`.

(5) Type packs add no runtime generic dispatch, type erasure, implicit boxing or runtime type dictionary; § 31 continues to exclude those.

## 17. Defaultability

A generic parameter has no implicit defaultability guarantee.

Invalid for unconstrained `T`:

```sec
fn Make[T]() T {
    let mut value: T
    return value
}
```

Generic code may use default construction only when the generic contract guarantees it under the applicable type/interface rules.

A concrete instantiation being Defaultable does not retroactively make an otherwise invalid unconstrained generic template valid.

## 18. Generic function inference

Generic function and method arguments may be inferred from:

- ordinary function arguments;
- receiver and owning generic type;
- expected result type where the surrounding expression supplies one;
- already explicit generic arguments.

Inference must resolve one consistent concrete type for each unresolved generic parameter.

Example:

```sec
let value := Identity(10)
```

may infer `T` from the argument.

Expected-result context may participate when necessary.

```sec
let result: Target := Convert(source)
```

may use the expected result type to infer a result-related generic parameter when the signature provides that relationship.

If inference cannot uniquely determine a parameter, the call is invalid and the programmer must supply more generic arguments or ordinary type context.

### 18.1 `Some(value)` payloads (MD-102)

A `Some(value)` argument for a parameter of type `Option[T]` supplies `T` from
its payload when the payload has enough type information under the ordinary
inference rules:

```sec
fn Process[T](value: Option[T]) void {
}

Process(Some(42)) // T = int.

fn Unwrap[T](value: Option[T], fallback: T) T {
    match value {
        Some(item) => return item
        None => return fallback
    }
}

let result := Unwrap(Some(42), 0) // T = int.
```

Inference considers all supplied arguments and constraints. A payload-derived
type must agree with every other inference source, explicit generic argument,
required interface or contract and the selected overload; otherwise the call
is rejected with a focused incompatibility diagnostic.

`None` carries no payload: `Process(None)` cannot infer `T` without other
context, while `Unwrap(None, 0)` may infer `T` from the fallback argument under
the existing compatibility and contextual-inference rules. An independently
unknown payload (bare `None`, empty `[]` or `null` without an expected type) is
never turned into an arbitrary `T`; the diagnostic explains the missing
evidence.

A successful substitution is only a typing result. Construction and call
transfer still pass the ordinary ownership, borrow and lifetime checks: no
implicit move from a reusable non-copyable Place, invented copy, concealed
reborrow, lifetime extension, unauthorized mutable borrow or escape of a
short-lived reference (`rules/types/types.md` "Contextual and self-inferred
`Some(value)`";
`rules/corrections/applied/md029-md042-md102-pattern-reachability-some-correction-20261028.md` § 12).

`E: error` uses the same inference (MD-120 § 7): ordinary arguments, receiver or owner, an expected result type with a unique answer, explicit arguments, and a unique compatible interface conformance (`interfaces.md` § 9). A result-only `E` without such context stays uninferrable: `let result := Ready()` is invalid, with no fallback to `error`. An explicit expected `Result[int, error]` infers `E = error` normally.

## 19. Explicit generic arguments

A caller may provide all generic arguments explicitly.

```sec
let value := Identity[int](10)
```

Explicit generic arguments are applied before inference.

They must satisfy:

- generic arity/prefix rules;
- type validity;
- constraints;
- ordinary parameter compatibility.

## 20. Partial explicit generic arguments

A function or method call may provide a positional prefix of its generic arguments and infer the remainder.

```sec
fn Convert[From, To](value: From) To {
    ...
}
```

Valid:

```sec
let result: string := Convert[int](value)
```

Here:

- `From` is explicitly fixed to `int`;
- `To` is inferred from remaining call/result context.

Also valid:

```sec
Foo[A](...)
Foo[A, B](...)
```

when the declaration has further parameters that can be inferred.

Explicit arguments always bind from left to right.

Generic argument holes are not supported.

Invalid:

```sec
Foo[, B](...)
```

Invalid:

```sec
Foo[_, B](...)
```

unless `_` is separately defined as generic inference syntax by another normative rule.

A generic type reference does not use partial inference; type references require all generic arguments.

## 21. Generic static members

Static storage in a generic implementation is specialized per concrete generic instantiation.

```sec
impl Cache[T] {
    static let mut Count: int := 0
}
```

These are distinct storage locations:

```sec
Cache[int].Count
Cache[string].Count
```

Static methods and static properties are likewise resolved on the concrete specialized type.

No hidden storage is shared across all `T` merely because one source template exists.

## 22. Generic interfaces

A generic interface is instantiated with concrete generic arguments before use as a concrete interface type or constraint.

```sec
interface Serializer[T] {
    fn Serialize(value: ref T) byte[]
}
```

Examples:

```sec
Serializer[User]
Serializer[Product]
```

are distinct interface instantiations.

Conformance must match the concrete instantiated interface contract.

Interface inheritance may refer to generic interface instantiations according to the interface rules.

A generic interface with an error parameter is implemented per complete concrete instantiation, and a borrowed view names its argument: `ref mut FormatSink[IOError]`, or `ref mut FormatSink[E]` in a generic body. A bare `FormatSink` is invalid; there is no default argument and no erasure to `error` (`interfaces.md` §§ 7.1, 9; MD-120).

## 23. Generic unions

Generic union variants are substituted with concrete types before layout, construction, matching and destruction.

```sec
type Result[T, E: error] union {
    Ok(T)
    Err(E)
}
```

This shows the shape and the requirement of the predeclared `Result` (MD-120); user code does not redeclare it.

For:

```sec
Result[int, IOError]
```

the compiler operates on a concrete closed union with concrete variant payload types.

Exhaustiveness and payload ownership are checked on the substituted concrete union.

Generic unions and enums may carry the `error` marker (`rules/errors/errorhandling.md` § 3.5).

### 23A. Types nested in a generic implementation

A type declared inside the implementation of a generic type has its own nominal
identity for each concrete instance of the owner, also when it does not use the
owner's type parameters. Outside the implementation it is written with the
owner's arguments; inside it the short name denotes the type of the current
instance:

```sec
type Box[T] struct {
    item: T,
}

impl Box[T] {
    type Mark struct {
        item: T,
    }

    fn Marked() Mark {
        return Mark { item: self.item }
    }
}

let mark: Box[int].Mark := box.Marked()
```

`Box[int].Mark` and `Box[bool].Mark` are different types. `Box.Mark` without
arguments names no type. Owner decision (2026-12-28).

## 24. Recursive generic structures

Generic declarations may participate in recursive type and callable structures.

Recursive by-value representation is governed by `rules/memory/layout.md` and
the owning declaration rulebooks. A finite generic instantiation set may still
have invalid recursive by-value layout.

Concrete specialization demand is governed by
`rules/compiler/monomorphization.md` and must converge to a finite set of
canonical instantiations.

Revisiting an existing canonical instantiation is not by itself an error.
Ordinary runtime recursion and finite mutually recursive specialization remain
governed by the call graph and owning semantic rules.

A generic dependency proven to generate an unbounded sequence of distinct
canonical instantiations is rejected according to
`rules/compiler/monomorphization.md` § 18.5, for types at their declaration.

## 25. Concrete specialization

Generics are specialized according to `rules/compiler/monomorphization.md`
before runtime-relevant generic semantics cross into representation-dependent
lowering.

A concrete instantiation includes the complete canonical substitution of all
generic parameters required by that specialization.

For every reachable concrete generic type or callable, the compiler resolves
every generic-dependent semantic fact required by the owning language rules,
including the complete concrete type surface, applicable
ownership/copy/move/destruction semantics, concrete callable signatures,
concrete member and associated identities, and per-specialization static-storage
identity.

Physical size, alignment, field offsets, ABI classification, target-sized
representation, and other `CompilationPlan`-dependent representation facts are
resolved by their owning layout, ABI, and lowering stages when required. They
are not prerequisites for target-independent generic identity merely because
the generic specialization is concrete.

Runtime-relevant concrete IR must not depend on unresolved generic parameters.
The verified lowering boundary is defined by
`rules/compiler/generics_lowering.md`.

## 26. Lazy instantiation

Canonical behavior is demand-driven monomorphization.

Unused concrete generic functions and methods need not produce backend code.

Repeated requests for the same declaration with the same concrete generic arguments reuse one canonical concrete instance.

The compiler may analyze generic templates before concrete use, but concrete code generation is based on reachable concrete instantiations.

Eager precomputation, speculative tooling, and cache population must not create
additional active semantic instantiations, `LinkRoot`s, per-specialization
static storage, or mandatory emitted code merely for implementation convenience.

## 27. ABI boundary

Generic source declarations do not themselves define a runtime ABI.

ABI sees concrete monomorphized instances.

For example:

```sec
fn Encode[T](value: T) byte[] {
    ...
}
```

has no single unresolved runtime ABI as `Encode[T]`.

A concrete reachable instantiation such as:

```sec
Encode[Packet]
```

may have an ABI once `Packet` and the full concrete function signature are known.

Foreign/exported ABI rules may impose additional restrictions on which concrete generic instantiations are ABI-visible.

Those restrictions belong to the ABI/FFI rulebooks.

## 28. Function values

A generic function or method declaration is a compile-time template, not one polymorphic runtime function value.

A function value must refer to a concrete specialized callable.

```sec
let transform: fn(int) string := Convert[int, string]
```

where otherwise valid.

Sec does not represent an unresolved generic function template as a runtime callable object.

**Amendment MD-138 (2026-11-24, Sec 0.1.1, `rules/corrections/applied/MD-138-callable-execution-requirements-v0.1.1-correction-2026-11-24-20261124.md` § 7(3)).** Statically resolved instantiations keep the execution-requirement component of every substituted callable type and use the concrete callees' requirements for inference. There are no effect variables, effect-polymorphic `fn` types or implicit existential requirements; an explicitly written plain `fn(...) T` in a generic declaration stays context-free, and a generic facility that cannot preserve a requirement rejects the operation rather than erasing it.

Generic lambda templates are not part of Sec 0.1. An anonymous
`fn[T](value: T) T { ... }` would be an unresolved compile-time template rather
than one concrete runtime callable. Use a named generic function and concretely
specialize it before converting it to a function value.

## 29. Overload resolution

Generic resolution participates in ordinary overload resolution.

The compiler must consider:

- ordinary parameter compatibility;
- explicit generic prefix arguments;
- inferred generic arguments;
- constraint satisfaction;
- expected result context where permitted.

Return type alone does not create otherwise duplicate overload declarations.

Inference must not select a candidate by inventing conversions that ordinary overload rules would reject.

## 30. Generic parameter scope

Generic parameters are type symbols.

They are visible only in the declaration scopes that own them.

For a generic type:

```sec
type Box[T] struct {
    value: T,
}
```

`T` is visible in the type declaration and its matching generic implementation scopes.

Method-level generic parameters are visible only in that method and nested scopes.

Generic parameters may shadow unrelated outer names only where normal type-symbol shadowing rules permit it.

A nested generic parameter may not redeclare another generic parameter from the same active generic declaration chain when that would make substitution ambiguous.

## 31. Unsupported generic mechanisms

The following are not part of the Sec 0.1 generic model:

- runtime generic dispatch;
- type erasure;
- implicit boxing;
- higher-kinded types;
- generic parameter packs other than one trailing heterogeneous type pack
  `[...Types]` (§ 16A, MD-117);
- variadic type-parameter lists other than that type pack;
- generic argument holes;
- automatic structural constraints inferred from member names;
- constraints on concrete types such as `[T: int]`, and error requirements inferred from a parameter's name or use;
- automatic interface implementation;
- negative constraints;
- union-of-types constraints;
- general-purpose structural compile-time reflection and declaration
  metaprogramming as a generic mechanism.

Const/value generics are not introduced by this rulebook. Compile-time value parameterization, if present elsewhere in Sec, must have separate normative semantics and must not be inferred from type-generic syntax.

Default generic type arguments are not part of the Sec 0.1 generic syntax.

## 32. Parser requirements

The parser must support:

- generic parameter lists after eligible declaration names;
- generic method parameter lists;
- `:` interface constraints;
- `&` between multiple constraints;
- comma-separated generic parameters;
- trailing commas;
- generic arguments in type references;
- generic arguments on function/method calls;
- partial explicit function/method generic prefixes;
- nested generic type references;
- generic enum declarations and concrete enum member owners;
- generic interface declarations;
- generic named type declarations;
- generic impl targets.
- ordinary, borrowed, forced-consuming, and typed variadic parameters on generic functions and methods.

The parser must reject or preserve for Sema with clear source locations:

- malformed generic lists;
- missing constraint after `:`;
- missing constraint after `&`;
- generic argument holes;
- arbitrary runtime expressions used as type arguments.

## 33. Sema requirements

Sema must:

- register generic declarations as templates;
- register generic arity before body analysis;
- register generic parameters as type symbols;
- reject duplicate generic parameter names;
- resolve all interface constraints;
- support multiple `&` constraints;
- reject unknown constraints;
- reject constraints that are not interfaces;
- verify explicit interface conformance for constraint satisfaction;
- create generic scopes;
- validate generic impl parameter correspondence;
- support method-level generic parameters;
- infer missing function/method generic arguments;
- apply explicit positional-prefix arguments before inference;
- reject unresolved generic parameters;
- reject generic argument holes;
- check constraints after resolution;
- use canonical `InstantiationIdentity` and demand rules from `rules/compiler/monomorphization.md`;
- apply the termination and non-convergence model from `rules/compiler/monomorphization.md`;
- substitute concrete types recursively;
- resolve generic-dependent semantic type properties after substitution while leaving plan-specific physical layout and ABI facts to their owning stages;
- preserve nominal identity;
- register generic enums as templates and preserve their ordinary enum member
  set, representation facts, and generic identity after substitution;
- make owning generic enum parameters visible in matching generic impl scopes;
- preserve consuming parameter modes and typed variadic shape through every concrete callable instantiation;
- register concrete method and static-member surfaces;
- ensure generic bodies use only capabilities guaranteed by their constraints;
- reject unresolved generic representation before ABI/backend lowering;
- report template-independent errors once;
- report concrete-dependent failures with instantiation context.

## 34. Semantic IR requirements

Semantic IR must distinguish generic templates from concrete instantiations.

It must preserve enough information to identify:

- source generic declaration;
- ordered generic parameters;
- constraints;
- concrete generic arguments;
- canonical concrete instance identity;
- concrete generic enum owner and variant identity;
- concrete substituted types;
- concrete called method/function symbols;
- instantiation source location.

Representation-dependent IR must operate on concrete types.

No backend-facing IR node may rely on runtime knowledge of an unresolved type parameter.

## 35. Diagnostics

Required diagnostics include at least:

```text
duplicate generic parameter T
```

```text
unknown generic constraint Missing for T
```

```text
generic constraint int is not an interface
```

```text
type User does not satisfy constraint Serializable for T
```

```text
cannot infer generic parameter To
```

```text
too many explicit generic arguments for Convert
```

```text
generic argument holes are not supported
```

```text
method-level generic parameter U conflicts with enclosing generic parameter U
```

```text
generic operation requires capability not guaranteed for T
```

```text
generic instantiation does not converge
```

```text
recursive by-value layout has no finite size
```

```text
generic instantiation resource limit exceeded
```

Non-convergence and resource limits are governed by
`rules/compiler/monomorphization.md`; recursive layout is governed by layout and
the owning declaration rules.

Diagnostics for concrete instantiation failures should show both the failing generic declaration and the concrete substitution that triggered the failure.

## 36. Best practice

- Keep generic parameter lists small and semantically meaningful.
- Use constraints only for capabilities the implementation actually needs.
- Prefer `T: Interface` over manual runtime capability checks.
- Combine independent interface requirements with `&`.
- Let inference handle obvious parameters; use an explicit positional prefix when it improves clarity or resolves ambiguity.
- Use method-level generics when the variation belongs to one operation rather than the whole type.
- Use unions when variants carry different payloads.
- Use generic enums when parameterized enum identity or associated behavior is useful.
- Avoid exposing unnecessary generic complexity across ABI or FFI boundaries.
- Keep static state in generic types intentional because every concrete specialization receives distinct storage.

## 37. Cross-rulebook ownership

This rulebook owns Sec type-generic declarations, generic parameters and
arguments, constraints, constraint satisfaction, inference, generic parameter
scope, generic declaration families, and template-level semantic validity.

Canonical concrete specialization, `InstantiationIdentity`, demand-driven
monomorphization, the specialization dependency graph, semantic-versus-physical
generic realization, implementation-sharing policy, monomorphization
termination, and generic-specific cross-module specialization behavior are
owned by `rules/compiler/monomorphization.md`.

Related rules are owned elsewhere:

- concrete `impl`, `impl extends`, implicit `self`, `new` and lifecycle members: `rules/declarations/impl.md`;
- interface declaration and explicit conformance: `rules/declarations/interfaces.md`;
- static members and per-specialization static storage: `rules/declarations/static.md`;
- named-type identity and contracts: type rulebooks;
- struct/union/enum/register representation: their declaration rulebooks;
- ownership, copy/move and borrowing: memory rulebooks;
- function signatures and overload resolution: functions rulebook;
- ABI-visible concrete representation: `rules/platform/abi.md`;
- FFI restrictions: platform FFI rulebook;
- verified concrete generic closure and representation-dependent lowering: `rules/compiler/generics_lowering.md`;
- Semantic IR and MLIR representation: their compiler rulebooks.

---

## 38. Generic MLIR function bodies

A generic native function may have an MLIR body (`rules/memory/unsafe.md`
§ 56.4(4)). Ordinary constraints, effects and ownership analysis apply to every
specialization; generic parameters are bound as typed Sec-dialect values and types,
never by text substitution, and a specialization that fails verification or
lowering is an error at that instance.

---

## 39. Callable copy classification in generics

Generic substitution keeps the copy classification of a callable argument. A type
parameter instantiated with a move-only closure or a `@noCopy` function type is
move-only in that specialization, and no specialization introduces it into a
copyable function-type contract (`rules/declarations/lambda-functions.md` § 48).
