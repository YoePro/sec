# Type Contracts

- **Status:** Normative
- **Created:** 2026-08-13
- **Last updated:** 2027-01-01 (§§ 5(3)–(5), 12, 17 checked partial writes, projected borrows and aggregate membership); 2026-12-23 (§ 12(3): arithmetic failure in `ContractError`); 2026-12-22 (§ 12(4): untried named-string conversion); 2026-11-28 (Amendment MD-150 constrained float getters and constants); 2026-11-19 (`ConversionError.InvalidDomain`, MD-048); 2026-11-18 (MD-131: panicking and fallible assignment forms); 2026-11-08 (stable chapter, subsection, and paragraph numbering); 2026-10-09
- **Document revision:** 2.2
- **Sec language version:** 0.1
- **Canonical path:** `rules/types/contracts.md`
- **Repository baseline reviewed:** `50655d3bc5d2e2596935dc5609cb1db1387e0cec`
- **Implementation governance:** `governance/types.yaml`
- **Replaces:** `rules/types/variable-contracts.txt`

---

## § 1 Scope and governance

**§ 1(1)** This is the canonical Sec rulebook for type contracts. Its canonical filename is
`contracts.md`; the obsolete variable-contract rulebook is no longer canonical.

**§ 1(2)** Contracts belong only to named types. They do not attach to variables, mutable
or immutable bindings, ordinary struct fields, or individual storage locations.

**§ 1(3)** Implementation progress is tracked by `frontend.type-contracts-v2` in
[`governance/types.yaml`](../../governance/types.yaml).

**§ 1(4)** Static proof of a local contract fact is not by itself a required CTE context.
The contract and default positions listed in "Compile-time-required contract
positions" are explicitly classified as `SemanticCompileTimeRequiredContext`s.
Otherwise canonical runtime contract behavior remains when the value is not
statically established.

## § 2 Core rule

**§ 2(1)** A contract restricts the valid semantic values of a named type:

```sec
type Percentage int range 0..100
type Role string in ["admin", "user", "guest"]
type FiniteTemperature float finite
```

**§ 2(2)** Use those types at storage sites:

```sec
let mut percentage: Percentage := 50
let mut role: Role := "user"
let mut temperature: FiniteTemperature := 20.0
```

**§ 2(3)** These obsolete variable-level forms are invalid:

```sec
let mut percentage: int range 0..100 := 50
let mut role: string in ["admin", "user", "guest"] := "user"
let mut temperature: float finite := 20.0
```

**§ 2(4)** Ordinary struct fields use named constrained types:

```sec
type Age int range 0..130

type User struct {
    age: Age,
}
```

**§ 2(5)** Inline field contracts are not Sec 0.1 syntax. They are recognized legacy
syntax and receive a focused migration diagnostic; because a correction would
have to choose a new named type, no automatic rewrite applies
(`rules/foundations/grammar.md`; `rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md` § 4).

## § 3 Compile-time-required contract positions

**§ 3(1)** Contract arguments and explicit defaults are ordinary Sec `Expression` syntax;
Sec 0.1 has no separate restricted constant language for them. Every position
that needs its value before runtime lowering is a
`SemanticCompileTimeRequiredContext` under
`rules/compiler/compile_time_evaluation.md`, evaluated by the canonical semantic
CTE evaluator rather than a contract-only evaluator:

```text
range lower bound
range upper bound
each in [...] member
multipleOf divisor
minLen value
maxLen value
exactLen value
minByteLen value
maxByteLen value
exactByteLen value
regex pattern
explicit default expression
```

**§ 3(2)** The owning rule below supplies each position's required result type and
domain. An immutable value already established by semantic CTE may be read when
ordinary visibility and dependency rules permit it; ordinary mutable static
state is not CTE-readable merely because its initial value was once known.
Ordinary functions, static functions, and instance methods may execute when the
concrete invocation is CTE-legal; no `const fn` category exists. Reading a
property during semantic CTE evaluates its getter, so a static property, or an
instance property whose receiver is available to CTE, may be used when the
executed getter is CTE-legal. Legality is path-sensitive: only the operations
actually executed must be CTE-permitted. Runtime-dependent values remain invalid
because the required evaluation cannot complete:

```sec
let MinimumPort: int := 1
let MaximumPort: int := 0xFFFF

fn DefaultPort() int {
    return 8080
}

type Port int
    range MinimumPort..MaximumPort
    default DefaultPort()
```

**§ 3(3)** Argumentless contracts (`odd`, `even`, `finite`, `notEmpty`, `unique`) introduce
no argument expression but participate fully in compile-time validation of every
compile-time-known value or default (MD-011; `rules/corrections/applied/missing-decisions-md010-md014-correction-20261003.md` § 3).

## § 4 Composition

**§ 4(1)** Contracts written sequentially are implicit conjunction. Every contract must
pass, in source order:

```sec
type PositiveEven int range 1..100 even
type SmallStep int range 0..100 multipleOf 5
```

**§ 4(2)** Sec does not introduce `and`, `or`, or `not` as contract-composition keywords.
Alternative finite values use `in [...]`; arbitrary validation requires a
separately specified mechanism.

**§ 4(3)** The compiler rejects contract sets that are provably unsatisfiable, including
`odd even`, `odd` combined with an even `multipleOf`, and empty intersections of
known integer ranges and divisibility constraints.

## § 5 Applicability

**§ 5(1)** The initial contracts apply as follows:

| Contract | Applicable type families |
|---|---|
| `range` | numeric and compatible unit-bearing named types |
| `in [...]` | named types whose values support compile-time equality |
| `odd`, `even`, `multipleOf` | integer-like named types |
| `finite` | float and decimal named types |
| `regex` | string-like named types |
| `minLen`, `maxLen`, `exactLen`, `notEmpty` | string and supported collection-shaped named types |
| `minByteLen`, `maxByteLen`, `exactByteLen` | string-like named types only |
| `unique` | supported collection-shaped named types with comparable elements |

**§ 5(2)** The compiler rejects a contract that does not apply to the named base type.

**§ 5(3)** `in [...]` applies to every named type whose values support compile-time
equality, including supported structs, fixed arrays and unions with payloads; a
type is not excluded because its values have parts. It uses the type's existing
equality: it defines no separate structural equality, synthesizes none and does
not change nominal compatibility. The constant-evaluation, compatibility,
uniqueness and composition rules of membership lists are unchanged.

**§ 5(4)** Constructing a constrained named value from runtime-dependent parts is neither
rejected for that reason nor allowed to publish an unchecked value: its effective
contracts are validated before the complete value is produced or published. An
explicit checked conversion reports `ConversionError` with a contract failure
wrapped in `ConversionError.Contract`; other constrained-value checks use
`ContractError` in the existing fallible form, and an unhandled violation panics
with `ContractFailure` (§ 12). Only existing construction and `try` syntax is used.

**§ 5(5)** A partial write into an aggregate with a membership contract validates the
candidate aggregate against the membership list (§ 17), without requiring a copy
or allocation of the whole aggregate. Construction, replacement and ownership
transfer keep the initialization, copy/move and destruction rules: an incomplete
construction or partially moved aggregate is never exposed as a valid value, and
the candidate is valid at the publication boundary.

## § 6 Range

**§ 6(1)** Canonical shape:

```sec
type Percent int range 0..100
type Port int range 1..<65536
```

**§ 6(2)** Each bound is an ordinary expression evaluated in a
`SemanticCompileTimeRequiredContext` and must produce a value compatible with the
named base type; it is not limited to a signed numeric literal. The range
operator controls inclusivity according to the range grammar. Runtime-dependent
contract bounds are not part of Sec 0.1 because their required evaluation cannot
complete:

```sec
let MaximumPort: int := 0xFFFF

type Port int range 1..MaximumPort
```

**§ 6(3)** The compiler validates constant initializers and explicit defaults at compile
time. A numeric type without an explicit default uses zero when valid, otherwise
the unique exactly representable valid value nearest zero. An equal-distance tie
requires an explicit default. Full default semantics are in `default_values.md`.

## § 7 Ordered membership

**§ 7(1)** Canonical shape:

```sec
type Role string in ["admin", "user", "guest"]
type RetryCount int in [1, 3, 5]
```

**§ 7(2)** The list:

- must contain at least one compile-time constant;
- must preserve source order;
- must not contain duplicates;
- must contain only values compatible with the named base type;
- must contain only values satisfying every other contract on the type.

**§ 7(3)** Invalid:

```sec
type EmptyRole string in []
type DuplicateRole string in ["admin", "admin"]
type InvalidEven int in [1, 2, 3] even
```

**§ 7(4)** Invalid membership entries are declaration errors. They are not silently
filtered. Without an explicit type default, the first listed value is the
default.

**§ 7(5)** Membership uses normal Sec semantic equality. It performs no text coercion,
case folding, numeric narrowing, or comparison by memory identity.

## § 8 Integer contracts

**§ 8(1)** `odd` accepts integer values with a nonzero low bit. `even` accepts integer
values with a zero low bit. They cannot appear together.

**§ 8(2)** `multipleOf divisor` requires a nonzero integer divisor established by semantic
CTE. Its sign does not affect validity:

```sec
type PageOffset int multipleOf 4096
type PositiveEven int range 1..100 even
```

**§ 8(3)** All integer constraints participate in compile-time consistency and default
resolution; checking each independently is insufficient.

## § 9 String and collection contracts

**§ 9(1)** `regex pattern` requires a string pattern established by semantic CTE and
applies to string-like named types.

**§ 9(2)** The canonical production is `RegexContract ::= Contextual("regex") Expression`
under `TypeContract` (`rules/foundations/grammar.md`), superseding the earlier
`ConstantExpression` shape. `regex` is a reserved contract spelling and is
unavailable as a user declaration name (`rules/foundations/lexical_structure.md`
§ 7.3). It has no same-line requirement (MD-009;
`rules/corrections/applied/missing-decisions-md001-md009-correction-20261003.md` § 10).

**§ 9(3)** The regular-expression language itself is not defined by this rulebook. Regular
expressions are useful outside type contracts, so Sec requires one dedicated
regex rulebook that owns the pattern syntax, escape interpretation over decoded
Sec strings, Unicode matching semantics, anchoring, whole-value validation
versus search, matching unit, character classes, flags, captures, unsupported
constructs, complexity guarantees, compiled-pattern semantics, invalid-pattern
diagnostics, runtime regex APIs, and contract integration. The `regex` contract
reuses that language and must never define a second, contract-private regex
grammar. Until the dedicated rulebook is accepted, regex contracts cannot be
validated (MD-010; `rules/corrections/applied/missing-decisions-md010-md014-correction-20261003.md` § 2).

**§ 9(4)** `minLen`, `maxLen`, and `exactLen` take nonnegative integer values established
by semantic CTE.
For strings, `Len` is the number of decoded Unicode scalar
values, without normalization, grapheme clustering or display-width counting.
`minLen`, `maxLen`, `exactLen` and `notEmpty` use this count. For supported
collections these contracts continue to count direct logical elements.

**§ 9(5)** The string-only contracts `minByteLen`, `maxByteLen` and `exactByteLen` take
nonnegative integers established by semantic CTE and compare the encoded UTF-8
byte count (the value-form `SizeOf`, MD-058). They do not apply to arrays or other collections.
Rune and byte contracts are independent requirements in the same source-ordered
conjunction; neither unit is silently substituted for the other.

**§ 9(6)** `notEmpty` means `Len > 0`. For strings this also implies `SizeOf > 0`.
Compile-time validation and runtime validation use the same units, including
explicit defaults, literal initialization and checked conversion.

```sec
type TwoRunes string exactLen 2
type FourBytes string exactByteLen 4
type Bounded string minLen 1 maxLen 8 maxByteLen 32
// "éΩ" has Len == 2 and SizeOf == 4.
```

**§ 9(7)** Runtime conversion evaluates its source exactly once and checks inherited and
local contracts in canonical order. On failure no constrained value is
constructed; the first failed length contract is reported through
`ConversionError.Contract(ContractError.Violation { Kind, DeclarationIndex })`.
The byte contracts use `ContractKind.MinByteLen`, `MaxByteLen` and
`ExactByteLen`. Empty strings, embedded U+0000 and non-BMP scalars use these
same counting rules; terminators are not part of SizeOf.

**§ 9(8)** `unique` requires every direct element of the contracted collection to be
semantically unequal to every other direct element. It does not recurse into
nested elements. The element type must support equality.

*Implementation note (2026-12-14).* A constrained named fixed array is a
named Semantic IR type over its array. Its extent decides every length and
`notEmpty` contract, so converting into it is not a checked conversion. For
more than one element, `unique` is checked at run time by comparing every
pair of direct elements in index order with the element type's own `==`
(2026-12-27). Owning dynamic arrays, slices and elements that need
destruction are not lowered yet (governance `frontend.type-contracts-v2`).

## § 10 Finite

**§ 10(1)** `finite` applies to float and decimal named types and excludes NaN and infinity
where the representation supports them:

```sec
type FiniteTemperature float finite
```

**§ 10(2)** A range does not replace `finite`; code must not rely on NaN comparison behavior
as validation. On decimal representations without NaN or infinity the contract
may be representation-trivial while remaining semantically meaningful.

## § 11 Explicit defaults

**§ 11(1)** The canonical clause follows every contract:

```sec
type Port int range 1..65535 default 8080
type Role string in ["admin", "user", "guest"] default "user"
```

**§ 11(2)** The default is an ordinary expression evaluated in a
`SemanticCompileTimeRequiredContext`. Its evaluation may use transient
evaluator-local allocation where semantic CTE permits it, but CTE evaluability
and static materializability remain separate: the resulting value must be
representable, materializable under the canonical default-value rules without
hidden runtime allocation, and satisfy every contract, including argumentless
contracts:

```sec
type EvenValue int even default 4    // valid
type EvenValue int even default 3    // compile-time contract error
```

**§ 11(3)** An invalid explicit default invalidates the type declaration; the compiler never
substitutes an implicit default (MD-011; `rules/corrections/applied/missing-decisions-md010-md014-correction-20261003.md` §§ 3.6–3.10, 3.35–3.38).

**§ 11(4)** Default precedence and aggregate defaultability are defined by
`default_values.md`.

## § 12 Initialization and assignment

**§ 12(1)** A compile-time literal initializer can be proved when the declaration is
analyzed:

```sec
let mut percentage: Percentage := 50
```

**§ 12(2)** Runtime conversion into a constrained named type checks the named
type's contracts. Both ordinary and `try` assignment are valid. Without `try`,
a failed runtime contract check panics with `ContractFailure`:

```sec
percentage = Percentage(value)
```

The canonical `try` assignment form handles or propagates the contract failure
through the error channel defined by § 13. The channel follows the right-hand
side: when it is a checked conversion into the constrained target, the try
uses the conversion's `ConversionError` channel, which carries the intrinsic
failures and wraps a contract violation as
`ConversionError.Contract(ContractError.Violation { … })`; every other value
check of a constrained target, including `try p = q` and the compound form of
§ 12(3), uses `ContractError` (owner decision 2026-12-18). A failed check never
stores: the target keeps its previous value.

```sec
try percentage = Percentage(value) {
    Err(error) => {
        discard error
    }
}
```

**§ 12(3)** Compound assignment follows the same choice: `percentage += amount`
checks the resulting value and panics with `ContractFailure` on violation;
`try percentage += amount` handles or propagates the failure. Its single error
channel is `ContractError`. A violated contract is `ContractError.Violation`; an
arithmetic failure of the operator itself, such as overflow, division by zero or
an invalid shift, is carried as `ContractError.Arithmetic(ArithmeticError)` with
the exact arithmetic variant and takes precedence, since no value then exists
for the contracts to check (owner decision 2026-12-23). Without `try` it panics
as the underlying operator does. This rule applies
to locals, fields, properties and referents. There is no hidden variable-level
contract setter; the invariant belongs to the named type. A runtime contract
check outside `try`, including a conversion, produces the configurable default
`Information` advisory `A2011` / `contracts.unchecked-contract-may-panic`.
`@noPanic` still requires proof that no panic is reachable. The former mandatory
`S1069` / `types.constrained-assignment-requires-try` is retired and must not be
emitted for either ordinary assignment form (MD-131, owner decision 2026-11-11).

**§ 12(4)** § 12(2)–(3) apply to every constrained carrier, named strings
included. `Name(text)` without `try` is valid and panics with `ContractFailure`
on violation. In `Name(try number.ToString())` the inner `try` covers only the
text materialization; the contract check stays untried (owner decision
2026-12-22, superseding § 7(4) of the MD-093 correction).

**§ 12(5)** A direct write to a part of a constrained value is a checked assignment; its rules are § 17.

## § 13 Conversion failure layers

**§ 13(1)** Conversion into a constrained named type distinguishes three semantic layers,
which must never collapse into one undifferentiated conversion error:

1. **No conversion relation.** When the source and target types have no defined
   explicit conversion, the program is invalid with a compile-time type
   diagnostic. No runtime `Result` error represents an illegal relationship
   between orthogonal types (`int("hello")` when no `string -> int` conversion
   exists).
   The same distinction applies to `type Name string`: direct numeric
   `Name(number)` has no relation (MD-093), even under `try`. Explicit text
   materialization must precede the available `string -> Name` relation.
2. **Intrinsic target-domain failure.** A defined conversion may fail because the
   runtime source value cannot form a valid value of the underlying primitive or
   scalar type: overflow or non-representability, forbidden precision loss, an
   invalid Unicode scalar value, or another validity failure owned by the target
   type. The intrinsic range of `uint8` is a property of the primitive type, not
   an implicit `range` contract.
3. **Declared contract failure.** Contracts are checked only after the value is
   valid for the underlying target domain. A failure here belongs to named-type
   validation.

**§ 13(2)** For a conversion into a constrained named type the order is: verify the
conversion relation exists, evaluate the source, convert into the underlying
target domain and stop on intrinsic failure, then evaluate the declared contracts
in canonical source order and stop on the first failure; only then does the
constrained value exist:

```sec
type SmallOdd int8
    range 1..100
    odd
```

```text
1000    intrinsic int8 representability failure
110     range contract failure
50      odd contract failure
51      success
```

**§ 13(3)** A compile-time-known invalid value is diagnosed at compile time rather than
lowered into a runtime failure.

### § 13.1 Public conversion and contract errors

**§ 13.1(1)** A runtime-dependent checked conversion reports failure through one public error
channel, `ConversionError`. A declared contract failure is carried inside it as
the independently meaningful `ContractError`. The canonical declarations of
`ContractKind`, `ContractError`, and `ConversionError` are owned by
`sec/core/error.sec` (`module core`) and are visible through normal core
visibility without an import. They must not be redeclared by the compiler, the
standard library, or another core source file, and this rulebook does not
restate them as a competing source of truth.

- An intrinsic target-domain failure produces the corresponding
  `ConversionError` variant (`OutOfRange`, `InvalidScalar`, `PrecisionLoss`,
  `ScaleOverflow`, `NonFinite`, or `InvalidDomain`) and takes precedence over declared
  contracts.
- After intrinsic validation succeeds, declared contracts are checked in source
  order. The first violated contract yields
  `ConversionError.Contract(ContractError.Violation { Kind, DeclarationIndex })`.
- `Kind` is the `ContractKind` of the failed contract (`Range`, `In`, `Odd`,
  `Even`, `MultipleOf`, `Finite`, `Regex`, `MinLen`, `MaxLen`, `ExactLen`,
  `NotEmpty`, `Unique`, `MinByteLen`, `MaxByteLen`, or `ExactByteLen`).
- `DeclarationIndex` is the zero-based source-order index of the failing
  contract within the named-type declaration. It is not promised stable across
  edits that insert, remove, or reorder contracts, and it is not a pointer,
  allocated message, or global identifier. Diagnostics use preserved source
  locations instead.
- A violated `finite` contract yields `ContractError.Violation` with
  `Kind: ContractKind.Finite`; `ConversionError.NonFinite` is reserved for
  intrinsic destination-domain restrictions.
- A conversion proven infallible needs no `Result` merely because the
  checked-conversion error family exists. These error types introduce no
  implicit allocation, reflection, exception, or GC behavior.

```sec
type Percent int range 0..100

fn Convert(value: int) Result[Percent, ConversionError] {
    let percent := try Percent(value)
    return Ok(percent)
}
```

**§ 13.1(2)** For a runtime value `150`, the `int` representation is valid but the range
contract fails: the result is the `Contract` variant holding a `Violation` with
`Kind: ContractKind.Range` and `DeclarationIndex: 0`. Payload construction and
pattern syntax remain governed by the union and match rulebooks.

**§ 13.1(3)** (MD-012 resolved 2026-10-08; `rules/corrections/applied/md012-md022-conversion-errors-ffi-literals-correction-20261008.md` §§ 3–5.)

## § 14 Diagnostics

**§ 14(1)** Stable diagnostics are required for:

- inapplicable or unsatisfiable contract sets;
- empty or duplicate membership lists;
- membership values incompatible with the base type;
- membership values violating another contract;
- invalid, unrepresentable, or runtime-dependent explicit defaults;
- ambiguous or unavailable implicit defaults;
- runtime contract checks outside `try`, with the configurable default
  `Information` advisory `A2011` defined by § 12(3).

**§ 14(2)** Diagnostics should point to both the offending value/default and the relevant
contract declaration when practical.

## § 16 Decimal scale contracts and range-inferred scale (MD-049)

**§ 16(1)** Integrated 2026-11-22 from `rules/corrections/applied/MD-049-decimal-range-scale-inference-capacity-correction-rev1-2-2026-11-21-20261122.md` (MD-049, owner-locked 2026-11-21). The correction holds the full normative text and test vectors T01–T65; this section is its owning summary. `scale N` is a contract only on named `decimal`/`decimal128` types; on other bases, storage sites, fields or parameters it is `S1064` (or the more specific existing diagnostic). A non-integer, out-of-`int32`, missing or non-CTE argument is `S1066`. Two local `scale` clauses, a local scale differing from an inherited fixed scale, an empty contract intersection, a range with no grid member, or a finite bound outside the fixed-scale coefficient domain is `S1065`.

**§ 16(2)** Without an inherited or explicit scale, the preferred scale `P` is the greatest represented scale of all present resolved bounds of the full conjunction of inherited and local `range` contracts, including numerically redundant bounds; an integer bound has scale 0 and omitted bounds contribute nothing. If no bound carries a scale the type stays variable-scale.

**§ 16(3)** Coefficient capacity has priority: the inferred scale `S` is the greatest signed-`int32` `S <= P` such that every nonzero bound `b` satisfies `ceil(|b| × 10^S) <= Cmax` (positive) or `<= -Cmin` (negative), with `Cmin = -2^(W-1)`, `Cmax = 2^(W-1)-1`, `W` 64 or 128. `S` may be 0 or negative. It is computed by digit-count/exponent comparison or bounded exact integers, never by materializing huge powers, scanning scales or using binary floats. No legal `S`, or no grid point satisfying the bounds, makes the declaration invalid. An explicit or inherited scale is authoritative and never reduced.

**§ 16(4)** Range bounds stay exact mathematical limits, independent of `S`: they need not lie on the grid, and the type's members are exactly the grid points satisfying every range. Multiple ranges are a logical AND kept as source-ordered contracts for diagnostics and `ContractError.DeclarationIndex`. A child of a fixed-scale base never re-infers its scale from more precise bounds.

**§ 16(5)** A declaration that infers a scale reports the information diagnostic `A2012` (`rules/tooling/diagnostics.md` § 31A); an inherited scale reports nothing.

**§ 16(6)** A `range` contract without any bound (`range ..` or `range ..<`) is invalid, as `rules/compiler/parser_recovery.md` § 34.1(2) already requires: it constrains nothing, and like an unreachable branch a contract that can never have an effect is an error in itself. Owner decision 2026-11-22; it supersedes MD-049 correction § 17 test vector T11 and the sentence of § 10(7) treating `range ..` as a valid variable-scale declaration. A decimal type with no scale-bearing bound and no explicit or inherited scale is still variable-scale.

---

## § 15 Related rulebooks

- `default_values.md` defines default selection and defaultability.
- `types.md` defines named identity, declarations, conversions and assignment.
- `operators.md` defines constant-expression operator semantics.
- `struct.md` requires named constrained field types.
- `collections.md` defines collection types and `shaped-types.md` defines shaped types.
- `diagnostics.md` defines diagnostic structure and stability.

## Amendment MD-150 (2026-11-28)

Integrated from `rules/corrections/applied/md150-float-core-members-correction-20261125-20261128.md` § 4. A compiler-known value-producing float getter on a constrained type validates its candidate against every effective contract, inherited ones included, before a successful value exists; where the member can violate a declared contract its public type is `Result[T, ContractError]` with the canonical `ContractError.Violation { Kind, DeclarationIndex }`, and a statically proven failure uses the existing checked-operation and constant-evaluation diagnostics. Associated float constants are validated against the effective contracts and are unavailable, as a compile-time diagnostic, when they fail (`rules/library/core-library.md` § 9.4(4), (6)).

---

## § 17 Partial writes to constrained values

### § 17.1 Checked direct writes

**§ 17.1(1)** A direct assignment to a legally writable Place within a constrained value
(an element, field or accessible payload that the language otherwise allows to be
assigned) is permitted and must preserve every effective contract of the value and
of each enclosing constrained value.

```sec
type Ids int[3] unique
```

For a valid mutable `ids`, `ids[0] = 7` is a checked partial write: it fails if it
would duplicate another element and succeeds if the elements stay distinct.

**§ 17.1(2)** The affected constrained values are determined from the resolved Place and its
enclosing projections. The candidate state is validated against their effective
contracts, including inherited ones, before the replacement is published. A
contract whose truth the operation cannot change need not be checked again.

**§ 17.1(3)** The failure model is that of § 12. An unhandled runtime failure panics with
`ContractFailure` under the panic-effect and advisory rules. A fallible
assignment uses the existing `try` form and error-channel selection:
`ContractError` for ordinary value checks, `ConversionError` with its `Contract`
variant when a checked conversion's channel is selected. A compound assignment
has the single `ContractError` channel, where failure of the arithmetic precedes
contract validation as `ContractError.Arithmetic(ArithmeticError)` under `try`
and keeps its ordinary panic without it. Compile-time-known invalid candidates
are diagnosed as usual.

**§ 17.1(4)** A uniqueness violation is the existing
`ContractError.Violation { Kind: ContractKind.Unique, DeclarationIndex: ... }`,
with index zero when `unique` is the declaring type's first contract. No new
error variant exists.

**§ 17.1(5)** A failed check does not commit the write: the destination keeps its previous
valid value with its ownership and cleanup obligations. Place resolution,
right-hand evaluation, candidate preparation, checks and commit happen in their
prescribed order without repeating observable evaluation. The displaced value is
not destroyed before validation succeeds, a reserved move source stays with its
owner on the failure edge and temporaries are cleaned up
(`rules/memory/copy_move.md` § 12.1, `rules/memory/destruction.md` § 13.2).
Effects already committed while evaluating the right side are not rolled back.

**§ 17.1(6)** These are logical candidate-state semantics. No hidden allocation or implicit
copy of the whole value is introduced: existing storage and the replacement may be
inspected, an overlay used or a check discharged by sound proof. For a valid
`unique` array a single-element write only compares the replacement with the other
elements using their `==`, and a fixed-array length contract is unaffected by an
element write. No optimization changes evaluation, failure or ownership.

**§ 17.1(7)** Each assignment is checked on its own. A sequence of writes never publishes an
invalid value expecting a later statement to repair it; a transformation that
cannot be written as individually valid writes uses a whole-value replacement.

### § 17.2 Mutable borrows of constrained projections

**§ 17.2(1)** An ordinary mutable reference to a part is rejected when mutation through it
could affect a contract of an enclosing constrained value, because the reference
does not carry that obligation. For `Ids`, `ref ids[1]` follows the ordinary
shared-borrow rules, `ref mut ids[1]` is rejected, and `ref mut ids` is permitted
because it keeps the constrained type and writes through it stay checked.

**§ 17.2(2)** A projected mutable borrow is not rejected merely because an ancestor has a
contract: it is permitted when mutation through it provably cannot affect any
effective contract of any enclosing constrained value, such as an element of an
array with only a length contract. If preservation cannot be established, it is
rejected.

**§ 17.2(3)** The rule applies to nested projections, reborrows, mutable receiver access,
mutable slices, iteration-derived references and every other path that exposes
ordinary mutable access. A reference to a whole constrained subobject still
cannot escape an obligation of an enclosing constrained object.

**§ 17.2(4)** A legal direct write is not forbidden because an unrestricted mutable reference
to the same part would be. Inherited members, property setters and compiler-known
mutable operations never bypass a contract: where a mutation cannot be
implemented with a valid checked candidate and the existing operation and error
model cannot express the failure, the operation is not available on the
constrained type. This adds no member API, reference kind or unsafe exemption.

### § 17.3 Nested validation order

**§ 17.3(1)** When a write affects several constrained values, the innermost candidate is
validated first and then the enclosing ones from inner to outer, each in its
canonical effective-contract order including inherited contracts and source
ordering.

**§ 17.3(2)** The first failing check determines the failure, and nothing is published until
all required checks succeed. Intrinsic, Place, bounds, borrowing and arithmetic
preconditions keep their order and precedence.

**§ 17.3(3)** `DeclarationIndex` stays the zero-based source-order index within the
declaration that owns the failed contract, never a flattened index across nested
or inherited types. Compiler facts keep the owning declaration and source
location for diagnostics; the public `ContractError` payload is unchanged.

### § 17.4 Required tests

**§ 17.4(1)** Tests cover: a valid unique element write and a duplicate failing with `Unique`
and the right index; a handled failure preserving the destination and ownership,
and the panic without `try`; arithmetic before contract in compound writes; legal
shared and whole mutable borrows and rejected contract-affecting projected ones,
including nested, reborrow, receiver, slice and iteration routes, with length-only
element borrows allowed; inner-to-outer checking and diagnostic attribution;
aggregate membership at compile and run time for structs, fixed arrays and payload
unions, and for partial writes; single evaluation, destruction after validation and
temporary cleanup; and lowering without hidden allocation or whole-aggregate copy.
