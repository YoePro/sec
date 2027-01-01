# Sec Interfaces

- **Status:** Normative
- **Created:** 2026-08-13
- **Last updated:** 2026-12-08 (§§ 2, 5, 6, 7 stack and reentry guarantees on method requirements); 2026-12-01 (§§ 2, 5, 6, 7 verified effect guarantees on method requirements, MD-053); 2026-11-01 (§§ 7.1, 9 error-constrained generic interfaces, MD-120); 2026-10-30 (`mut fn` is interface-only, P2037); 2026-10-18 (MD-057 borrowed interface views)
- **Document revision:** 2.3
- **Replaces:** `rules/declarations/interfaces.txt`
- **Sec language version:** 0.1
- **Canonical path:** `rules/declarations/interfaces.md`

## 1. Purpose

An interface defines a behavioral contract that a concrete Sec type may explicitly implement.

Interfaces define required behavior and associated API surface. They do not define or extend the stored instance representation of an implementing type.

## 2. Interface declaration

```sec
interface Reader {
    fn Read(buffer: ref mut byte[]) Result[int, IOError]
}
```

An interface may declare:

- instance methods,
- mutable instance methods,
- consuming instance methods,
- static methods where meaningful,
- properties,
- associated or nested type declarations where permitted by the corresponding declaration rules.

An interface must not require stored instance fields.

**Amendment MD-053 (2026-12-01, Sec 0.1, retained in 0.1.1, `rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md` §§ 1–2).** An individual interface method requirement — shared, `mut`, consuming or `static`, wherever that category is otherwise legal — may be preceded by any combination of the verified effect guarantees `@noAlloc`, `@noPanic` and `@noBlock`, one attribute per line in canonical formatting:

```sec
interface Counter {
    @noAlloc
    @noPanic
    @noBlock
    fn Value() int
}
```

The guarantees keep their meanings from `rules/foundations/attributes.md` §§ 55–67. They are behavioral obligations of conformance (§ 6) and facts available to callers through the member contract (§ 7). The attribute list is normalized under the existing attribute rules: order does not change the declared set and duplicate validation applies. No other attribute is authorized on a method requirement, and these attributes may not be attached to a whole interface, properties, accessors, events, generic parameters or function types (`rules/foundations/attributes.md` § 68(7)). The permission legalizes no otherwise invalid method category or ownership form.

If a contract requires readable or writable state, express that requirement through a property or method.

A method requirement may also declare the callable guarantees `@stackBound`
and `@noReentry` (`rules/foundations/attributes.md` §§ 96–98). They are a
requirement on every conforming implementation, not a proof of a body:

```sec
interface Calculator {
    @stackBound(bytes: 1024, measurement: "machine")
    @noReentry
    fn Calculate(value: int) int
}
```

## 3. Receiver capability

Interface methods have no implementation body from which receiver requirements can be inferred. Therefore the receiver capability is part of the interface contract.

### 3.1 Shared receiver

```sec
interface Counter {
    fn Value() int
}
```

Plain `fn` requires only shared/non-mutating receiver access.

### 3.2 Mutable receiver

```sec
interface Counter {
    mut fn Increment() void
}
```

`mut fn` requires mutable/exclusive receiver access. It belongs to the interface
declaration only: the implementing method is written `fn`, and `mut fn` on it is
the error P2037 (`impl.md`).

### 3.3 No whole-self consuming receiver

Ordinary interface instance methods do not have a receiver contract that
consumes the complete implementing value. Whole-instance lifetime termination
belongs to `free` and the destruction model. A method may still consume an
ordinary `->` parameter, or mutate/consume an owned member when its receiver
contract supplies sufficient mutable/exclusive authority.

An interface declares no `free` and is never the target of an `impl` that
supplies one: it has no completed instance with independently owned fields. A
concrete type with custom `free` may implement any interface; conformance and
custom destruction are separate mechanisms (MD-025.4, 2026-10-15,
`impl.md` § 19).

### 3.4 Static member

```sec
interface Parsable {
    static fn Parse(value: string) Result[Self, ParseError]
}
```

`static fn` is a type-level member and has no instance receiver.

`Self` in an interface requirement's parameter or result types, including
nested positions such as `Result[Self, ParseError]`, names the conforming
type; conformance compares the implementation with the requirement after that
substitution (implemented 2026-10-04).

### 3.5 Concrete implementations

Concrete implementation methods use ordinary `fn` syntax with implicit `self`.

```sec
impl CounterImpl implements Counter {
    fn Value() int {
        return self.value
    }

    fn Increment() void {
        self.value += 1
    }
}
```

Sema infers the concrete receiver requirement from the method body and verifies that the implementation does not require stronger receiver capability than the interface contract permits.

### 3.6 Receiver and parameter ownership are independent

Receiver capability does not replace the ownership contract of ordinary
parameters. For example:

```sec
interface Sender {
    mut fn Send(-> message: Message) Result[void, SendError]
}
```

requires mutable/exclusive receiver access and independently consumes
`message`. Interface conformance must preserve both contracts.

## 4. Explicit conformance

Concrete interface conformance is declared on the primary implementation.

```sec
type FileReader struct {
    handle: FileHandle,
}

impl FileReader implements Reader, Closeable {
    fn Read(buffer: ref mut byte[]) Result[int, IOError] {
        ...
    }

    fn Close() void {
        ...
    }
}
```

The `implements` list belongs to the primary `impl`.

`impl extends Type` fragments contribute behavior to the same implementation but do not redeclare the interface list.

```sec
impl extends FileReader {
    fn Helper() void {
        ...
    }
}
```

The type declaration remains focused on representation.

## 5. Interface inheritance

An interface may implement one or more other interfaces.

```sec
interface ReadWriter implements Reader, Writer {
}
```

An interface that implements another interface inherits that interface's behavioral requirements.

Duplicate or conflicting inherited requirements are compile-time errors unless the declarations are semantically identical under the applicable member compatibility rules.

**Amendment MD-138 (2026-11-24, Sec 0.1.1, `rules/corrections/applied/MD-138-callable-execution-requirements-v0.1.1-correction-2026-11-24-20261124.md` § 7(5)).** Normalized execution requirements take part in that semantic signature comparison; conflicting inherited contracts are not merged into an invented weaker or stronger signature.

**Amendment MD-053 (2026-12-01, `rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md` § 4).** Inherited method requirements keep their declared effect guarantees; a derived interface neither removes nor adds guarantees to them. The normalized guarantee set is part of semantic requirement identity: otherwise identical inherited requirements with different sets are conflicting and rejected; equal sets in a different attribute order are identical. The compiler never synthesizes a union or intersection of effect sets. A concrete method implementing requirements of several interfaces must satisfy every applicable obligation, but the public contracts are not merged: a call through one interface sees only that interface's resolved member contract. Effect guarantees never distinguish overloads or select an otherwise ambiguous member (`rules/declarations/generics.md` §§ 11–14).

Inherited method requirements keep their stack and reentry guarantees in the
same way: an inherited requirement cannot be weakened or silently dropped, and
the normalized guarantee set takes part in requirement identity.

## 6. Conformance requirements

A concrete type conforms to an interface only when all required members are present and compatible.

Conformance checks include, where applicable:

- member name,
- member category,
- parameter count and parameter types,
- parameter borrow, consuming, and variadic modes,
- generic constraints,
- result type,
- fallibility,
- property access contract,
- receiver capability,
- static versus instance membership,
- ordinary parameter ownership behavior.
- execution requirements (**Amendment MD-138 (2026-11-24, Sec 0.1.1, `rules/corrections/applied/MD-138-callable-execution-requirements-v0.1.1-correction-2026-11-24-20261124.md` § 7(4)**): a native interface method signature may end with `require(...)` (`rules/foundations/grammar.md` § 27(6), § 101A); an omitted clause means no requirement. The conforming method's effective contract must be compatible with the member's declared contract (`D implies S`, `rules/concurrency/cancellation.md` § 24A(7)), and interface dispatch and generic-constraint calls use the declared member contract. For `fn Work() void require(task)`, a method requiring a task, only a cancellable context or nothing conforms; one requiring a physical thread in addition does not. Effect guarantees on interface members are specified by MD-053 below; they are compatible independently of this `require(...)` check.

- verified effect guarantees (**Amendment MD-053 (2026-12-01, `rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md` § 3)**): let `G` be the guarantees declared on the resolved requirement and `P` the guarantees the compiler can establish for the concrete implementation under the applicable semantic context and CompilationPlan; conformance requires `G ⊆ P`. Each member of `G` is verified with the same transitive proof obligations as the corresponding explicit attribute on a concrete callable body, covering reachable operations, calls, compiler-generated behavior and cleanup. Declaring an attribute is not proof; unknown effect facts prove nothing; unsafe regions, FFI and generic specialization do not permit an excluded effect. A failed proof invalidates the conformance even when no caller uses it. The implementation may provide stronger guarantees and need not repeat the attribute; its own declared guarantees remain independently verified. Guarantees on a generic requirement or generic implementing method hold for every valid substitution, proven from the template's contracts only. Guarantees are postconditions, not caller requirements: they neither compensate for nor are compensated by `require(...)` compatibility or any other part of the member contract.
- stack and reentry guarantees: for every applicable specialization and
  CompilationPlan, the implementation must prove each `@stackBound` of the
  requirement at the same measurement level with a maximum no greater than the
  required one, and must prove `@noReentry` where it is required. Repeating the
  attributes on the implementation is not required when conformance proves
  them. A stronger proved guarantee is permitted (for the same level a lower
  maximum is stronger); a bound at another measurement level never satisfies a
  requirement.

Return type is not an overload discriminator.

A requirement may be satisfied only where it is visible. An interface with a
module-internal requirement (`_Name`) can therefore be implemented only by types
of the declaring module; another module's `implements` clause is an error, also
when the type declares a member of the same name. Owner decision (2026-12-28).

Concrete receiver behavior may be less demanding than the interface contract, but never more demanding.

Examples:

- interface `fn` + concrete method requiring mutation: invalid;
- interface `mut fn` + concrete non-mutating method: valid;

## 7. Interface values and borrowing

An interface is a behavioral contract and no owned concrete type (MD-107, owner
decision 2026-12-28, `rules/corrections/applied/MD-107-MD-108-interface-views-correction-20261228-20261228.md`).
A parameter that has an interface type by value is therefore invalid, also when
it is consuming, variadic, a parameter of an interface requirement, a lambda or a
function type, and also for a complete instance of a generic interface. It is not
a borrowed view, an implicit generic parameter, a boxed value or a dynamic owner.
A callable accepts an implementing object in these forms:

```sec
fn Inspect(value: ref Reader) void             // borrowed view, § 7.1
fn Update(value: ref mut Reader) void          // exclusive borrowed view, § 7.1
fn InspectStatic[T: Reader](value: T) void     // a concrete type by value, § 9
fn BorrowStatic[T: Reader](value: ref T) void  // a borrowed concrete type, § 9
```

Independent `ref Reader` parameters may refer to different implementing types;
every use of one named generic parameter is the same concrete type in a
specialization. The rejection is S1172 `interfaces.by-value-parameter` and names
these alternatives.

Calls through a borrowed view obey the receiver capability declared by the interface.

```sec
fn Inspect(value: ref Counter) void {
    value.Value()
}
```

A shared borrow cannot call `mut fn`.

```sec
fn Update(value: ref mut Counter) void {
    value.Increment()
}
```

A mutable borrow may call shared and mutable methods.

**Amendment MD-053 (2026-12-01, `rules/corrections/applied/MD-053-constraint-effect-guarantees-correction-2026-12-01-20261201.md` §§ 5, 6(6)).** A call through a resolved interface method requirement — generic-constraint dispatch or a borrowed interface view (§ 7.1) — may use exactly the effect guarantees that requirement declares. A guarantee is not available merely because a currently known implementation satisfies it; without a declared guarantee the abstract call's effect stays unknown unless the concrete callee is statically known and existing effect analysis proves the fact. The guarantee covers only the member invocation: argument evaluation, dispatch-related operations and cleanup of the enclosing callable are checked separately. Guarantees do not change Result/Option propagation, panic, allocation-failure or cancellation semantics, and add no runtime check, effect flag, dispatch kind or effect-dependent ABI.

```sec
interface Counter {
    @noAlloc
    fn Value() int
}

@noAlloc
fn Read[T: Counter](counter: ref T) int {
    return counter.Value()
}
```

### 7.1 Borrowed interface views

A function or method parameter may borrow an implementing object through a
named interface type using the ordinary reference syntax (MD-057,
`rules/corrections/applied/md057-interface-iterator-parameters-correction-20261017.md`):

```sec
fn Inspect(value: ref Reader) void
fn Update(value: ref mut Counter) void
fn Consume(values: ref mut Iterator[string]) void
```

The named interface is the complete behavioral contract the concrete argument
type must explicitly implement. No `dyn` keyword, anonymous type parameter or
redundant generic parameter is required to accept different implementing
types.

Such a parameter is a **borrowed interface view**. Its underlying concrete type
may differ between invocations, and instance members are dispatched through
the view at runtime. The view never owns the implementing object.

- `ref Interface` grants shared receiver authority; `ref mut Interface` grants
  exclusive mutable receiver authority under the ordinary borrowing and
  reborrowing rules. A `mut fn` member cannot be called through a shared view.
- The borrow is tied to the lifetime of the underlying implementing object and
  cannot escape it. Creating or passing a view never transfers ownership and
  never authorizes implicit copying or destruction of that object.
- A view is a data reference and a reference to an immutable dispatch table
  (§ 7.2). Creating and invoking a view must not inherently allocate on the heap.
  The compiler may devirtualize when proven safe.
- Conformance stays explicit (`impl Concrete implements Interface`, § 4); a
  matching set of method names without explicit conformance is insufficient.
- A generic interface must be fully instantiated in the view, for example
  `Iterator[string]`. Views do not provide runtime dispatch of method-level
  generic methods (§ 9).

A named generic constraint keeps its static meaning:

```sec
fn CountStatic[I: Iterator[int]](values: ref mut I) uint {
    let mut count: uint := 0
    for value in values {
        count += 1
    }
    return count
}
```

`I` is a concrete type parameter resolved at specialization. Prefer it when a
signature must keep the same concrete type across several positions, expose
that type in a result, or deliberately specialize operations. The view and the
constraint differ internally: the view permits runtime dispatch, the
constraint performs static substitution and concrete specialization. Two
independent `ref Reader` parameters need not refer to objects of the same
concrete type; a shared named generic parameter requires the same type.

This section defines borrowed views for function and method parameters and
their ordinary uses. It does not create a generally owned, unsized, by-value
interface object, interface-valued stored fields, implicit conversions for
generic containers, or new rules for type-level and static members. Members
that depend on a statically known concrete `Self`, including static
constructors, keep their existing rules.

A view of a generic interface names its complete instantiation (MD-120): `ref mut FormatSink[IOError]`, or `ref mut FormatSink[E]` in a generic body with `E` fixed per specialization. A bare `ref mut FormatSink` is invalid; there is no default argument and no erasure to `error`. MD-057 dispatch is unchanged, and no owned interface value, boxing or heap allocation is implied.

A call through a resolved method requirement may use exactly the stack and
reentry guarantees that requirement declares, under its canonical callable
contract identity; a currently known implementation does not close the open
set of permitted implementations (`rules/analysis/call_graph.md` § 49).

### 7.2 Representation and dispatch of a borrowed view

These rules are the resolved design of MD-108 (owner decision 2026-12-28,
`rules/corrections/applied/MD-107-MD-108-interface-views-correction-20261228-20261228.md`).
They describe a compiler-internal representation under one CompilationPlan, not a
public object layout, an FFI contract or a promise about pointer size.

1. **View.** A view is `{ reference, dispatchTable }`. The reference is the
   ordinary Sec reference with its own validity rules, never an erased raw
   pointer. A proven reference is the object address; a reference that needs its
   dynamic epoch keeps address, domain and epoch
   (`rules/memory/reference_model.md` § 45). A view has no epoch of its own. An
   argument checked at the call is proven for that call only, as for any
   reference.
2. **Table identity.** Each pair of a concrete type and a complete interface
   instance has one logical immutable table. It belongs to the conformance, not
   to an object or a borrow. Shared and mutable views use the same table;
   receiver authority is a static property.
3. **Entries.** The table has a slot for every instance method requirement and
   every property accessor that is dispatched at run time; getter and setter are
   separate slots. Static requirements, consuming receivers, generic methods,
   requirements that need a known `Self`, nested types and events have none.
   Every table also has a slot for the universal `ToString()` of an interface
   value (`rules/compiler/compiler_known_members.md` § 15(3)), unless the
   interface or a parent requires that member itself. Destruction, size, ownership and type information are not added.
4. **Order.** The requirements of the parents come first, in the declared parent
   order and recursively, then the interface's own in declaration order; a getter
   precedes its setter. A requirement inherited more than once has one slot,
   decided by the resolved requirement and not by its spelling. Overloads keep
   separate slots. The universal `ToString()` comes last. Conflicting requirements stay errors (§ 5).
5. **Ownership.** The module of the explicit conformance owns the table. A table
   is emitted when a reachable view or a child's table needs it; a constraint used
   for static specialization needs none. There is no runtime registry, type search
   or construction of tables.
6. **Slot signature.** A slot has the ABI of the interface requirement,
   independent of the implementing type. An implementation with the same ABI is
   referenced directly; any other is reached through a compiler-generated adapter
   that keeps receiver authority, ownership, context, error channel and contract,
   and that neither checks a type nor allocates. The `ToString()` slot of a type
   without its own `ToString` refers to a compiler-generated function that gives
   the type's compiler-known text.
7. **Upcast.** A table refers to the table of each direct parent for the same
   concrete type. Converting a view to a parent interface follows that path and
   keeps the reference, its lifetime and at most its authority. Every path to the
   same parent instance reaches the same logical table. There is no downcast,
   runtime interface query or structural conformance.
8. **Layout.** A table is the callable pointers in slot order, followed by the
   parent table pointers in declared order. Pointer sizes, alignment and address
   spaces come from the target.

## 8. Properties instead of required fields

Interfaces do not declare required stored fields.

Use properties when the contract requires state exposure.

```sec
interface Positioned {
    property Position: Point {
        get
        set position
    }
}
```

The implementing type decides how the value is represented or computed.

Interface property accessors have no body. A setter still declares its incoming
value parameter explicitly:

```sec
interface Configurable {
    property Mode: Mode {
        get
        try set mode
    }
}
```

`get` requires readable access. `set name` requires infallible writable access,
and `try set name` requires fallible writable access. A setter requirement
implies mutable receiver access. Conformance checks the property type, accessor
availability, setter fallibility, receiver capability, and static versus
instance category.

## 9. Generics

Interfaces may be used as generic constraints according to the generic rules.

```sec
fn Print[T: Printable](value: ref T) void {
    ...
}
```

`T: Printable` constrains substitution; it does not declare implementation.
Constraint satisfaction requires valid explicit conformance such as
`impl Document implements Printable`.

Interfaces may themselves declare generic parameters:

```sec
interface Sink[T] {
    mut fn Write(value: T) void
}
```

`Sink[byte]` is one concrete interface contract. A method requirement may use
the interface's generic parameters but may not introduce additional
method-level generic parameters, because interface dispatch must remain finite
and Sec has no runtime generic dispatch.

Invalid:

```sec
interface Mapper[T] {
    fn Map[U](value: T) U
}
```

Interface inheritance and explicit implementation participate in generic
constraint satisfaction.

Error-constrained generic interfaces (MD-120, 2026-10-31) follow the same rules. An implementation names the complete concrete specialization and satisfies a `mut fn` contract with an ordinary `fn`:

```sec
interface FormatSink[E: error] {
    mut fn WriteText(text: string) Result[void, E]
}

impl StdoutSink implements FormatSink[IOError] {
    fn WriteText(text: string) Result[void, IOError] {
        return Ok()
    }
}
```

When an argument's explicit conformance determines exactly one compatible `FormatSink[E]` instantiation, ordinary inference may derive `E` from it. With more than one candidate, inference does not guess; explicit arguments or other unambiguous context must resolve it. Conformance to `FormatSink[IOError]` neither satisfies nor produces a view of `FormatSink[error]`.

### 9.1 Compiler-known generic interfaces

A compiler-known interface follows the same explicit conformance and generic
substitution rules as a source-declared interface, but its identity and required
members are supplied by the compiler and cannot be redeclared by source code.

`Iterator[T]` is the initial compiler-known interface. Its exact loop behavior
is owned by `rules/control-flow/flowcontrol_for.md`, section 37. Its compiler
knowledge concerns how the compiler *recognizes* iteration, not whether a
borrowed interface view is permitted: like any other applicable interface it
may appear as a `ref mut Iterator[T]` parameter (§ 7.1, MD-057). Iteration over
a concrete implementer or through a named generic parameter resolves `Next()`
statically, without interface values, boxing or virtual dispatch; only
iteration through a borrowed view dispatches at runtime
(`flowcontrol_for.md` § 37). Neither form implies owned interface values or
runtime generic dispatch.

## 10. Associated and nested declarations

Interfaces may own associated or nested declarations where the corresponding declaration rules permit them.

Such declarations do not add stored instance data to implementing types.

The implemented type's stored representation remains defined solely by its type declaration.

## 11. Primary implementation and module ownership

Ordinary `impl` ownership rules apply.

A concrete type's primary implementation and `impl extends` fragments belong to the type's defining module.

Interface conformance declared by that primary implementation is therefore also owned by the defining module.

Cross-module ordinary implementation of imported foreign types is not permitted.

## 12. Diagnostics

The compiler must diagnose at least:

- missing required interface member,
- incompatible member signature,
- incompatible property contract,
- receiver capability stronger than the interface contract,
- invalid static/instance mismatch,
- invalid consuming call through a borrow,
- duplicate interface in an `implements` list,
- incompatible inherited interface requirements,
- `implements` declared on an `impl extends` fragment,
- required stored field declared directly in an interface,
- ordinary interface implementation outside the type's defining module.

Implemented (2026-10-04): a missing member is reported as S1106
`interfaces.missing-member` on the type's `implements` reference, and an
incompatible member as S1107 `interfaces.incompatible-member` on the
implementing member. Both carry the interface requirement as the related
location labelled "interface requirement". An incompatible method names the
first § 6 difference (static versus instance membership, a mutable receiver
against a shared promise, parameter count, parameter borrow or consuming mode,
parameter type, or result type), and its help shows the requirement with
`Self` substituted.

## 13. Best practice

- Keep interfaces focused on observable behavior and API contracts.
- Prefer properties over exposing representation requirements.
- Use plain `fn` whenever mutation is not part of the contract.
- Use `mut fn` only when callers must provide mutable/exclusive receiver access.
- Use `->` on ordinary parameters when consuming that argument is part of the
  semantic contract; whole-self consuming interface receivers do not exist.
- Keep the `implements` list on the primary `impl` so programmers have one clear conformance entry point.
- Prefer small, composable interfaces and use interface inheritance only when the semantic relationship is real.

## 14. Cross-rulebook ownership

This rulebook owns interface declaration, receiver capability in interface contracts, interface inheritance, and explicit conformance placement.

The following are defined elsewhere:

- ordinary and extended implementation structure: `rules/declarations/impl.md`;
- function and method signatures: functions rulebook;
- properties: properties rulebook;
- borrowing and ownership: borrowing/ownership rulebooks;
- generics and interface constraints: generics rulebook;
- lifecycle construction/destruction: `rules/declarations/impl.md` and destruction rules.
