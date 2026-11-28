# MD-150 — Numeric properties, named floating-point types and unit-bearing floats

- **Status:** Design approved; normative integration and implementation pending
- **Created:** 2026-11-25
- **Last updated:** 2026-11-25
- **Document revision:** 1.0
- **Sec language version:** 0.1
- **Canonical decision ID:** `MD-150`
- **Canonical destination on integration:** `rules/corrections/applied/`
- **Decision tracking:** `missing-decisions.yaml`, MD-150
- **Primary normative owners:** `rules/library/core-library.md`; `rules/types/types.md`; `rules/types/units.md`; `rules/compiler/compiler_known_members.md`
- **Related normative owners:** `rules/types/contracts.md`; `rules/declarations/properties.md`; `rules/errors/errorhandling.md`; `rules/compiler/semantic_ir.md`; `rules/mlir/packages/sec-mlir-dialect_package20.md`
- **Implementation governance:** `governance/lowering.yaml` (`lowering.sec-mlir-package20`); `governance/core.yaml` (`compiler.compiler-known-surfaces`); affected type, property and tooling entries
- **Repository baseline:** `6e589f2843aa3fc1fa812ad11f574d6d924b6dcf` (checked 2026-11-25)
- **Replaces:** unresolved MD-150 design questions and incompatible primitive-only floating-point member restrictions; the method-shaped spellings identified in § 3

> **Decision authority:** This correction records the language-design decisions approved in the MD-150 discussion. Integration instructions and tests are derived from those decisions and the existing rulebooks. The error-family reconciliation in § 4(5) is an explicitly identified integration detail, not a separately approved new error API. No repository file has been modified.

---

## § 1. Scope

**§ 1(1).** The binary floating-point core member family applies to `float`, `float32`, `float64`, eligible named types derived from these carriers, unit-bearing quantities using these carriers, and eligible named types over such quantities. Eligibility follows `compiler_known_members.md` § 14 and all applicable nominal-type and unit rules.

**§ 1(2).** This correction closes the design questions concerning inheritance, nominal result identity, contract preservation, unit-preserving operations, argument compatibility and associated constants recorded in MD-150. It also introduces the numeric associated property `Unit` and corrects the property/method distinction for the listed floating-point members.

**§ 1(3).** Existing P20 numerical semantics, including target-selected width, signed zero, non-finite values, rounding and classification, remain authoritative unless this correction explicitly changes the public member shape or constrained-type result contract. This correction does not introduce `SquareRoot` lowering or alter the existing P20 boundary for advanced mathematics.

## § 2. Named and unit-bearing types

**§ 2(1).** A named type inherits applicable compiler-known and core members of its underlying floating-point type subject to the existing member-eligibility and lookup rules. Inheritance is not nominal equivalence and does not introduce an implicit conversion.

**§ 2(2).** Let `T` denote the exact resolved receiver type, including nominal identity, numeric carrier, unit identity, and all inherited and locally declared contracts. A member producing a value of the receiver's numeric type shall preserve `T` as its success type. It shall not silently return an underlying primitive or remove a unit or contract.

**§ 2(3).** This rule applies equally to named types with and without contracts, chained named types and concrete generic named-type instantiations. A contract may make an otherwise total operation fallible; it shall not implicitly change the successful result type.

**§ 2(4).** Classification properties return `bool`. Text formatting, pointer access and other members whose existing semantics explicitly define a different result type retain those result types and rules. This correction does not replace their independent semantic contracts.

```sec
type Measurement float64
type Distance float64<km>

let value: Measurement := -12.5g
let absolute := value.Abs
// absolute has type Measurement.

let distance: Distance := 1.75g
let rounded := distance.Floor
// rounded has type Distance and numeric coordinate 1 in km.
```

## § 3. Public property and method shapes

**§ 3(1).** A member that exposes a value or a computed observation of its receiver, without requiring an input argument, should use the property model where appropriate. A property may compute its returned value; it need not correspond to stored data. The following floating-point members are read-only instance properties, not methods:

```sec
property Abs: T { get }
property IsFinite: bool { get }
property IsInfinite: bool { get }
property IsNaN: bool { get }
property IsNormal: bool { get }
property IsSubnormal: bool { get }
property Floor: T { get }
property Ceiling: T { get }
property Truncate: T { get }
property Round: T { get }
```

These are the unconstrained shapes. The value-producing getters specialize according to § 4 when contracts make them fallible. They do not mutate the receiver.

**§ 3(2).** The canonical source forms are `value.Abs`, `value.IsFinite`, `value.IsInfinite`, `value.IsNaN`, `value.IsNormal`, `value.IsSubnormal`, `value.Floor`, `value.Ceiling`, `value.Truncate` and `value.Round`. The former zero-argument call spellings are superseded for these compiler-known members. Do not keep a second public API merely to preserve the old spelling; follow the canonical member migration and diagnostic policy.

**§ 3(3).** Operations requiring additional numeric operands remain methods:

```sec
fn Min(other: T) T
fn Max(other: T) T
fn Clamp(minimum: T, maximum: T) Result[T, RangeError]
```

The associated properties `T.Min` and `T.Max` remain distinct from instance methods `value.Min(other)` and `value.Max(other)`.

**§ 3(4).** The property-shape correction is normative for the floating-point family listed above. It does not, by itself, rename existing integer or decimal APIs, or turn every zero-argument operation into a property. The broader property principle is not a blanket source migration of unrelated APIs.

## § 4. Contracts and fallible property reads

**§ 4(1).** A computed numeric value may differ from its receiver even if it was obtained through property syntax. In particular, absolute value is a new mathematical value. All contracts of `T` shall hold before a computed result is exposed as a successful value of `T`.

**§ 4(2).** When the operation can violate a declared contract, its public result shall express failure as `Result[T, E]`, using the existing typed error model. A result which violates a contract must never be materialized or exposed as a valid `T`. When failure is impossible under the member's resolved type-level contract, no additional contract-failure channel is necessary. An optimization or receiver-specific proof shall not change a resolved public signature.

**§ 4(3).** `Abs`, `Floor`, `Ceiling`, `Truncate` and `Round` must be assessed against the complete effective contracts, including inherited contracts. Classification is an observation returning `bool` and introduces no contract reconstruction. `Min` and `Max` select a valid operand's numeric value (with the existing P20 NaN and signed-zero rules); `Clamp` selects the input or one of the valid bounds and retains its existing invalid-range failure channel. Do not add redundant contract failures merely because an already valid value is selected, provided the canonical result semantics preserve validity.

**§ 4(4).** Example:

```sec
type Offset float64 range -100..50

let value: Offset := -80
let absolute := try value.Abs
```

The input `-80` satisfies the declared range. Its absolute value `80` does not. The getter's contract-failure path is required; if failure is proven at compile time, apply the existing checked-operation and constant-evaluation diagnostic rules. In no case may this expression produce a successful `Offset` containing `80`.

A programmer who intentionally wants the underlying unconstrained value must express the conversion explicitly:

```sec
let unrestricted := float64(value).Abs
// unrestricted has type float64 and value 80.
```

**§ 4(5).** Error-family integration: the discussion used `RangeError` as an illustrative error type for a range-constrained `Abs`. The canonical contract model (`contracts.md` § 13.1 and `sec/core/error.sec`) already supplies `ContractError.Violation { Kind, DeclarationIndex }` for declared contract violations, including non-range contracts. The recommended integration is to use `Result[T, ContractError]` for getters whose only new failure is contract validation, preserving canonical contract identity and ordering; `Clamp` retains `RangeError` for invalid bounds. Reconcile the exact getter error type with the canonical checked-operation error rules before publishing the signatures. Do not invent a new error family, treat every contract violation as an invalid clamp range, or claim that this specific error-type spelling was independently decided in MD-150.

**§ 4(6).** A fallible getter uses the existing ordinary property declaration with a `Result[T,E]` property type. Reading it yields that `Result`, which is handled through ordinary `try`, matching or other permitted Result handling. No `try get` accessor syntax, hidden propagation or special numeric-only getter mechanism is introduced.

```sec
// Illustrative shape using the recommended contract-error integration.
property Abs: Result[Offset, ContractError] {
    get
}
```

This is a compiler-known read-only property declaration shape, not a complete user-written accessor implementation. MD-077 correction § 2(4) already recognizes Result-valued getters; MD-150 reuses this mechanism. Reconcile stale statements in `properties.md` § 6 and `errorhandling.md` that describe all getters as infallible: the absence of a `try get` form does not prohibit ordinary getters returning a Result. Retain negative tests for the unsupported `try get` syntax.

## § 5. Unit-preserving numeric operations

**§ 5(1).** The numeric members defined here operate on the receiver's numeric coordinate in its existing declared unit. Successful value-producing operations retain the exact numeric carrier, unit identity and nominal type.

**§ 5(2).** These members shall not normalize the unit to a base unit, select a different magnitude, change a unit prefix, or perform a hidden unit conversion. A change of unit or magnitude requires explicit source code using the existing conversion mechanisms.

```sec
let distance: float64<km> := 1.75g
let rounded := distance.Floor
// rounded: float64<km>, numeric value 1.
```

The result is `1<km>`, not `1750<m>` or a value rounded in metres. Rounding before converting and converting before rounding are distinct operations. Existing rounding policies for explicit numeric and unit conversions remain unchanged.

**§ 5(3).** `Abs`, `Min`, `Max`, `Clamp`, `Floor`, `Ceiling`, `Truncate` and `Round` preserve the receiver's exact type as their success type. Classification properties return `bool` and examine the original carrier value. Existing unit-kind, point/difference, domain and transform rules shall not be bypassed by member inheritance.

## § 6. Exact argument compatibility

**§ 6(1).** `Min`, `Max` and `Clamp` require each numeric argument to have the receiver's exact semantic type `T`. This includes numeric carrier, nominal identity and unit identity. Compatible dimensions, representation compatibility or an exact conversion scale are insufficient by themselves.

**§ 6(2).** Existing contextual literal shaping may supply a literal of `T`; it does not permit a typed argument of a different type to be implicitly converted for these methods. The member's exact-type constraint takes precedence over otherwise permitted implicit unit conversions.

```sec
let distance: float64<km> := 2
let limit: float64<m> := 1500

// Invalid: different unit identities.
let invalid := distance.Min(limit)

let limitKm := try float64<km>(limit)
let minimum := distance.Min(limitKm)
```

The explicit conversion is subject to the existing unit-conversion and fallibility rules; if the conversion is statically proven infallible, use the corresponding infallible source form instead. The member call itself does not request or authorize conversion.

**§ 6(3).** Two distinct named types derived from the same primitive, or from the same unit-bearing carrier, remain distinct and are not interchangeable as arguments to these methods.

## § 7. Associated floating-point properties

**§ 7(1).** The associated properties `Min`, `Max`, `Epsilon`, `Infinity`, `NegativeInfinity` and `NaN` describe the actual resolved type, not merely the underlying primitive. Each available numeric constant has the exact type `T`, including its unit and nominal identity.

**§ 7(2).** `T.Min` and `T.Max` retain the existing finite-extrema meanings for primitive floats. For a constrained type, the extrema must be the least and greatest representable finite values admitted by its effective contracts, rather than blindly returning an underlying carrier constant or a nonrepresentable contract endpoint. A constant may not be exposed as `T` if it fails validation. Use the existing target and contract machinery to establish availability.

**§ 7(3).** `T.Epsilon` retains the P20 carrier definition (not the smallest positive subnormal). It is available only when the carrier's epsilon value, interpreted in the type's declared unit where applicable, satisfies the effective contracts. Do not replace an inadmissible epsilon with another positive value.

**§ 7(4).** `T.Infinity`, `T.NegativeInfinity` and `T.NaN` are available only where the existing carrier, unit domain and effective contracts admit the corresponding value. For a bounded range such as the approved `Offset` example, these three properties are unavailable. A `finite` contract excludes them. The existing distinction between `finite` and `range` contracts remains in force; do not validate NaN through unchecked ordered comparisons.

**§ 7(5).** Associated constants are compile-time properties. An unavailable constant produces a compile-time diagnostic identifying the property and the relevant type restriction. Do not return `Option[T]`, introduce a runtime failure or silently strip a contract to make such a constant available.

| Property | For `type Offset float64 range -100..50` |
| --- | --- |
| `Offset.Min` | `-100`, of type `Offset` |
| `Offset.Max` | `50`, of type `Offset` |
| `Offset.Epsilon` | Binary64 epsilon, of type `Offset` |
| `Offset.Infinity` | Unavailable |
| `Offset.NegativeInfinity` | Unavailable |
| `Offset.NaN` | Unavailable |

## § 8. Numeric associated property `Unit`

**§ 8(1).** All numeric types, including unitless primitives, unit-bearing quantities, and named numeric types, expose the compiler-known read-only associated property:

```sec
type property Unit: Option[string] {
    get
}
```

**§ 8(2).** For a numeric type carrying a unit, `Unit` returns `Some` containing the unit's declared identity expressed as text. For a numeric type without a unit, it returns `None`. Unit absence shall not be encoded by an empty string.

```sec
type Weight float64<g>
type Measurement float64

let weightUnit := Weight.Unit
// Some("g")

let measurementUnit := Measurement.Unit
// None

let primitiveUnit := float64.Unit
// None
```

**§ 8(3).** The property is a compile-time constant determined from the fully resolved semantic type. It introduces no per-instance field, dynamic reflection, runtime unit discovery, or hidden per-access allocation. The compiler shall materialize the constant through the existing static string and Option representation rules.

**§ 8(4).** `Unit` describes the actual declared unit, retaining its magnitude and identity. It does not substitute a canonical SI base unit, the numeric carrier's name, or a compatible unit. In particular, a declared gram unit returns `Some("g")`, not `Some("kg")`.

**§ 8(5).** The unit text is not a new unit-conversion API and is distinct from the unit metadata property `<U>.Symbol`. For qualified and structural units, reuse the canonical unit-identity rendering where it is already defined. MD-150 does not independently specify a new textual serialization grammar, alias normalization algorithm, or metadata fallback policy. If those details are not already canonical, record the narrow integration issue rather than inventing a new unit identity rule.

**§ 8(6).** This is an associated type property; the approved source surface is `TypeName.Unit`. It is not a method, and no additional instance spelling is introduced by this correction.

## § 9. Compiler and tooling obligations

**§ 9(1).** Resolve inherited members against the full semantic receiver type before checking argument types and determining result and failure types. Preserve the canonical compiler-known member identity and effective specialized signature in Sema, CTE, Semantic IR, lowering and tooling. The property form must remain distinguishable from a method call and a stored field access.

**§ 9(2).** Replace primitive-only eligibility restrictions (including the `floatCoreReceiver` restriction identified in MD-150) with semantic eligibility checks. Do not indiscriminately accept every type with an equivalent LLVM floating representation. Preserve nominal identity, contracts, unit identity, target width and existing member-lookup priority.

**§ 9(3).** A fallible numeric property must carry its explicit checked-result semantics through Semantic IR and lowering. Validate the candidate value before successful constrained-value construction. Preserve existing CTE/runtime agreement, canonical contract diagnostic identity and cleanup rules; never infer contract success from a backend floating representation alone.

**§ 9(4).** LSP completion, hover and signature information must reflect property versus method shape, exact specialized result type, actual contract failure channel and available associated constants. Use the canonical resolved member registry rather than separate lists of primitive-only members. The formatter shall preserve property access syntax.

**§ 9(5).** Keep the established P20 binary-float semantics for `Abs`, NaN propagation, signed-zero ordering, classification and rounding. Update source-facing package examples and tests without gratuitously changing existing dialect operation names or numeric algorithms. Any necessary schema extension must be tracked through normal dialect governance, not assumed by this correction.

## § 10. Integration and conformance acceptance

**§ 10(1).** Reconcile the following canonical locations, preserving existing paragraph identifiers and updating document revision metadata as appropriate:

| Location | Required integration |
| --- | --- |
| `rules/library/core-library.md` §§ 9.1–9.3 | Associated constants, property declarations, exact-type method arguments and constrained specializations. |
| `rules/compiler/compiler_known_members.md` §§ 12–14, 74 | Member lookup, inheritance eligibility, property identities, specialized signatures, constant availability and numeric `Unit` registration. |
| `rules/types/types.md` §§ 11, 22, 25–28, 37 | Preserve nominal identity and contracts; link the numeric associated `Unit` property and member semantics. |
| `rules/types/units.md` §§ 14, 30, 33–34, 45 | Current-unit coordinate semantics, no hidden magnitude change, exact method argument identity and `Unit`. |
| `rules/types/contracts.md` | Confirm checked getter failure mapping and constant validation against the canonical contract model. |
| `rules/declarations/properties.md`; `rules/errors/errorhandling.md` | Distinguish Result-valued getters from the prohibited `try get` syntax; reconcile MD-077 and stale infallible-getter wording. |
| `rules/mlir/packages/sec-mlir-dialect_package20.md` §§ 28–38 | Update source member shape, named/unit eligibility and checked result behavior; retain numeric algorithms and advanced-math boundary. |
| Affected core sources, Sema, CTE, Semantic IR, lowering, LSP, formatter and tests | Implement the resolved surface consistently; use canonical rule references. |

**§ 10(2).** Add positive and negative conformance coverage at least for:

| Case | Required observation |
| --- | --- |
| Primitive `float`, `float32`, `float64` | Approved property syntax and unchanged numerical semantics; correct platform width. |
| Named unconstrained and chained types | Successful numeric result retains exact nominal identity. |
| `Offset` with input `-80` | `Abs` cannot return an invalid successful `Offset`; appropriate contract failure or existing static-failure diagnostic. |
| `Offset` with input `-20` | Successful absolute value is `20` of type `Offset`. |
| Explicit `float64(value).Abs` | Deliberate conversion produces underlying value `80`. |
| Constrained rounding and finite-only types | No invalid value produced; Result shape and failure contract agree with the public signature. |
| `float64<km>` with value `1.75` | `Floor` produces `1<km>` and preserves the carrier and unit. |
| Exact vs different numeric, nominal or unit argument types | Exact arguments accepted; distinct typed arguments rejected for `Min`, `Max`, `Clamp`; explicit conversion path accepted where valid. |
| Associated `Min`, `Max`, `Epsilon`, infinities and NaN | Exact type and valid finite extrema; prohibited constants unavailable; target-dependent epsilon. |
| `Unit` on numeric primitives and named/unit-bearing types | `None` for unitless, `Some("g")` for grams, no implicit magnitude change, compile-time evaluation and no instance layout change. |
| Getter/property syntax | Result-valued ordinary getters accepted; unsupported `try get` rejected; compiler-known old method spellings diagnosed according to migration rules. |
| P20 edge cases | Existing NaN, infinity, signed-zero, subnormal and rounding behavior preserved. |
| Tooling and IR | Hover/completion and resolved IR use the same exact types, member identities and failure semantics as Sema. |

**§ 10(3).** Update `missing-decisions.yaml` using the repository's canonical closure convention once the normative merge is complete. Do not leave MD-150 described as an undecided language-design question. Update `lowering.sec-mlir-package20` in `governance/lowering.yaml` to track the approved, outstanding implementation work rather than an unresolved design. Update the canonical compiler-known surface and other affected owner fragments, and synchronize aggregate status by the existing governance process. Preserve existing verified primitive implementation facts; do not claim named/unit coverage, property migration or `Unit` implementation before they are verified.

**§ 10(4).** Integration shall preserve the status of unrelated decisions and uncommitted work. MD-140, MD-151 and the separately completed concurrency decisions are outside this correction. Apply only MD-150 changes; do not assume that unrelated local work is included in the recorded repository baseline.

## § 11. Deferred follow-up

**§ 11(1).** A possible compiler-known helper for explicit magnitude changes between related units (for example `g`/`kg`, `m`/`km`, or `ms`/`s`) may be considered separately. Its API, admissible transforms, failure semantics and relationship to existing conversions were not decided by MD-150.

**§ 11(2).** Do not introduce this helper as part of MD-150 or make it a prerequisite for closing the decision. The exact-type method-argument rule and explicit unit-conversion policy remain authoritative.
