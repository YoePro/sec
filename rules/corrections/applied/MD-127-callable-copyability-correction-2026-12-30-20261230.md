# MD-127 — Callable environment copyability and named non-copyable function types

- **Decision:** MD-127
- **Status:** Owner-approved; normative and governance synchronization required
- **Created:** 2026-12-30
- **Last updated:** 2026-12-30
- **Document revision:** 1.0
- **Sec language version:** 0.1.1
- **Repository baseline:** `YoePro/sec` `main` at `079c010b0cefc6ca352a1110265e77e2c2749a44`

## § 1. Decision D01 — Callable capability and copyability are independent

**§ 1(1)** Callable capability (`fn`, `mut fn`, `-> fn`) determines the authority required to invoke a callable and whether invocation consumes it. Copy classification determines whether its value may be implicitly duplicated. Neither substitutes for the other.

**§ 1(2)** An explicitly declared plain reusable function type (`fn(...) R` or `mut fn(...) R`) admits only callable values whose entire resolved environment is implicitly copyable under `rules/memory/copy_move.md` §§ 3 and 4.7. This includes the absence of an environment, and environments whose independent duplication is legal under the existing trivial-copy and borrowing rules. A known target with a move-only environment must not enter this contract merely because its invocation signature matches.

**§ 1(3)** An inferred closure value retains the copy classification of its complete environment: a move-only owned capture, an exclusive `ref mut` capture, or another non-copyable constituent makes the closure move-only. A consuming `-> fn` remains move-only independently of its environment. Inference, assignment, conversion, abstraction and storage must not lose these facts. An inferred reusable move-only closure is not interchangeable with an explicitly declared copyable callable contract of identical invocation signature.

**§ 1(4)** Copy classification must participate in the resolved semantic type/contract identity where needed to prevent erasure, including generic specialization, aggregate layout/destruction selection, and independently compiled callable boundaries. Individual capture names, creation-site identity and concrete physical environments need not become source-visible type names or parts of the public invocation signature. Do not recover classification from an arbitrary runtime target, infer it from representation size, or select copyability merely because no environment is visible at a use site.

**§ 1(5)** Introducing a value into a copyable callable contract requires a proven compatible copy classification; an unknown or potentially non-copyable environment is insufficient. A copyable closure's environment is duplicated independently as required by the existing closure rules. There is no implicit user-defined clone, hidden allocation, shared mutable alias, or new copy classification. If a legal copy cannot yet be realized by the target representation, lowering must fail closed as an implementation capability limit rather than silently aliasing the environment.

## § 2. Decision D02 — Named non-copyable function types

**§ 2(1)** The existing nominal `@noCopy` policy applies to named native function-type declarations, including reusable callable capabilities. No new keyword, anonymous-type annotation, or variable-level copy-policy override is introduced.

```sec
@noCopy
type CounterAction mut fn() int
```

This type has mutable/exclusive, reusable invocation authority. Its values are explicitly non-copyable and remain subject to ordinary ownership and destruction rules. The corresponding `@noCopy` named type over `fn(...) R` has shared, reusable invocation authority; over `-> fn(...) R` it remains consuming and non-copyable.

**§ 2(2)** A compatible inferred move-only closure may be explicitly converted directly into an appropriate `@noCopy` named function type, preserving its actual environment and transferring ownership using the existing explicit-move rules. Do not implement this conversion by first converting the value to an ordinary copyable function type.

```sec
let mut count := 0
let mut next := capture(ref mut count) fn() int {
    count += 1
    return count
}

let mut action := CounterAction(<-next)
action()
action()
```

`next` becomes unavailable when transfer commits. The exclusive borrow remains tied to the environment now owned by `action`. Repeated invocation is legal with the requisite mutable authority; it is not a consuming call. The original captured storage must outlive the environment's required uses.

**§ 2(3)** The target's nominal copy restriction applies even when the admitted source happens to be copyable. Conversely, an explicitly non-copyable callable cannot be converted into a copyable contract to bypass `@noCopy`. Existing permitted strengthening of invocation authority is separate: an otherwise compatible callable may be explicitly converted to a consuming callable contract if ordinary transfer, nominal compatibility, lifetime, requirements and effect rules permit it. The consuming target then has its existing one-shot invocation semantics.

**§ 2(4)** Named callable guarantees (`@noAlloc`, `@noPanic`, `@noBlock`, `@stackBound`, `@noReentry`), execution requirements, signatures, parameter modes, target/ABI constraints and nominal conversion rules remain independently enforced. `@noCopy` authorizes no otherwise-incompatible operation or relaxation of lifetime, exclusivity, move, pinning, transferability or cleanup.

**§ 2(5)** `@noCopy` is not a linear-use obligation. An ordinary non-copyable callable may be destroyed without being invoked. `-> fn` controls consumption at invocation, not mandatory invocation. The future `@mustUse` linear-type design remains separate; no future linear terminal obligation may be erased by conversion to an ordinary non-copyable or callable type. This correction defines no linear syntax or terminal protocol.

## § 3. D03 — Consequences of existing ownership rules

**§ 3(1)** Named non-copyable callables may be borrowed, moved, returned and stored in aggregate/collection positions under the existing rules. A shared/exclusive reference to a non-copyable callable does not grant permission to copy its referent. In particular, borrowing does not make an otherwise incompatible copyable function-type contract legal. No new structural callable-borrow coercion is introduced.

```sec
fn Execute(action: ref mut CounterAction) int {
    return action()
}
```

**§ 3(2)** A named reusable non-copyable source supplied by value uses ordinary explicit move syntax at a transfer boundary; return boundaries retain existing intrinsically transferring semantics. A fresh inferred closure retains its actual classification even when directly introduced into a compatible context. Parameters, fields, union payloads, arrays, collections, assignments, returns and generics must all respect the same compatibility and ownership rules. Aggregate classification composes from its actual contained types; a non-copyable constituent cannot become copyable because it has an otherwise copyable invocation signature.

**§ 3(3)** The compiler must preserve classification across flow joins, generic substitution, reanalysis, imported signatures and persistent analysis artifacts. No open callable contract may be treated as copyable merely from the known subset of possible dynamic targets. Every possible admitted value must satisfy the copyability contract.

## § 4. Normative synchronization

| Canonical owner | Required integration |
|---|---|
| `rules/declarations/lambda-functions.md` §§ 8–11, 17, 26–28, 36, 38–39 | Integrate the independent copyability contract, named non-copyable callable introductions, inference/escape rules, and composition. |
| `rules/types/types.md` §§ 22.5, 23, 25, 33 | Reconcile resolved type identity, assignability and conversions; do not make a public capture-shape spelling mandatory. |
| `rules/memory/copy_move.md` §§ 3, 4.7, 5–9 | Preserve trivial-copy-only semantics, explicit transfers, reference-copy restrictions and the distinction from invocation consumption. |
| `rules/foundations/attributes.md` §§ 50–53, 68 | Document named native function types as valid nominal `@noCopy` targets; do not permit inline annotation on anonymous types or bindings. |
| `rules/declarations/functions.md` § 25; `rules/declarations/generics.md` | Preserve callable guarantees and copy restrictions through introduction, calls and substitution. |
| `rules/analysis/closure_analysis.md`, `rules/compiler/semantic_ir.md`, `rules/memory/layout.md` § 23A, ABI/MLIR owners where affected | Preserve resolved copy/transfer/cleanup and borrow facts end to end; retain existing native representation when sufficient, never use its physical equality as copy authorization. |

Use the existing section numbering and ownership of rulebooks. Do not introduce a parallel callable model or force a new native ABI/layout merely by this correction.

## § 5. Implementation and acceptance points

Synchronize the existing schema-v2 governance integration `frontend.lambda-functions-v2` in `governance/declarations.yaml`, specifically **DECL-000300**. Preserve its ID. Replace the missing-decision wording with the accepted implementation scope and keep it remaining/partial until supported and verified. Do not mark the separate environment-storage item DECL-000301 or complete-matrix item DECL-000302 implemented by this decision. Synchronize other existing owners only for affected obligations; avoid a duplicate backlog.

1. Resolve and preserve the callable copyability contract in Sema, canonical type identities, named function-type declarations/conversions, generic substitution, overload selection, flow joins, aggregate classification and published analysis/cache facts. Explicitly distinguish copyable reusable types, inferred move-only reusable closures, nominal `@noCopy` callable types and consuming callables.
2. Enforce all value-introduction paths (including arguments, contextual lambda typing, named conversion, storage, assignment, return and generic inference). Reject any weakening of copy restrictions, including attempts through borrowed views or a carrier conversion. Validate explicit transfer and commit semantics without destroying the source on a rejected or uncommitted conversion.
3. Ensure Semantic IR, dialect verifiers, native lowering and cleanup preserve the same copy/move classification. Use existing capability boundaries for not-yet-representable closure environments. The current two-word descriptor is not itself a proof that implicit copying is legal; independent mutable capture state and exactly-once cleanup must remain correct.
4. Synchronize parser/formatter/LSP presentation as required for existing `@noCopy` named-type syntax, resolved callable classification and focused diagnostics. Invalidate incompatible persisted contract/type facts or version them under established cache rules.

### § 5.1 Required conformance matrix

| Test | Expected outcome |
|---|---|
| T01: ordinary named function or non-capturing lambda introduced into plain compatible `fn`/`mut fn` | Accepted, copy remains legal. |
| T02: reusable lambda with trivially copyable owned capture introduced into compatible plain type | Accepted; where copied and invoked, mutable environment copies have independent state. |
| T03: inferred closure with `ref mut` capture, or with a move-only owned capture that it does not consume on invocation | Move-only; ordinary copy rejected, permitted transfer and repeated invocation retain original authority. |
| T04: T03 introduced into explicitly copyable `fn`/`mut fn` through binding, contextual expression, argument, field, return, conversion or generic specialization | Rejected; no erasure or silent duplication. |
| T05: direct `CounterAction(<-next)` and repeated invocation through `ref mut CounterAction` | Legal when lifetime and other contracts permit; original source unavailable after committed transfer. |
| T06: copy of named `@noCopy` callable, or conversion of that value into plain copyable function type, including via a borrowed referent | Rejected, even if a particular environment would otherwise be copyable. |
| T07: ordinary move, return and storage in valid aggregates of a named non-copyable callable | Accepted; aggregate copy rejected and ownership/cleanup preserved. |
| T08: closure with captured borrow escaping through named conversion or aggregate | Rejected if original borrow cannot live that long; no escape repair. |
| T09: `-> fn` and legal capability strengthening | Retain consuming invocation; no inference that ownership transfer of a reusable callable necessarily consumes its invocation. |
| T10: named callable effect/stack/reentry or execution requirements, generic/imported boundaries and reanalysis | Existing checks preserved; copyability cannot be erased by any boundary or stale metadata. |
| T11: native supported copies, moves, calls and destruction; unsupported environment/representation | Correct independent state and cleanup, or named fail-closed capability rejection; no partial successful artifact. |

Tests must use the existing test infrastructure and report actual execution evidence. A frontend-only pass is not proof of native closure support.

## § 6. Closure

Once the approved decisions are integrated into the owning rulebooks and affected governance is synchronized, remove **only MD-127** from `missing-decisions.yaml` under the repository closure convention. Preserve the registry's `last_id`, other records and their statuses; update its date. Archive this correction in the existing applied-corrections location. Implementation progress remains in the existing governance items until verified. No new MD is required for the already decided 0.1.1 scope, and the future linear-type design is not closed by this correction.
