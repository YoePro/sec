# P28 Sec MLIR Dialect Amendment — No Automatic Schema Bump

- **Status:** Proposed implementation package; not an implementation report
- **Created:** 2026-12-14
- **Last updated:** 2026-12-14
- **Document revision:** 1
- **Sec language version:** 0.1 / current normative amendments
- **Package identity:** SEC-MLIR-P28
- **Repository:** https://github.com/YoePro/sec
- **Audited `main` HEAD:** `80c609d81bc9f8cba2970ad9786e0e4038dfff7b` (2026-12-13)
- **Repository status limitation:** GitHub committed `main` was inspected; an uncommitted local working tree and installed toolchain were not accessible.
- **Authority:** canonical rulebooks and applied decisions supersede retained package drafts.

## § 1 Version status

Current consolidated **normative** dialect version is `16` at the audited HEAD. Schemas v17–v22 exist as versioned package documents; their presence does not prove native support. P28 adds **no new `sec.*` operation, type or attr by default** and therefore requires no new schema version.

## § 2 Existing operations reused

Reuse existing `sec.result.ok`, `.err`, `.is_err`, `.unwrap_ok`, `.unwrap_err`, `sec.union.construct`, `.is_variant`, `.unwrap_payload`, `.unwrap_field`, `sec.struct.construct`, `.extract`, `.replace_field`, `.spread_fields`, `sec.array.construct`, `.fill`, `.len`, `.index_in_bounds`, `.extract`, `sec.own.*` and `sec.cleanup.*` where enabled by their schemas. Do not invent a new duplicate tagged-value family.

## § 3 Type requirements

Exact source and target/result types survive the high-level dialect. Type converters may recursively convert scalar leaves without erasing nominal identity before semantic verification. A cast between nominally distinct error types is not justified by equal physical bit widths.

## § 4 Verified payload operations

Native lowering may read a payload only after exact active-case proof with dominator or equivalently checked CFG facts. Unchecked direct `unwrap` and inactive-payload access fail the verifier/readiness gate; `llvm.undef` inactive storage is not a semantic value.

## § 5 Ownership and cleanup

Schema 13 ownership/cleanup semantics stay active until soundly discharged. `sec.own.*` or `sec.cleanup.*` must not be silently erased to pass finalization; no unverified physical carrier implies `CopyTrivial`.

## § 6 Layout and ABI

P28 does not choose `LLVMStructType` as the Sec native ABI. Physical aggregate and call representation still require P24/P25. Existing experimental native carriers may remain as a narrowly scoped internal implementation with explicit support gates.

## § 7 Finalization

Every source-relevant `sec.*` attribute or proof obligation must be discharged before removal; P27 owns the general finalizer. A new verifier may be implemented only as a reviewable targeted pass with both positive and negative lit tests.

## § 8 Schema promotion

If implementation genuinely needs a new Sec dialect operation, stop and prepare a separately reviewed schema amendment with ID, parser/printer, verification, compatibility, pass ordering, negative tests and explicit predecessor acceptance. Do not silently use schema 23 because P28 follows P27 numerically.
