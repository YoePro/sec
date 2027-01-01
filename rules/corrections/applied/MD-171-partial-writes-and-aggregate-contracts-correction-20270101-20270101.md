# MD-171 — Partial writes and aggregate type contracts

- **Document:** Owner decision and rulebook correction
- **Date:** 2027-01-01
- **Revision:** 1.0
- **Target version:** 0.1.1
- **Decision status:** Decided
- **Implementation status:** To be synchronized and implemented
- **Repository baseline:** `YoePro/sec`, main at `71ce559eafb8437c4d08af4fecbf8485b4ef106e`
- **Governance owners:** `frontend.type-contracts-v2`, `sema.pitfall-analysis`

## § 1 Resolution

**§ 1(1)** MD-171 is resolved using **Option B**, with the refinements below. A legal direct write to a part of a constrained value is supported. It must preserve every effective contract of the affected value and its enclosing constrained values.

**§ 1(2)** This correction also resolves aggregate membership contracts and runtime-dependent aggregate construction. It does not introduce a new public error type, reference kind, assignment syntax, aggregate equality rule, or implicit transaction across statements.

**§ 1(3)** The decisions amend `rules/types/contracts.md`, especially §§ 5, 7, 9, 12 and 13.1. Synchronize the owning collection, borrowing, assignment, construction and analysis rules as needed. Existing rules remain authoritative where this correction makes no change.

## § 2 D01 — Checked direct partial writes

**§ 2(1)** A direct assignment to a legally writable Place within a constrained value is permitted, including an element, field or accessible payload where the existing language rules permit its assignment.

```sec
type Ids int[3] unique
```

For a valid mutable `ids` of type `Ids`, `ids[0] = 7` is a checked partial write. A value that would duplicate another element violates `unique`; a value leaving all elements distinct satisfies it.

**§ 2(2)** Determine the affected constrained values from the resolved Place and its enclosing storage projections. Validate the candidate state against their effective contracts before publishing the replacement. Inherited contracts participate under the existing composition rules. A contract whose truth cannot change through the operation need not be checked again.

**§ 2(3)** Apply the existing assignment failure model in contracts.md § 12:

- An unhandled runtime contract failure panics with `ContractFailure`, subject to existing panic-effect and advisory rules.
- A fallible assignment uses the existing `try` form and error-channel selection. Ordinary value/assignment checking uses `ContractError`. When the existing rule selects a checked conversion's `ConversionError` channel, contract violations are carried by its existing `Contract` variant.
- A compound assignment has the existing single `ContractError` channel. Failure of its underlying arithmetic precedes contract validation and uses `ContractError.Arithmetic(ArithmeticError)` under `try`; an unchecked operation retains its normal arithmetic panic behavior.
- Compile-time-known invalid candidates follow the existing compile-time diagnostic rules. No new exception to those rules is introduced.

**§ 2(4)** A uniqueness violation is represented by the existing canonical error:

```sec
ContractError.Violation {
    Kind: ContractKind.Unique,
    DeclarationIndex: 0
}
```

Here, index zero assumes that `unique` is the declaring type's first contract. Do not introduce `UniqueViolation` or change the canonical declarations in `sec/core/error.sec`. The conversion wrapper, when applicable, remains `ConversionError.Contract(...)`.

**§ 2(5)** Failed validation does not commit the write. The destination retains its preceding valid value, including any ownership and cleanup obligations. Perform existing Place resolution, RHS evaluation, candidate preparation, checks and commit in their prescribed order, without repeating observable evaluations. Do not destroy the displaced value before successful validation. Preserve the existing failure-edge ownership of a reserved move source and cleanup of temporaries (copy_move.md § 12.1 and destruction.md § 13.2); effects already committed while evaluating the RHS are not rolled back.

**§ 2(6)** These are logical candidate-state semantics, not a requirement to materialize a full aggregate copy. The compiler must not introduce hidden allocation or an implicit whole-value copy merely to validate a partial write. It may inspect the existing storage and candidate replacement, use an overlay, or discharge checks by sound proof. In particular, if the original array is known valid under `unique`, a single-element replacement needs only to compare the replacement against the other elements using the existing element equality. A fixed-array length contract is unaffected by an element replacement. No optimization may change observable evaluation, failure or ownership semantics.

**§ 2(7)** Each assignment is checked independently. A sequence of partial writes cannot temporarily publish an invalid value on the assumption that a later statement repairs it. Use a valid whole-value replacement when the desired transformation cannot be expressed as individually valid writes.

## § 3 D02 — Mutable borrows of constrained projections

**§ 3(1)** An ordinary mutable reference to a projected part must be rejected when mutation through that reference can affect a contract of an enclosing constrained value. The projected reference does not carry the enclosing type's contract obligation and must not become an unchecked mutation path.

For the `Ids` example:

- `ref ids[1]` is permitted when the ordinary shared-borrow rules permit it.
- `ref mut ids[1]` is rejected because the reference could violate the enclosing `unique` contract.
- `ref mut ids` is permitted under the ordinary borrowing rules because it preserves the constrained type. Writes through that referent remain checked.

**§ 3(2)** A projected mutable borrow is not rejected merely because an ancestor has a contract. It is permitted when the compiler establishes that mutation through the projected reference cannot affect any effective contract of any enclosing constrained value. For example, replacing an element of a fixed array does not change its fixed length. If preservation cannot be established, reject the ordinary projected mutable borrow.

**§ 3(3)** Apply the same rule to nested projections, reborrows, mutable receiver access, mutable slices, iteration-derived references and other existing paths that expose ordinary mutable access. A reference to an entire constrained subobject still cannot escape an obligation imposed by an enclosing constrained object. Shared borrows remain subject to the existing borrowing rules.

**§ 3(4)** A legal direct mutation is not prohibited merely because exposing an unrestricted mutable reference to the same part would be prohibited. Direct writes retain the enclosing contract context; ordinary projected references do not.

**§ 3(5)** Existing inherited members, property setters and compiler-known mutable operations must not silently bypass a contract. Preserve their existing contract-preservation requirements. Where a mutation cannot be implemented with a valid checked candidate and the existing operation/error model cannot represent the necessary failure, do not silently make that operation available on the constrained type. This correction does not introduce new member APIs, reference types or unsafe exemptions; existing unsafe and borrowing rules remain in force.

## § 4 D03 — Nested validation and deterministic failure order

**§ 4(1)** Where a partial write affects multiple constrained values, validate the innermost affected constrained candidate first, then its affected enclosing constrained candidates from inner to outer. For each value, use the existing canonical effective-contract order, including inherited contracts and declaration/source ordering.

**§ 4(2)** The first failing check determines the failure. No destination replacement is published until all required checks succeed. Existing intrinsic, Place, bounds, borrowing and arithmetic preconditions retain their prescribed evaluation and failure precedence.

**§ 4(3)** `DeclarationIndex` retains its existing meaning: the zero-based source-order index within the declaration owning the failed contract. It is not a flattened index across nested or inherited types. Preserve the owning declaration and source location in compiler facts for diagnostic attribution; do not extend the public `ContractError` payload.

## § 5 D04 — Aggregate membership and construction

**§ 5(1)** Retain the applicability rule in contracts.md § 5(1): `in [...]` applies to named types whose values support compile-time equality. Do not restrict membership contracts to values without parts. Supported structs, fixed arrays and unions with payloads are eligible when their values satisfy that equality requirement. Existing membership-list constant evaluation, compatibility, uniqueness and composition rules remain unchanged.

**§ 5(2)** Use the existing equality semantics of the relevant type. Aggregate membership does not define a separate structural equality operator, synthesize equality where none exists, or alter nominal type compatibility.

**§ 5(3)** Runtime-dependent aggregate construction of a constrained named type must perform the necessary effective-contract validation before the complete value is successfully produced or published. A construction with runtime-dependent parts is neither rejected merely because they are runtime-dependent nor allowed to publish an unchecked constrained value.

**§ 5(4)** Follow the existing failure-layer distinction: an explicit checked conversion uses `ConversionError`, with declared contract failures wrapped in `ConversionError.Contract`; other constrained-value checks use `ContractError` when handled through the existing fallible form. An unhandled runtime contract violation follows the existing `ContractFailure` panic rule. Use only existing legal construction and `try` syntax.

**§ 5(5)** A partial write into an aggregate with a membership contract validates the candidate aggregate against the membership list. It may use the logical candidate-state implementation described in § 2(6). The same nested validation, failure atomicity and borrowing rules apply. This does not require copying or allocating an entire aggregate for comparison.

**§ 5(6)** Construction, replacement and ownership transfer obey the existing initialization, copy/move and destruction rules. An incomplete construction or partially moved aggregate must not be exposed as an available valid value contrary to those rules. The candidate must be valid at the existing publication/commit boundary.

## § 6 Contract-domain pitfall analysis

**§ 6(1)** Extend pitfall analysis to an assignment or conversion whose source and destination have provably incompatible contract domains. This is a separate analysis implementation task arising from MD-171, not an additional unresolved design decision.

The motivating case is:

```sec
a = b
```

If no value admissible for `b` can satisfy the effective contracts of `a` at this operation, the assignment cannot succeed.

**§ 6(2)** First resolve ordinary assignability, representation, conversion and unit compatibility under the normative type rules. The example above presupposes a legal assignment relation; unrelated named types are not made implicitly assignable by this analysis. For a legal conversion, compare the image of the source domain under the actual conversion's successful intrinsic mapping with the destination's admissible domain. Account for representability, unit semantics, inherited/local conjunctions and endpoint inclusivity. Do not compare incompatible raw representations.

**§ 6(3)** Using canonical semantic facts, distinguish these cases:

| Relationship | Consequence |
|---|---|
| Source candidate domain is a subset of the target contract domain | The target contract check is redundant if the proof is sound; unrelated checks remain required. |
| Domains provably partially overlap | The operation may succeed or fail; retain runtime validation unless a stronger proof applies at the operation site. |
| Domains are provably disjoint | Contract validation cannot succeed for any candidate in the proven source domain. |
| Relationship is unknown | Retain normal checks; do not infer impossibility or emit a disjoint-domain finding. |

For a conversion, intrinsic failure remains a separate possibility; a subset proof does not establish that the conversion itself is intrinsically infallible.

**§ 6(4)** Initial useful cases include disjoint numeric ranges, odd versus even, disjoint ordered memberships and effective conjunctions of supported contracts. Apply only sound proofs over the actual domain; regex, complex equality, unsupported conversions and insufficient facts remain unknown unless separately proven. Use existing mandatory semantic proofs where available rather than reproducing them in optional analysis.

**§ 6(5)** Follow pitfall_analysis.md §§ 4–5 and the existing diagnostics policy. A mandatory semantic error remains owned by the normative semantic validator; enrich its evidence instead of emitting a redundant advisory. Where the operation is legal but every attempted candidate would fail its checked contract, report the proven impossibility through the applicable pitfall policy without declaring intentionally handled runtime failure illegal. Preserve the existing compile-time-known invalidity rules. Explain the source and destination constraints and the proof of incompatibility. Do not invent a replacement, remove an observable operation, or certify an automatic edit without the existing complete proof requirements.

## § 7 Implementation and verification requirements

**§ 7(1)** Implement one canonical checked-mutation model consumed by semantic analysis, Semantic IR, MLIR/native lowering and relevant execution paths. Preserve the destination and move-source obligations on failure, check the candidate before destructive commit, and keep validation independent of hidden copying or allocation.

**§ 7(2)** Required conformance and regression coverage (use existing canonical language syntax and the appropriate harness):

| ID | Coverage |
|---|---|
| T01 | Valid unique fixed-array element write succeeds; invalid duplicate write fails with `Unique` and the correct declaration index. |
| T02 | Fallible failed partial assignment preserves the previous destination, including ownership/cleanup obligations; unchecked failure follows panic policy. |
| T03 | Compound partial write: arithmetic failure precedes contract checking; successful arithmetic with invalid contract candidate reports the contract failure. |
| T04 | Shared projected borrow and whole constrained mutable borrow are legal; contract-affecting projected mutable borrow is rejected. |
| T05 | Fixed-array length-only contract permits an otherwise legal mutable element borrow; nested/reborrow/receiver/slice/iteration routes cannot evade an affected outer contract. |
| T06 | Nested constrained candidates check inside out; first failure within a type follows canonical contract order, including inheritance; diagnostic attribution identifies the actual declaration. |
| T07 | Aggregate membership: valid and invalid compile-time values and runtime constructions for supported structs, fixed arrays and payload unions; no new equality semantics. |
| T08 | Aggregate membership partial write succeeds only if the resulting aggregate is a listed value; failure preserves the destination. |
| T09 | RHS and Place evaluation occurs once; displaced owning value is destroyed only after successful validation; reserved move availability and temporary cleanup obey existing failure rules. |
| T10 | Lowering performs no hidden allocation or mandatory whole-aggregate copy. Optimized unique-element validation preserves canonical failure and equality behavior. |
| T11 | Domain analysis distinguishes subset, partial overlap, proven disjointness and unknown; include ranges, parity, membership, inherited conjunctions and boundary cases. |
| T12 | Invalid nominal assignment keeps its owning diagnostic; legal explicit conversions use their actual mapping, unit/representation semantics and intrinsic failure precedence; no duplicate advisory or unsupported proof. |
| T13 | Handled failure is not newly invalidated; ordinary runtime validation remains correct with pitfall analysis disabled, and unknown or intentionally suppressed findings remain conservative. |
| T14 | Domain comparison does not remove checks or change behavior when analysis is budget-limited, stale, unavailable or unsupported; test cold/warm diagnostic consistency as applicable. |

**§ 7(3)** These are implementation and verification requirements, not a claim that the compiler currently satisfies them. Existing tests and implementation evidence must be retained.

## § 8 Synchronization instructions for Claude Code / Codex

**§ 8(1)** Read the current repository HEAD and synchronize against the actual rulebooks, governance schema and current `missing-decisions.yaml`. The baseline above identifies the reviewed state; if newer changes exist, reconcile them without reverting unrelated work.

**§ 8(2)** Update `rules/types/contracts.md` to remove the MD-171 open-status wording in § 9 and integrate §§ 2–5 of this correction into the appropriate existing sections. Keep § 5(1)'s general equality-based applicability. Update `rules/collections/collections.md` and `rules/memory/borrowing.md` with the corresponding direct-write and projected-borrow distinctions. Cross-reference the existing assignment, construction, copy/move and destruction rules instead of duplicating or replacing their semantics. Update `rules/analysis/pitfall_analysis.md` with § 6. Preserve existing stable paragraph numbering; add subparagraphs or new numbered sections where needed. Update revision/date metadata using repository conventions.

**§ 8(3)** In `governance/types.yaml`, integration `frontend.type-contracts-v2`:

- Revise existing partial item `TYPE-000383` to retain its completed scalar/no-parts membership coverage and describe the now-decided aggregate membership, runtime construction, checked partial writes, nested checking and mutable-borrow restrictions that remain to be implemented/verified.
- Retain the completed evidence in `TYPE-000382`; distinguish existing whole-value uniqueness and named aggregate support from the newly specified constrained projected-write semantics.
- Do not close `TYPE-000384` or remove its outstanding dynamic-array/slice and ownership/destruction work. Reconcile overlapping checked-mutation requirements without duplicating implementation obligations.
- If the current schema or newly added entries warrant splitting a distinct implementation obligation, allocate its ID from the current governance counter at synchronization time. Do not invent a fixed ID in this correction. Keep implementation work in the appropriate non-completed state until verified.

**§ 8(4)** In `governance/analysis.yaml`, integration `sema.pitfall-analysis`, record the contract-domain detector described in § 6, using the existing schema-v2 lifecycle and required-test structure. Reuse an existing item if it already covers the obligation; otherwise allocate one new implementation item ID from the current counter at synchronization time. Do not register a new MD. Retain the distinction between mandatory semantic validation and optional pitfall analysis.

**§ 8(5)** After the normative rules and governance implementation obligations reflect the decisions, resolve/remove only the MD-171 entry according to the current missing-decisions maintenance procedure. Do not renumber other entries or rewind any ID counter. Outstanding implementations are governance work, not open design questions merely because code is not yet implemented.

**§ 8(6)** Run the repository's governance validation and applicable tests as work is implemented, recording only actual results. Do not mark the implementation complete solely because the design decision is closed.
