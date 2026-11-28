# MD-153 — Arena reset headroom

- **Document type:** Normative correction
- **Document revision:** 1.0
- **Status:** Owner-approved design; pending rulebook integration and implementation
- **Decision date:** 2026-11-27
- **Language version:** Sec 0.1.x (v0.1.1 member addition; no new grammar)
- **Repository baseline:** `674cddf25c8a9f879018e1059310e04d7c9853f6`
- **Decision:** MD-153
- **Governance owners:** `analysis.arena`, `lowering.sec-mlir-package19`
- **Depends on:** MD-140, canonical Arena and reference validity semantics
- **Primary rulebook:** `rules/memory/arena.md`

## § 1. Scope and approved decision

**§ 1(1)** Add one read-only boolean instance property to the compiler-known `Arena` type. The property reports whether the current Arena epoch mechanism has headroom for one successful epoch advancement.

**§ 1(2)** A positive observation may establish a nonexhaustion proof for a subsequent `Reset()` of the same ArenaDomain while that proof remains valid.

**§ 1(3)** An unproven reachable Reset exhaustion path produces a configurable informational diagnostic, independently of the selected epoch width. The diagnostic proposes checking the property before Reset.

**§ 1(4)** MD-140 remains authoritative for Reset failure: `Reset()` returns `void`, and exhaustion panics with `panic.arena-epoch-exhaustion` before committing any Reset transition. This correction does not create a fallible Reset, change the panic reason, expose the epoch counter or width, or permit rekeying during Reset.

**§ 1(5)** The property is an addition to the existing Arena member surface, not a new language construct. Existing programs not using the property retain their MD-140 Reset semantics. Diagnostic policy may affect whether analysis succeeds, but cannot change runtime semantics.

## § 2. Exact public member contract

**§ 2(1)** The canonical source-visible member signature is:

```sec
property HasResetHeadroom: bool
```

This is signature notation for a compiler-known get-only member, not a proposal for a bodyless user-defined property declaration. `Arena` remains a semantic builtin under `arena.md` § 5. The compiler must expose the member through the canonical Arena identity; no second source-defined Arena type is introduced.

**§ 2(2)** The property is readable through an available Arena owner or an otherwise legal shared or exclusive reference to that Arena. It requires read authority, not exclusive mutation authority. Ordinary lifetime, availability, borrow and access restrictions remain mandatory.

**§ 2(3)** The result is exactly `bool`. There is no setter, `try set`, callable overload, mutable reference to the result, or independently stored public field. Reading the property does not consume, copy or move the Arena.

**§ 2(4)** The getter is allocation-free, nonblocking and panic-free. It has no alternate/failure result, no provider invocation, no allocation or deallocation, no cursor mutation, no invalidation, no epoch increment, no state-version increment, and no transfer of backing ownership. It does not reserve or consume headroom.

**§ 2(5)** The getter is not an authorization to Reset. In particular, it does not establish exclusive access, absence of live validity-preserving dependencies, legal execution affinity, or compliance with unrelated profile restrictions.

**§ 2(6)** Example (inside a function with the appropriate `AllocationError` propagation channel):

```sec
let mut arena := try Arena.WithCapacity(4096)
if arena.HasResetHeadroom {
    arena.Reset()
}
```

The ordinary Arena creation, borrowing and destruction contracts continue to apply. The example illustrates the guard, not a new constructor or failure policy.

## § 3. Meaning of the returned value

**§ 3(1)** The query uses the canonical resolved logical epoch representation of the current ArenaDomain. For a retained numeric epoch with current value `E` and largest valid value `MaxEpoch`, the result is:

```text
HasResetHeadroom = E < MaxEpoch
```

`MaxEpoch` is the same limit used by MD-140 Reset lowering. The getter must not advance the epoch merely to test it. If reserved representations exist, the canonical next-epoch validity rule governs rather than an independent arithmetic assumption.

**§ 3(2)** A nonnumeric representation supplies the equivalent predicate: whether the next epoch can be established by the existing advancement mechanism without exhaustion. A representation may not substitute a potentially failing allocation, blocking operation, or panic for the query. If the selected representation cannot provide a conforming getter, that member use remains a target capability failure until a valid realization exists.

**§ 3(3)** Reaching the maximal epoch is a successful Reset under MD-140. The property becomes `false` at that epoch. It remains false on repeated reads while that ArenaDomain and epoch remain unchanged. Ordinary allocation does not advance the epoch and does not by itself change this result.

**§ 3(4)** The result is `true` when the canonical analysis has legitimately eliminated the ArenaDomain's runtime epoch mechanism under `arena.md` §§ 39(6), 105. This case has no epoch-exhaustion branch. The logical invalidation effects of Reset remain intact.

**§ 3(5)** The result may be folded to `true` when a proof establishes at least one remaining valid advancement at the queried point, or to `false` when retained-epoch exhaustion is established. Unknown headroom is not equivalent to either boolean constant. In the retained, unproven case the getter computes the actual predicate at runtime.

**§ 3(6)** Metadata elimination remains governed by MD-140. A compiler may not remove otherwise-required epoch metadata, select a different width, or silently change the resolved representation to make the property return `true`. The selected epoch policy and elimination facts are shared by all observations and Reset operations in the relevant ArenaDomain; inconsistent independent decisions by compiler passes are invalid.

**§ 3(7)** No numerical remaining count, epoch width, current counter or maximum epoch becomes source-visible through this property. The 64-bit default and all permitted shorter widths share the same boolean contract. A finite headroom result is not a promise of any particular number of additional Reset operations beyond one.

**§ 3(8)** A false result permits ordinary program logic to avoid Reset, or to release and create an Arena under the existing legal API. Such creation has its ordinary fresh-domain and backing-lifetime requirements; the getter itself neither releases nor recreates an Arena. No stale handle may become valid through the query.

## § 4. Flow-sensitive headroom proof

**§ 4(1)** On a control-flow edge that establishes a true result from `HasResetHeadroom`, Sema/analysis may record a proof of one nonexhausting epoch advancement for the observed ArenaDomain at the observed epoch state. The receiver must resolve to the same canonical domain as the subsequent Reset. Source spelling or variable-name equality is insufficient.

**§ 4(2)** The canonical supported form is:

```sec
if arena.HasResetHeadroom {
    arena.Reset()
}
```

If the Reset satisfies its existing ownership and dependency requirements, the true edge proves absence of the exhaustion panic. No independent exhaustion check is required on that edge when lowering can consume the proof. The Reset still performs its normal state transition and invalidation.

**§ 4(3)** The same proof may be obtained through semantically equivalent boolean flow, immutable local bindings, negated early-return guards, or existing analysis facts, when the exact origin and truth of the observation remain established. For example:

```sec
let canAdvance := arena.HasResetHeadroom
if canAdvance {
    arena.Reset()
}
```

The stored boolean is not a durable capability or reservation. Its proof value depends on the current domain and epoch, not merely its value being `true`.

**§ 4(4)** A successful Reset invalidates a one-advance proof for subsequent Reset operations unless an independent proof establishes further headroom. A fresh read may establish another proof.

```sec
if arena.HasResetHeadroom {
    arena.Reset()
    arena.Reset() // The first observation alone does not prove this advance.
}
```

**§ 4(5)** Any intervening operation that may advance the epoch, end the domain, replace the observed owner with another domain, or obscure the required identity/state relation invalidates the applicable proof unless the owning analysis establishes that the relevant state remains unchanged. Unknown calls with sufficient access to mutate the observed Arena are conservative proof barriers. Moving an owner does not inherently advance the epoch; preservation across a move requires proof of the same domain and valid access at the destination.

**§ 4(6)** Ordinary allocation and other operations proven not to change the relevant epoch/domain do not by themselves invalidate this proof, even if they advance the distinct Arena state version. Proof tracking must therefore distinguish epoch dependencies from general owner-state mutations (`arena.md` § 92).

**§ 4(7)** At a control-flow join, retain the proof only if it holds on every reachable incoming path for the subsequent receiver. A loop cannot reuse a single true observation to justify arbitrarily many advancing iterations. A fresh dominating observation per iteration is sufficient when no intervening invalidating action occurs.

**§ 4(8)** A true observation for one ArenaDomain never proves headroom for another, even if they use the same backing address at different times, share a provider, or have identical types and layouts. No address-only identity test is sufficient.

**§ 4(9)** A false observation does not authorize any Reset. It may establish exhaustion for a retained unchanged epoch. If such a Reset is executed, MD-140 still governs its panic and pre-commit state. This correction does not introduce a new source-level mandatory diagnostic merely because exhaustion is statically established; existing reachability, effect, and profile rules govern.

**§ 4(10)** Proofs are local to their validated semantic context and compatible compilation snapshot. Interprocedural propagation is permitted only through established identity, access and effect facts. No new general boolean-contract language, concurrency synchronization primitive, or trust annotation is introduced.

## § 5. Ownership, effects and panic guarantees

**§ 5(1)** The getter does not invalidate ordinary references or stale-capable handles and does not end a backing borrow. Reading it does not resolve any lifecycle or cleanup obligation.

**§ 5(2)** The getter contributes no allocation, blocking or panic effect of its own. Evaluation of the receiver expression and surrounding expressions retains its actual effects. A legal getter does not make a potentially panicking receiver expression panic-free.

**§ 5(3)** Under `effect_analysis.md` §§ 23(6), 26(4), a valid headroom proof removes only the `panic.arena-epoch-exhaustion` cause for the protected Reset. A callable annotated `@noPanic` may therefore use a guarded Reset when every remaining reachable operation and cleanup action satisfies the guarantee.

**§ 5(4)** An unguarded or inadequately guarded Reset with retained, unproven epoch headroom continues to contribute `MayPanic`. An invalidated guard cannot satisfy `@noPanic`. Mandatory effect diagnostics and target restrictions remain in force regardless of advisory diagnostic policy.

**§ 5(5)** The existing borrow and invalidation checks are independent. A live reference that would cross Reset still makes that Reset invalid on a proven-positive headroom path. No getter or guard turns an ordinary Arena into a concurrently mutable object. No synchronization or ISR permission is inferred solely from the getter being nonblocking and panic-free.

**§ 5(6)** A retained dynamic epoch comparison and advancement use the canonical target representation, including multiword representations where required. The getter must preserve normal Arena access guarantees without introducing a racy read, hidden lock or unsupported target assumption. Context legality is assessed by the existing access and profile rules.

## § 6. Informational diagnostic

**§ 6(1)** Register one configurable advisory definition with default severity `Information` for a reachable, otherwise semantically valid `Arena.Reset()` whose retained epoch exhaustion has not been proven impossible. The trigger is an unproven bound relative to available headroom at that Reset, including unknown repetition in a loop, recursion, calls, or an unknown starting epoch. It is not necessary that the Reset occur syntactically in a loop.

**§ 6(2)** The trigger applies identically to **all** permitted logical epoch widths, including 64 bits. Width is an input to proof, never a severity or suppression criterion. A profile's typical lifetime or expected reset frequency cannot replace a proof. No special default exemption is introduced for Hosted or 64-bit targets.

**§ 6(3)** Do not emit the advisory for a Reset whose nonexhaustion is proven (including a valid property guard), whose epoch mechanism is legitimately eliminated, or whose path is proven unreachable. A source operation already invalid for independent ownership/type reasons must retain its mandatory diagnostic; avoid misleading secondary advice that suggests the invalid operation becomes legal merely by checking headroom.

**§ 6(4)** Proposed stable symbolic name for registry integration:

```text
arena.reset-headroom-unproven
```

Canonical English diagnostic message:

```text
Cannot prove that this Arena.Reset() has sufficient validity epoch headroom.
```

Suggested help:

```text
Check HasResetHeadroom before Reset(), or establish a bound on the number of resets.
```

The diagnostics registry assigns a fresh stable ID according to `diagnostics.md` §§ 4–5, 18. Do not reuse the runtime `PanicID` or invent a numeric advisory ID independently. The symbolic name is an integration naming proposal, not a new public member.

**§ 6(5)** The primary location is the Reset source operation. Where available, preserve the resolved logical width, observed or bounded epoch state, relevant ArenaDomain/declaration, loop/call provenance, and reason the proof could not be established. The message must describe an unproven guarantee, not an observed runtime failure or a prediction of inevitable exhaustion.

**§ 6(6)** Deduplicate repeated visits to the same source occurrence using existing diagnostic identity and provenance rules. Distinct Reset occurrences with independently unproven headroom remain independently actionable. Generic or interprocedural proof witnesses should be attached using the canonical diagnostic grouping model rather than flooding the user with duplicates.

**§ 6(7)** CLI, JSON and LSP share the registered identity, canonical message, source range and help. Existing analysis depth and diagnostic display policies remain in effect; this rule does not require running a deep whole-program proof pass in every interactive analysis. Unknown proof status must not be reported as proven safe. The advisory is configurable as `off`, `info`, `warning` or `error` under `diagnostics.md` § 18. Promotion does not change runtime behavior; disabling the advisory does not suppress a mandatory `@noPanic`/profile diagnostic.

**§ 6(8)** Do not automatically wrap a Reset in a conditional or insert an early return as a semantics-preserving fix. Skipping Reset may change capacity, lifetime and application behavior. A code action may be offered as an explicit programmer-reviewed refactoring under the existing tooling contract; no unconditional autofix is required.

## § 7. CompilationPlan and analysis facts

**§ 7(1)** Use the same immutable `CompilationPlan`, reference policy, logical epoch width, canonical epoch representation and MD-140 panic policy used for Reset. No independent configuration option, separate headroom width or new profile strategy is introduced.

**§ 7(2)** The property resolution must retain sufficient facts for Sema, effects, IR and tooling to agree, conceptually:

```text
Canonical member identity: Arena.HasResetHeadroom
Receiver Place and read authority
ArenaDomain and epoch-state dependency
Resolved logical width and representation
Epoch metadata policy: retained or legitimately eliminated
Query mode: runtime predicate or proven constant
Proof provenance, when folded
Source provenance and plan identity
Result type: bool
```

**§ 7(3)** The guarded Reset plan retains the existing MD-140 transition facts, plus any validated nonexhaustion proof and its observation/control-flow provenance. An exhausted or unknown state is never turned into a positive fact merely because representation or proof metadata is absent.

**§ 7(4)** A query that requires unresolved representation facts may remain unproven during source analysis, consistent with existing target-capability boundaries. Executable lowering must fail closed until a conforming predicate or a valid constant proof is established. Tooling must distinguish an unsupported implementation from a valid source member.

**§ 7(5)** Incremental reuse of headroom proofs, diagnostics, and resolved operations must respect existing semantic dependencies and plan compatibility. Changes to domain identity, access facts, relevant calls, control flow, epoch width or representation policy invalidate dependent facts as appropriate. No separate cache authority is introduced.

## § 8. Semantic IR and P19 lowering

**§ 8(1)** Semantic IR must represent the query as a canonical Arena observation or an equivalent verified constant with provenance. It has one boolean result, a readable receiver, and no mutating state transition. Do not derive its meaning from an ordinary call name or an assumed physical field offset.

**§ 8(2)** Preserve ordering against operations that may advance the observed epoch or end/replace its domain. An optimization must not hoist, sink or common-subexpression-eliminate a query across a relevant epoch mutation unless the existing proof establishes equivalence. General Arena state-version changes that are proven not to affect the predicate need not prevent valid optimization.

**§ 8(3)** The P19 reset plan (`sec-mlir-dialect_package19.md` § 74) consumes validated nonexhaustion proofs. The checked advance remains the default for an unproven retained epoch. A proven-safe advance may omit the exhaustion branch, and metadata elimination may omit the physical advance, subject to MD-140.

**§ 8(4)** Neither query evaluation nor a positive result performs `AdvanceEpoch`, invalidates storage, advances a cursor, or consumes backing. Actual `ArenaResetOp`/`sec.arena.reset` retain their existing commit and failure contracts. No partial Reset transition can precede an unresolved exhaustion check.

**§ 8(5)** P19 lowering may implement a retained numeric query using a comparison against the resolved maximum, or another validated equivalent predicate. Multiword comparisons preserve full logical width. A legitimate constant result does not require materializing epoch storage. Compiler-host word size and backend integer defaults are not authorities.

**§ 8(6)** A new explicit dialect operation or metadata form, if necessary, belongs to the owning Semantic IR and P19 dialect/schema specification. This correction requires the semantic distinction but does not allocate an opcode, schema number, or ABI independently. Until an executable lowering path is supported, emission reports the named capability/implementation boundary rather than returning a fabricated boolean or dropping the operation.

**§ 8(7)** The verifier must reject inconsistent facts, including a proof tied to another domain, a proof that crosses a potentially invalidating advance without justification, a missing resolved predicate at executable lowering, or omission of a required Reset check. Lowering may not re-run source borrow analysis or invent a proof.

## § 9. Conformance requirements

The following are required test scenarios, not claims of implemented functionality. Runtime exhaustion cases should use a validated compact-epoch test profile or controlled internal fixture rather than requiring billions of Reset operations. The fixture must not expose a public epoch setter or relax safe-language rules.

| ID | Scenario | Expected behavior |
|---|---|---|
| T01 | Read `arena.HasResetHeadroom` | Exact type `bool`. |
| T02 | Assign to the property | Rejected; get-only. |
| T03 | Invoke as `arena.HasResetHeadroom()` | Rejected as a non-callable boolean member. |
| T04 | Read from an available immutable Arena binding | Valid read, no mutation authority implied. |
| T05 | Read through legal shared Arena reference | Valid; no new exclusive borrow. |
| T06 | Read through legal exclusive Arena reference | Valid under ordinary access rules. |
| T07 | Read after move or Release | Existing availability diagnostic. |
| T08 | Query with conflicting active access | Existing borrow/access diagnostic. |
| T09 | Repeated read of unchanged retained epoch | Same boolean, no state change. |
| T10 | Retained epoch one below maximum | `true`. |
| T11 | Reset from one below maximum | Success; query becomes `false`. |
| T12 | Query at maximum | `false`, no panic. |
| T13 | Unguarded Reset at maximum | MD-140 panic before Reset commit. |
| T14 | Ordinary allocation at maximum | Existing allocation behavior, no epoch-exhaustion failure. |
| T15 | Query after ordinary allocation | Same predicate if epoch unchanged. |
| T16 | Legitimately eliminated epoch metadata | `true`; no counter materialization. |
| T17 | Proven remaining advance on retained epoch | Constant `true` permitted. |
| T18 | Proven maximum retained epoch | Constant `false` permitted. |
| T19 | Unproven retained headroom | Runtime predicate, not assumed `true`. |
| T20 | Missing required representation at emission | Explicit capability/implementation failure. |
| T21 | True-edge direct guard then Reset | Exhaustion proof valid; no exhaustion advisory. |
| T22 | False-edge Reset with retained maximum | No positive proof; MD-140 behavior. |
| T23 | Immutable boolean guard with known provenance | Equivalent proof when state unchanged. |
| T24 | Negated guard with early return | Proof on continuing true-headroom path. |
| T25 | Two Resets after one true observation | Second unproven absent independent bound. |
| T26 | Fresh guard before each of two Resets | Each can establish its own proof. |
| T27 | Loop with a fresh valid guard per iteration | No exhaustion advisory on guarded Reset. |
| T28 | Single guard outside unbounded Reset loop | Does not prove every iteration safe. |
| T29 | Proven non-epoch-mutating intervening operation | Headroom proof may remain valid. |
| T30 | Intervening allocation changes only state version | No automatic invalidation of epoch proof. |
| T31 | Intervening potentially resetting call | Proof invalidated unless preservation is proven. |
| T32 | Unrelated Arena Reset | Does not invalidate an independently proven domain. |
| T33 | True observation of A used for B | Not a proof for B. |
| T34 | Release/recreation over same backing | Old domain proof cannot authorize new domain. |
| T35 | Owner moved, same domain proven | Proof may follow canonical identity, not old binding. |
| T36 | Join with only one incoming path guarded | No proof at join absent other facts. |
| T37 | Join with valid proof on every incoming path | Proof may survive join. |
| T38 | Guarded Reset inside `@noPanic` | Exhaustion cause absent; other effects still checked. |
| T39 | Unproven retained Reset inside `@noPanic` | Mandatory effect failure. |
| T40 | Guarded Reset with unrelated panic | `@noPanic` still fails. |
| T41 | Positive headroom with live blocking dependency | Reset rejected under existing dependency rule. |
| T42 | Getter in allocation-free callable | No allocation effect from member. |
| T43 | Getter in nonblocking callable | No blocking effect from member. |
| T44 | Panic-capable receiver expression | Its panic effect remains. |
| T45 | Unproven 16-bit retained epoch Reset | Default Information. |
| T46 | Unproven 32-bit retained epoch Reset | Same diagnostic identity/severity. |
| T47 | Unproven 64-bit retained epoch Reset | Same diagnostic identity/severity. |
| T48 | Unproven Reset outside a syntactic loop | Information if reachable and otherwise valid. |
| T49 | Proven bounded advances | No exhaustion advisory when bound fits. |
| T50 | Legitimate metadata elimination | No exhaustion advisory. |
| T51 | Unreachable Reset | No exhaustion advisory. |
| T52 | Advisory set to `off` with unproven Reset | Advisory omitted; runtime check remains. |
| T53 | Advisory promoted to `error` | Configured analysis failure, same identity. |
| T54 | Advisory off inside invalid `@noPanic` | Mandatory effect failure remains. |
| T55 | Repeated analysis visits same occurrence | Deduplicated advice. |
| T56 | CLI/JSON/LSP diagnostic projection | Same identity and meaningful proof provenance. |
| T57 | 64-bit epoch on narrower target | Full-width predicate and advancement. |
| T58 | Query followed by Reset and second query | Optimizer preserves changed observation. |
| T59 | Forged cross-domain nonexhaustion proof in IR | Verifier rejects. |
| T60 | Query emits no mutation/AdvanceEpoch | IR verifier and lowering preserve read semantics. |
| T61 | Unproven retained Reset after query with no branch | Required exhaustion check retained. |
| T62 | Fixed borrowed Arena | Query does not release backing borrow. |
| T63 | Growable Arena | Query does not call provider or change segments/cursors. |
| T64 | Surviving stale-capable handle | Query never revives old handle. |
| T65 | Change selected epoch width between analyses | Dependent proofs and advisory facts recomputed. |
| T66 | Unsupported physical query lowering | Explicit boundary, no fabricated constant. |

## § 10. Integration and governance

**§ 10(1)** Integrate with stable numbering. Existing rulebook chapter/paragraph references must remain valid. New suffix paragraphs or a new adjacent section may be allocated by the integrating maintainer; do not renumber existing rules.

| Owning source | Required integration |
|---|---|
| `rules/memory/arena.md` §§ 5, 35, 38–39, 42, 91–94, 105, 119–121, 125–126 | Add exact semantic-builtin member and headroom contract; integrate proof, effects, lowering, diagnostic and tests. Reconcile the MD-140 § 35(6) statement forbidding an epoch access property: raw epoch access remains forbidden, but this boolean query is explicitly authorized. |
| `rules/memory/reference_model.md` §§ 30, 33–40 | Cross-reference the Arena-owned boolean query; preserve epoch width and exhaustion rules. |
| `rules/platform/target_profiles.md` §§ 13, 29–32 | Preserve the existing profile panic contract; use the same resolved reference policy and capability proof. |
| `rules/analysis/effect_analysis.md` §§ 23(6), 26(4), 27 | Record the query effects and use valid nonexhaustion proofs to remove only the relevant panic cause. |
| `rules/declarations/properties.md` § 4 | Existing getter semantics apply; no grammar change required. Cross-reference only if necessary. |
| `rules/tooling/diagnostics.md` §§ 4–5, 18, 24 | Allocate one stable advisory definition in the canonical registry; integrate provenance and configurable policy. |
| `rules/compiler/semantic_ir.md` | Preserve the canonical Arena observation and valid proof facts through IR. Use existing Arena ownership of operation naming. |
| `rules/mlir/packages/sec-mlir-dialect_package19.md` §§ 42, 74, 94, 115, 152 | Specify observation lowering, guard-proof consumption, verification, and test requirements without weakening Reset. |
| `missing-decisions.yaml` | Record the approved MD-153 decision and correction reference when the normative integration is complete. |

**§ 10(2)** The historical MD-140 correction remains a record of its original decision. MD-153 authorizes only the boolean `HasResetHeadroom` member; it supersedes any reading of the earlier restriction that would prohibit this specific query. It does not authorize an epoch access property, `ResetsRemaining`, `CanReset`, `TryReset`, a fallible `Reset` overload, or a new `ArenaError` case.

**§ 10(3)** In the existing governance index/fragments, locate the current entries for `analysis.arena` and `lowering.sec-mlir-package19`, and reconcile all dependent diagnostic, effect, Semantic IR and tooling entries with their actual owners. Do not create competing top-level status registries. Retain separate frontend, proof-analysis, IR, dialect, physical-lowering, tooling and conformance implementation statuses. A decided or integrated rule does not establish implementation completion.

**§ 10(4)** Implementation order: (1) normative integration and member/diagnostic registration; (2) source typing and effect facts; (3) flow-sensitive proof and diagnostics; (4) Semantic IR and verifier; (5) P19 dialect and physical realization; (6) cross-stage conformance. Implement and test one stage at a time. Preserve source provenance and rule references in implementation changes.

**§ 10(5)** Design closure requires no further owner decision for the approved member, guard proof or width-independent advisory. The symbolic advisory spelling, registry allocation, IR operation spelling and implementation details remain ordinary integration work, not new source-language decisions.

## § 11. Source baseline and integration notes

This correction uses the repository baseline identified in the header. The controlling sources are `missing-decisions.yaml` (MD-153), `arena.md` §§ 5, 35–42, 91–94, 105, 119–121, `reference_model.md` §§ 30, 33–40, `target_profiles.md` §§ 13, 29–32, `properties.md` § 4, `effect_analysis.md` §§ 23(6), 26(4), `diagnostics.md` § 18, P19 §§ 42, 74, 94, 115, 152, and the applied correction `rules/corrections/applied/MD-140-arena-epoch-exhaustion-correction-2026-11-24-20261125.md`.

The owner explicitly selected the get-only boolean property, accepted use as a nonexhaustion proof, and required identical advisory policy for all epoch widths. The detailed proof invalidation, diagnostic naming proposal, test matrix and integration order are derived implementation guidance. The version designation records the member addition in the current v0.1.1 work; the underlying MD-140 semantics are unchanged. No numeric diagnostic ID, dialect opcode or schema allocation is claimed. No repository edit, compiler build, or executable test has been performed by this correction author.
