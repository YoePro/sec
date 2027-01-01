# Sec MLIR Dialect — Schema v18 (Named Contracts)

- **Status:** Installed as an explicit schema (2026-12-18, P22-21..24; see § 12); the emitter's default schema is unchanged
- **Created:** 2026-10-16
- **Last updated:** 2026-12-18 (schema 18 installed; contract operations, module table and --sec-verify-named-contracts)
- **Document revision:** 1.1
- **Sec language version:** 0.1
- **Canonical path (proposed):** `rules/mlir/dialect-versions/sec_mlir_dialect_v18.md`
- **Replaces:** None; additive package amendment only
- **Package:** `SEC-MLIR-P22`

---

## § 1. Version prerequisite

This is the delta from **v17 to v18**. Source `rules/mlir/sec_mlir_dialect.md` may still describe an earlier *implemented* schema; do not promote v18 without actual v17 predecessor compatibility. Compiler-generated v18 modules shall carry:

```mlir
sec.dialect_version = 18 : i32
```

## § 2. Reused types

Use existing `!sec.named<...>` / `!sec.distinct<...>` as appropriate to canonical named type; P11 ordinary enum and union types for `ContractKind`, `ContractError`, `ConversionError`; existing `!sec.result` for checked flow. **No** `!sec.contract_error`, `!sec.conversion_error`, or duplicate source-facing error wrapper.

## § 3. Minimal new operation: `sec.contract.check`

Input: a semantically valid **underlying** typed value plus resolved plan information (no AST). Output: `i1` meaning **contract accepted**. Required metadata: `sec.contract_kind`, `sec.contract_origin_type_id`, `sec.contract_declaration_index`, `sec.contract_predicate_plan_id`, `sec.contract_proof`, `sec.source_location`. Optional typed comparison operands come from CTE plan and are immutable. Reject unknown predicate kinds/unsupported validation families.

## § 4. Nominal construction

Introduce `sec.contract.validated_named` only if existing named wrap/construct op cannot express the success-precondition. Input underlying T; output canonical nominal T. Require provenance that all intrinsic/contract guards dominate the operation, or a concrete static proof for a complete known value. No fallible source declaration is implicit in this op itself.

## § 5. Error constructors

Prefer existing `sec.enum.constant` plus `sec.union.construct` to form actual `ContractError.Violation` and `ConversionError.Contract`. A dedicated `sec.contract.violation` shorthand is **not required**; if added it must canonicalize exactly to those values and may not define a new public error type.

## § 6. Guard structure

Compiler-generated CFG:

```text
intrinsic-check
    failed -> ConversionError intrinsic variant
    success -> contract-0.check
contract-N.check
    false -> Violation(Kind, DeclarationIndex) -> ConversionError.Contract
    true -> next or nominal construct
```

Use standard `cf.cond_br`/`cf.br` and typed block arguments. Existing Result/try handler verifiers remain authoritative.

## § 7. Predicate families

Concrete lowering may reduce `range`, parity/divisibility and `finite` to Arith predicates; string rune/byte length and collection logical count to their canonical compiler-known observations. `unique` uses only a Sema-resolved equality/iteration plan. Regex must not carry `proof=validated` before MD-010 semantic rulebook exists.

## § 8. Readiness and provenance

Source Kind, declaration ordinal, declaring TypeID and plan identity are compiler metadata; user-visible error payload remains only `Kind` and `DeclarationIndex`. No backend may manufacture a plan by scanning source-level type spelling.

## § 9. Verifier pass

`--sec-verify-named-contracts` rejects invalid nominal construction, wrong order/payload, a guard not dominating its error branch, unproven suppression, wrong core error identity, unsupported/regex success, wrong source value, and early destination commit.

## § 10. Parse/print and backward compatibility

All new ops and attrs require deterministic custom/generic parse-print and verification. Old schema v1–v17 regression inputs remain valid under declared compatibility policy. Unknown dialect versions fail closed. Do not alter existing numbered schema paragraphs; append v18 section in canonical rulebook.

## § 11. No runtime or physical layout

No mandatory object metadata or contract runtime table; no nominal data field; no LLVM exception/contract trap. The contract is validated semantically; representation may be erased only when proof is retained.

## § 12. Implementation notes (2026-12-18)

1. **Version.** The dialect accepts schema 18. The emitter writes it only on
   explicit request (`EmitOptions.DialectVersion = 18`); the default and the
   CLI schemas are unchanged. Schema 17 and earlier keep the block-argument
   form of a contract check and the nominal `sec.named.convert`. Semantic IR
   stays version 1 (package22 § 23).
2. **`sec.contract.check`.** The operands are the carrier value and its
   `accepted : i1` flag. Semantic IR has already expanded the predicate with
   ordinary operations (package22 § 23 permits this), so the operation
   *references* its immutable plan rather than interpreting one (§ 3). The
   properties are:
   - `contract_target`: the named type;
   - `contract_kind`: the core `ContractKind` case name;
   - `contract_origin_type`: the identity of the declaring type;
   - `contract_declaration_index`;
   - `contract_predicate_plan_id`: the effective ordinal into the
     `sec.named_contracts` entry of the target;
   - `contract_proof`: always `runtime-check`, because a proven contract has
     no check.

   The source location is the operation's MLIR location; there is no separate
   `sec.source_location` attribute. The operation is not `Pure`, so nothing
   folds, merges or drops a check before lowering.
3. **`sec.contract.validated_named`.** It is added because `sec.named.convert`
   cannot carry the success precondition (§ 4). The operands are the carrier
   value and, in order, the result of every runtime check. The
   `contract_sequence` property lists every effective contract as
   `{index, kind, proof}`, where `proof` is `runtime-check` or `proven-true`.
4. **Module table.** `sec.named_contracts` maps each constrained nominal
   identity to its effective contracts in order, each written as
   `{kind, origin, declaration_index}`. Fixed-scale decimal types are included;
   their grid stays with `sec.decimal_fixed_scales` (MD-049).
5. **Prevalidated defaults.** A compiler-synthesized default that Sema proved
   valid is `sec.named.convert` with `sec.contract_proof =
   "prevalidated-default"`. No other operation may carry that attribute.
6. **No `sec.contract.violation`.** Violations use `sec.enum.constant` and
   `sec.union.construct` (§ 5).
7. **Verifier (§ 9).** The operation verifiers check:
   - the schema;
   - the admitted kinds; `Regex` is never admitted before MD-010;
   - kind/carrier applicability; collections are fixed arrays only; `In`
     applies to every carrier, a fixed array included, because membership uses
     the equality of the whole value (`contracts.md` § 5(3), MD-171);
   - the carrier type;
   - the sequence order;
   - check attribution.

   `--sec-verify-named-contracts` checks the table and the control flow:
   - plan match;
   - one guarding `cf.cond_br`, with polarity;
   - single-predecessor edges;
   - the exact `ContractError.Violation { Kind, DeclarationIndex }` payload,
     wrapped only in `ConversionError.Contract`, or the `ContractFailure`
     panic;
   - intrinsic success before a candidate check;
   - ordered success dominance of the construction;
   - no runtime `sec.named.convert` into a constrained type, except a widening
     from a derived type, a constant, a prevalidated default, or a fixed-scale
     decimal type.

   Early destination commit cannot be expressed: the nominal value exists
   only after the construction. Checked assignment commit belongs to P22-19.
8. **Lowering.** `--sec-lower-named-contract-predicates` runs first in
   `--sec-lower-to-llvm`. It replaces each check with its accepted flag and
   each construction with `sec.named.convert`.
