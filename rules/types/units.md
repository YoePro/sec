# Units

- **Status:** Normative
- **Created:** 2026-08-18
- **Last updated:** 2026-11-28 (Amendment MD-150 unit-preserving float members, exact arguments, T.Unit); 2026-11-19 (MD-048 affine and logarithmic conversion semantics: §§ 21.1, 22.1–22.5); 2026-11-08 (stable chapter, subsection, and paragraph numbering); 2026-10-27 (MD-062 unit metadata value types)
- **Document revision:** 2.3
- **Sec language version:** 0.1
- **Canonical path:** `rules/types/units.md`
- **Replaces:** `rules/types/units.txt`
- **Repository baseline reviewed:** `cc987fc3bbab8229f45227e3e2be47839d67e282`
- **Implementation governance:** `governance/types.yaml`

---

## § 1 Purpose

**§ 1(1)** Sec units attach semantic meaning to numeric quantities so that the compiler can
reject or warn about numerically valid but semantically suspicious operations.

**§ 1(2)** The unit system is designed to prevent mistakes such as:

- mixing incompatible physical units;
- confusing quantities with the same machine representation;
- confusing frequency with rotational frequency;
- confusing one currency with another;
- losing semantic meaning when deriving rates, ratios, or dimensions;
- silently applying an unknown runtime conversion relationship;
- silently rounding or truncating a unit conversion.

**§ 1(3)** Unit checking is a compile-time semantic feature. A backend representation must
not be used to infer unit meaning.

**§ 1(4)** Static unit conversion/dimension proof is not automatically a semantic-CTE
request. An owning unit/type source position that requires evaluation before
runtime lowering must declare the appropriate required context explicitly. CTE
preserves the exact nominal unit and carrier semantics rather than evaluating
only the underlying representation.

**§ 1(5)** Implementation status is maintained outside this rulebook.

---

## § 2 Core principles

**§ 2(1)** A unit is semantic identity.

**§ 2(2)** A unit is not inherently tied to one numeric representation.

**§ 2(3)** The following concepts are separate:

```text
unit identity
numeric carrier
category
dimension
kind
system
transform
scale and transform metadata
```

**§ 2(4)** For example, the unit `m` may be carried by different numeric types:

```sec
let exactDistance: decimal<m> := 10
let measuredDistance: float64<m> := 10
let counterDistance: int64<m> := 10
```

**§ 2(5)** All three quantities use the same unit identity `m` while using different
numeric carriers.

**§ 2(6)** A unit declaration may provide a default numeric representation. The default is
only shorthand selection. It is not part of the unit's semantic identity.

**§ 2(7)** Unit semantics must survive semantic analysis and Semantic IR until all unit
validation, conversion, diagnostics, and lowering decisions are complete.
Runtime values do not need to carry unit metadata after those decisions have
been fully lowered.

---

## § 3 Unit declarations

**§ 3(1)** Canonical declaration syntax:

```sec
unit m physical
```

**§ 3(2)** A declaration may specify a preferred/default numeric representation:

```sec
unit Item uint other
```

**§ 3(3)** Conceptually:

```text
unit Name [DefaultNumericRepresentation] [Category]
```

**§ 3(4)** If the default numeric representation is omitted, it is `decimal`.

**§ 3(5)** If the category is omitted, it is `other`.

**§ 3(6)** Canonical public and standard-library units should normally spell their category
explicitly.

**§ 3(7)** The optional default numeric representation must be a supported plain numeric
scalar carrier. It must not itself be unit-bearing.

**§ 3(8)** Compiler-known hardware layout forms such as `bit` and `register` are not unit
numeric carriers.

**§ 3(9)** The default numeric representation does not restrict explicit use of another
compatible numeric carrier.

**§ 3(10)** Example:

```sec
unit Item uint other

let count: <Item> := 4
let exactCount: decimal<Item> := 4
```

**§ 3(11)** `<Item>` uses `uint` because the unit declares it as its default numeric
representation. `decimal<Item>` uses the same unit identity with a different
numeric carrier.

---

## § 4 Unit names and compiler-known names

**§ 4(1)** A unit name must not collide with a compiler-known type, type constructor,
keyword, or other name reserved by the language in the relevant namespace.

**§ 4(2)** In particular, these are not valid user unit declarations:

```sec
unit bit information
unit byte information
```

**§ 4(3)** `bit` has compiler-known hardware semantics and `byte` is a compiler-known type.

**§ 4(4)** Information units should use non-conflicting names or symbols, for example:

```sec
unit octet uint information
unit KiB uint information
```

**§ 4(5)** A unit symbol stored in metadata may still be `"B"`, `"KiB"`, or another
human-facing spelling that does not need to be the source identifier.

**§ 4(6)** Declared unit symbols occupy a separate unit-symbol namespace, not the shared
declaration namespace of `rules/foundations/names_scopes_visibility.md`. A unit
symbol therefore does not conflict with an ordinary identifier of the same
spelling: after `unit s physical`, a local, parameter, or field named `s` is
valid, and unit symbol `<s>` still names the unit. Shadowing, duplicate
declaration, and visually confusable checks do not compare unit symbols with
ordinary identifiers (`rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md` § 8).

**§ 4(7)** The same holds for ordinary type declarations: a project may declare
`type A int` or `type K struct { ... }` although trusted core declares the
units `A` (ampere) and `K` (kelvin), and a unit and an ordinary type of the
same spelling may coexist even within one module (MD-040, 2026-10-13,
`rules/corrections/applied/md040-md046-md047-md056-units-register-bits-rounding-correction-20261013.md`
§ 2).

### § 4.1 Qualified unit references

**§ 4.1(1)** A reference to a unit **always** uses the `<...>` spelling, whether or not an
ordinary type of the same name exists. A unit declaration keeps the
`unit Name ...` syntax; it is a declaration, not a reference.

```sec
unit Volt physical

type Volt uint

impl <Volt> {
    LongName: "Volt"
    Symbol: "V"
    Kind: UnitKind.ElectricPotential
    Dimension: [mass^1, length^2, time^-3, electric_current^-1]
    Scale: 1
    System: UnitSystem.SI
}

impl Volt {
    fn IsZero() bool {
        return self == 0
    }
}
```

- `impl <Volt>` targets only the unit and holds its metadata and unit
  functions; it must be in the module that declares the unit. `impl Volt`
  targets only the ordinary type. Resolution never depends on declaration
  order, fallback lookup or a preference for types over units. A unit
  impl cannot declare `free`: units express measurement semantics, not a
  destructible instance (MD-025.4, 2026-10-15).
- A unit conversion is called `<Volt>(value)`; a unit function is called
  `<Volt>.Name(...)`; unit metadata is read `<Volt>.Symbol`. The ordinary type
  forms `Volt(value)` and `Volt.SizeOf` keep their meaning, and neither form
  changes the other's namespace.
- Unit annotations keep their forms: `uint16<Volt>`, `decimal<Volt>`,
  `<Volt>` and `5<s>`.
- A bare unit name is never a unit reference: `impl rpm`, `rpm(hz)` and a type
  written `rpm` are errors whose help names the `<rpm>` spelling.

**§ 4.1(2)** Every unit metadata member, plus the implicit `Name` and `Category`, is
readable as `<U>.Member` with the exact value type given in "Unit metadata
value types" below (MD-062, 2026-10-27).

---

## § 5 Unit categories

**§ 5(1)** Sec 0.1 defines these compiler-known unit categories:

```text
physical
currency
information
ratio
other
```

**§ 5(2)** The category controls high-level semantic and diagnostic policy.

**§ 5(3)** Category is not the same as dimension or system.

### § 5.1 `physical`

**§ 5.1(1)** `physical` is used for physical quantities that participate in dimensional
analysis.

**§ 5.1(2)** Examples include:

```text
length
mass
time
force
energy
frequency
rotational frequency
```

**§ 5.1(3)** A physical unit normally declares an explicit `Dimension`.

### § 5.2 `currency`

**§ 5.2(1)** `currency` is used for currencies and currency-denominated quantities.

**§ 5.2(2)** Different named currencies remain semantically distinct even when they use the
same numeric carrier.

**§ 5.2(3)** Examples:

```sec
unit EUR currency
unit SEK currency
```

**§ 5.2(4)** If a currency unit omits `Dimension`, the compiler assigns it a unique currency
semantic axis derived from the unit identity. The compiler must not infer a
runtime exchange rate from dimensional compatibility.

### § 5.3 `information`

**§ 5.3(1)** `information` is used for quantities representing information amount.

**§ 5.3(2)** Its canonical base dimension is:

```text
information
```

**§ 5.3(3)** An information unit that omits `Dimension` defaults to:

```text
[information^1]
```

**§ 5.3(4)** Systems such as IEC belong in `System`, not in the category.

**§ 5.3(5)** Example:

```sec
unit KiB uint information

impl <KiB> {
    LongName: "Kibibyte"
    Symbol: "KiB"
    Dimension: [information^1]
    Scale: 8192
    System: UnitSystem.IEC
}
```

### § 5.4 `ratio`

**§ 5.4(1)** `ratio` is used for semantically named dimensionless quantities.

**§ 5.4(2)** Examples include:

```text
percent
permille
ppm
basis point
```

**§ 5.4(3)** A ratio unit defaults to an empty dimension vector:

```text
[]
```

**§ 5.4(4)** A named ratio retains nominal identity even though its mathematical dimension is
dimensionless.

### § 5.5 `other`

**§ 5.5(1)** `other` is used for application and domain-specific quantities that do not need
an additional compiler-known category policy.

**§ 5.5(2)** Examples may include:

```text
Item
Packet
Batch
Request
```

**§ 5.5(3)** `other` does not mean that the compiler ignores the unit. Domain units still
participate in type checking and unit algebra.

**§ 5.5(4)** If an `other` unit omits `Dimension`, the compiler assigns a unique semantic
base axis derived from the unit identity.

---

## § 6 Category provenance in derived expressions

**§ 6(1)** A structural unit expression may combine factors from multiple categories.

**§ 6(2)** Examples:

```text
<EUR/s>
<EUR/SEK>
<KiB/s>
<Packet/s>
```

**§ 6(3)** Such a structural expression is not forced into exactly one source category.
The compiler retains category provenance for semantic checks and diagnostics.

**§ 6(4)** For example, a structural expression containing a currency factor remains known
to contain currency even when divided by a physical time unit.

---

## § 7 Dimensions

**§ 7(1)** A dimension is a normalized mapping from semantic axes to non-zero integer
exponents.

**§ 7(2)** Canonical syntax:

```sec
impl <m> {
    Dimension: [length^1]
}

impl <mps> {
    Dimension: [length^1, time^-1]
}
```

**§ 7(3)** The old spelling using multiplication inside dimension metadata is not
canonical:

```text
length * 1
```

**§ 7(4)** Canonical Sec 0.1 uses:

```text
length^1
```

**§ 7(5)** Dimension rules:

- every exponent is a non-zero compile-time integer;
- an axis may occur only once in one declared `Dimension` vector;
- declaration order is not semantically significant;
- multiplication adds exponents;
- division subtracts exponents;
- axes whose resulting exponent is zero are removed;
- an empty normalized dimension vector is dimensionless.

**§ 7(6)** The canonical SI base axes are:

```text
length
mass
time
electric_current
thermodynamic_temperature
amount_of_substance
luminous_intensity
```

**§ 7(7)** Additional compiler-known or domain axes may be defined by the unit model.

---

## § 8 Dimensionless identity

**§ 8(1)** Sec has one canonical structural dimensionless identity:

```text
<1>
```

**§ 8(2)** Examples:

```text
<m/m>       -> <1>
<s^-1*s>    -> <1>
```

**§ 8(3)** Named dimensionless units, especially ratio units, do not lose their nominal
identity merely because their normalized dimension is `<1>`.

**§ 8(4)** For example, a named percent value remains percent unless a defined operation or
conversion produces an ordinary dimensionless scalar.

---

## § 9 Kind

**§ 9(1)** `Dimension` answers:

```text
What mathematical dimension does this quantity have?
```

**§ 9(2)** `Kind` answers:

```text
What semantic quantity does this value represent?
```

**§ 9(3)** Units may declare:

```sec
Kind: UnitKind.Energy
```

**§ 9(4)** or:

```sec
Kind: UnitKind.Torque
```

**§ 9(5)** Two units may have the same dimension while having different Kinds.

**§ 9(6)** Example:

```text
energy  -> [mass^1, length^2, time^-2]
torque  -> [mass^1, length^2, time^-2]
```

**§ 9(7)** Equal dimension therefore does not prove semantic compatibility.

**§ 9(8)** Another important example is:

```text
Hz
    Dimension: [time^-1]
    Kind: UnitKind.Frequency

rpm
    Dimension: [time^-1]
    Kind: UnitKind.RotationalFrequency
```

**§ 9(9)** A fixed numeric relationship may exist while the Kinds remain intentionally
different.

### § 9.1 Known and unknown Kind

**§ 9.1(1)** `Kind` metadata is optional in Sec 0.1 so that existing catalogs and local units
can migrate incrementally.

**§ 9.1(2)** If omitted, the unit's Kind is `UnitKind.Unknown`. `Kind` may also name a
member of a user-declared enum ("Unit metadata value types" (4)); `Unknown` is
an absence marker, never a compatibility fact.

**§ 9.1(3)** Unknown Kind must not be used as evidence that two different named units are
implicitly semantically compatible.

**§ 9.1(4)** When both Kinds are known and differ, the compiler must not perform implicit
cross-unit conversion merely because dimensions and scales match.

**§ 9.1(5)** An explicit validated conversion may cross Kind boundaries.

### § 9.2 Kind inference

**§ 9.2(1)** The compiler must not invent Kind solely from a dimension vector.

**§ 9.2(2)** For example:

```text
<N*m>
```

**§ 9.2(3)** must not automatically become either energy or torque.

**§ 9.2(4)** A target named unit may provide the expected Kind and validate the structural
expression when the operation is otherwise compatible.

**§ 9.2(5)** Addition and subtraction preserve Kind when the operands are compatible.
Multiplication and division generally produce an unknown Kind unless a specific
rule can preserve it without ambiguity.

**§ 9.2(6)** Multiplication or division by a dimensionless ratio may preserve the other
operand's Kind where the operation is semantically valid.

---

## § 10 System

**§ 10(1)** `System` is descriptive and conversion metadata for a named unit system.

**§ 10(2)** The standard systems are the members of the core enum `UnitSystem`
(`rules/library/core-library.md` § 27): `Unspecified`, `Other`, `SI`, `CGS`,
`CGSGaussian`, `CGSElectrostatic`, `CGSElectromagnetic`, `IEC`, `Imperial`,
`USCustomary`, `Nautical`, `Astronomical`, `Natural`, `Planck`, `Atomic`,
`Currency`, `Domain` and `Historical`. `System` may also name a member of a
user-declared enum. Historical units (for example region- or period-specific
aln, famn and cubit) keep distinct unit identities and their declared
transforms; their provenance is `UnitSystem.Historical`, not a status.

**§ 10(3)** A matching system never proves fixed convertibility or a currency exchange
relationship. System does not determine dimensional compatibility.

**§ 10(4)** Two units from different systems may be dimensionally compatible.
Two units in the same system may represent completely different dimensions.

**§ 10(5)** `System` must not be used as a replacement for `Category`, `Dimension`, or
`Kind`.

---

## § 11 Named units

**§ 11(1)** A declared unit has nominal identity.

**§ 11(2)** Example:

```sec
unit mps physical

impl <mps> {
    LongName: "Meter per second"
    Symbol: "m/s"
    Kind: UnitKind.Velocity
    Dimension: [length^1, time^-1]
    Scale: 1
    System: UnitSystem.SI
}
```

**§ 11(3)** The type:

```text
<mps>
```

**§ 11(4)** uses the named unit `mps`.

**§ 11(5)** Named identity is not erased merely because another unit or structural unit
expression has the same dimension and scale.

---

## § 12 Structural unit expressions

**§ 12(1)** A unit annotation may contain a structural unit expression.

**§ 12(2)** Examples:

```text
<m/s>
<kg*m/s^2>
<KiB/s>
<EUR/s>
<EUR/SEK>
<m^2>
<1>
```

**§ 12(3)** A structural unit expression supports:

- named unit factors;
- multiplication with `*`;
- division with `/`;
- signed integer exponents with `^`;
- parentheses when needed for grouping;
- the structural identity `1`.

**§ 12(4)** The compiler resolves and canonicalizes structural expressions semantically.

**§ 12(5)** For example, factor ordering does not change the structural result:

```text
<kg*m/s^2>
<m*kg/s^2>
```

**§ 12(6)** are structurally equivalent after canonicalization.

**§ 12(7)** The formatter must not replace a structural expression with a named unit or
reorder source factors merely because the compiler canonicalizes them
internally.

---

## § 13 Named unit versus structural unit expression

**§ 13(1)** These are intentionally distinct:

```text
<mps>   named unit
<m/s>   structural unit expression
```

**§ 13(2)** They may describe compatible mathematical quantities while retaining different
source-level identity.

**§ 13(3)** If a structural expression is checked against a target named unit, the compiler
may validate the expression against the target's:

- dimension;
- scale/transform relationship;
- known Kind;
- point/difference role;
- numeric carrier exactness.

**§ 13(4)** Without target context, the compiler must not arbitrarily choose one named unit
when several named units could match the same structural result.

**§ 13(5)** An anonymous structural result remains structural unless an unambiguous language
rule or explicit target gives it named identity.

---

## § 14 Unit-bearing numeric types

**§ 14(1)** A unit-bearing numeric type consists of:

```text
numeric carrier + unit descriptor
```

**§ 14(2)** Explicit form:

```sec
let distance: decimal<m> := 10
let sampleRate: uint64<Hz> := 48000
```

**§ 14(3)** The numeric carrier controls numeric representation and ordinary numeric
representability.

**§ 14(4)** The unit descriptor controls unit identity and semantic compatibility.

**§ 14(5)** A numeric cast and a unit conversion are different operations.

**§ 14(6)** Changing `uint64` to `decimal` does not by itself change the unit.
Changing `m` to `mm` does not by itself authorize changing the numeric carrier.

---

## § 15 Unit-only type shorthand

**§ 15(1)** A unit-only type annotation uses angle brackets:

```sec
let distance: <m> := 10
```

**§ 15(2)** For a single named unit, `<Unit>` selects that unit's declared default numeric
representation.

**§ 15(3)** If no default was explicitly declared, the default is `decimal`.

**§ 15(4)** Therefore:

```sec
unit m physical
```

**§ 15(5)** makes:

```text
<m>
```

**§ 15(6)** shorthand for a quantity equivalent to:

```text
decimal<m>
```

**§ 15(7)** For a compound structural unit expression, the default numeric carrier is
`decimal` unless an explicit numeric carrier is written.

**§ 15(8)** Example:

```text
<m/s>          default decimal carrier
float64<m/s>   explicit binary floating-point carrier
```

**§ 15(9)** This rule avoids accidentally inheriting an unsuitable integer carrier from one
factor of a derived expression.

---

## § 16 Quantity literals

**§ 16(1)** Decided by MD-015 (2026-10-13,
`rules/corrections/applied/md015-time-unit-duration-conversion-correction-20261013.md`).

**§ 16(2)** A numeric literal immediately followed by a unit annotation is one
unit-bearing numeric quantity:

```text
QuantityLiteral
    ::= (IntegerLiteral | FloatingLiteral) UnitAnnotation

UnitAnnotation
    ::= "<" UnitExpression ">"
```

```sec
let seconds := 5<s>
let milliseconds := 250<ms>
let negative := -5<s>
let fractional := 0.5<ns>
let distance := 100<m>
let velocity := distance / seconds
```

**§ 16(3)** `UnitAnnotation` and `UnitExpression` are the ordinary unit grammar and name
resolution of "Structural unit expressions"; there is one general production,
not a time-only parser. A leading sign is an ordinary unary expression, not
part of the literal.

**§ 16(4)** The `<` must follow the literal without intervening whitespace and the
complete annotation must close on the same line; otherwise `<` is the ordinary
comparison operator (`5 < s`, `5<count`). Formatting keeps the adjacent
spelling (`500<ms>`).

**§ 16(5)** The numeric carrier is the expected unit-bearing numeric type when it has the
same unit coordinates (`let t: int64<ms> := 250<ms>`), otherwise the unit's
default carrier exactly as for the unit-only type shorthand (`5<s>` is
`decimal<s>` unless `s` declares another default). An integral literal does
not by itself select an integer carrier. The literal must initialize that
carrier exactly. Unknown units and malformed unit expressions receive the
ordinary unit diagnostics.

**§ 16(6)** A quantity with the dimension of time stays a unit-bearing quantity; it
becomes a `duration` only through the conversion of
`rules/types/temporal.md` § 5. Only the literal itself is materialized in an
expected-`duration` position; once bound, the quantity keeps its unit type
and needs a written `duration(...)` (MD-015, 2026-10-15). The time units `s`, `ms`, `us` and `ns` are
core units (`rules/types/temporal.md` § 5.2).

---

## § 17 Unit metadata

**§ 17(1)** Unit metadata is declared in the unit's ordinary `impl` block.

**§ 17(2)** Canonical metadata names are PascalCase.

**§ 17(3)** Sec 0.1 recognizes these unit metadata fields:

```text
LongName
Symbol
BaseUnit
Status
Dimension
Kind
Scale
System
Transform
Offset
Origin
LogBase
LogFactor
Reference
```

**§ 17(4)** The parser may accept older case/underscore variants for migration, but
canonical generated and formatted metadata spelling is PascalCase.

**§ 17(5)** `Name` and `Category` are not metadata fields: they are implicit,
declaration-derived members, and writing `Name:` or `Category:` inside
`impl <U>` is an error ("Unit metadata value types" (6)). A metadata key
defined twice for one unit, including through migration spellings that
normalize to the same key or across several `impl <U>` blocks, is an error
naming both declarations.

### § 17.1 `LongName`

**§ 17.1(1)** Human-readable unit name.

### § 17.2 `Symbol`

**§ 17.2(1)** Human-readable symbol used by documentation, formatting, or tooling.

**§ 17.2(2)** The symbol does not define source identity.

### § 17.3 `BaseUnit`

**§ 17.3(1)** Marks a unit as the catalog's canonical/base unit where the unit system uses that
concept. `BaseUnit` is the only spelling; there is no `IsBaseunit`,
`IsBaseUnit` or `IsBase` alias.

### § 17.4 `Status`

**§ 17.4(1)** Allowed values are the members of the closed core enum `UnitStatus`:

```text
UnitStatus.Active
UnitStatus.Deprecated
UnitStatus.Obsolete
```

**§ 17.4(2)** Default:

```text
UnitStatus.Active
```

**§ 17.4(3)** Historical provenance is not a status: a historical unit may be `Active`.

**§ 17.4(4)** Use of deprecated or obsolete units may produce diagnostics according to the
normal diagnostic policy.

### § 17.5 `Dimension`

**§ 17.5(1)** The normalized semantic dimension vector.

### § 17.6 `Kind`

**§ 17.6(1)** Optional semantic quantity kind.

### § 17.7 `Scale`

**§ 17.7(1)** The linear scale relative to the canonical quantity representation.

**§ 17.7(2)** For a linear unit, `Scale` must be a non-zero compile-time numeric
expression; positive and negative values are valid (MD-062, superseding the
former strictly-positive rule). A negative scale reverses coordinate
direction: conversion ratios, value intervals and range proofs must handle the
sign, including swapping interval endpoints. A zero scale is invalid because
it is not invertible. A negative affine `Scale` is valid as well and follows § 21.1(2) (MD-048).
Exact rational forms are preferred where practical; the compiler keeps the
exact rational for unit algebra.

### § 17.8 `System`

**§ 17.8(1)** Named unit system metadata.

### § 17.9 Transform metadata

**§ 17.9(1)** `Transform`, `Offset`, `Origin`, `LogBase`, `LogFactor`, and `Reference` are
defined below.

---

## § 18 Unit metadata value types

**§ 18(1)** This section integrates MD-062
(`rules/corrections/applied/md062-unit-metadata-value-types-correction-20261027-20261121.md`,
§§ 1–16). Paragraph numbers are stable.

**§ 18(2)** **(1) Observation surface.** A named unit `<U>` exposes exactly 16 read-only
metadata members: the 14 metadata fields above plus the implicit `Name` and
`Category`. Each read is an immutable, typed, compile-time-known value that
may be constant-folded or materialized in ordinary runtime code. Reads never
depend on a mutable runtime unit registry, a runtime lookup by unit spelling,
or metadata attached to quantity values. Public projection is distinct from
the compiler's exact unit semantics; in particular the `decimal` projection of
`Scale` never replaces the exact rational used for conversions.

| `<U>` member | Value type | Source | When omitted |
| --- | --- | --- | --- |
| `Name` | `string` | declaration identifier | always available |
| `Category` | `UnitCategory` | declaration category | `UnitCategory.Other` |
| `LongName` | `string` | `LongName:` | compile-time error on read |
| `Symbol` | `string` | `Symbol:` | compile-time error on read |
| `BaseUnit` | `bool` | `BaseUnit:` | `false` |
| `Status` | `UnitStatus` | `Status:` | `UnitStatus.Active` |
| `Dimension` | `UnitDimension` | `Dimension:` or category default | (8); error on read if not established |
| `Kind` | concrete enum type of its value | `Kind:` | `UnitKind.Unknown` |
| `Scale` | `decimal` | `Scale:` | `1` for linear units; (9) |
| `System` | concrete enum type of its value | `System:` | `UnitSystem.Unspecified` |
| `Transform` | `UnitTransform` | `Transform:` | `UnitTransform.Linear` |
| `Offset` | `decimal` | `Offset:` | `0` for linear units; affine requires it |
| `Origin` | concrete enum type of its value | `Origin:` | `UnitOrigin.None` |
| `LogBase` | `decimal` | `LogBase:` | compile-time error on read |
| `LogFactor` | `decimal` | `LogFactor:` | compile-time error on read |
| `Reference` | `decimal` or `decimal<V>` | `Reference:` | compile-time error on read |

**§ 18(3)** **(2) Named units only.** Reads require a resolvable named unit. A structural
expression such as `<m/s>` has no `Name`, `Category` or other public
metadata: `<m/s>.Name` and `<m/s>.Dimension` are errors, although the compiler
still knows its dimension for unit algebra. The optional default numeric
carrier (`uint` in `unit Item uint other`) is not a member; `<U>.DefaultNumericType`
or any other seventeenth member is an error. Source, import and declaration
order never change a member's type or value.

**§ 18(4)** **(3) Core enums.** `UnitKind`, `UnitSystem`, `UnitOrigin`, `UnitTransform`,
`UnitCategory` and `UnitStatus` are ordinary nominal closed Sec enums declared
in `sec/core` (`rules/library/core-library.md` § 27), with ordinary enum
equality and `match`. No shadow enum types exist in Sema, Semantic IR, the LSP
or the standard library. `Unknown`, `Unspecified` and `None` are absence
markers: they never establish compatibility between units, and they are not
collapsed into `Other`. `UnitOrigin.Zero` and `UnitOrigin.One` are declared
coordinate conventions, not proof of a shared physical datum; origin
compatibility stays with point semantics and § 21.1(3). Extending `UnitKind` or
`UnitSystem` is a deliberate change to the core declaration, never an open
enum.

**§ 18(5)** **(4) User enum values.** `Kind:`, `System:` and `Origin:` may name a
compile-time-known member of any ordinary declared enum. The read keeps that
enum's exact nominal type, identified by canonical module and declaration
identity, not by spelling: `LaboratoryKind.ParticleFlux` and
`OtherKind.ParticleFlux` are distinct, and a user member named `Energy` is not
`UnitKind.Energy`. Runtime enum variables, strings, integers, `any` and
reflection are not valid metadata values. `Transform:`, `Category` and
`Status:` accept only their core enums.

```sec
enum LaboratoryKind {
    ParticleFlux
    ReactionRate
}

unit Flux uint other

impl <Flux> {
    Kind: LaboratoryKind.ParticleFlux
}

let selected := <Flux>.Kind // LaboratoryKind
```

**§ 18(6)** **(5) Canonical spelling and migration.** Newly written enum-backed metadata
uses qualified members such as `Kind: UnitKind.Length`,
`System: UnitSystem.SI` and `Transform: UnitTransform.Logarithmic`. Legacy
bare names in Sec 0.1 catalogs (`Kind: energy`, `Kind: temperature`,
`Transform: logarithmic`, `System: SI`, `Origin: absolute_zero`,
`Status: active`) remain accepted during the 0.1 migration and normalize to
the standard enum members; `temperature` maps to
`UnitKind.ThermodynamicTemperature`. The implementation keeps one canonical
migration table built from the actual `sec/core`, `sec/stdlib/unit` and
fixture vocabulary, with a test per entry. A bare token with no unambiguous
mapping is a migration diagnostic asking for `CustomEnum.Member`; the compiler
never invents a standard member or searches user enums by member name. The
migration is contextual to unit metadata and adds no keywords, implicit enum
conversions or case-insensitive enum lookup elsewhere. The formatter rewrites
legacy names only under a documented policy that preserves the resolved
meaning.

**§ 18(7)** **(6) `Name` and `Category`.** `Name` is the declaration identifier (not
`LongName`, `Symbol`, an import alias or an internal ID) and does not change
with the importing module. `Category` is the declared category, or
`UnitCategory.Other` when omitted; the `unit` declaration grammar and its
category tokens are unchanged. `<U>.Name` is the value member;
`<U>.Name(...)` still calls a unit function of that name if one is legally
declared, and resolution must keep the two forms apart rather than shadow
either.

**§ 18(8)** **(7) `UnitDimension`.** `UnitDimension` is a public, nominal, compiler-known,
opaque, immutable, copyable `sec/core` value type. Its complete Sec 0.1 public
surface is the read-only properties `AxisCount: uint` (number of non-zero
axes) and `IsDimensionless: bool` (the normalized axis set is empty), and the
operators `==` and `!=` on two `UnitDimension` operands
(`rules/foundations/operators.md`). There are no constructors, literals,
writable fields, setters, `Get...` methods, indexing, iteration, ordering,
arithmetic or implicit conversions, and no special `ToString`. It is not
defaultable, has no destructor or owned resource, may be stored in aggregates
and passed or returned by value, needs no heap allocation, and has no
guaranteed FFI layout.

**§ 18(9)** A dimension is a finite map from semantic axis identity to non-zero
mathematical integer exponent; multiplication adds and division subtracts
exponents and zero entries are erased, so spelling and iteration order are
irrelevant. `a == b` holds iff both maps have the same axis identities with the
same exponents; it is independent of unit name, category, Kind, scale, system,
transform, point/difference role and storage. Equal dimensions (energy and
torque) never make units interchangeable.

**§ 18(10)** The SI base axes (`length`, `mass`, `time`, `electric_current`,
`thermodynamic_temperature`, `amount_of_substance`, `luminous_intensity`) and
`information` have fixed compiler-known identities. A user or domain axis is
identified by its defining `ModuleIdentity` and declared name: two modules
using the same spelling create distinct axes, while one exported axis reached
through different import aliases stays one axis. Sema, module surfaces,
incremental facts and serialization compare resolved identities. No new axis
declaration syntax exists; `Dimension: [axis^exponent, ...]` keeps its form,
qualified axes must resolve against accessible metadata, each exponent is a
non-zero compile-time integer, duplicate resolved axes are rejected, and
exponent overflow is a deterministic diagnostic, never wrapping.

**§ 18(11)** Runtime equality must stay correct for parameters and aggregate fields. It may
use statically materialized descriptors or collision-free canonical IDs;
hash-only equality without collision checking and pointer identity without
guaranteed global interning are invalid. Equality across modules and separate
compilation is semantic and uses the selected `CompilationPlan`.

```sec
let length := <m>.Dimension
let sameLength := length == <km>.Dimension    // true
let count := <mps>.Dimension.AxisCount        // 2
let empty := <dB>.Dimension.IsDimensionless   // true

fn SameDimension(left: UnitDimension, right: UnitDimension) bool {
    return left == right
}
```

**§ 18(12)** **(8) Omitted `Dimension`.** The category defaults in "Compiler-known
defaults by category" apply. For a `physical` unit with no `Dimension:` the
dimension is unknown: that is an absence of knowledge, not a `UnitDimension`
value, not dimensionless, and not an `Option`; reading `<U>.Dimension` is a
source-positioned error. A declared `Dimension: []` (or an omitted one on a
`ratio` unit) is an ordinary dimensionless value with `AxisCount == 0`.

**§ 18(13)** **(9) Numeric members.** `Scale`, `Offset`, `LogBase` and `LogFactor` read as
`decimal`. `Reference` reads as `decimal` for a dimensionless reference and as
`decimal<V>` for a reference quantity in linear unit `V` (`Reference: 1`,
`Reference: 0.001<W>`); its concrete type is resolved statically and its unit
identity is kept. Omitted `Scale` of a linear unit is exactly `1` and omitted
`Offset` of a linear unit is `0`; an affine point unit must still declare
`Scale`, `Offset` and `Origin`, and reading a logarithmic unit's missing
`Scale` or `Offset` never fabricates linear semantics. The public
`Reference` read is a *projection*: the declared initializer may use a wider
typed carrier (for example `decimal128<W>(0.001)`), the exact normalized
reference is kept internally for conversion and is never replaced by the
projection, and a read whose accepted initializer the projection cannot
represent is diagnosed (§ 22.2(6)). A declared reference is a positive finite
linear quantity (§ 22.1(1)); a unit without `Reference` has no public value,
and reading it is a compile-time error. This does not add a member or change
the 16-member surface.

**§ 18(14)** The `decimal` read of `Scale` projects the exact rational to the nearest
representable `decimal`, breaking exact ties with `RoundingMode.NearestEven`.
It is one deterministic projection, independent of host, target, iteration
order and optimization flags, and is not a rounding permission for unit
conversion, the other numeric members or decimal arithmetic (decimal operator
result scale and division rounding are defined by MD-066 in
`rules/foundations/operators.md` "Decimal arithmetic"; the nearest
representable value ranges over the whole signed `int32` scale domain). The
approximate value never feeds back into exact unit
semantics. When an accepted value cannot be represented in its public type
under the governing numeric contract, the read or materialization fails with a
source-positioned diagnostic; the declaration is not altered.

**§ 18(15)** **(10) Defaults and diagnostics.** Defaults are typed immutable constants, not
optional, deferred or runtime-fetched values. Missing `LongName` or `Symbol`
is an error only on read; declarations without them stay valid. `LogBase`,
`LogFactor` and `Reference` have no defaults. A logarithmic declaration
missing `LogBase` or `LogFactor` is a declaration error even when nothing reads
it, and the two errors are reported independently; `Reference` may be omitted
only for a reference-free logarithmic ratio (§ 22.1(3)), and reading an absent
`Reference` is a compile-time error. `UnitOrigin.None` never satisfies a
required origin. Explicit malformed, mistyped, duplicate, unknown or
non-constant metadata is always diagnosed and never replaced by a default.
Metadata reads cannot be assigned, mutably addressed or set.

**§ 18(16)** **(11) Resolution.** The member name is resolved after the named unit; one of
the 16 names yields the field's typed constant, reused from the facts bound
during analysis rather than reparsed. Enum-typed members compare only with the
same nominal enum type. Compile-time and runtime uses give the same values,
and runtime functions may take `UnitDimension`, enum, `decimal` and
`decimal<V>` values without re-resolving the unit. The members are registered
through the compiler-known member registry
(`rules/compiler/compiler_known_members.md`, "Unit metadata members"), and
`UnitDimension` equality through ordinary operator resolution, not a user
operator. Unit metadata stays correct when a unit shares its spelling with an
ordinary type and when it is imported under a module alias.

---

## § 19 Transform model

**§ 19(1)** A unit's transform describes how its numeric coordinate relates to its canonical
quantity representation.

**§ 19(2)** Sec 0.1 defines these transform modes:

```text
linear
affine
logarithmic
```

**§ 19(3)** If `Transform` is omitted, it defaults to:

```text
linear
```

**§ 19(4)** Transform is independent of Category.

**§ 19(5)** A physical unit may be logarithmic.
A ratio unit may be logarithmic.
A physical unit may use an affine transform.

---

## § 20 Linear transform

**§ 20(1)** Linear units use `Scale`.

**§ 20(2)** Conceptually:

```text
canonical = value * Scale
```

**§ 20(3)** Example:

```sec
unit mm physical

impl <mm> {
    LongName: "Millimeter"
    Symbol: "mm"
    Kind: UnitKind.Length
    Dimension: [length^1]
    Scale: 1 / 1000
    System: UnitSystem.SI
}
```

**§ 20(4)** `Transform: UnitTransform.Linear` may be written explicitly but is normally
omitted.

---

## § 21 Affine transform

**§ 21(1)** Affine units use:

```text
Scale
Offset
```

**§ 21(2)** Conceptually:

```text
canonical = value * Scale + Offset
```

**§ 21(3)** An affine unit that represents a point must also define a compatible `Origin`.

**§ 21(4)** Affine conversion must not be reduced to scale-only arithmetic.

**§ 21(5)** The compiler must preserve the difference between point values and differences.

### § 21.1 Exact affine conversion

**§ 21.1(1)** *Exact affine mapping.* For source affine coordinate `a`, source metadata `S_s`, `O_s`, destination metadata `S_t`, `O_t`, and a common canonical point coordinate `c`:

```text
c = a * S_s + O_s
b = (c - O_t) / S_t
  = (a * S_s + O_s - O_t) / S_t
```

A source or destination with `UnitTransform.Linear` uses its linear formula (`O = 0` for coordinate mapping), **only** when point/difference roles and origin compatibility permit it. Intermediate arithmetic above denotes one exact mathematical expression, not mandatory physical storage operations.

**§ 21.1(2)** *Nonzero and signed Scale.* Affine `Scale` is any finite, nonzero compile-time real scale accepted by the unit metadata numeric contract. Negative values are valid and reverse coordinate direction; zero is invalid at declaration time. The implementation must correctly reverse interval endpoints and comparison/range proof ordering when `Scale < 0`. This extends § 17.7 without weakening point algebra.

**§ 21.1(3)** *Origin and point identity.* Matching dimensions and numerical scales alone do not establish that two point origins are compatible. `Origin` is a semantic datum and `Offset` a coordinate displacement; one must not be inferred from the other. A conversion that cannot establish compatible point origins at compile time is rejected unless a separately declared and validated explicit relationship supplies it. `UnitOrigin.None` is not evidence of compatibility.

**§ 21.1(4)** *Difference path.* The difference corresponding to an affine point uses the scale but **not** the point offset:

```text
difference_canonical = difference_source * S_s
difference_target = difference_canonical / S_t
```

A difference shall never gain or lose a point offset merely because it is represented using the same unit spelling as a point. The point algebra in § 23 remains unchanged. Two compatible points may be subtracted; two points may not be added.

**§ 21.1(5)** *Result errors.* A known invalid scale, inconsistent origin, or invalid unit relationship is a compile-time diagnostic. A mathematically valid conversion whose target carrier cannot represent the result follows §§ 29–30 and § 22.5 below; it is not silently clamped, wrapped, or rounded twice.

---

## § 22 Logarithmic transform

**§ 22(1)** A logarithmic unit uses transform metadata instead of pretending that ordinary
`Scale` alone describes its representation.

**§ 22(2)** Canonical metadata includes:

```text
Transform: UnitTransform.Logarithmic
LogBase
LogFactor
Reference
```

`LogBase` and `LogFactor` are always required. `Reference` is read as
*when present*: it is required for a referenced level and may be omitted only
for a reference-free logarithmic ratio, whose semantics are defined without a
fabricated default (§ 22.1(3)).

**§ 22(3)** Conceptually, a logarithmic value maps to a compatible positive linear quantity
(with `Reference`) or to a positive dimensionless ratio (without it) through
its declared base and factor. `LogFactor` multiplies the logarithm,
`l = LogFactor * log_LogBase(q / Reference)`; the equations are fixed in
§ 22.1(2) and § 22.1(3).

**§ 22(4)** A declared `Reference` must resolve to a compile-time linear quantity compatible
with the target linear quantity domain; its typing, dimension and Kind rules
are defined in § 22.2.

**§ 22(5)** For a dimensionless logarithmic ratio, a dimensionless reference such as `1`
is valid. Omitting `Reference` declares a reference-free ratio, which is not the
same declaration as `Reference: 1` (§ 22.1(3)).

**§ 22(6)** Example shape:

```sec
unit dB ratio

impl <dB> {
    LongName: "Decibel"
    Symbol: "dB"
    Dimension: []
    Kind: UnitKind.Ratio
    Transform: UnitTransform.Logarithmic
    LogBase: 10
    LogFactor: 10
    Reference: 1
    System: UnitSystem.Other
}
```

A reference-free logarithmic ratio omits `Reference`:

```sec
unit bel ratio

impl <bel> {
    LongName: "Bel"
    Symbol: "B"
    Dimension: []
    Kind: UnitKind.Ratio
    Transform: UnitTransform.Logarithmic
    LogBase: 10
    LogFactor: 1
    System: UnitSystem.Other
}
```

**§ 22(7)** Ordinary linear arithmetic must not be silently applied to logarithmic unit
values.

**§ 22(8)** Unless a specialized rule explicitly permits an operation, arithmetic on
logarithmic values must use explicit conversion to a compatible linear quantity
or an explicitly defined logarithmic operation.

**§ 22(9)** The affine and logarithmic conversion semantics of §§ 21.1 and 22.1–22.5 were
decided by MD-048 (2026-11-19,
`rules/corrections/applied/MD-048-units-normative-correction-2026-11-19-20261119.md`).
The source spelling of numeric-strategy selection, error-bound limits and target
preferences, processor floating-point state, tasks, threads and FFI are outside
this rulebook; §§ 22.5(8)–(10) fix only the semantics a unit conversion
consumes from them.

### § 22.1 Parameters and mappings

**§ 22.1(1)** *Parameters.* For a logarithmic unit define: source logarithmic coordinate `l`; logarithm base `B` (`LogBase`); logarithmic factor `F` (`LogFactor`); optional explicitly declared linear reference quantity `R` (`Reference`). `B` must be a positive finite real other than 1; `F` must be finite and nonzero; a declared `R` must be a positive finite compatible *linear* quantity. Invalid constant metadata is a declaration error.

**§ 22.1(2)** *Level with Reference.* If `Reference` is present, the corresponding linear quantity `q` is:

```text
q = R * B^(l / F)
l = F * log_B(q / R)
```

The inverse is defined for finite real `q > 0`, within compatible source/destination quantity domains. `q == 0` and `q < 0` have **no finite real inverse** under this model. A negative logarithmic coordinate `l` is entirely valid; it does not imply a negative `q`.

**§ 22.1(3)** *Ratio without Reference.* Without `Reference`, the unit denotes a *logarithmic ratio coordinate* and maps to a positive, dimensionless linear ratio `r`:

```text
r = B^(l / F)
l = F * log_B(r)
```

This is a *mathematical ratio mapping*, **not** an implicit metadata initializer `Reference: 1`. Omitted `Reference` and explicit `Reference: 1` remain distinguishable metadata and semantic declarations. The compiler may not invent a unit-dependent physical reference.

**§ 22.1(4)** *Base and factor signs.* `0 < B < 1` is permitted. A negative `F` is permitted. Both preserve invertibility of the logarithmic mapping; monotonic direction depends on `ln(B) / F`. Division by zero in `F`, base 1, nonpositive base, and nonpositive reference are declaration errors. No accidental `abs(q)` transformation is allowed for a negative underlying input.

**§ 22.1(5)** *Natural logarithm.* The semantics use the mathematical constant `B`, not a host approximation to it. An expression for `LogBase` must be supported by the existing compile-time constant rules. This correction introduces **no new literal, built-in `e`, symbolic irrational constant expression, or implicit approximation** solely to spell a natural base. When existing expression facilities cannot supply an exact intended base, the unit declaration cannot claim that exact base by writing a rounded substitute.

### § 22.2 Typed Reference and underlying quantity domain

**§ 22.2(1)** `Reference:` accepts an ordinary typed compile-time numeric quantity expression, including a carrier-qualified constructor. Sec introduces **no** `Reference[T]:` syntax.

```sec
unit dBm ratio

impl <dBm> {
    Dimension: []
    Kind: UnitKind.Ratio
    Transform: UnitTransform.Logarithmic
    LogBase: 10
    LogFactor: 10
    Reference: decimal128<W>(0.001)
}
```

**§ 22.2(2)** `Reference: 0.001<W>` is also valid; the ordinary default numeric carrier for a quantity literal is `decimal` where the unit has not specified another carrier. Explicit `decimal128<W>` selects the initializer's carrier, **not** the later result's carrier. Typed reference initializer expressions are not metadata-specific grammar; they use the normal Sec expression/type rules and must be evaluable at compile time.

**§ 22.2(3)** Analyze and retain separately: (a) the *logarithmic coordinate unit* (`dBm` may have `Dimension: []`, `Kind: UnitKind.Ratio`), and (b) the *linear reference domain* (`W` has its own physical dimension and Kind). The coordinate unit's dimensionless representation must not erase the referenced physical dimension. Two referenced logarithmic levels can convert via a fixed relationship only when their resolved linear reference domains are compatible; a log ratio without a reference does not thereby become a physical power level.

**§ 22.2(4)** Compatibility of references requires resolved unit identity/dimensional compatibility, compatible known physical Kind, compatible role (ordinary positive linear quantity, not an affine point), and a known exact canonical relationship. Different known Kinds may not be bridged by a guessed scale or a mere equality of dimensions. Explicit declared conversion functions and their existing authority remain available as specified in § 31.

**§ 22.2(5)** The compiler retains the reference's normalized mathematical value, source type, carrier, original unit identity, resolved dimension, Kind, and positive-domain proof. The metadata initializer **may be typed differently** from both the logarithmic coordinate and conversion result. Conversion arithmetic must not use an inexact public metadata projection in place of these semantic facts.

**§ 22.2(6)** *Public metadata reconciliation.* § 18 exposes `<U>.Reference` through its existing public projection (`decimal` or `decimal<V>`), whereas the declaration can have a wider initializer carrier (e.g. `decimal128<W>`). The public read is **not** the exact internal reference value. If the existing projection cannot represent an accepted initializer under § 18's numeric-read contract, the public read is diagnosed, rather than invalidating the unit declaration or silently changing conversion semantics. An absent `Reference` is a compile-time error **when read**, not a fabricated `1`; for a valid reference-free logarithmic ratio, omission alone is **not** a declaration error.

### § 22.3 Explicit conversion paths

**§ 22.3(1)** *Linear/affine to logarithmic.* Normalize the source's compatible physical *linear quantity* (or dimensionless ratio) to canonical value `q`, then evaluate the destination's inverse logarithmic mapping. A point cannot be silently used as a free quantity. Require `q > 0` before taking the logarithm; reject a conversion with an unsatisfied domain. The destination metadata determines the reference domain and logarithmic coordinate.

**§ 22.3(2)** *Logarithmic to linear/affine.* Apply the source forward mapping to the compatible positive canonical quantity or ratio, then convert to the destination linear representation. A conversion into a destination point still requires an independently valid point-origin relationship and must not be inferred from a physical matching dimension.

**§ 22.3(3)** *Logarithmic to logarithmic.* For two referenced *levels* with source `(B_s,F_s,R_s)` and destination `(B_t,F_t,R_t)`, assuming `R_s` and `R_t` are expressed in the **same exact canonical linear quantity**, the mathematical target coordinate is:

```text
l_t = F_t * [ ln(R_s / R_t) + (l_s / F_s) * ln(B_s) ] / ln(B_t)
```

This is exactly equivalent to `q = R_s * B_s^(l_s/F_s)` followed by `l_t = F_t * log_(B_t)(q/R_t)` for all finite real in-domain values. The implementation should compose the expression directly or use an equivalent stable method; it must **not** require materialization of a `q` which can overflow an intermediate carrier when the final `l_t` is finite and representable.

**§ 22.3(4)** *Ratio-to-ratio.* For two *reference-free* logarithmic ratios sharing a compatible underlying ratio domain:

```text
l_t = (F_t / F_s) * (ln(B_s) / ln(B_t)) * l_s
```

This simplification must preserve exact mathematical meaning and the chosen numerical policy. The compiler shall not mix referenced levels and reference-free ratios as if `Reference: 1` had been declared, unless an independently valid explicit conversion supplies the missing physical reference/domain relationship.

**§ 22.3(5)** *Example.* With `dBm` reference `0.001<W>` and `dBW` reference `1<W>`, both base 10 and factor 10, an in-domain source coordinate of `30 dBm` converts to `0 dBW` (exact mathematical result). A log-level conversion may be representable exactly even when a naive intermediate `pow()` is not; final representability decides success, not an incidental evaluation order.

**§ 22.3(6)** *Conversion resolution.* Constructor-style explicit conversion and carrier-qualified conversion follow §§ 30–32. Do not add an implicit log conversion merely because a numerical transform exists. The explicit destination conversion function remains authoritative when called (§ 31(6)). No ordinary addition/multiplication of logarithmic coordinates is introduced here; § 22(7)–(8) remains in force.

### § 22.4 Conversion-plan and proof invariants

**§ 22.4(1)** Analysis must construct a specialized transform plan preserving: source/target unit IDs and role; transform kinds; canonical dimension and Kind; origin compatibility; exact Scale/Offset facts; source/destination base/factor; reference presence and reference physical domains; normalized reference values; source/target numeric carriers; effective strategy; explicit rounding mode, if present; known domain and representability proofs; and compile-time/runtime error classification.

**§ 22.4(2)** A plan is rejected before lowering if source/target relationship or compile-time metadata is invalid. Do not silently turn an invalid or unresolved logarithmic plan into a scale-only plan; do not retain only source text for `Reference` as if it were a validated semantic constant.

**§ 22.4(3)** Lowering may algebraically fold and compose conversions and may use target-specific optimized operations, but cannot alter their unit semantics, cause multiple independently rounded intermediate conversions, or bypass errors/required checks. Source expression evaluation order and the rights of an explicitly called conversion function remain governed by the original rulebooks.

### § 22.5 Exactness, rounding, strategies and failure

**§ 22.5(1)** *Mathematical reference.* The mathematical result `x` is the real-number result of the *entire* valid unit transform expressed in the destination's coordinate system, before target-carrier rounding. Exact intermediate rational arithmetic is retained where applicable. Transcendental log/exp steps are specified by the exact mathematical functions; a host or target libm is not implicitly an exact oracle.

**§ 22.5(2)** *Strict.* `Strict` is the default. An implicit conversion requires exact representability and all usual implicit-unit conditions. An explicit conversion without rounding/approximation permission also requires exact representability. When a conversion is permitted an explicit `RoundingMode`, the returned representable result must be the mathematical value rounded **once at the final destination carrier** in the requested direction; all intermediate operations must be sufficiently accurate to prove that final result. A compiler may use arbitrary precision, algebraic proofs, or certified routines; it may not substitute a merely approximate `log()`/`exp()` and claim correctly rounded Strict semantics. If an implementation cannot establish the required result for a particular target/path, it may take a different conforming implementation or diagnose the unsupported guarantee; it may not silently weaken it.

**§ 22.5(3)** *One rounding.* In accord with MD-047, `RoundingMode` never means “round the source, round a linear intermediate, then round the destination.” Mathematical cancellations and exact conversions must remain eligible for exact final results (e.g. `30 dBm` to `0 dBW`). Any internal rounding is implementation detail whose combined effect must not change the externally required final result.

**§ 22.5(4)** *BoundedApproximation.* An explicitly selected bounded strategy admits an implementation only if its **delivered** finite numeric result `y` satisfies its stated bound against exact final target-coordinate `x`, inclusive of every internal approximation and the final carrier representation. It does not authorize unit or domain violations, NaN/infinity substitution, or undisclosed target-range failures. If the guarantee cannot be established, fall back to a conforming implementation; reject a proven-impossible constant requirement; otherwise report a checked precision failure on paths for which the implementation cannot establish the promise. The bounded strategy does not itself grant an arbitrary extra rounding at the conversion boundary.

**§ 22.5(5)** *Absolute/relative metric.* For nonnegative absolute error allowance `A` in the destination *difference* coordinate and nonnegative dimensionless relative allowance `R`, the combined rule is:

```text
x = exact mathematical destination coordinate
y = delivered destination coordinate
absolute_error = |y - x|
allowed_error = max(A, R * |x|)
accept iff absolute_error <= allowed_error
```

With an affine point, `A` is a difference (no offset); with a logarithmic level or ratio, `A` is an interval in the destination's **logarithmic coordinate**, not a physical linear power error. For standalone relative tolerance at `x = 0`, only exact zero is accepted unless an explicit absolute allowance is also present; no divide-by-zero evaluation is necessary. `A = 0` or `R = 0` demands the corresponding exact target-coordinate result.

**§ 22.5(6)** *ULP metric.* For a finite real exact coordinate `x`, ULP refers to the resolved **destination binary floating format** (not intermediate format and not metadata initializer carrier). For a finite nonrepresentable `x`, local ULP is the gap between its consecutive representable neighbors; for an exactly representable `x`, use the *smaller positive gap* to adjacent distinct finite values. At zero/subnormal magnitudes use the smallest positive subnormal step. Signed zero has zero numerical distance to zero but other signed-zero rules remain independent. NaN, infinity, and out-of-finite-range values do not satisfy a finite ULP bound. The format-parametric rule covers binary32/binary64 and future float16/bfloat16 **once supported**, including their actual exponent and significand parameters. This is a conservative precise boundary convention; the source syntax for ULP limits belongs to the common numeric-policy interface.

**§ 22.5(7)** *Multiple bounds.* The combined Absolute+Relative envelope in § 22.5(5) is normative. A ULP allowance independently specifies an eligible bound; when more than one independently specified metric is active for the same result, **each supplied independent metric must be satisfied** unless the common numeric-policy interface expressly defines a single combined form. This is not permission to silently sum separate error budgets.

**§ 22.5(8)** *FastMath.* `FastMath` is an explicit opt-in without a universal numerical error guarantee. It may select faster approximation strategies for eligible binary float unit conversions, but never silently bypasses transform/domain/Kind/range/named-type checks or changes the meanings of a separately supplied `RoundingMode`. Selecting `FastMath` alone does **not** assert absence of NaN/infinity and does **not** enable FTZ or DAZ. `nnan`, `ninf`, blanket LLVM `fast`, FTZ, and DAZ require their separate approved permissions or compiler proof. Do not silently reinterpret `decimal`, `decimal128`, or future exact `rational` using binary fast-math.

**§ 22.5(9)** *Active strategy.* For a unit conversion, the active policy is the nearest explicitly selected lexical-block policy, otherwise the function policy, otherwise the project default, otherwise `Strict`. Callees do not inherit strategy dynamically. A local `Strict` selection overrides a broader `FastMath` default. These are required semantic precedence rules. This rulebook ratifies **no source spelling** for strategy selection or error-bound limits: no parser may accept `@math(...)`, `absolute:`, `math = ...` or similar forms on the strength of this paragraph. The common numeric-policy rulebook owns that grammar and must specify it without changing the unit conversion contract.

**§ 22.5(10)** *Target selection.* The compiler normally selects a conforming conversion implementation automatically. An explicit `Allow` target preference may fall back to another conforming implementation, but must report unavailability and the chosen route with actionable advice. An unsatisfied explicit `Demand` is a compile-time diagnostic; a named target-feature demand (e.g. AVX2) requires that feature in the declared compilation target, not a runtime fallback. A named capability is not a demand to emit a particular instruction; exact instruction choice belongs to explicitly target-gated intrinsics, specified outside this unit rulebook. FTZ and DAZ are independent explicit preferences; neither is implicit in `FastMath` and neither bypasses a bounded-error promise.

**§ 22.5(11)** *Failure categories.* The compiler distinguishes:

| Situation | Constant/proven-invalid at compilation | Runtime-dependent checked conversion |
| --- | --- | --- |
| Invalid unit/Kind/origin relationship or invalid metadata | Compile-time error | Not dynamically repairable; compile-time error |
| Logarithm of nonpositive linear input / invalid logarithmic domain | Compile-time error | `ConversionError.InvalidDomain` (§ 22.5(12)) |
| Otherwise valid result outside destination carrier range | Compile-time error | `ConversionError.OutOfRange` |
| Result not exactly representable without a permitted rounding/approximation, or certified bound cannot be met | Compile-time error when provable | `ConversionError.PrecisionLoss` |
| Nonfinite floating input incompatible with conversion domain | Compile-time error when provable | Existing `ConversionError.NonFinite` where applicable; `InvalidDomain` for a finite but logarithmically invalid real input |

A conversion's required `try` behavior continues to follow § 46 and existing effect/failure analysis: a provably total conversion does not become fallible merely because a mode was specified.

**§ 22.5(12)** *Core error synchronization.* The public `ConversionError` union declared in `sec/core/error.sec` (`rules/types/types.md` § 25(11), `rules/types/contracts.md` "Public conversion and contract errors") contains the intrinsic variants `OutOfRange`, `InvalidScalar`, `PrecisionLoss`, `ScaleOverflow` and `NonFinite`, the contract variant `Contract(ContractError)`, and the variant `InvalidDomain`: a finite real input lies outside the mathematical domain of the conversion (for example, a logarithm of a nonpositive linear quantity). `InvalidDomain` extends that one union; no second conversion error family exists. `MathError.DomainError` remains the math-library error and is never substituted for the checked *conversion* error.

**§ 22.5(13)** *Precision versus measurement.* A sensor's measurement uncertainty is **not** the same as a conversion's approximation error tolerance. MD-048 measures only numeric conversion error in destination coordinates. The compiler shall not infer an allowable bound from the physical accuracy of a sensor or measurement.

---

## § 23 Point and difference semantics

**§ 23(1)** Some quantities represent points in a coordinate space rather than free
vectors/differences.

**§ 23(2)** Examples include:

- absolute temperature readings;
- timestamps;
- altitudes relative to a declared datum;
- other measurements with a meaningful origin.

**§ 23(3)** `Origin` marks the canonical origin used by a point quantity.

**§ 23(4)** A linear transform may still represent a point when `Origin` is present.
Therefore point semantics are not identical to affine transform semantics.

**§ 23(5)** Example concept:

```text
Kelvin
    Transform: UnitTransform.Linear
    Origin: UnitOrigin.AbsoluteZero

Celsius
    Transform: UnitTransform.Affine
    Origin: UnitOrigin.AbsoluteZero
```

**§ 23(6)** `Offset` defines the coordinate displacement; `Origin` defines the semantic
point space.

### § 23.1 Point algebra

**§ 23.1(1)** For compatible point `P` and difference `D` quantities:

```text
P - P -> D
P + D -> P
P - D -> P
D + D -> D
D - D -> D
```

**§ 23.1(2)** The following is invalid:

```text
P + P
```

**§ 23.1(3)** Multiplication and division of point quantities are invalid unless a specialized
rule explicitly defines their meaning.

**§ 23.1(4)** Comparisons between points require compatible dimension, Kind, origin, and a
valid conversion relationship.

### § 23.2 Difference result

**§ 23.2(1)** Subtracting two compatible points produces a difference quantity.

**§ 23.2(2)** For an affine unit, the offset cancels when producing the difference. The
difference uses scale semantics, not point-offset semantics.

**§ 23.2(3)** Sec 0.1 may infer an anonymous difference quantity.

**§ 23.2(4)** This rulebook does not introduce a general source syntax such as
`difference<Celsius>`.

**§ 23.2(5)** When a stable explicit type is required, code may use a separately named linear
difference unit or another compatible declared difference quantity.

**§ 23.2(6)** A future version may add dedicated ergonomic syntax for point/difference type
relationships without changing the semantic model defined here.

---

## § 24 Ratio semantics

**§ 24(1)** Ratios are mathematically dimensionless but semantically significant.

**§ 24(2)** A named ratio unit preserves its name, scale, and Kind.

**§ 24(3)** Example:

```sec
unit percent ratio

impl <percent> {
    LongName: "Percent"
    Symbol: "%"
    Dimension: []
    Kind: UnitKind.Ratio
    Scale: 1 / 100
    System: UnitSystem.Other
}
```

**§ 24(4)** When semantically valid, multiplication by a linear ratio acts dimensionally as
multiplication by a scalar while preserving the other operand's dimension and
Kind.

**§ 24(5)** The compiler must not erase a named ratio prematurely merely because its
normalized dimension is empty.

---

## § 25 Currency semantics

**§ 25(1)** Currencies are nominal and runtime relationships between different currencies
must never be invented by the compiler.

**§ 25(2)** Example:

```sec
unit EUR currency
unit SEK currency
```

**§ 25(3)** These remain different units.

**§ 25(4)** A value in `SEK` is not implicitly converted to `EUR` through an external or
current market rate.

### § 25.1 Derived currency expressions

**§ 25.1(1)** Structural currency expressions are valid:

```text
<EUR/s>
<SEK/EUR>
<EUR/SEK>
```

**§ 25.1(2)** They are not language errors.

**§ 25.1(3)** Because such expressions can easily be mistaken for compiler-known exchange
relationships, the compiler should emit a warning-class diagnostic by default
when an anonymous derived structural unit contains currency through
multiplication or division.

**§ 25.1(4)** The warning must not make otherwise valid code fail to compile under the normal
warning policy.

**§ 25.1(5)** Tooling may distinguish especially suspicious currency ratios from ordinary
currency-per-time rates, but both remain valid unit expressions.

### § 25.2 Runtime/configured currency conversion

**§ 25.2(1)** Sec supports an explicit factor-provided conversion form:

```sec
let eur := <EUR>(sek, factor)
```

**§ 25.2(2)** For a source quantity in `SEK` and a target `EUR`, `factor` must have compatible
unit algebra equivalent to:

```text
<EUR/SEK>
```

**§ 25.2(3)** The compiler validates:

```text
SEK * EUR/SEK -> EUR
```

**§ 25.2(4)** The compiler validates the unit relationship but does not validate or invent the
runtime market value of `factor`.

**§ 25.2(5)** The factor may be runtime or configured data.

**§ 25.2(6)** This two-argument factor form applies to linear factor-based conversions. It is
not sufficient for affine or logarithmic conversions unless their specialized
rules explicitly reduce to such a factor.

---

## § 26 Information semantics

**§ 26(1)** Information quantities use Category `information`.

**§ 26(2)** Example:

```sec
unit KiB uint information

impl <KiB> {
    LongName: "Kibibyte"
    Symbol: "KiB"
    Kind: UnitKind.InformationAmount
    Dimension: [information^1]
    Scale: 8192
    System: UnitSystem.IEC
}
```

**§ 26(3)** A structural rate is valid:

```text
<KiB/s>
```

**§ 26(4)** The result combines information amount with time dimension.

**§ 26(5)** The names `bit` and `byte` remain unavailable for user unit declarations because
they already have compiler-known language meanings.

---

## § 27 Arithmetic

**§ 27(1)** Unit-bearing arithmetic is validated after ordinary numeric operator validity.

**§ 27(2)** The unit system does not make an otherwise invalid numeric operation valid.

### § 27.1 Addition and subtraction

**§ 27.1(1)** Addition and subtraction require compatible quantity semantics.

**§ 27.1(2)** The compiler must consider:

- dimension;
- named identity or valid conversion relationship;
- known Kind;
- transform;
- point/difference role;
- numeric carrier exactness.

**§ 27.1(3)** Compatible linear units of the same known Kind may use an exact fixed conversion
path when the language context permits it.

**§ 27.1(4)** Different known Kinds are not implicitly combined merely because dimensions
match.

**§ 27.1(5)** Point arithmetic follows the point rules rather than ordinary scalar addition.

**§ 27.1(6)** Logarithmic arithmetic follows specialized logarithmic rules and must not fall
through to linear arithmetic.

### § 27.2 Multiplication and division

**§ 27.2(1)** For ordinary linear quantities, multiplication and division combine structural
unit expressions by adding or subtracting dimension exponents.

**§ 27.2(2)** The result normally has structural unit identity.

**§ 27.2(3)** The compiler must not invent a named result or Kind when several semantic
interpretations are possible.

**§ 27.2(4)** Target context may validate the result against a named target.

**§ 27.2(5)** Examples:

```text
<m> / <s>       -> <m/s>
<KiB> / <s>     -> <KiB/s>
<Packet> / <s>  -> <Packet/s>
```

**§ 27.2(6)** Point operands and logarithmic operands are restricted as defined by their
specialized rules.

### § 27.3 Remainder

**§ 27.3(1)** Remainder requires compatible unit-bearing numeric operands and preserves the
left operand's unit semantics when the underlying numeric remainder operation is
valid.

### § 27.4 Comparison

**§ 27.4(1)** Equality and ordering require compatible quantity semantics and a valid exact or
explicitly permitted conversion path.

**§ 27.4(2)** The compiler must not compare different currencies by inventing an exchange
rate.

---

## § 28 Exact fixed conversions

**§ 28(1)** A fixed conversion may be compiler-known when all of the following hold:

- source and target dimensions are compatible;
- source and target point/difference roles are compatible;
- known Kinds are compatible;
- the transform relationship is completely known;
- the conversion is representable without hidden loss in the chosen numeric
  carrier;
- the language context permits an implicit fixed conversion.

**§ 28(2)** Example candidates include metric prefix changes such as `m` and `mm`.

**§ 28(3)** A fixed relationship does not imply implicit conversion when Kinds differ.

**§ 28(4)** For example, `Hz` and `rpm` may have a fixed scale relationship but different
Kinds. Their conversion remains explicit.

**§ 28(5)** *Decimal representation of an implicit fixed conversion (owner decision
2026-12-14).* An implicit fixed conversion of a `decimal` or `decimal128` carrier
is defined as `value * factor + offset` written with the decimal operators: the
exact product by the finite decimal factor takes the multiplication's preferred
scale (the sum of the operand scales) and the offset is added with the addition's
scale rule (the larger scale); a zero offset adds nothing. A coefficient that does
not fit at any exact scale fails exactly like that arithmetic would (precision
exhaustion), so `1.5` m converts to `1500.0` mm (scale 1) and `1500` mm to `1.500` m
(scale 3).

---

## § 29 No hidden precision loss

**§ 29(1)** The compiler must not silently round, truncate, overflow, or otherwise lose
numeric information merely to make a unit conversion fit a target carrier.

**§ 29(2)** If an otherwise valid unit conversion is not exactly representable in the target
numeric carrier, implicit conversion is not permitted.

**§ 29(3)** The programmer must choose one of:

- a more suitable numeric carrier;
- an explicit numeric conversion;
- an explicit rounding policy (see "Explicit rounding");
- another explicitly defined conversion operation.

**§ 29(4)** Unit compatibility and numeric representability are both required.

---

## § 30 Explicit rounding

**§ 30(1)** Decided by MD-047 (2026-10-13,
`rules/corrections/applied/md040-md046-md047-md056-units-register-bits-rounding-correction-20261013.md`
§ 5).

**§ 30(2)** No unit or numeric conversion silently rounds, truncates, overflows or loses
precision. A program may request one explicit rounding mode as an additional
argument of the ordinary typed numeric or unit conversion; there is no new
keyword or rounding operator:

```sec
let speed: decimal<rpm> := 100
let hz := try uint16<Hz>(speed, RoundingMode.Ceil)
let low := int8(value, RoundingMode.Floor)
```

**§ 30(3)** The argument is a case of the one core `RoundingMode` enum
(`rules/library/core-library.md` § 10.3). Rounding cannot manufacture unit
compatibility: the conversion must still satisfy every type, dimension, Kind,
range and named-type rule, and units with different Kinds still need a
declared conversion.

**§ 30(4)** Rounding happens exactly once, after the exact mathematical unit transform
(scale and, where defined, offset), to a value representable in the target
carrier. No intermediate value is rounded and then transformed again.
Affine and logarithmic transforms follow § 21.1 and § 22.5: the complete
transform, including any `pow` or `log` step, is one exact mathematical
expression rounded once at the final destination carrier; no intermediate
`pow`/`log` result is rounded.

A decimal target with a fixed scale (`decimal scale N`) rounds once, directly to
the scale of the target. The other contracts of the type are checked afterwards,
on the rounded value (owner decision 2026-12-28):

```sec
type Price decimal scale 2 range 0..1000

let price := try Price(value, RoundingMode.NearestEven)
```

| Mode | 1.6 | -1.6 | Halfway 2.5 | Halfway -2.5 |
|---|---:|---:|---:|---:|
| `NearestEven` | 2 | -2 | 2 | -2 |
| `NearestAwayFromZero` | 2 | -2 | 3 | -3 |
| `TowardZero` | 1 | -1 | 2 | -2 |
| `AwayFromZero` | 2 | -2 | 3 | -3 |
| `Ceil` | 2 | -1 | 3 | -2 |
| `Floor` | 1 | -2 | 2 | -3 |

**§ 30(5)** Without a mode, an exact representable conversion succeeds; a statically known
inexact or out-of-range conversion is a compile-time error, and a dynamic
checked conversion uses `ConversionError`. With a mode, the chosen loss of the
fractional part is permitted, but no other error is: a known out-of-range
result is a compile-time error and a dynamic one fails with
`ConversionError.OutOfRange`. `try` is required exactly when the conversion
remains fallible — not merely because a rounding mode is written; a proven
constant or bounded integer source needs none. Failures use the core
`ConversionError` (`PrecisionLoss`, `OutOfRange`); there is no `RoundingError`.
`duration(q, mode)` follows the same model (`rules/types/temporal.md` § 5.6).

*Implementation note (2026-12-14).* A `decimal` or `decimal128` runtime source
lowers to one Semantic IR `decimal.to-integer` operation and one Sec dialect
`sec.decimal.to_integer` (attribute `mode`, failures `["OutOfRange"]`). The
exact coefficient is rounded once to an integral value by the mode and the
range check runs on that value; there is no intermediate float or second
rounding. A binary-float source uses `float.round` followed by the checked
numeric conversion. With a unit scale or offset, or a quantity source or
target, an integer or decimal source lowers to one `unit.to-integer`
(`sec.unit.to_integer`) that rounds the exact rational `value * factor +
offset` once by the mode. A decimal or binary-float target, and a binary-float
source with a unit, lower to one `unit.round` (`sec.unit.round`) with the same
exact value and one rounding. A decimal target keeps an exact value at the scale
nearest its source scale and otherwise takes the finest scale that fits
(`rules/foundations/operators.md` § 27.2(2)–(3)); a lost whole-number digit is
`OutOfRange`. NaN and the infinities keep their category in a binary-float target
and fail with `NonFinite` in any other. A fixed-scale decimal target
(`decimal scale N`) uses the same operation with the attribute `fixed_scale`: the
exact value times 10^N is rounded once to the integer coefficient. A constant
through a logarithm or exponential takes the same targets: an irrational result is
enclosed until both ends round to the same value of the target.

*Implementation note (2026-12-26).* A conversion without a mode has one plan
with the exact transform. An integer target uses `unit.to-integer` with the
rounding kind `exact`; a decimal target converts its carrier and then applies
`value * factor + offset` as in § 28(5), or uses `unit.round` with the kind
`exact` when the factor has no finite decimal or a binary float takes part. A logarithmic pair whose base and
reference ratios have rational logarithms is such an affine transform (`dBm` to
`dBW` is `x - 30`). Other logarithmic conversions are evaluated at compile time
for a constant; for a run-time value they are a named boundary.

---

## § 31 Explicit unit conversion functions

**§ 31(1)** A unit may define explicit conversion functions in its `impl <Unit>` block.

**§ 31(2)** A conversion function whose name equals the target unit participates in
constructor-style conversion resolution and is called `<Unit>(value)`
(MD-040). Other unit functions are called `<Unit>.Name(...)`.

**§ 31(3)** Example:

```sec
unit Hz physical
unit rpm physical

impl <Hz> {
    Kind: UnitKind.Frequency
    Dimension: [time^-1]
    Scale: 1
    System: UnitSystem.SI
}

impl <rpm> {
    Kind: UnitKind.RotationalFrequency
    Dimension: [time^-1]
    Scale: 1 / 60
    System: UnitSystem.Other

    fn rpm(hz: <Hz>) <rpm> {
        return decimal<rpm>(hz)
    }
}
```

`decimal<rpm>(hz)` converts the unit (§ 30), so the body must not also scale the
number by hand. A body that computes the factor itself stays inside the unit
system, for example `energy / decimal<J/Wh>(3600m)`, whose result already has the
target unit. Owner decision (2026-12-28).

**§ 31(4)** The exact body may use ordinary explicit numeric/unit conversion syntax as
permitted by the type and conversion rules.

**§ 31(5)** Conversion-function rules:

- the conversion is explicit at the call site;
- the function name equals the target unit declaration name;
- the result uses the target unit;
- overloads are resolved by the source quantity type;
- duplicate conversions from the same source type are invalid;
- source and target dimensional relationship must be valid;
- crossing a known Kind boundary is allowed only because the conversion is
  explicit and validated;
- assignment alone must not silently call a user-defined conversion function.

**§ 31(6)** An explicitly called conversion function is authoritative for that call even if
a fixed scale path also exists.

---

## § 32 Constructor-style unit conversion

**§ 32(1)** Unit conversion and numeric construction may appear call-shaped.

**§ 32(2)** Examples include:

```sec
let exact: decimal<m> := decimal<m>(value)
let eur := <EUR>(sek, factor)
```

**§ 32(3)** A unit conversion or factor-provided conversion is always written with the
qualified unit reference `<Unit>(...)` (MD-040); `decimal<m>(value)` remains a
carrier-qualified conversion.

**§ 32(4)** Sema resolves whether the call is:

- numeric carrier conversion;
- unit conversion;
- explicit unit conversion function;
- factor-provided unit conversion;
- another valid callable form.

**§ 32(5)** The parser must preserve enough information for semantic resolution and must not
infer conversion semantics from spelling alone.

---

## § 33 Unit identity and named types

**§ 33(1)** A unit and a named type are related but distinct concepts.

**§ 33(2)** A unit supplies semantic quantity identity.
A named type may add independent nominal identity and contracts.

**§ 33(3)** Example:

```sec
type Distance decimal<m>
type Altitude decimal<m>
```

**§ 33(4)** `Distance` and `Altitude` are different named types even though both use the same
numeric carrier and unit.

**§ 33(5)** Named type identity continues to follow the normal named-type rules.

**§ 33(6)** Unit compatibility does not erase named type identity.

---

## § 34 Contracts on unit-bearing named types

**§ 34(1)** A unit-bearing named type may use contracts when the contract is valid for its
numeric carrier and quantity semantics.

**§ 34(2)** Example:

```sec
type PositiveDistance decimal<m> range 0..
```

**§ 34(3)** Contracts belong to the named type, not to the unit declaration itself unless a
separate unit metadata rule explicitly defines a unit invariant.

**§ 34(4)** Unit conversion must not bypass named-type contracts.

---

## § 35 Structural result selection

**§ 35(1)** When multiplication or division produces a structural unit result, the compiler
must preserve that structural result unless target context or another explicit
rule identifies a named target.

**§ 35(2)** If several named units share compatible dimension and scale, the compiler must
not pick one arbitrarily.

**§ 35(3)** This is especially important where different Kinds share one dimension.

**§ 35(4)** Example:

```text
<N*m>
```

**§ 35(5)** must not become energy or torque without semantic context.

---

## § 36 Evaluation order

**§ 36(1)** Unit checking must not change Sec expression evaluation order.

**§ 36(2)** Conversions that require runtime computation are ordinary evaluated operations
at their source position.

**§ 36(3)** Compile-time unit metadata checks do not create hidden source-visible evaluation.

---

## § 37 Diagnostics

**§ 37(1)** Unit diagnostics must distinguish at least:

- unknown unit;
- invalid unit expression;
- incompatible dimension;
- incompatible known Kind;
- incompatible point/difference role;
- incompatible origin;
- invalid affine operation;
- invalid logarithmic operation;
- invalid transform metadata;
- invalid dimension metadata;
- impossible or lossy implicit conversion;
- missing explicit runtime/configured conversion;
- deprecated or obsolete unit use;
- anonymous derived currency warning.

**§ 37(2)** A diagnostic should report both the numeric type and unit semantics when that
information helps explain the error.

**§ 37(3)** Example shape:

```text
cannot implicitly convert frequency Hz to rotational_frequency rpm
help: use an explicit unit conversion
```

**§ 37(4)** Warnings must remain warnings unless project diagnostic policy promotes them.

**§ 37(5)** In particular, `<EUR/s>` and `<SEK/EUR>` are valid expressions and must not be
rejected merely because currency participates in structural algebra.

**§ 37(6)** A diagnostic for an affine or logarithmic conversion identifies the source and
destination units, the failing condition, the relevant `Reference` dimension and
Kind, any demanded target feature, whether the invalid value was known at compile
time, and a viable correction: provide an explicit reference, use a compatible
unit, choose a representable carrier, supply a valid rounding mode, or relax a
nonessential explicit hardware preference. A compatible, supported logarithmic
relationship is never reported with the generic text "requires a specialized
conversion operation".

---

## § 38 LSP requirements

**§ 38(1)** The LSP must consume unit facts produced by the compiler rather than implement a
second independent unit algebra.

**§ 38(2)** Hover and related semantic information should expose, when known:

```text
unit name
symbol
numeric carrier
default numeric representation
category
dimension
kind
system
transform
scale
offset
origin
logarithmic metadata
canonical structural form
point or difference role
conversion exactness
```

**§ 38(3)** The LSP should surface unit warnings while editing, including derived currency
warnings and deprecated/obsolete unit use.

**§ 38(4)** For an incompatible operation, tooling should show the semantic reason, not only
the underlying numeric type mismatch.

**§ 38(5)** Hover on a metadata read shows the concrete result type from "Unit metadata
value types", including a user enum type for custom `Kind`, `System` or
`Origin`, never a generic enum or `any`. Completion on a `UnitDimension`
offers exactly `AxisCount` and `IsDimensionless`. A missing-metadata
diagnostic explains how to declare or correct the value.

---

## § 39 Formatter requirements

**§ 39(1)** Canonical unit declaration metadata spelling is PascalCase.

**§ 39(2)** Canonical dimension syntax uses `^` integer exponents:

```text
[length^1, time^-1]
```

**§ 39(3)** Canonical structural unit expressions use compact operator spacing:

```text
<kg*m/s^2>
```

**§ 39(4)** The formatter must not:

- replace `<m/s>` with `<mps>`;
- replace a named unit with a structural expression;
- reorder factors merely to match the compiler's internal canonical form;
- change unit identity;
- invent a conversion;
- rewrite exact written numeric metadata such as `Scale: 1 / 60`;
- rename `BaseUnit` or emit `IsBaseunit`.

**§ 39(5)** The formatter recognizes typed metadata values such as `UnitKind.Energy` and
legacy bare names in unit metadata, stays idempotent, and rewrites a legacy
name only under the documented migration policy ("Unit metadata value types"
(5)).

**§ 39(6)** Semantic canonicalization belongs to the compiler, not source rewriting.

---

## § 40 Compiler semantic representation

**§ 40(1)** The compiler must preserve sufficient information to distinguish:

- the numeric carrier;
- named versus structural unit identity;
- source named factors;
- normalized structural dimension;
- category provenance;
- known or unknown Kind;
- System;
- transform mode;
- Scale;
- Offset;
- Origin;
- LogBase;
- LogFactor;
- Reference;
- point/difference role;
- conversion plan and exactness.

**§ 40(2)** The compiler must not reduce all unit-bearing quantities to only a dimension
vector.

**§ 40(3)** Doing so would lose distinctions such as energy versus torque and Hz versus rpm.

**§ 40(4)** An affine or logarithmic conversion plan retains the facts enumerated in
§ 22.4(1), including `Reference` presence versus omission, its normalized exact
value, source type, carrier, unit identity, dimension and Kind, and the effective
numeric strategy. The public `decimal` projection and source text never serve as
plan identity.

---

## § 41 Semantic IR and lowering

**§ 41(1)** Semantic IR must retain resolved unit semantics until unit-sensitive operations
have been made explicit.

**§ 41(2)** A conversion inserted or required by Sema must be represented explicitly enough
for later verification and lowering.

**§ 41(3)** After all semantic unit behavior has been lowered into explicit numeric
operations, runtime checks, or conversion calls, backend IR may erase unit
metadata that no longer affects runtime behavior.

**§ 41(4)** LLVM or target code must never be asked to rediscover source-language units from
numeric representation.

**§ 41(5)** For metadata reads, Semantic IR keeps the resolved member, the unit
declaration, the concrete enum identity, the normalized dimension and whether
a numeric value is exact or the projected `decimal` read. Lowering may fold or
materialize read-only constants only after legality, precision and identity
checks are discharged. Sec MLIR and target lowering support `UnitDimension`
values and both equality predicates when they escape compile-time evaluation,
with a finite static representation and no heap allocation or mutable global
registry. A path that cannot lower them fails with
`[unsupported-lowering]`, never by discarding metadata.

**§ 41(6)** Affine and logarithmic conversion plans lower under § 22.4(3) and § 22.5: exact
affine composition and logarithmic transforms are not forced through premature
floating intermediates and never produce two final roundings. A target may use
platform-specific instructions or certified numerical libraries only within the
Strict contract, any bounded-result guarantee and the explicit `FastMath`
permissions of the selected strategy.

---

## § 42 Standard-library unit catalog

**§ 42(1)** Standard-library units should declare complete metadata appropriate to their
category.

**§ 42(2)** For ordinary linear physical units, the catalog should normally provide:

```text
LongName
Symbol
BaseUnit
Status
Dimension
Kind
Scale
System
```

**§ 42(3)** `Transform: linear` may be omitted because linear is the default.

**§ 42(4)** Existing units that do not yet declare `Kind` remain syntactically valid, but the
catalog should add Kind where it materially improves semantic safety, especially
for units sharing one dimension with different meanings.

**§ 42(5)** Affine and logarithmic units require their additional transform metadata before
they are considered semantically complete.

---

## § 43 Compiler-known defaults by category

**§ 43(1)** The compiler may synthesize only these safe defaults:

```text
no explicit numeric representation
    -> decimal

no explicit category
    -> other

ratio with no Dimension
    -> []

information with no Dimension
    -> [information^1]

currency with no Dimension
    -> unique currency axis derived from named unit identity

other with no Dimension
    -> unique semantic axis derived from named unit identity

no Transform
    -> UnitTransform.Linear

no Status
    -> UnitStatus.Active

no Kind
    -> UnitKind.Unknown

no System
    -> UnitSystem.Unspecified

no Origin
    -> UnitOrigin.None (observable only; never satisfies a required origin)

no BaseUnit
    -> false

no Scale on a linear unit
    -> 1

no Offset on a linear unit
    -> 0
```

**§ 43(2)** The compiler must not synthesize:

- a Kind from dimension alone;
- an exchange rate;
- an affine offset;
- a logarithmic reference;
- an origin;
- a named result from an ambiguous structural expression.

---

## § 44 Validation of metadata

**§ 44(1)** The compiler must validate unit metadata before using it for algebra.

**§ 44(2)** At minimum:

- `Scale` is non-zero for linear units (negative is valid; MD-062);
- enum-backed metadata names a member of the field's permitted enum (core
  `UnitTransform`, `UnitStatus`; any declared enum for `Kind`, `System`,
  `Origin`), or a legacy name in the migration table;
- no metadata key is defined twice and `Name:`/`Category:` are not declared;
- Dimension exponents are non-zero compile-time integers;
- duplicate Dimension axes are rejected;
- `Transform` is one of the compiler-known transform modes;
- affine point units provide required offset/origin information and a finite
  non-zero `Scale` (negative is valid; § 21.1(2));
- logarithmic units provide `LogBase` (positive, finite, not 1) and `LogFactor`
  (finite, non-zero); a declared `Reference` is a positive finite linear
  compile-time quantity, required for a referenced level and omitted only for a
  reference-free ratio (§ 22.1);
- metadata expressions are compile-time values where the field requires that;
- a declared `Reference` is compatible with the logarithmic quantity domain
  (§ 22.2);
- `BaseUnit` declarations do not create contradictory canonical units within one
  catalog domain;
- unit identifiers do not collide with compiler-known reserved names;
- default numeric representations are valid numeric carriers.

**§ 44(3)** Invalid metadata is a compile-time error.

---

## § 45 Explicit versus implicit conversion policy

**§ 45(1)** Sec distinguishes four important cases.

### § 45.1 Same named unit

**§ 45.1(1)** No unit conversion is required. Numeric carrier conversion may still be needed.

### § 45.2 Different named units with fixed exact compatible relationship

**§ 45.2(1)** An implicit conversion is permitted only when:

- the language context permits it;
- known Kinds are compatible;
- point/difference semantics are compatible;
- conversion is exact in the destination carrier;
- no runtime/configured factor is required.

**§ 45.2(2)** Otherwise conversion must be explicit.

### § 45.3 Different known Kinds

**§ 45.3(1)** Conversion is explicit even if dimension and fixed scale relationship are known.

### § 45.4 Runtime/configured relationship

**§ 45.4(1)** Conversion is explicit and must receive or call the relationship explicitly.

**§ 45.4(2)** Currency conversion is the primary example:

```sec
let eur := <EUR>(sek, factor)
```

---

## § 46 Interaction with `try`

**§ 46(1)** Unit conversion itself is not automatically fallible merely because it changes
units.

**§ 46(2)** If a conversion operation can fail because of:

- numeric overflow;
- explicit checked rounding policy;
- runtime lookup;
- external conversion service;
- another fallible implementation detail;

**§ 46(3)** that operation must expose ordinary Sec `Result` semantics and use `try` like any
other fallible operation.

**§ 46(4)** The unit system must not hide such failure.

---

## § 47 Interaction with registers and FFI

**§ 47(1)** Units may describe the semantic meaning of numeric hardware or foreign values.

**§ 47(2)** A unit annotation does not change ABI representation by itself.

**§ 47(3)** Register field width, FFI ABI type, and unit semantics remain separate.

**§ 47(4)** Decided by MD-046 (2026-10-13,
`rules/corrections/applied/md040-md046-md047-md056-units-register-bits-rounding-correction-20261013.md`
§ 4); `rules/declarations/registers.md` § 12 owns the field rules:

- A field `bit[N]<U>` occupies N register bits and carries the unit `<U>`.
  Reading it gives the smallest unsigned carrier of N bits with the unit
  preserved (`bit[12]<rpm>` reads as `uint16<rpm>`) and the field range
  `0..2^N-1`.
- A write proves both the unit identity and the N-bit range. It is never
  truncated and never becomes fallible; an unknown or wider value is narrowed
  explicitly first.
- `bit[N](value)` never inherits a unit. The optional suffix
  `bit[N](value)<U>` gives the result the unit `U`: it labels a unitless raw
  value (the programmer's assertion at the hardware boundary), or keeps a
  unit-bearing source's own unit. It never changes a unit — `bit[12](speed)<Hz>`
  with `speed` in rpm is an error; `<Hz>(speed)` is the conversion. No scale,
  offset, logarithm or rounding is applied.

```sec
let raw: uint16 := 0x1ABC
let frequency: uint16<rpm> := ReadSpeed()

let plain := bit[12](raw)               // uint16; unitless
let speed := bit[12](raw)<rpm>          // uint16<rpm>
let bare := bit[12](frequency)          // uint16; unit explicitly discarded
let retained := bit[12](frequency)<rpm> // uint16<rpm>
let invalid := bit[12](frequency)<Hz>   // error: unit change without conversion
```

**§ 47(5)** FFI metadata or wrappers may use units to validate arguments and results, but a
foreign ABI does not gain hidden runtime unit metadata.

**§ 47(6)** Runtime/configured conversion relationships must remain explicit at the Sec
boundary.

---

## § 48 Future unit-polymorphic generics

**§ 48(1)** Sec 0.1 does not define generic parameters over units.

**§ 48(2)** A future design may support concepts such as:

```sec
fn Add[U](a: decimal<U>, b: decimal<U>) decimal<U> {
    return a + b
}
```

**§ 48(3)** This example is conceptual future syntax, not Sec 0.1 syntax.

**§ 48(4)** Current generic parameters are type parameters. Unit parameters require a
separate design.

**§ 48(5)** The Sec 0.1 unit model must preserve unit identity independently from numeric
carrier so that future unit polymorphism can be added without redesigning the
basic quantity model.

---

## § 49 Non-goals for Sec 0.1

**§ 49(1)** This rulebook does not define:

- arbitrary user-defined unit categories;
- arbitrary user-defined transform modes;
- unit generic parameters;
- automatic market exchange-rate discovery;
- hidden network/configuration lookup for conversion;
- general source syntax for anonymous difference types;
- automatic semantic Kind inference from dimension alone;
- runtime reflection that requires every numeric value to carry unit metadata.

**§ 49(2)** These may be extended by later rulebooks only when they preserve the safety model
defined here.

---

## § 50 Summary of invariants

**§ 50(1)** The following rules are normative:

1. A unit is semantic identity and is not inherently bound to one numeric type.
2. A unit-bearing quantity combines a numeric carrier with unit semantics.
3. Named units and structural unit expressions are distinct.
4. Dimension alone does not prove semantic compatibility.
5. Known Kind protects quantities with equal dimensions but different meaning.
6. The compiler does not invent Kind, exchange rates, origins, offsets, or
   logarithmic references.
7. Currency-derived structural expressions are legal and warning-worthy, not
   language errors merely because they contain currency.
8. Runtime/configured conversions are explicit.
9. Point and difference quantities obey affine-space algebra.
10. Logarithmic values do not silently use ordinary linear arithmetic.
11. Named dimensionless ratios retain semantic identity.
12. Unit conversion must never hide rounding, truncation, or other precision
    loss.
13. Compiler and LSP use one shared semantic unit model.
14. Unit metadata may be erased only after all semantic consequences have been
    made explicit in lowering.

## Amendment MD-150 (2026-11-28)

Integrated from `rules/corrections/applied/md150-float-core-members-correction-20261125-20261128.md`. Float core members on a unit-bearing quantity operate on its coordinate in the current declared unit and keep carrier and unit: no normalization, prefix or magnitude change and no hidden conversion (`rules/library/core-library.md` § 9.4(3)). `Min`, `Max` and `Clamp` require arguments of exactly the receiver's unit identity; the member's exact-type rule takes precedence over otherwise permitted implicit unit conversions (§ 9.4(5)). `T.Unit` is `Some` of the declared unit's identity text or `None`, distinct from `<U>.Symbol` (§ 9.4(7)). Unit-kind, point/difference, domain and transform rules are not bypassed by member inheritance.
