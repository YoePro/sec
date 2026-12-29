# MD-078 and MD-170 — FFI contract boundary and staged extension

- Date: 2026-12-29
- Revision: 1.0
- Status: Owner approved; repository synchronization required
- Repository baseline: `YoePro/sec` `main` at `666435d7a80d2d578c3e1816d67bc035960e072f`
- Current target: Sec 0.1.1
- Extension target: Sec 0.1.61, before 0.2.0

## § 1. Approved decision: baseline FFI semantics (option A)

**§ 1(1)** Sec 0.1.1 does not introduce a declarative contract language or additional trusted metadata payloads for foreign retention, pointer lifetime, ownership transfer, release or callback-specific safety facts. Foreign interaction continues to use the established extern declarations, `RawPtr[T]`, explicit unsafe boundaries and ordinary Sec resource-owning wrappers.

**§ 1(2)** A safe reference passed to an otherwise legal extern parameter is call-bounded and must not be retained by foreign code beyond that call. There is no source or metadata exception for foreign retention in 0.1.1. A pointer that may be retained, is nullable, or has otherwise unproven foreign lifetime or aliasing requirements uses `RawPtr[T]`. A raw pointer conveys neither ownership nor a compiler-proven retention/lifetime guarantee. Do not silently relax safe-reference validity or infer that an opaque raw-pointer operation is non-retaining.

**§ 1(3)** An extern pointer return remains `RawPtr[T]`; no implicit foreign-to-safe-reference or owning-value conversion is introduced. Safe ownership and lifetime abstractions are implemented through ordinary Sec wrappers with explicit responsibility for the actual foreign contract, including allocation, validation, retention, successful transfer, failure and release. A wrapper must establish the invariants it exposes, not merely hide an unchecked operation inside `unsafe`.

**§ 1(4)** A foreign release operation does not acquire a compiler-known consume or release effect merely from its name, opaque implementation or a raw-pointer argument. The compiler continues to reject double release where existing sound semantic facts prove it (`destruction.md` § 15.4). A resource-owning wrapper must prevent duplicate release in accordance with the existing ownership and destruction rules. An unknown foreign release is not proof of either release or non-release.

**§ 1(5)** MD-059's existing rejection of `c::callback(UnsafeSecFunction)` remains in force in 0.1.1: no new contract form authorizes direct adaptation of an unsafe Sec callable. An otherwise legal safe adapter remains possible when it establishes the required obligations for every allowed invocation. Callback pointer arguments remain `RawPtr[T]` rather than safe references as already specified. State transport, thread attachment, allocation context, ABI validation and the no-unwind boundary retain their existing rules. The programmer is responsible for the foreign assumptions at explicit unsafe boundaries and for ensuring that any safe wrapper actually satisfies its guarantees.

**§ 1(6)** Existing MD-045 stack/reentry claims and attestations remain unchanged. They do not establish pointer validity, lifetime, retention, ownership, affinity or release facts. No new trusted-fact payload or implicit trust is introduced by this correction.

## § 2. Normative and implementation synchronization

| Owner | Required correction/check |
|---|---|
| `rules/platform/ffi.md` §§ 12–14, 25, 35–38, 57 | State the 0.1.1 boundary explicitly; distinguish baseline support from the future extension. Retain the existing RawPtr, wrapper, callback and stack/reentry contracts. |
| `rules/memory/borrowing.md` §§ 8.1, 24, 28, 35.8 | Scope hypothetical explicit foreign-retention exceptions to the future extension; preserve call-bounded safe extern borrows and conservative opaque/raw behavior. |
| `rules/memory/lifetime_analysis.md` §§ 13, 16, 23 | Distinguish the existing call-bounded contract and explicit unsafe/wrapper responsibility from future compiler-readable lifetime facts. Do not imply that 0.1.1 provides a nonexistent annotation or trusted metadata payload. |
| `rules/memory/destruction.md` §§ 15.4, 22 | Retain proven double-release rejection and ordinary wrapper cleanup. Do not invent a foreign release-effect proof. |
| `rules/memory/unsafe.md` and MD-059/MD-045 cross-references | Keep existing unsafe boundary, provenance and callback restrictions; distinguish a programmer assumption from a compiler-proven fact. |

Synchronize the existing governance items for FFI, borrowing, lifetime, destruction and their analysis/lowering consumers; do not create duplicate baseline implementation tracks. Preserve current paragraph identifiers. Add or retain focused tests for call-bounded extern references, raw foreign pointer returns and retention, wrapper cleanup/ownership transfer, rejection of direct unsafe callback adaptation, and absence of inferred foreign release/retention guarantees. Existing ABI and safe-wrapper behavior must not regress. Do not claim incomplete implementation or unrun tests as completed.

## § 3. New missing decision: extended declarative FFI contracts (option B)

**§ 3(1)** The owner has approved delivery of the extension in **Sec 0.1.61**, before 0.2.0. It is an additive extension of § 1, not a replacement of RawPtr, unsafe boundaries, or resource-owning wrappers. Exact semantic contracts, syntax, representation and analysis remain to be designed.

**§ 3(2)** Create a **new MD entry** in `missing-decisions.yaml` with a **new unique ID allocated at synchronization time**. No numeric MD identifier is reserved by this document. Read the current registry and `last_id`, check concurrent changes, allocate the next unused identifier under the repository ID convention, and update `last_id` accordingly. Do not reuse MD-078 or MD-170. If a matching new entry has already been created for this decision, reconcile it instead of creating a duplicate.

Required content of the new entry:

- Area: `extended-foreign-lifetime-ownership-and-callback-contracts`
- Target `version`: `0.1.61`
- Classification: `constraining`
- Status: `open`
- Rulebooks: `rules/platform/ffi.md`, `rules/memory/borrowing.md`, `rules/memory/lifetime_analysis.md`, `rules/memory/destruction.md`, `rules/memory/unsafe.md`, and the owning attribute/analysis-contract specifications where required.
- Description: Design the additive compiler-readable FFI contract extension deferred from MD-078 and MD-170. Decide the declaration/attestation form and authority; retained and released pointers and owners; result ownership and returned-borrow origins; lifetime/extent, nullability and exclusivity; transfer timing and success/failure; static, thread-local, next-call and explicit-release validity; callback registration, retention, invocation cardinality/sequencing and thread affinity; validation of every unsafe-callable obligation before any direct callback adaptation; and target/ABI/library/version/provenance matching and invalidation. Reuse MD-045's external contract architecture where appropriate without treating an attestation as proof of unrelated facts. Define conservative behavior for missing or incompatible claims, analysis/tooling/IR preservation, and regression/conformance obligations. No particular syntax or metadata schema extension is preapproved. Preserve existing baseline FFI interoperation and wrappers.

## § 4. Roadmap integration and closure

1. Update `0.2/sec-release-staging-0.1x-to-0.2-detailed-rev04-2026-11-02.md` (or its current authoritative successor) with **0.1.61 — Extended declarative FFI contracts**, linking the newly allocated MD ID. Add a corresponding detail section under the existing roadmap revision discipline. The final pre-0.2 integration/compatibility acceptance must cover this extension; the existing 0.1.55 milestone must not silently exclude later accepted features. Do not renumber unrelated releases or existing rulebook paragraphs.
2. Synchronize § 1 into the owning rulebooks and affected governance; register § 3 and the roadmap placement. Then remove only MD-078 and MD-170 as resolved design decisions for the baseline version. Preserve all unrelated entries and their statuses, and update the registry date. Any baseline implementation gaps remain tracked under existing governance owners.
3. Archive this correction under the existing applied-corrections convention after synchronization. Report the newly assigned MD ID and the actual files/tests changed. Do not mark the new 0.1.61 extension implemented or normatively complete.
