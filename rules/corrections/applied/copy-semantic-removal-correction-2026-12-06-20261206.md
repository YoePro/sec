# Removal of the Semantically Copyable Classification

- **Status:** Owner-approved correction (2026-12-06); integrated into the target rulebooks 2026-12-06 (see § 11)
- **Created:** 2026-12-06
- **Document revision:** 1.0
- **Sec language version:** 0.1.1
- **Decision:** owner decision 2026-12-06: Sec has no semantically copyable classification
- **Repository baseline:** `9b6b7ad6`
- **Affected rulebooks:** `rules/memory/copy_move.md`, `rules/declarations/struct.md`, `rules/tooling/lsp.md`, `rules/collections/collections.md`, `rules/compiler/semantic_ir.md`, `rules/mlir/semantic-ir/sec_semantic_ir_ownership_destruction_v1.md`, `rules/mlir/normative-sync/sec_ownership_destruction_sync_v1.md`, `rules/mlir/sec_mlir_dialect.md`, `rules/mlir/sec_mlir_lowering.md`, `rules/mlir/semantic-ir/sec_semantic_ir_struct_v1.md`, `rules/mlir/dialect-versions/sec_mlir_dialect_v13.md`, `rules/mlir/lowering-versions/sec_mlir_lowering_v13.md`
- **Governance:** `lifetime.yaml` copy-semantic-removal-rulebooks, copy-semantic-removal-sema, copy-semantic-removal-semantic-ir; `tooling_lsp.yaml` copy-semantic-removal-lsp

## § 1 Scope and decision

**§ 1(1)** Sec has no *semantically copyable* copy classification. A Sec value is trivially copyable, conditionally copyable, move-only, or explicitly non-copyable.

**§ 1(2)** Every implicit copy accepted by the language duplicates the value without type-defined behavior, allocation, failure, ownership transfer, or observable side effects (`copy_move.md` § 3.2). The language defines no type-defined copy operation that an implicit copy could invoke.

**§ 1(3)** Duplication that may allocate, fail, or duplicate an external resource stays an ordinary explicit operation, as before (`copy_move.md` § 3.3(2)–(3)). This correction does not add or change any such operation.

**§ 1(4)** No valid or invalid program changes meaning. No type has ever been classified as semantically copyable. The compiler's `TestNoConcreteTypeIsSemanticallyCopyable` shows this for every builtin type and the aggregates over them. The classification only produced unreachable paths: LSP `copy` hints that never appear, and a Semantic IR / Sec MLIR semantic-copy operation with no source producer.

**§ 1(5)** Phrases that use "semantic" for the language-level meaning of a copy, as opposed to its machine lowering, are not the classification and stay. Examples: "a large value passed through a hidden pointer may still be semantically copied" (`copy_move.md` § 27(2)), "a semantic copy is not automatically equivalent to `memcpy`" (`sec_mlir.md`), and `semantic_ir.md` § 34 "Copy". § 8 lists them.

## § 2 `copy_move.md`

**§ 2(1)** In § 3.1(2), remove `SemanticallyCopyable` from the list of canonical conceptual classifications. The list becomes:

```text
TriviallyCopyable
ConditionallyCopyable
MoveOnly
ExplicitlyNonCopyable
```

**§ 2(2)** Keep the § 3.3 number so that existing references stay valid. Change its title to "No type-defined implicit copy" and replace § 3.3(1) with:

> **§ 3.3(1)** Sec defines no semantically copyable classification and no type-defined implicit copy. An implicit copy is always a trivial copy of the resolved value (§ 3.2); a type whose duplication would need type-defined behavior, allocation, failure or side effects is not implicitly copyable.

§ 3.3(2) and § 3.3(3) (named duplication methods are not implicit copy implementations; they remain explicit operations) are unchanged.

**§ 2(3)** Add to § 3.4 "Conditionally copyable":

> **§ 3.4(3)** At the concrete use site a conditionally copyable type resolves either to trivially copyable or to not implicitly copyable (move-only or explicitly non-copyable).

**§ 2(4)** All other copy_move.md text is unchanged, including the use of "semantically" in § 27(2) (§ 1(5)).

## § 3 `struct.md`

**§ 3(1)** In § 12 "Copy and move classification", replace

> A struct may be trivially or semantically copyable when all relevant fields and nominal policies permit safe implicit copy.

with

> A struct is trivially copyable when all relevant fields and nominal policies permit safe implicit copy, and conditionally copyable when that depends on resolved type arguments.

## § 4 `lsp.md`

**§ 4(1)** In § 17(3), delete the last bullet of the ownership hints:

> - `copy` before a plain place passed by value or used as a `let` initializer when its type copies semantically, and after a semantically copying match binding.

**§ 4(2)** In § 17(4), replace "and trivial copies get no hint" with "and copies get no hint". Every implicit copy is trivial (§ 1(2)), so an implicit copy has no hidden effect for a hint to show.

## § 5 `collections.md`

**§ 5(1)** In § 7.9 "Slice `Fill`", replace "when `T` supports ordinary infallible semantic copying" with "when `T` is implicitly copyable (`copy_move.md` § 3: trivially copyable, or conditionally copyable resolving to trivially copyable at the use site)". The meaning of `Fill` is unchanged.

## § 6 `semantic_ir.md`

**§ 6(1)** § 34 "Copy" uses "semantic copy" for a copy at the language level, and stays. Add:

> **§ 34(5)** Every Semantic IR copy of a Sec value is a trivial copy (`copy_move.md` §§ 3.2–3.3); Semantic IR has no type-defined or semantic-copy-plan copy operation.

**§ 6(2)** The § 3 invariant line "every semantic copy is explicit until proven erasable" stays (language-level meaning).

## § 7 Semantic IR and Sec MLIR rulebooks

**§ 7(1)** `sec_semantic_ir_ownership_destruction_v1.md` § 7 "Semantic copy" is replaced with:

> Semantic IR has no semantic-copy operation. A copy is a trivial copy (`semantic_ir.md` § 34(5)). Fallible or type-defined duplication remains an explicit call returning its own result.

**§ 7(2)** `sec_ownership_destruction_sync_v1.md` § 14 "Infallible semantic copy" is retitled "No hidden duplication", and its first line is replaced with "Implicit and ordinary ownership transfer contains only trivial copies." Its remaining lines (fallible duplication is an explicit function returning `Result`; no assignment may hide copy failure) are unchanged.

**§ 7(3)** The next Sec MLIR dialect version (after `sec_mlir_dialect_v22.md`) retires `sec.own.semantic_copy`. The next lowering version (after `sec_mlir_lowering_v23.md`) removes its lowering. The operation spellings follow the delegated MLIR naming authority. The Semantic IR operation `own.semantic-copy`, its `SemanticCopyPlan` fact, and the P17 `SemanticCopyValueOp` are retired with it.

**§ 7(4)** Package documents are implementation history and are not edited: `sec-mlir-dialect_package17.md` §§ 6, 50, 89 and the earlier dialect and lowering versions that list the operation. The new dialect version records the retirement.

## § 8 Unaffected uses

These texts use "semantic copy" or "semantically copied" in the language-level sense of § 1(5) and are not changed:

- `copy_move.md` § 27(2)
- `functions.md` (line ~998: "each supplied argument is semantically copied into the call")
- `concurrency.md` § 17(5)
- `abi.md` ("a new semantic copy or move")
- `parameter_usage_analysis.md` § 12(7) and its summary list
- `sec_mlir.md` ("A semantic copy is not automatically equivalent to `memcpy`")
- `sec_mlir_lowering.md` (copy as a transfer kind)
- `sec_mlir_dialect_v21.md` ABI note ("No semantic copy occurs")
- `sec_semantic_ir_fixed_array_v1.md`, `sec_semantic_ir_match_v1.md`
- `sec_dynamic_array_sync_v1.md` ("implicit semantic copy must not allocate or fail", now true by construction)
- `sec-mlir-dialect_package25.md` (ABI marshalling never creates a new semantic copy)

## § 9 Implementation points

Each point already has its own governance item:

| Point | Governance |
|---|---|
| Integrate §§ 2–7 into the target rulebooks; issue the next dialect and lowering versions | `lifetime.yaml` copy-semantic-removal-rulebooks |
| Remove `CopySemantic` from the copy classification and `TransferCopySemantic` from transfer plans, with every Sema consumer | `lifetime.yaml` copy-semantic-removal-sema |
| Retire `own.semantic-copy` / `sec.own.semantic_copy` from Semantic IR, the verifier, capabilities and Sec MLIR lowering | `lifetime.yaml` copy-semantic-removal-semantic-ir |
| Remove the `copy` inlay hints and the semantic-copy wording in ownership hover | `tooling_lsp.yaml` copy-semantic-removal-lsp |

## § 10 Required tests

**§ 10(1)** A copy classification test enumerates the classifications and finds no semantically copyable one. It replaces `TestNoConcreteTypeIsSemanticallyCopyable`.

**§ 10(2)** The Semantic IR verifier and Sec MLIR dialect reject the retired operation name.

**§ 10(3)** The LSP inlay hint tests show that no `copy` hint is produced for by-value arguments, `let` initializers or match bindings.

**§ 10(4)** Existing copy/move, ownership and lowering tests pass unchanged, because no program depended on the classification (§ 1(4)).

## § 11 Integration record (2026-12-06)

**§ 11(1)** §§ 2–6 and § 7(1)–(2) were integrated as written. The integrated paragraphs are copy_move.md §§ 3.1(2), 3.3(1) and 3.4(3), struct.md § 12, lsp.md § 17(3)–(4), collections.md § 7.9, semantic_ir.md § 34(5), sec_semantic_ir_ownership_destruction_v1.md § 7 and sec_ownership_destruction_sync_v1.md § 14.

**§ 11(2)** § 7(3) was integrated through the established amendment practice of the canonical dialect rulebook, not a new planned package version. `sec_mlir_dialect.md` amendment v11.41.8 retires `sec.own.semantic_copy` and the `semantic-copy` transfer action, and the amendment table records the retirement. Dialect v13 § 5 and lowering v13 carry a retirement note above their historical text. Package documents are unchanged (§ 7(4)).

**§ 11(3)** Integration found four further classification-specific uses that § 8 did not list, and they were removed:
- `semantic-copy` in the resolved-action list of `sec_semantic_ir_struct_v1.md`
- "semantic copy" in the union-payload action list and in the P13 rejected-action list of `sec_mlir_lowering.md`
- "semantic-copy" in `sec_mlir_dialect.md` § 41 and in the P14 spread note

The shared-reference and shared-slice copy notes in `sec_mlir_lowering.md` (v11.12, v12.10) use the language-level sense and stay.

**§ 11(4)** The implementation points of § 9 remain in governance. The rulebook item (`lifetime.yaml` copy-semantic-removal-rulebooks) is complete with this integration.
