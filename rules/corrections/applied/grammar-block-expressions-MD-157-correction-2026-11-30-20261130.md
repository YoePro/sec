# Grammar correction — Value-producing block expressions and MD-157

- **Language version:** Sec 0.1.1 (general block expressions); MD-157 reconciles the previously specified unsafe expression form in Sec 0.1 with the explicit-return model
- **Document revision:** 1.0
- **Created:** 2026-11-30
- **Last updated:** 2026-11-30
- **Status:** Owner-approved block-expression design; normative integration and implementation pending
- **Decision:** MD-157 — `unsafe-block-expression`, resolved through a general grammar correction
- **Repository baseline:** `YoePro/sec`, main `fb92bceeff678023c746762aa7d7d37b451b13b4`
- **Primary rulebook:** `rules/foundations/grammar.md`
- **Related rulebooks:** `rules/memory/unsafe.md`, `rules/declarations/functions.md`, `rules/foundations/operators.md`, `rules/errors/errorhandling.md`, `rules/errors/runtime_checks.md`, `rules/types/types.md`, `rules/memory/ownership.md`, `rules/memory/borrowing.md`, `rules/memory/references.md`, `rules/memory/destruction.md`, `rules/compiler/semantic_ir.md`, `rules/tooling/formatter.md`
- **Governance owners:** `frontend.grammar-conformance`, `frontend.unsafe`; coordinate with existing control-flow, error-handling, ownership, Semantic IR and tooling owners
- **Related decisions:** MD-133 (explicit returns in spawn blocks), MD-137 (set literals), MD-079 (direct unsafe call)

## § 1. Purpose and approved decision

§ 1(1) Introduce one general synchronous value-producing block expression. An unsafe block expression is the same result-producing construct with a lexically scoped unsafe authorization. Unsafe does not have a separate result inference model.

§ 1(2) The owner-approved principle is explicit value-bearing `return`, consistent with MD-133. A final expression statement is not an implicit return. A block used to supply a value must produce that value explicitly on every normally completing path. This replaces the earlier unsafe example that implicitly returned its last expression.

§ 1(3) Existing statement blocks, unsafe statements, direct unsafe calls and spawn blocks remain valid with their existing independent contracts. No implicit function, lambda, allocation, task, thread or process is created by a block expression.

§ 1(4) The general expression form is a Sec 0.1.1 extension. The unsafe expression form was already described in the Sec 0.1 unsafe book but was not present in the consolidated grammar. Integrate the explicit-return correction there and implement the shared grammar and semantic model for Sec 0.1.1. Do not silently advertise the general new form as previously implemented Sec 0.1 syntax.

## § 2. Source grammar

§ 2(1) Retain `Block` in grammar § 45 and `ReturnStatement` in § 48 without changing their productions. Add the following production to a new stable subsection, proposed § 67A (check availability before integration):

```text
BlockExpression
    ::= Block

UnsafeBlockExpression
    ::= "unsafe" BlockExpression
```

§ 2(2) Add `BlockExpression` and `UnsafeBlockExpression` to the `PrimaryExpression` alternatives in grammar § 67. `Block` supplies the existing brace-delimited sequence of statements. The distinction between a statement block and a block expression belongs to the enclosing syntactic production and is retained in the AST and CST. The disambiguation rules in § 3 below are normative when a bare brace can also start a set literal.

§ 2(3) A block expression may occur in ordinary expression positions, including initializers, assignment sources, return operands, arguments, grouped expressions and operands, subject to the existing contextual grammar, typing, ownership and effect restrictions. Ordinary postfix and infix continuations follow its closing brace. It is not intrinsically an assignable Place; a returned reference may provide ordinary referent access under the existing reference rules.

§ 2(4) Preserve grammar § 64: at statement start, `unsafe {` introduces `UnsafeStatement`. In an expression-required position, `unsafe {` introduces `UnsafeBlockExpression`. The direct `UnsafeCallExpression` in § 91 is unchanged. An ordinary leading brace in a position that explicitly requires an existing statement body still denotes that body. No new standalone anonymous statement-block production is introduced by this correction.

§ 2(5) Examples (assuming `Validate` is an ordinary safe validation function, `pointer` is a valid typed pointer and `Read` is an unsafe callable returning a value):

```sec
let value := unsafe {
    Validate(pointer)
    return pointer.Read()
}
```

```sec
let value := {
    Validate(pointer)
    return unsafe pointer.Read()
}
```

```sec
let value := {
    let scaled := input * 2
    return scaled + 1
}
```

Invalid in a value-required position:

```sec
let value := unsafe {
    Validate(pointer)
    pointer.Read()
}
```

The existing unsafe statement remains valid, subject to ordinary discarded-result rules:

```sec
unsafe {
    Validate(pointer)
    pointer.Read()
}
```

## § 3. Brace disambiguation and compatibility with MD-137

§ 3(1) Preserve all existing explicitly delimited block positions: callable bodies, `if`, loop and other control-flow bodies, spawn bodies, handler bodies, and contextual match-arm blocks. A brace required by one of those productions is not reinterpreted as a general block expression or a set merely because a type would make that interpretation attractive.

§ 3(2) In a general expression position, the unprefixed brace forms of MD-137 retain their established meaning. The empty brace pair is an empty set literal, and a complete brace-delimited comma-separated sequence of element expressions, including a single expression without a comma, is a set literal. Its typing follows MD-137. An expected scalar type does not turn a syntactically valid set literal into a block expression.

```sec
let numbers := { 1, 2, 3 }
let singleton := { 1 }
let empty: set[int] := {}
let number := { return 1 }
```

§ 3(3) Where the bare-brace contents do not form a complete set-literal element sequence and instead form a statement block, parse a `BlockExpression`. A top-level `return`, declaration or other statement-only syntax distinguishes the block form. Nested expressions and delimiters must be recognized according to their own grammar: a `return` inside a lambda, nested block expression or match arm does not by itself classify the surrounding brace pair. A syntactically valid block lacking a value return is a block-result semantic error, not a set-literal conversion.

§ 3(4) Disambiguation is syntactic, independent of symbol lookup, inferred types, overload resolution and target capabilities. The parser may use bounded syntactic lookahead or equivalent grammar recognition over balanced delimiters. Preserve the set interpretation where both complete productions could accept a single expression. Malformed input receives a focused syntax diagnostic; do not recover by deleting statements or commas or by silently changing the meaning of a valid set literal. Physical newlines do not become separators between set elements. Typed set literals remain unambiguous and follow MD-137.

§ 3(5) `unsafe { ... }` in expression position is always a block expression, never a set literal. For a set result from such a block, return the set explicitly. Existing typed struct literals, empty lists and array literals retain their own grammars. This correction does not introduce map literals.

§ 3(6) Preserve the existing contextual match-arm rule in grammar § 56(2), which permits a final expression to supply a match arm's value. That rule is not a general block-expression return rule. Where an enclosing construct already selects a contextual block production, use grouping to request a general block expression as a distinct expression operand when necessary. Do not reinterpret existing match-arm blocks or add a new local return boundary to them by default.

## § 4. Result type and explicit return boundary

§ 4(1) A block expression introduces a local result boundary. A `return` belonging to that boundary completes the block expression, not the surrounding function. A statement block does not introduce such a boundary. This distinction is lexical, not dependent on the runtime type of an expression.

§ 4(2) Resolve a `return` to the nearest enclosing applicable return boundary. Ordinary functions, methods, lambdas and spawn bodies keep their own boundaries. Nested statement blocks, including `if` branches and unsafe statements, do not introduce new ones. A nested block expression establishes its own local result boundary. A nested callable is never bypassed to return to an outer block expression.

```sec
fn Calculate(input: int) int {
    let intermediate := {
        if input == 0 {
            return 1
        }
        return input
    }
    return intermediate + 2
}
```

§ 4(3) Infer one complete block result type from its reachable explicit value-bearing returns, using ordinary contextual typing, assignability, literal typing and existing inference rules. An expected type may provide context where those rules allow it. It is not permission to insert implicit conversions outside the existing rules. No arbitrary common union, universal type, boxing, implicit reference conversion or numerical coercion is introduced. Return type alone does not select a callable overload.

§ 4(4) Every reachable path that normally completes a value-producing block expression must return a compatible value. Bare `return` and reachable fallthrough cannot supply a value. A block with incompatible return values is invalid; a last expression does not supply missing returns. Noncontinuing paths, such as a definite panic or a provably nonterminating path, need not produce a value. A block with no reachable value-returning path cannot infer a result type from nothing; existing contextual typing and reachability rules may establish a type for a noncontinuing expression, but this correction adds no new bottom type or implicit result type.

§ 4(5) The block result is a single value. An explicit `return <- value` follows the existing terminal transfer spelling in grammar § 48; the marker remains optional where an ordinary owning return permits omission. Ordinary return assignability, ownership and borrow rules apply to the result of the block. The returned expression is evaluated once.

§ 4(6) The construct executes synchronously at its expression position. It does not create an independent callable ABI, closure environment, capture list or execution context. Ordinary outer bindings are accessible under their existing lexical scope and ownership rules. Preserve existing function and lambda return-type requirements. Amend the overbroad sentence in functions § 3 (MD-133 amendment) that calls spawn the only inferred-return construct: ordinary callable declarations still require their explicit return types; block expressions infer their expression result, not a callable signature.

§ 4(7) An ordinary statement-block `return` still targets the nearest existing applicable return boundary; for an unsafe statement directly inside a function this is the function. An unsafe statement inside a block expression targets that block expression unless a nested callable or nested block expression intervenes. Do not rewrite such statements into expression blocks.

## § 5. Control flow and error handling

§ 5(1) Execute the selected block body in ordinary statement order. Preserve existing expression evaluation order relative to enclosing operands. Enter only if the containing expression path is reached. The local return edge joins the block expression's result continuation; no subsequent statement in that body executes on the returned path.

§ 5(2) Existing lexical loop and switch control flow, including legal `break`, `continue` and `fallthrough`, retains its ordinary target and validity restrictions. This is a synchronous lexical block, not a new function boundary. A legal transfer that leaves the block without continuing the enclosing expression must perform the applicable cleanup and must not manufacture a block result. Do not add new control-transfer targets or permit a transfer forbidden by the owning control-flow rules.

§ 5(3) As an integration consequence of the local explicit-return boundary, an unhandled bodyless `try` inside a block expression uses the nearest block result's established compatible `Result` or `Option` channel, just as a spawn body uses its own result channel under MD-133. It does not silently bypass the block result and return from the enclosing callable. This local propagation rule applies to fallible assignments as well. A complete compatible result channel must be established through the block's explicit returns and ordinary contextual typing; no wrapper, error union, or cross-channel mapping is inferred solely because `try` occurs.

```sec
let result: Result[int, ReadError] := {
    let value := try ReadValue()
    return Ok(value)
}
```

In this illustrative example, `ReadValue()` returns `Result[int, ReadError]`. Failure returns `Err` as the block result; it is not an implicit return from the enclosing function. A block whose result is `int` cannot propagate `ReadError` through that result merely because the surrounding function returns a compatible `Result`. Use a local handler or an explicit compatible block result and propagate it outside the block under the normal rules.

§ 5(4) A `try` applied to the completed block result, where legal, follows the existing enclosing expression-boundary rules. Keep independent nested `try` boundaries, local handlers, first-failure order and panic semantics. This correction neither introduces an exception catcher nor turns arbitrary panic into a result. The ordinary rules for explicitly protected operations and must-use results remain in force.

§ 5(5) The effect of every reachable operation in the block, including its cleanup, belongs to the enclosing execution. A local result boundary does not hide allocation, blocking, panic, cancellation, unsafe obligations, I/O, volatile operations or other effects. Existing context requirements are inherited from the enclosing execution and are checked as usual. No new effect guarantee is inferred simply from the use of braces.

## § 6. Scope, ownership, borrowing and cleanup

§ 6(1) A block expression establishes an ordinary lexical scope for its local declarations. Shadowing, declaration visibility and lookup follow existing rules. It does not implicitly copy or capture enclosing values. Actual moves and mutations of outer Places affect their ordinary availability and state after the block; there is no automatic rollback because the block later returns an error value.

§ 6(2) The local result is prepared and transferred before destruction of local owners that no longer own it. All still-owned local values, defers and applicable temporaries are cleaned on each exiting path in the existing order. Cleanup must finish before the containing expression continues. A moved result must not also be destroyed by block cleanup. If a local value remains owned on another path, its cleanup remains path-sensitive under existing availability rules.

§ 6(3) Reference results must satisfy ordinary origin, lifetime, authority and escape analysis. A returned reference cannot outlive a local referent destroyed on block exit. A reference to valid surrounding storage can be returned when its actual lifetime and borrow obligations permit. Moving an owning result may transfer valid backing relations as already permitted by ownership rules; do not equate return of an owner with escape of a borrow into destroyed local storage.

§ 6(4) Preserve borrow exclusivity, partial availability, nested reborrows, destruction and temporary full-expression rules. Do not extend local lifetimes by hiding an allocation or materializing an implicit closure. Any implementation bookkeeping is subject to existing target/project restrictions.

## § 7. Unsafe authorization — MD-157

§ 7(1) `UnsafeBlockExpression` applies ordinary block-expression semantics without modification, with the unsafe lexical authorization defined in unsafe § 4. Its lexical unsafe context begins and ends with that block and does not authorize operations in the surrounding expression or following statements.

§ 7(2) Replace unsafe § 4(4) with the explicit-return example in § 2(5) above. Replace § 4(5) with a reference to the canonical general block-expression production and result rules. Explicitly retain the existing statement form and § 4(9) preference for the direct single-call form when only one unsafe call needs authorization.

§ 7(3) Unsafe authorization is not a result type qualifier, proof of pointer validity, lifetime extension, ownership bypass or effect guarantee. All existing unsafe obligations, trusted facts, and type, borrow, reference, effect and target checks remain applicable. A safe outer scope can consume the returned result only under its normal semantic contract. No unchecked assumptions may be invented because the result was computed in an unsafe block.

§ 7(4) Replace the unsafe § 51(1) formatter example with the explicit-return form. Update § 53(1) and § 54(1) to cover statement and expression variants distinctly, including missing return and authorization-boundary regressions. Update § 55(2) to summarize direct call, unsafe statement and unsafe expression without a separate return rule.

## § 8. Frontend, Semantic IR and tooling

§ 8(1) AST/CST retain whether a brace body is a statement block, contextual match arm, set literal, ordinary block expression or unsafe block expression. Retain all delimiters, statements, source ranges, local return targets and unsafe marker provenance. Do not infer this distinction from the type after parsing. Formatter preserves the chosen construction and never inserts `return` or converts a set literal to a block as ordinary formatting.

§ 8(2) Sema establishes lexical scopes, result type, reachable result paths, explicit return targets, typed propagation targets, ownership and borrow state, cleanup edges and actual effects before emission. Mandatory errors include missing value return, incompatible result types, illegal returned-reference lifetime, invalid propagation, and ordinary unsafe-obligation failures. An implementation limitation is not a language-level error.

§ 8(3) Semantic IR must retain a local result continuation distinct from callable return and from spawn completion, plus the ordered execution of the block body, cleanup, transferred result, provenance and effects. Each continuing predecessor must supply a compatible initialized result. A legal noncontinuing predecessor supplies no result. Existing CFG/Place/ownership/cleanup operations may express this contract; no new dialect opcode, schema version, hidden callable or runtime mechanism is mandated. Lowering may use a join value, destination storage or equivalent verified representation, preserving move-only and nontrivial destruction semantics.

§ 8(4) A normal result edge may become executable only after its required block cleanup. The verifier must reject missing or incompatible result inputs, incorrect callable-return edges, result use before initialization, invalid escape, double destruction or loss of required unsafe/effect provenance. Backend transformations must preserve the observable control flow, evaluation order and cleanup.

§ 8(5) Parser recovery, formatter, LSP, semantic highlighting, hover and diagnostics must agree about the local boundary. Use existing diagnostic identities when their meanings match; allocate any genuinely needed new identity through the central registry. A missing-return message should explain that a final expression is not an implicit return and suggest an explicit `return` only when that is the apparent intent. Do not silently rewrite invalid code or weaken a must-use error.

## § 9. Required conformance coverage

Each row is a separate acceptance criterion. Examples assume the relevant declarations and ordinary type/borrow/effect preconditions are supplied. Tests of unsupported target lowering remain fail-closed until implemented; do not claim implementation completion on the basis of parser acceptance.

| ID | Case | Required result |
|---|---|---|
| B01 | `let x := { return 1 }` | Valid; ordinary integer result |
| B02 | Local declaration followed by explicit return | Valid; lexical scope and result |
| B03 | Unsafe expression with explicit value return | Valid if unsafe obligations hold |
| B04 | Unsafe expression ending in a nonvoid call without return | Mandatory missing-result error |
| B05 | Ordinary block expression with declarations but no return | Mandatory missing-result error |
| B06 | Existing unsafe statement ending in a call | Existing discarded-result semantics |
| B07 | Direct `unsafe pointer.Read()` | Existing direct-call authorization |
| B08 | Ordinary block calling unsafe function without authorization | Mandatory unsafe error |
| B09 | Ordinary block with explicitly authorized call | Valid subject to obligations |
| B10 | Two branches both return compatible values | Valid single result type |
| B11 | One returning branch, one reachable fallthrough | Error |
| B12 | One returning branch, one definite panic | Valid result typing; panic effect retained |
| B13 | Bare return on a continuing result path | Error |
| B14 | Incompatible return types | Error; no implicit union |
| B15 | Contextual numeric literal return | Existing literal typing |
| B16 | Local return followed by outer function work | Outer function continues |
| B17 | Unsafe statement return in ordinary function | Returns from function |
| B18 | Unsafe statement return inside block expression | Returns from that expression |
| B19 | Nested block expressions | Innermost applicable return boundary |
| B20 | Nested lambda return | Lambda boundary unchanged |
| B21 | Existing spawn block with explicit return | MD-133 unchanged |
| B22 | Existing spawn block with discarded final call | MD-133 void result unchanged |
| B23 | `{ 1, 2, 3 }` | Set literal under MD-137 |
| B24 | `{ 1 }` | Singleton set; not scalar result |
| B25 | `{}` with expected set type | Empty set |
| B26 | Untyped `{}` | Existing set inference error |
| B27 | `{ return 1 }` with expected scalar type | Block expression |
| B28 | Typed set literal | Existing set grammar |
| B29 | Missing set comma | Syntax error; no silent semantic rewrite |
| B30 | Existing contextual match-arm block | Existing final-expression arm rule |
| B31 | Grouped block expression in match result position | Local explicit-return semantics |
| B32 | Nested lambda with return inside set element | No misclassification of outer braces |
| B33 | Block expression as callable argument | Ordered single evaluation |
| B34 | Postfix/infix continuation after closing brace | Ordinary expression grammar |
| B35 | Unreached short-circuit operand containing block | No body effects |
| B36 | Outer binding moved into block result | Correct outer availability |
| B37 | Local move-only result | No duplicate destruction |
| B38 | Nontrivial local not returned | Exact-once cleanup |
| B39 | Local defer and result transfer | Existing ordering before continuation |
| B40 | Reference to destroyed local returned | Lifetime error |
| B41 | Legal reference to surrounding storage returned | Preserved origin and authority |
| B42 | Conflicting mutable borrow | Ordinary borrow error |
| B43 | Local `try` with compatible block Result | Failure produces block result |
| B44 | Local `try` with compatible block Option | Absence produces block result |
| B45 | Local `try` with incompatible scalar result and compatible outer function | Error; no hidden bypass |
| B46 | Local handler resolves error before value return | Valid according to handler rules |
| B47 | Outer `try` on block Result | Existing propagation of completed result |
| B48 | Panic inside protected operation | Existing panic semantics; not arbitrary catch |
| B49 | Legal enclosing-loop transfer from block | Correct cleanup; no fabricated result |
| B50 | Unsafe authorization outside closing brace | Rejected when no other authorization exists |
| B51 | Unsafe result with unproven lifetime/authority | Ordinary safety diagnostic |
| B52 | Block inside `@noPanic` with reachable panic | Guarantee fails |
| B53 | Block in context requiring allocation restriction | Ordinary effect validation |
| B54 | Malformed/unclosed block | Focused recovery retaining subsequent source |
| B55 | Formatter round trip across brace forms | Preserved AST meaning and explicit returns |
| B56 | Semantic IR return target incorrectly set to function | Verifier rejection |
| B57 | Semantic IR continuing edge missing result | Verifier rejection |
| B58 | Semantic IR result used before required cleanup | Verifier rejection |
| B59 | Unsafe marker/provenance removed in lowering | Verifier or lowering rejection |
| B60 | Existing ordinary callable missing declared return type | Still rejected |

## § 10. Normative integration and governance

§ 10(1) Preserve existing section numbers. The following is an integration map, not a direction to replace unrelated chapters. Add paragraphs or stable lettered subsections after checking their availability in the actual integration revision. Record the correction date and history in each modified book.

| Owner | Required integration |
|---|---|
| `rules/foundations/grammar.md` §§ 45, 48, 56, 64, 67, 91 | Add shared block-expression syntax and brace disambiguation; define local return target; preserve existing contextual block precedence; distinguish direct unsafe call and unsafe statement. Proposed new § 67A. |
| `rules/memory/unsafe.md` §§ 4, 51, 53–55 | Replace implicit-tail examples; reference shared grammar and result rules; add acceptance tests for both forms. |
| `rules/declarations/functions.md` §§ 3, 12–14 | Qualify MD-133's exclusive inference wording; retain explicit callable signatures and return semantics. |
| `rules/errors/errorhandling.md` § 12, § 23; `grammar.md` § 43(2) | Describe the local block result propagation boundary; retain existing compatibility rules. |
| `rules/memory/ownership.md`, `borrowing.md`, `references.md`, `destruction.md` | Cross-reference local return transfer, cleanup and lifetime analysis where relevant; preserve existing owning rules. |
| `rules/compiler/semantic_ir.md` and owning lowering specifications | Represent verified local result/cleanup flow; no mandatory new opcode or schema without a separate implementation need. |
| `rules/tooling/formatter.md`, parser recovery and LSP rules | Preserve syntactic distinction and explicit return, including error recovery. |
| MD-137 correction and its grammar integration | Qualify exclusion of general block expressions: they are now independently authorized by this correction; retain set syntax and block-position precedence. Do not reopen MD-137's collection/error semantics. |
| MD-133 correction and its integrated anchors | Keep explicit spawn returns, separate child boundary and lifecycle; qualify statements excluding general block expressions only insofar as this later correction adds them. |

§ 10(2) Update existing `frontend.grammar-conformance` and `frontend.unsafe` governance entries and link relevant existing semantic/control-flow, error-handling, ownership and tooling entries. Record the new implementation work, tests and remaining boundaries under the existing owners; do not create an independent duplicate governance ledger. Do not mark an unimplemented path implemented. No previously completed package is automatically reopened merely because an additional source form is specified.

§ 10(3) Close MD-157 in `missing-decisions.yaml` only when this correction is integrated, recording that the design was resolved by the general block-expression grammar rather than by a special unsafe-only grammar. Keep source implementation status distinct from the decision status. The approved design does not itself constitute passing compiler tests.

§ 10(4) Integration notes for review: the version split in § 1(4), the syntactic choice preserving singleton/empty sets in § 3, the local `try` propagation boundary in § 5(3), and retaining ordinary lexical loop transfers in § 5(2) are explicit integration choices derived from the agreed design and existing rules. The owner explicitly approved general block expressions, explicit return and unsafe symmetry, but did not separately vote on these detailed integration consequences. Review them as such; they are not claims about existing parser behavior. If an owning rule independently forbids a particular transfer, preserve that restriction rather than treating this correction as a blanket override.

## § 11. Source anchors and scope limits

§ 11(1) Source verification used repository main `fb92bceeff678023c746762aa7d7d37b451b13b4`. The relevant unsafe book is dated 2026-09-02 (revision 2.1, last updated 2026-10-18); the grammar book is dated 2026-08-02 (revision 1, latest recorded update 2026-11-23). The unsafe expression example in §§ 4(4)–(5) is real normative text, not an implementation inference. The grammar's existing statement and direct-call productions do not define that expression form.

§ 11(2) MD-133 was reviewed in `rules/corrections/applied/MD-133-spawn-block-return-type-correction-2026-11-24-20261124.md` and its integrated grammar § 89(4). MD-137 is still open in the baseline ledger; the owner-approved correction `MD-137-set-literals-channel-capabilities-v0.1.1-correction-2026-11-24.md` was reviewed as a separate local design artifact, especially §§ 1(5), 2(1)–(6) and 3(3). Its integration is a dependency for the set-literal compatibility tests, not evidence that set literals already parse at the baseline.

§ 11(3) This correction introduces no general implicit tail-return semantics, conditional expression syntax, new keyword, block-local callable type, general compile-time execution permission, map literal, new error type or unsafe runtime flag. Existing match-arm result rules and direct unsafe calls remain independent. It does not claim that every hypothetical block usage is already implemented, and does not authorize unrelated changes to packages, allocation or the language's generic model.
