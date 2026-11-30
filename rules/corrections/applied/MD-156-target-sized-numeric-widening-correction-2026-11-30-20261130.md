# MD-156 — Plan-resolved numeric operand widening

- **Status:** Owner-approved design; normative integration and implementation verification pending
- **Document revision:** 1.0
- **Date:** 2026-11-30
- **Sec language version:** 0.1 and 0.1.1 (semantic correction to the existing mixed-width operator rule)
- **Decision:** MD-156 — `target-sized-numeric-widening`
- **Repository baseline:** `YoePro/sec`, main `fb92bceeff678023c746762aa7d7d37b451b13b4`
- **Governance owner:** `frontend.wide-numeric-language-types` in `governance/types.yaml`
- **Primary normative owners:** `rules/foundations/operators.md` § 17(7)–(11); `rules/types/types.md` §§ 10.3, 11, 41
- **Related decisions:** MD-014 (canonical platform-sized float); owner decision 2026-11-28 on mixed-width numeric operands

## § 1. Approved decision and scope

§ 1(1) Target-sized primitive numeric types participate in the same numeric-family widening rule as explicit-width primitive numeric types. The canonical width of a target-sized operand is resolved from the selected CompilationPlan before the common operand type is selected.

§ 1(2) For two different eligible primitive numeric types in the same family, the common operand type is the explicit-width type in that family corresponding to the greater resolved width. Identical operand type identities preserve their type identity. A native-width type does not take precedence merely because it is native-width or because its resolved width equals that of an explicit-width operand.

§ 1(3) This rule is symmetric in the two operand types. It applies even when the greater resolved width belongs to the target-sized operand. It is not limited to conversions from a target-sized operand to a fixed-width operand that was already present in the expression.

§ 1(4) The result type of a mixed-width expression may consequently differ between CompilationPlans. This is intentional and is a consequence of the existing target-sized type model. There is no requirement that the selected type be large enough for every other supported platform.

§ 1(5) No new syntax, numeric family, conversion operator, error type, or target width policy is introduced. This decision resolves MD-156 and does not reopen the independently defined numeric execution strategy (MD-144).

## § 2. Canonical selection rule

§ 2(1) The eligible families remain those in `operators.md` § 17(7), extended to include their target-sized members: signed primitive integers (`int` and explicit-width signed integers), unsigned primitive integers (`uint` and explicit-width unsigned integers), primitive binary floating-point types (`float` and explicit-width binary floats), and the existing exact decimal family. No other type becomes eligible merely because its representation is numeric.

§ 2(2) For an eligible binary operation on already resolved operand types `L` and `R`, the compiler selects the common type `C` as follows. The following is semantic pseudocode, not new Sec syntax:

```text
if L and R have identical semantic type identity:
    C = L
else if L and R belong to the same eligible numeric family F:
    W = max(ResolvedWidth(L, Plan), ResolvedWidth(R, Plan))
    C = ExplicitWidthType(F, W)
else:
    apply the existing operand compatibility rules
```

This selection rule does not itself make an otherwise unavailable operator valid for a type.

§ 2(3) `ResolvedWidth` means the canonical numeric width, not the size of an enclosing object, padded storage size, alignment, address width, or the host compiler's integer width. For the existing exact decimal family it means the coefficient width; scale representation and decimal arithmetic semantics are unchanged. `ExplicitWidthType` denotes the existing canonical explicit-width member of the family, including `decimal` as the existing 64-bit-coefficient decimal type. It introduces no `decimal64` spelling.

§ 2(4) Both operands are represented in `C` before the operation. Any necessary conversion follows the existing exact same-family widening semantics, including a change of semantic identity without a change of physical width. This is a compiler-resolved operation-local conversion, not a general implicit assignment or argument conversion. If the necessary width, explicit type or exact representation relation is not established by the canonical type and plan facts, the compiler shall reject or retain the existing unresolved-plan boundary; it must not guess a width, select a narrower type, or silently introduce a lossy conversion.

§ 2(5) The rule is type-based, not value-based. A small runtime value, a constant-folded result or proof that the value would fit into a narrower type does not alter the selected common semantic type. The existing contextual typing of untyped literals in `operators.md` § 17(2)–(4) takes place before this rule is applied; this correction does not change default literal inference.

## § 3. Operators, result types and failure semantics

§ 3(1) The arithmetic operators `+`, `-`, `*`, `/` and `%` use `C` as their result type and execute the existing operator semantics in that type, subject to the existing operator availability rules. This preserves the scope of the owner decision in `operators.md` § 17(7).

§ 3(2) Ordered and equality comparisons covered by § 17(8) compare operands in `C` and retain their existing `bool` result. Operand order does not change the selected common type. This does not make noncommutative operations commutative or change evaluation order.

§ 3(3) Integer overflow, division by zero, remainder, binary floating-point behavior, decimal scale and precision failure, and fallible `try` behavior remain governed by their existing rules for the resolved common type. No additional widening is selected to accommodate a mathematical result. In particular, multiplication does not select the sum of the operand widths, and addition does not automatically add a result bit.

§ 3(4) The rule is restricted to the eligible families and operators. Signed/unsigned mixing, integer/floating-point mixing, binary-float/decimal mixing, named, constrained and unit-bearing types, bitwise operators and shifts retain their independently defined compatibility and conversion rules. `byte`, `char`, `rune`, enums, foreign scalars and pointers do not acquire a widening relationship through their representation.

§ 3(5) Existing compound-assignment rules remain in force. The corresponding arithmetic operation is resolved by this common-type rule; storing its result must independently satisfy the destination's ordinary assignment rules. A compound assignment never changes the destination's declared type or silently narrows its result. Equal physical widths do not establish assignability between distinct type identities. An explicit conversion or other separately authorized assignment relation remains necessary where required.

## § 4. CompilationPlan and compiler obligations

§ 4(1) The selected platform's canonical width facts under `types.md` §§ 10.3 and 11 govern this selection. The MD-014 coupling of native integer width and `float` width remains unchanged. Neither the host compiler's architecture nor a backend preference supplies substitute facts.

§ 4(2) A target-sized primitive retains its own semantic type identity outside this operation-local selection. This correction does not make `int` an alias for `int32` or `int64`, change overload identity, change type declarations, or authorize broad implicit assignment, parameter, or return conversions.

§ 4(3) Sema and constant evaluation use the same common-type resolution. Contextual inference, overload resolution of surrounding calls, and generic specialization consume the actual selected result type; they do not choose a different operand width in order to satisfy a desired destination or return type. Generic contracts are neither weakened nor extended by this correction.

§ 4(4) Semantic IR must retain the resolved operand identities, operation/common type, result identity, necessary exact conversions, source provenance and existing effect/failure facts. Lowering consumes these facts; it must not independently choose another common type based on backend carrier widths. Equal-width identity changes may require no physical instructions, but their semantic effect must remain represented correctly. Constant evaluation, folding and optimization preserve the result identity and the operation's failure semantics.

§ 4(5) Reuse of semantic or lowered results must respect the existing CompilationPlan compatibility rules. A result derived from a native width on one plan is not reusable on another plan without proof of compatibility of the relevant facts. Unsupported target widths or missing lowering support remain explicit boundaries, not permissions to truncate or guess.

## § 5. Normative integration

§ 5(1) Update `rules/foundations/operators.md` without renumbering existing paragraphs. Replace the mixed-width selection wording of § 17(7) with the rule in §§ 1–2 of this correction, retaining its operator scope and examples. Update § 17(8) to refer to the selected common operand type. Retain § 17(9)–(10), adding a cross-reference to the common-type rule where useful. In § 17(11), remove the unresolved MD-156 restriction on target-sized types and replace it with a reference to the resolved-width rule. Keep the existing named, constrained and unit-bearing exclusions.

§ 5(2) Update `rules/types/types.md` §§ 10.3 and 11 with cross-references to `operators.md` § 17. Preserve native type identity, platform width authority and the explicit-width ABI guidance. The statement in § 11(4) that the platform-width rule itself does not change conversion or type-identity rules remains true; identify MD-156 as the independently authorized operator-specific conversion. Add a corresponding clarification to § 41(5) that this is an operation defined by the owning operator rulebook, not a general conversion relation. Retain stable paragraph numbers and update document revision/date metadata using the repository convention.

§ 5(3) Align affected compiler/Semantic IR documentation and tests with the same rule; do not introduce a second canonical width selection policy. Existing fixed-width and decimal widening evidence must remain valid.

§ 5(4) Record MD-156 as decided in `missing-decisions.yaml` when the correction is integrated, preserving its original identity, provenance and owner link. Update the existing `frontend.wide-numeric-language-types` governance entry in `governance/types.yaml` with the correction reference and actual remaining implementation/verification evidence. Its existing `implemented` status for earlier wide-type work is not evidence that the newly approved native-width mixing has been implemented; track the specific missing capability and reconcile status under the existing governance conventions. Do not mark new coverage verified before tests have run. No parallel governance entry or arbitrary new diagnostic ID is required.

## § 6. Required conformance and regression coverage

§ 6(1) The following are representative tests, not an exhaustive compatibility table or an alternative definition of the rule. Use the canonical supported 32-bit and 64-bit CompilationPlans and verify semantic type identity rather than only the emitted carrier width.

| ID | Test | Required outcome |
|---|---|---|
| W01 | `int + int` on both plans | Result identity `int` |
| W02 | `uint * uint` on both plans | Result identity `uint` |
| W03 | `float + float` on both plans | Result identity `float` |
| W04 | `int + int16` | `int32` on 32-bit, `int64` on 64-bit |
| W05 | `int + int32` | `int32` on 32-bit, `int64` on 64-bit |
| W06 | `int32 + int` | Same type as W05 |
| W07 | `int + int64` | `int64` on both plans |
| W08 | `int * int128` | `int128` on both plans |
| W09 | `uint + uint32` | `uint32` on 32-bit, `uint64` on 64-bit |
| W10 | `uint256 * uint` | `uint256` on both plans |
| W11 | `float + float32` | `float32` on 32-bit, `float64` on 64-bit |
| W12 | `float64 * float` | `float64` on both plans |
| W13 | Existing `decimal * decimal128` | `decimal128`, existing decimal semantics |
| W14 | Existing same-family fixed-width mixing | Greater explicit width, unchanged |
| W15 | Native/fixed mixed subtraction, division and remainder | Common type by § 2; operand order preserved |
| W16 | All existing eligible ordered and equality comparisons | Compare in common type; result `bool` |
| W17 | Negative signed operand widened to greater signed width | Value preserved; no unsigned reinterpretation |
| W18 | Maximum unsigned operand widened | Value preserved; no host-width truncation |
| W19 | Equal-width native/fixed operands | Explicit-width result identity even if no physical conversion is needed |
| W20 | Arithmetic result exceeds common integer type | Existing overflow behavior; no further widening |
| W21 | Fallible arithmetic under `try` | Existing canonical error and control flow |
| W22 | Different numeric families | Existing type error |
| W23 | Named, constrained, unit-bearing or representation-only numeric-like operands | No new widening permission |
| W24 | Bitwise/shift operations | Existing independent rules unchanged |
| W25 | Untyped literal shaped to native operand type | Existing contextual literal rule; native identity retained |
| W26 | Constant-folded versus runtime operation with same resolved operand types | Identical result type and semantic behavior |
| W27 | Compound assignment with valid common type but incompatible destination type | Assignment rejected, no silent narrowing or identity conversion |
| W28 | Ordinary assignment/argument/return of distinct equal-width types | No new conversion permission from MD-156 |
| W29 | Same source compiled with different native width plans | Correct plan-specific inference; no stale cached result |
| W30 | Unresolved canonical native width or unsupported common type/lowering | Existing explicit rejection or unresolved boundary; no guessed width |
| W31 | Operands with observable evaluation effects | Existing evaluation order, once per operand |
| W32 | Semantic IR and backend verification | Resolved identities, widening, result and checked failure facts preserved |

§ 6(2) Generate further family/width cases from the canonical type inventory where useful. Check symmetry of common-type selection for every eligible pair, separately from operator evaluation order and value semantics. Verify both same-type preservation and explicit-width selection for different identities. Do not infer compatibility from backend integer or floating-point carrier equality.

§ 6(3) Run targeted Sema, constant evaluation, layout, Semantic IR, Sec MLIR and relevant executable tests as the implementation becomes available; record actual commands and results in the owning governance entry. This document does not assert that any of these tests have been executed.

## § 7. Decision closure and limits

§ 7(1) MD-156 is resolved from the design side by the owner's acceptance of plan-dependent maximum-width selection and explicit-width results for different primitive type identities. The same-type identity preservation rule is retained.

§ 7(2) The use of existing operator scope, comparison semantics, destination assignability, exact conversions, failure rules, verification and governance is derived from the existing rulebooks rather than a new independent policy. Unsupported representations and future types remain subject to their own canonical specifications.

§ 7(3) No repository mutation or implementation verification was performed in preparing this correction. The normative and implementation integration steps remain to be applied.
