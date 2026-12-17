# Package 22 Decision Index

- **Status:** Decision audit — no new P22 decision proposed
- **Created:** 2026-10-16
- **Last updated:** 2026-12-17 (current decision registry reconciliation)
- **Document revision:** 1.1
- **Sec language version:** 0.1
- **Canonical path (proposed):** `rules/mlir/packages/sec-mlir-dialect_package22_decision-index.md`
- **Replaces:** None; additive package amendment only
- **Package:** `SEC-MLIR-P22`

---

## § 1. Numbering protocol

When a genuinely new unresolved normative fork arises, first search the canonical `missing-decisions.yaml` and the applied corrections. Record a genuinely missing decision in that registry using its next MD ID; supporting English Markdown may explain the options. Historical Pxx-Dy labels are cross-references, not a second decision registry. Do not duplicate an existing MD item under a new Pxx-Dy number.

## § 2. New P22 decisions

```text
None discovered during the 2026-10-16 P22 specification audit.
```

No P22-D1 file is created merely to occupy a number. This index can be updated if implementation uncovers a genuinely new normative choice.

## § 3. Existing unresolved dependencies

| Existing ID | Subject | P22 handling |
|---|---|---|
| MD-010 | Canonical regex language and contract integration | Block regex lowering; no substitute implementation. |
| MD-169 | Unsuffixed literal typing in explicit numeric conversion | Existing P21/source typing question; P22 must not invent target shaping. |

## § 4. Already settled, not new questions

| ID | Resolved fact |
|---|---|
| MD-012 | Public checked-conversion error is `ConversionError`, with nested `ContractError`. |
| MD-048 | `ConversionError.InvalidDomain` follows the pre-existing conversion variants for mathematical domain errors. |
| MD-050 | Every string is valid UTF-8; applied 2026-10-17. No unresolved malformed-string policy. |
| MD-066 / P21-D1 | Approved signed int32 decimal scale/result policy. |
| MD-067 / P21-D2 | Decimal arithmetic uses `ArithmeticError`, including ScaleOverflow/PrecisionExhausted. |
| MD-068 / P21-D3 | decimal128 mirrors the approved decimal member family. |
| MD-014 | Platform-width float semantics supersede old hardcoded width assumptions. |
| MD-058 | String `.Len` counts Unicode scalars and value `SizeOf` counts UTF-8 bytes. |

The approved decimal correction is
[`md066-md067-md068-decimal-correction-20261028.md`](../../corrections/applied/md066-md067-md068-decimal-correction-20261028.md).
The string decision is
[`md050-md071-md072-string-utf8-positions-materialization-correction-20261017.md`](../../corrections/applied/md050-md071-md072-string-utf8-positions-materialization-correction-20261017.md).
Resolved MD-050/066/067/068 were removed from the open registry; absence does
not reopen them. Decision acceptance and implementation completion are separate.

## § 5. Supporting decision-file template for future packages

```text
# MD-### — <Short Decision Title>
Status: Open
Created: YYYY-MM-DD
Revision: 1
Applies to: SEC-MLIR-Pxx
Canonical rulebooks: <paths>
Existing MD reference: <ID or none>

§ 1. Existing normative facts
§ 2. Genuine unresolved fork
§ 3. Options and consequences
§ 4. Technical recommendation
§ 5. Decision reserved for the Sec owner
§ 6. Required rulebook/governance/test synchronization after approval
```

Each decision is submitted for explicit approval. A package implementation agent must not assume a recommendation is accepted.
