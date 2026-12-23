# SEC-MLIR-P28 — Decision Index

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

## § 1 New package decisions

No new unresolved P28-D# is created by the public 2026-12-13 snapshot audit. Physical tagged payload layout, call ABI, owned cleanup and LLVM finalization already have canonical owners or existing MD entries. A new decision ID must represent **genuinely new** source semantics, not an ordinary implementation difficulty.

## § 2 Existing open decisions (do not duplicate)

| ID | Owner | P28 effect | Handling |
|---|---|---|---|
| MD-101 | Single compilation track implementation specifics | temporary panic/entry/LLVM choices | preserve temporary status; no permanent ABI or panic policy inferred |
| MD-154 | Dynamic ownership bookkeeping policy | conditional hidden drop/availability flags | nontrivial dynamic paths stay gated where policy matters |

## § 3 Already settled / absent from open registry

MD-019, MD-031, MD-070 and MD-117 were **not** present as open entries in the audited `missing-decisions.yaml`; do not recreate them. Recheck applied corrections and the implementer's local copy before declaring their precise settled content.

## § 4 When an issue is found

Create a separate file named `P28-D1.md`, `P28-D2.md`, etc., only after comparing local `missing-decisions.yaml` and the relevant rulebook. Include: problem, concrete source example, governing references, distinct options, recommended choice, compatibility/security/ABI effects, status `Proposed`, and later `MD-###` mapping. Do not silently assign a new `MD-###` number.
