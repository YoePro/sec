# MD-137 — Set literals, channel capabilities and protected collection literals

- **Language version:** Sec 0.1.1 (new literal and protected-construction syntax/semantics; no retroactive change to Sec 0.1)
- **Document revision:** 1.0
- **Date:** 2026-11-24
- **Status:** Owner-approved design; normative integration pending; implementation not verified
- **Decision:** MD-137 — `channel-capability-set-literal`
- **Governance owner:** `concurrency.channels-v2`; coordinate with collection, grammar, semantic CTE, error-handling and allocation owners
- **Repository baseline:** `YoePro/sec`, main `3ed6048c0b9e25b28030a49c1f7cbe62421cd5e1`
- **Primary rulebooks:** `rules/concurrency/channels.md`, `rules/foundations/grammar.md`, `rules/collections/collections.md`
- **Related rulebooks:** `rules/types/types.md`, `rules/types/default_values.md`, `rules/errors/errorhandling.md`, `rules/memory/allocation.md`, `rules/compiler/compile_time_evaluation.md`, `rules/foundations/operators.md`, `rules/compiler/semantic_ir.md`, ownership, destruction, effect analysis, formatter and diagnostics rulebooks.

## § 1. Approved decision and scope

§ 1(1) Sec 0.1.1 defines a general set literal, rather than a special channel-only capability syntax. The literal uses braces and comma-separated element expressions. Its type can be written explicitly, supplied by context or inferred from a nonempty homogeneous element sequence.

```sec
let numbers: set[int] := { 1, 2, 3 }
let explicit := set[int] { 1, 2, 3 }
let inferred := { 1, 2, 3 }
```

§ 1(2) The ordinary construction may panic on allocation failure. The protected construction uses `try` and reports recoverable collection construction failure through the normal Sec error-handling model, following the established distinction between ordinary and protected string materialization. The success type is unchanged.

```sec
let numbers := set[int] { 1, 2, 3 }
let protected := try set[int] { 1, 2, 3 }
let inferred := try { 1, 2, 3 }
```

§ 1(3) Protected array literals are also permitted, including fixed arrays whose construction has no failure path:

```sec
let numbers := try [1, 2, 3]
```

The inferred type is `int[3]`, not `int[]`, `Result[int[3], CollectionError]` or another container. An otherwise infallible collection literal is an expressly permitted `try` operand in Sec 0.1.1. This exception does not permit `try` on arbitrary infallible expressions.

§ 1(4) The default `ChannelOptions.Capabilities` is an empty set. Optional capabilities must be semantically established at compile time, together with `MaxSenders`. The simple capacity constructor retains its existing semantics.

§ 1(5) These rules do not introduce map literals, owning dynamic-array population literals, nonempty list literals, general block expressions, spread/range syntax for sets, or a general compile-time materialization rule for owning collections. Existing contextual empty array forms remain unchanged, including forms already legal for `T[]` under the existing rules. No change to collection method signatures or `ChannelCapability` variants is authorized.

## § 2. Source grammar and disambiguation

§ 2(1) Extend `grammar.md` § 67 with `SetLiteral` as a primary expression. Add a stable new § 72A after the existing empty-list literal section; retain all existing section identities. The productions below reuse the owning type-reference grammar for the exact dynamic and bounded set types:

```ebnf
SetLiteral
    ::= [ SetTypeReference ] "{" [ SetElement
          { "," SetElement } [ "," ] ] "}"

SetTypeReference
    ::= Contextual("set") "[" TypeReference
        [ "," Expression ] "]"

SetElement
    ::= Expression
```

`SetTypeReference` is a reference to the existing collection type syntax, not a second independent definition of it. Its capacity argument is subject to the existing compile-time capacity/type constraints. `SetElement` accepts ordinary expressions, not array `RangeSegment` or spread contributions as new set syntax. No lexer keyword is added.

§ 2(2) Commas separate elements; a trailing comma is allowed for a nonempty literal. Physical newlines do not replace commas. `{}` is syntactically an empty set in a set-literal value position; semantic typing requires sufficient context or an explicit set type. `{,}` and consecutive commas are invalid.

§ 2(3) A typed set literal is recognized as the built-in set type followed by its literal body. Do not parse it as a struct construction or general indexing operation. A contextual `set` identifier remains available outside its already-defined type/collection positions. An ordinary named type with braces follows its own struct/constructor grammar, not this rule.

§ 2(4) A bare brace literal is admitted in expression positions in which an opening brace denotes a value. Existing grammar positions that explicitly expect a block remain block positions: function bodies, control-flow bodies, `spawn { ... }`, ordinary handler bodies and other established block constructs. No implicit conversion between a block and a set exists. Where an existing expression-or-block production treats a leading brace as a block, retain that precedence; grouping an expression, e.g. `({ 1, 2 })`, or using an explicit set type makes the intended expression unambiguous. The enclosing construct must independently permit that expression.

§ 2(5) `try` uses the existing `TryExpression` grammar. Do not create an independent keyword or alternate precedence rule for protected literals. The brace/bracket closing delimiter terminates the literal; any local try-handler block is outside that literal. Existing `try` expression-boundary rules apply to the enclosing protected subtree.

§ 2(6) Update § 3(2) of `grammar.md`: map and set literal syntax was unresolved in Sec 0.1; the set literal is defined beginning with Sec 0.1.1. Preserve the map restriction and the existing array and empty-list grammar. Version-aware tooling must distinguish the added forms from previously legal Sec 0.1 forms, not report an implementation limitation as an invalid language feature.

## § 3. Type resolution and contextual inference

§ 3(1) An explicitly written `set[T]` determines the element type and dynamic set identity. An explicitly written `set[T, Capacity]` selects the existing bounded set identity and capacity. A literal with no explicit type receives an unambiguous expected set type from an ordinary contextual type position. This includes declarations, assignments, returns, struct-field initializers, collection elements and callable arguments wherever ordinary context rules permit.

§ 3(2) In the absence of an expected type, a nonempty untyped literal infers `set[T]` if every element resolves to the same complete element type `T` under ordinary literal and expression typing. It does not infer a bounded capacity from the source element count. Default integer and other literal types remain those of `types.md`. A contextual literal uses the expected element type under existing representability, nominal identity and conversion rules. No new numeric promotion, implicit nominal conversion, union synthesis or `any` boxing is introduced.

§ 3(3) An empty untyped literal cannot determine its element type without context:

```sec
let empty: set[int] := {}
let explicit := set[int] {}
let invalid := {} // Missing element type.
```

The same type resolution applies under `try`. A protected empty literal is not independently inferable without context. An expected non-set type does not silently turn braces into that type. An array literal does not implicitly become a set.

§ 3(4) Apply `types.md` § 17.5 to contextual set arguments. Consider ordinary overload viability and all input arguments together. A uniquely resolved expected set type supplies the context. When multiple remaining overloads provide incompatible valid set contexts and ordinary ranking does not establish a unique winner, diagnose ambiguity; do not choose a capacity, element type or dynamic/bounded identity arbitrarily. Return type never selects an overload. Explicit type spelling resolves the contextual ambiguity subject to existing compatibility rules.

§ 3(5) Set element admissibility, equality/hash semantics, sizedness and ownership classification remain those of the existing set type. Literal construction must not introduce an independent element equality protocol. All normal type constraints are checked before lowering. The type of a successfully constructed set is independent of insertion order, duplicate count and whether `try` was used.

## § 4. Construction, uniqueness and ownership

§ 4(1) Evaluate element expressions once, left to right, under ordinary Sec evaluation and ownership rules. Each successful element contributes to the new set according to the same equality/membership semantics as `Add`. Equal elements represent one member. The already-present outcome is not a `CollectionError`; duplicate evaluation is not skipped merely because an equivalent element is already present. No iteration-order guarantee is introduced.

§ 4(2) The construction owns the live inserted elements. Insertion of a duplicate does not create a second live member; any temporary owned value not retained by the set must be cleaned up exactly once according to its ownership contract. Reusable move-only sources require the ordinary explicit transfer marker where required. Do not copy a move-only value or implicitly deep-copy an owning collection. The literal is a construction, not an assignment into pre-existing element storage.

§ 4(3) A dynamic empty set has length zero, capacity zero, no initialized elements and no backing allocation. A bounded empty set has length zero, its declared maximum capacity, no live elements and no hidden growth allocation. Empty construction does not construct a default `T` or require `T` itself to be defaultable. Apply existing type validity and layout rules even for empty sets.

§ 4(4) A bounded set counts distinct elements against its existing capacity limit, not the number of source expressions. A runtime insertion that would exceed that limit cannot silently truncate the result; it follows `CollectionError.CapacityExceeded`. This is the ordinary bounded-set construction consequence, not a new capacity mechanism. Compile-time-invalid capacity/type/layout arguments remain mandatory errors. Where an independently required compile-time evaluation fails, diagnose that evaluation rather than emitting a runtime error. No rule here requires arbitrary runtime expressions to be evaluated during compilation merely to predict duplicate identity or capacity exhaustion.

§ 4(5) Literal construction may use an implementation-specific allocation plan, but it must preserve the ordinary element evaluation, resource and failure semantics. It may not reorder side effects, skip duplicate expressions, expose partial sets, introduce unapproved allocation providers, or choose a semantic allocation failure simply because a conservative maximum source count exceeds the actual distinct count.

§ 4(6) On a failed construction, destroy live inserted elements and caller-owned temporaries as required by the actual initialization state, release temporary backing resources and terminate evaluation of subsequent elements. No partial set is returned. Independently completed element-expression effects and ownership transfers are not rolled back. Pending versus committed transfers follow existing ownership and call-commit rules; this is not the transactional spawn operation of MD-128 and does not establish a new global rollback promise for collections. Explicit panic cleanup follows the existing panic model, not a newly invented recoverable unwind mechanism.

## § 5. Ordinary and protected construction

§ 5(1) An ordinary set literal selects the panic form for construction failures. On successful construction it produces the resolved set directly. A failed construction that would report `CollectionError` in protected mode follows the ordinary panic path, including allocation failure. A protected literal selects the corresponding recoverable construction path, with the same successful set type and the existing collection-facing failure category:

```text
Success:  set[T] or set[T, Capacity]
Failure:  CollectionError
```

Use the existing cases `AllocationFailed`, `CapacityExceeded` and `SizeOverflow` as applicable. No new error enum, alternate payload or blanket error conversion is introduced. Distinct existing allocation provider errors are mapped by the collection contract; allocation APIs themselves retain their canonical fallible surface.

§ 5(2) `try` is not a panic catcher. It selects the fallible construction mode before the allocation or insertion takes place. Existing `try` subtree rules apply to nested element expressions, including independent fallible calls and checked operations. Their own alternate channels remain distinct; they are not automatically converted into `CollectionError`. An unrelated panic in a called function remains a panic. The first actual recoverable failure terminates the protected expression according to `errorhandling.md` §§ 9–13 and 31–32. Type/ownership/target violations are compile-time errors, not recoverable collection errors.

§ 5(3) For a construction with a language-defined recoverable failure channel, existing local handler or enclosing propagation rules apply. Its success payload is not implicitly wrapped in `Result` merely because the literal is allocating. Static proof or optimization of an otherwise fallible construction does not by itself change its source-level error contract. A missing permissible runtime allocation context is a target/context diagnostic, not an allocation failure returned from an invented allocator.

§ 5(4) Amend `allocation.md` § 10(6), which currently names only string `+` and `+=` as the narrow panic-mode exception. Beginning in Sec 0.1.1, set literal construction is an additional explicitly authorized exception. This does not extend panic-mode allocation to unrelated APIs or operations. In particular, `Add`, `Reserve`, `WithCapacity` and dynamic-array growth keep their existing failure contracts.

§ 5(5) Effect analysis distinguishes allocation capability, required ambient allocation context, panic possibility and recoverable error paths. Protected construction alone does not prove `@noPanic` for the entire expression; independent panic effects must also be absent. `try` does not remove allocation for `@noAlloc`. A genuinely allocation-free empty set must not acquire allocation effects merely because its type is dynamically sized.

## § 6. Protected array and infallible collection literals

§ 6(1) Extend `errorhandling.md` § 9 with a narrow Sec 0.1.1 exception: a directly protected array literal, set literal or existing empty collection literal is legal even when that literal construction and its protected element expressions have no alternate/failure state. Transparent grouping does not change this classification. This exception does not extend to an arbitrary expression whose result happens to be a collection.

```sec
let values := [1, 2, 3]
let protected := try [1, 2, 3]
let typed: byte[3] := try [1, 2, 3]
let empty: int[0] := try []
let emptySet := try set[int] {}
let emptyList := try list[int] {}
```

§ 6(2) The fixed-array type inference and extent rules of `collections.md` §§ 5.1–5.6a remain unchanged. A fixed array owns its elements directly; its literal does not inherently allocate backing storage. For `[1, 2, 3]` and `try [1, 2, 3]`, the inferred type is `int[3]`. No implicit dynamic array, heap storage, ownership conversion or new array error type follows from the presence of `try`.

§ 6(3) For an intrinsically infallible literal with no fallible protected subexpression, `try` has only a success path. It creates no synthetic failure state and needs no otherwise-unused `Result` or `Option` return channel in the enclosing function. It must not fabricate an error or force a handler. For a protected literal with actual language-defined element failures, the existing `try` rules apply; the element's resolved success type contributes to the literal, and its alternate state retains its owning error/absence contract.

§ 6(4) Static invalidity is unchanged. A fixed-array extent mismatch, invalid compile-time range segment, unresolved type, incompatible element type or forbidden ownership operation is a compile-time error under `try` as without it. No general dynamic-array population syntax is defined by this correction. The exception for infallible literals is not a general no-op `try` rule; for example `try 42` and `try PlainInfallibleFunction()` remain invalid under the existing rules unless another owning rule explicitly permits the operand.

§ 6(5) The formatter preserves an explicit `try` even when its literal has no failure path. An infallible literal's `try` must not receive a mandatory invalid-operand diagnostic. No new redundant-try advisory is mandated by this decision; any future advisory is a separate tooling decision. A local handler cannot match a fabricated failure channel; existing handler validity and reachability rules govern any handler attached to an infallible construction.

## § 7. Default values and channel configuration

§ 7(1) Extend `default_values.md` § 31 with set defaults under their own new stable subsection. Every valid dynamic or bounded set type has the empty default specified in § 4(3) of this correction. Existing map and list rules remain independent.

§ 7(2) Retain the exact public `ChannelOptions` type and the four existing `ChannelCapability` variants:

```sec
enum ChannelCapability {
    // Enables SendRevocable and message-ticket revocation.
    Revocation
    // Enables message-lifetime send operations.
    Expiration
    // Allows target-validated bounded nonblocking send from ISR context.
    ISRSafeSend
    // Enables Statistics snapshots.
    Statistics
}

type ChannelOptions struct {
    // Zero creates a rendezvous channel; positive values create a bounded buffer.
    Capacity: uint,
    // Maximum live Sender capabilities, including the initial sender.
    MaxSenders: uint,
    // Closed compile-time set of optional capabilities.
    Capabilities: set[ChannelCapability],
}
```

Comments are placed before the declarations they document. These are existing public types, not newly introduced declarations. No priority capability or default optional feature is added.

§ 7(3) Omitted struct fields use their type defaults. `Capabilities` is empty (no optional features); `Capacity` is zero (rendezvous); `MaxSenders` is zero and is invalid for channel construction under `channels.md` § 6(2). A caller using `ChannelOptions` must establish `MaxSenders >= 1`. Do not introduce a hidden field-specific default that bypasses the existing requirement. The simple constructor still selects normal FIFO semantics, no optional capabilities and the selected profile's finite default maximum sender count.

```sec
let channel := try Channel[Message](32)
let configured := try Channel[Message](
    ChannelOptions {
        Capacity: 32,
        MaxSenders: 8,
        Capabilities: {
            ChannelCapability.Revocation,
            ChannelCapability.Expiration,
        },
    }
)
```

§ 7(4) Correct the missing element separators in `channels.md` § 20(2). Explicit typed and contextual forms denote the same capability set. Duplicate capabilities are harmless and contribute one distinct member. Omitted `Capabilities`, `Capabilities: {}` and `Capabilities: set[ChannelCapability] {}` all denote the empty set. A set with unsupported members or a combination unsupported by the selected target is not silently reduced to a supported subset.

## § 8. Semantic compile-time evaluation of channel options

§ 8(1) Replace the vague compile-time-known wording in `channels.md` § 6(3) with an owning required-context contract under `compile_time_evaluation.md` § 8. At every `Channel[T](options)` construction, the selected `MaxSenders` and `Capabilities` values must be established as canonical semantic CTE values. `Capacity` remains an ordinary runtime-capable field. This is not a requirement that the complete options struct or its runtime capacity be evaluated at compile time.

| Required-context property | MaxSenders | Capabilities |
|---|---|---|
| Source construct | Effective `ChannelOptions.MaxSenders` at the options constructor boundary | Effective `ChannelOptions.Capabilities` at that boundary |
| Context | `SemanticCompileTimeRequiredContext` | `SemanticCompileTimeRequiredContext` |
| Source syntax | Ordinary expression or established field value | Ordinary set expression or established field value |
| Result | `uint` | `set[ChannelCapability]` |
| Legal domain | At least 1 and supported by the selected profile | Exactly the declared enum members; supported combination in selected profile |
| Materialization | Canonical integer configuration fact | Canonical finite member set; no owning runtime collection materialization required for this metadata |
| Inputs | Inputs permitted by canonical semantic CTE, including permitted immutable CTE values and CTE-legal calls | Same |

§ 8(2) Evaluate directly supplied required field expressions in the corresponding semantic CTE context. Defaults produce their canonical typed values. Ordinary user-defined functions, concrete generic specializations and property getters are permitted where their actual executed path meets the existing CTE rules. No `const fn`, new constant-only syntax or separate channel-specific evaluator is introduced.

§ 8(3) For options supplied indirectly, the compiler must establish the effective field values on every applicable construction path, with sound provenance to canonical CTE values or required field expressions. Do not accept an arbitrary runtime `set` simply because its element type is an enum, a variable is immutable, or a particular optimization happens to fold its initializer. A runtime options parameter with unknown required fields is invalid at construction. A runtime-dependent capacity is permitted when the two required fields are independently established. This correction does not make all local `let` bindings CTE-required, permit replay of runtime side effects, or authorize erasing a real runtime collection allocation/destruction solely because a later constructor needs compile-time metadata. If values cannot be established without such a change to ordinary runtime semantics, require a source form that supplies the required values explicitly. Preserve ownership of any independently materialized options values under the ordinary construction contract.

§ 8(4) Set literal construction has a canonical evaluator-local equivalent when executed in a semantic CTE context: use a typed transient set with the ordinary uniqueness, evaluation-order, element-ownership and bounded-capacity semantics. This explicitly authorizes transient evaluator storage under `compile_time_evaluation.md` §§ 24–25 and 34 for that construction, not use of a target runtime allocator. An explicit runtime allocator resource is not replaced by an evaluator allocator. Host resource exhaustion or evaluator limits produce the appropriate compiler/evaluation diagnostic, never a fabricated target allocation error. Normal modeled recoverable operations in CTE remain governed by the existing CTE error rules.

§ 8(5) The canonical channel configuration consumes the resulting finite membership facts and sender count. A directly evaluated capability literal need not allocate a runtime owning set merely to deliver those facts to lowering. This is a semantic metadata context, not a general static materialization rule for arbitrary sets, and it must not leak evaluator pointers or allocation identities into the generated program. Runtime channel backing storage remains subject to the existing allocation/profile/constructor rules; `try Channel[T](...)` still handles the channel's own `AllocationError` contract.

§ 8(6) Apply the selected immutable `CompilationPlan` to validate capability combinations, maximum sender count, storage and target constraints before lowering (`channels.md` §§ 6 and 56). Invalid required values, an unsupported capability or combination, and unresolved required evaluation are compile-time diagnostics. Neither `try` nor a default fallback converts these into channel runtime errors. The simple constructor's profile-selected sender limit remains a plan-derived configuration fact, not the invalid zero default of the options struct.

## § 9. Frontend, Semantic IR, tooling and diagnostics

§ 9(1) AST retains explicit versus contextual set spelling, source element order, delimiters, each element expression and its source range, and the surrounding `TryExpression`. The parser does not assume a result type or attempt to evaluate element equality. Recovery for missing commas or closing braces must not consume the following declaration or enclosing body when a valid recovery boundary is available. Formatter output preserves the chosen explicit/contextual spelling and `try`, with commas between elements and canonical existing indentation/trailing-comma policy.

§ 9(2) Sema resolves complete type identity, element types and ownership modes, fixed or bounded extents, protected versus ordinary construction, applicable failure channel and actual initialization/cleanup edges. It must distinguish literal-construction failure from nested element-expression failures. Channel construction additionally retains canonical required CTE values, their provenance, selected target/profile proofs and the separately resolved runtime capacity. Unknown proof facts are not treated as successful validation.

§ 9(3) Semantic IR and lowering retain the resolved collection kind and type, ordered element evaluations, uniqueness/insertion semantics, live-element state, permitted allocation context, resource/size/capacity failure edges, selected panic versus recoverable mode and cleanup. Channel metadata carries canonical membership rather than evaluator storage identity. Do not infer source semantics from LLVM/MLIR allocation operations or use an implicit runtime allocator. Runtime collection operations, fixed arrays and channel allocation keep their separate result/error contracts.

§ 9(4) Diagnostics use existing owning error identities where they exactly apply; allocate a stable registry identity for a genuinely new programmer-visible rule through the diagnostics registry, not an invented numeric ID in this correction. Illustrative canonical English messages:

```text
cannot infer the element type of an empty set literal
set literal element has type string; expected int
expected ',' between set literal elements
channel Capabilities must be established by semantic compile-time evaluation
channel MaxSenders must be at least 1
selected target does not support the requested channel capability combination
```

An empty untyped literal diagnostic suggests `set[T] {}` or an explicitly typed binding. An unresolved channel field diagnostic identifies the field and the first relevant runtime dependency, with a suggestion to supply a CTE-legal expression. Type errors, unavailable target capabilities and unknown required CTE facts are not advisory warnings. An implementation that recognizes approved syntax but cannot lower it must report the appropriate implementation-capability boundary, not claim the language forbids it. LSP, CLI and formatter share the same source grammar and type/error semantics.

## § 10. Conformance tests

The following are required semantic test obligations, not claims of implemented or executed tests. Independent snippets are evaluated in an appropriate valid enclosing context; `try` with an actual recoverable failure has a suitable handler/return channel unless the test explicitly exercises its absence. Use actual valid element types and test fixtures, a supported target and controlled allocation/failure instrumentation where necessary. Assert ownership, cleanup and failure order, not backend-specific storage layout.

| ID | Source / fixture | Required observation |
|---|---|---|
| T01 | `let s := set[int] { 1, 2, 3 }` | `set[int]`, three members |
| T02 | `let s: set[int] := { 1, 2, 3 }` | Same type and membership |
| T03 | `let s := { 1, 2, 3 }` | Infer dynamic `set[int]` |
| T04 | `let s := try { 1, 2, 3 }` | Same success type, protected construction |
| T05 | `let s := try set[int] { 1, 2, 3 }` | Same success type and membership |
| T06 | `let s: set[int] := try { 1, 2, 3 }` | Context preserved under `try` |
| T07 | `let s := {}` | Missing type diagnostic |
| T08 | `let s := try {}` | Missing type diagnostic |
| T09 | `let s: set[int] := {}` | Empty, no allocation |
| T10 | `let s := set[int] {}` | Empty, no allocation |
| T11 | `let mut s: set[int]` | Initialized empty default |
| T12 | Empty valid set over nondefaultable element type | No default element construction |
| T13 | `let s := { 1, 1, 2 }` | Length two, duplicates not errors |
| T14 | Multiple element calls with equal returned values | Calls evaluated once each, left to right |
| T15 | `set[int, 2] { 1, 1, 2 }` | Capacity two, length two |
| T16 | Bounded set with runtime third distinct value and capacity two | Protected mode reports `CapacityExceeded`; no partial result |
| T17 | Bounded empty set | Declared capacity retained, no growth allocation |
| T18 | Ordinary set literal with injected allocation failure | Panic path, no partial result |
| T19 | Protected set literal with injected allocation failure | `CollectionError.AllocationFailed`, recoverable path |
| T20 | Construction size overflow on a recoverable runtime path | Existing `SizeOverflow` in protected mode |
| T21 | Fallible nested element followed by another effectful element | First failure stops later evaluation |
| T22 | Independently panicking element call under `try` | Panic not caught by literal protection |
| T23 | Move-only admissible element with required transfer marker | Valid ownership transfer, no hidden copying |
| T24 | Same element without required marker | Mandatory ownership error |
| T25 | Failure after several live elements inserted | Exactly-once cleanup, no partial owner |
| T26 | Duplicate owned element with observable destruction | Nonretained value cleaned exactly once |
| T27 | Previously completed nested ownership transfer then failure | No retroactive rollback of nested transfer |
| T28 | `let s := { 1, "a" }` | No inferred heterogeneous set type |
| T29 | Contextual `set[byte]` with representable integer literals | `byte` elements by ordinary context rules |
| T30 | Literal with incompatible explicitly typed element | Mandatory type error, also under `try` |
| T31 | Nonempty literal supplied to an unambiguous set argument | Expected element type preserved |
| T32 | Empty literal supplied to competing incompatible set overloads | Ambiguity unless other inputs resolve it |
| T33 | Explicit typed argument resolves T32 | Normal overload resolution |
| T34 | `let s := { 1, 2, }` | Valid trailing comma |
| T35 | `{ 1 2 }` or `{,}` in value position | Missing/malformed separator diagnostic |
| T36 | Ordinary block and `spawn { ... }` | Existing block grammar unchanged |
| T37 | `let s := { 1..3 }` or set-specific spread attempt | No new range/spread rule |
| T38 | `let a := try [1, 2, 3]` in a void function | `int[3]`, no synthetic failure channel |
| T39 | `let a: byte[3] := try [1, 2, 3]` | `byte[3]`, contextual typing unchanged |
| T40 | `let a: int[0] := try []` | Legal empty array |
| T41 | `let a := try []` | Missing expected type |
| T42 | `let a: int[2] := try [1, 2, 3]` | Static extent mismatch |
| T43 | Fixed array with legal existing spread/range under `try` | Existing extent inference unchanged |
| T44 | Array with fallible element operation under `try` | Existing short circuit and actual error channel |
| T45 | `try 42` or ordinary infallible call | Still invalid outside literal exception |
| T46 | `try list[int] {}` and `try set[int] {}` | Valid existing/new empty literal construction |
| T47 | `ChannelOptions { MaxSenders: 8 }` | No optional capabilities, rendezvous capacity |
| T48 | `ChannelOptions {}` passed to constructor | Invalid zero sender count |
| T49 | Explicit empty capability literal versus omission | Identical capability metadata |
| T50 | Two supported enum members in contextual capability literal | Canonical two-member configuration |
| T51 | Duplicate capability | One member, no duplicate error |
| T52 | CTE-legal helper supplies capability value in required field | Accepted via canonical semantic CTE |
| T53 | Runtime-only required capability dependency | Compile-time error, not runtime channel error |
| T54 | Runtime-only `MaxSenders` dependency | Compile-time error |
| T55 | Runtime `Capacity`, CTE-required fields independently established | Valid, capacity remains runtime-capable |
| T56 | Unsupported capability or combination | Compile-time target diagnostic, even under `try` |
| T57 | Direct capability literal in required CTE context on a supported no-ambient-allocation profile | No runtime set backing required; channel's own storage rules still apply |
| T58 | CTE attempts an explicit runtime allocator operation | Existing CTE restriction, no substituted host allocator |
| T59 | Simple constructor | FIFO, no optional caps, finite profile sender default unchanged |
| T60 | Channel allocation fails after valid configuration | Existing channel `AllocationError` path |
| T61 | Protected allocating set in `@noAlloc` without allocation-free proof | Existing effect violation |
| T62 | Protected set with independent panic in `@noPanic` | Existing effect violation |
| T63 | Empty set in an otherwise valid allocation-free context | No allocation effect solely from type |
| T64 | Parse/format/reparse typed, inferred and contextual literals | Equivalent AST/type semantics, explicit `try` preserved |
| T65 | Sec 0.1 versus 0.1.1 language modes | New syntax/exception attributed only to 0.1.1 |
| T66 | Nonempty owning dynamic-array population or map literal | Not newly authorized by MD-137 |
| T67 | Indirect options with unresolved required field and apparently foldable runtime initializer | No optimization-dependent acceptance or erased runtime effects |
| T68 | CTE resource exhaustion | Compiler evaluation diagnostic, not fabricated target allocation failure |

## § 11. Normative integration and governance

§ 11(1) Integrate this correction without renumbering existing sections. The following identifies affected owners and anchors; any new subsection number must be checked against the latest repository before insertion. Preserve existing document history and source references.

| Rulebook | Integration |
|---|---|
| `rules/foundations/grammar.md` | §§ 3, 67, 71–72 and new § 72A: versioned set grammar, brace disambiguation and protected literal compatibility |
| `rules/collections/collections.md` | §§ 5.5–5.6a, 15.1–15.5, 16: set literal construction, bounded/dynamic identities, protected arrays and existing error cases |
| `rules/types/types.md` | §§ 17.5 and 24, applicable collection type rules: contextual set typing and inference |
| `rules/types/default_values.md` | §§ 20, 31, 49: empty defaults, omission and allocation-free empty construction |
| `rules/errors/errorhandling.md` | §§ 9, 13, 31–32: literal-only infallible-try exception and protected construction/error boundaries |
| `rules/memory/allocation.md` | § 10(6) and allocation/effect contracts: additional set-literal panic-mode exception, versioned 0.1.1 |
| `rules/concurrency/channels.md` | §§ 5–6, 15, 19–20, 56–57: required CTE fields, default capability set, corrected example, target validation |
| `rules/compiler/compile_time_evaluation.md` | §§ 8, 10, 24–25, 34: owning context contract and canonical transient set construction, no generalized static materialization |
| `rules/compiler/semantic_ir.md`, effect analysis and owning tooling books | Retain required semantic facts; diagnostics, formatter, LSP, versioning and tests |

§ 11(2) Synchronize the owning fragments under `governance/` using the current index and stable owner IDs. `concurrency.channels-v2` owns MD-137; collection construction, semantic CTE, protected literals, allocation effects, parser and tooling capabilities belong to their existing respective owners. Do not duplicate capability identities or claim full implementation on the basis of this decision. Record separate frontend, lowering/runtime and conformance evidence as appropriate. The existing implemented channel creation and `MaxSenders` checks are not invalidated by the decision, but the new paths require verification.

§ 11(3) Once integrated, resolve the design entry MD-137 in `missing-decisions.yaml` using the repository's established resolved-decision workflow and link the applied correction. Do not equate a resolved design with implemented set literals, CTE or channel optional-capability functionality. Update language-version inventories, grammar fixtures, manuals and diagnostic registry as applicable. Keep the correction's provenance and the original decision ID.

§ 11(4) Implement and test incrementally: grammar and recovery; contextual and inferred type resolution; empty/default construction; dynamic/bounded literal ownership and failure handling; protected arrays and the limited infallible exception; semantic CTE and channel validation; IR/lowering/runtime and cross-tool conformance. Each completed stage requires its own regression evidence. Unsupported approved features fail closed until their semantic owners are implemented. No repository changes or test execution are claimed by this document.

## § 12. Explicit scope notes for review

§ 12(1) The owner approved brace literals, contextual and explicit types, nonempty self-inference, empty defaults, ordinary panic/protected recoverable construction, compile-time channel capabilities, and protected fixed-array literals without changing inferred type. These are the locked decisions. The correction applies ordinary collection semantics to bounded sets as well: capacity counts distinct values and runtime structural construction failure follows the same ordinary/protected distinction. This is a derived specification choice, not a separately voted syntax feature. If the owner wants different bounded-set failure behavior, revise that part explicitly before integration.

§ 12(2) The exact resolution strategy for an indirect options value must remain sound and independent of optional optimization. The specified conservative acceptance boundary permits explicit field expressions and established canonical CTE values without silently reclassifying arbitrary runtime locals. This is an integration constraint; it does not promise a general partial-evaluation language feature or a particular runtime layout for `ChannelOptions`.

§ 12(3) No general contract syntax, new keywords, dynamic array population, set spread/range, map literals, static materialization of arbitrary dynamic collections or blanket panic-catching `try` is approved here. Those topics require their own owning rules if introduced later.
