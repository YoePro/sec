# SEC-MLIR Package 28 — Verified Aggregates and Typed Error-Path Lowering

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

---

## Implementation scope

This package is staged and evidence-based. It extends an existing, already executable native subset and enforces fail-closed semantics. **No code changes or tests were performed as part of drafting this package.**

## § 1 Purpose and boundary

P28 is **Verified Aggregates and Typed Error-Path Lowering**, a continuation of the *one* Sec compilation track. It expands or hardens native execution of `Result`, `Option`, tagged unions, structs, fixed arrays and explicit typed error/`try` control flow only where canonical Sema, Semantic IR, layout, ownership and target facts are available. It must not reintroduce an AST-to-LLVM path, invent a second tagged-value model, or equate executable smoke tests with package conformance.

## § 2 Repository evidence and changed baseline

Unlike the October proposal, HEAD already contains `mlir/lib/Conversion/SecToLLVM/TaggedValues.cpp`, which lowers a supported subset of `Result`, union, struct and fixed-array values, plus `Strings.cpp`, `DecimalStatics.cpp`, and native/lit fixtures. The 2026-12-13 commit extended string aggregates, native fixed-array/struct transport and static decimal values. Reuse this implementation. The bundled sync inventory records exact paths and outstanding ownership gates.

## § 3 Version discipline

The current consolidated dialect and lowering rulebooks declare normative **version 16**; the versioned documents for schemas 17–22 and planned lowering v23 exist, but publication does not prove execution support. The native CLI is capped at package 14, inspection at package 18/schema 14 in `cmd/compiler/native_pipeline.go`. **P28 does not automatically bump the dialect schema.** No new Sec source or `sec.*` operation is required by this plan; if later verified implementation demonstrates a missing operation, create a separately reviewed version increment after its prerequisites rather than unilaterally claiming v23 or v24.

## § 4 Normative hierarchy

Read `rules/errors/errorhandling.md`, `rules/control-flow/flowcontrol_match.md`, `rules/memory/ownership.md`, `rules/memory/destruction.md`, `rules/memory/layout.md`, `rules/compiler/semantic_ir.md`, `rules/compiler/compiler_pipeline.md`, `rules/platform/abi.md`, `rules/mlir/sec_mlir_dialect.md`, `rules/mlir/sec_mlir_lowering.md`, `rules/compiler/compiler_testing.md`, latest corrections and `missing-decisions.yaml` **at exact HEAD**. In conflicts, preserve numbered paragraphs and use newest canonical applied decisions. Retained P10–P27 package texts are reference/planning material, not separate normative authorities.

## § 5 Predecessor implementation truth

The repository's P15–P18 TODOs are checked, P19 is 35/39 checked and P20 38/39, while P21–P27 remain partly incomplete at this commit. `package24-todo.md` has 11/61 checked, `package25-todo.md` 5/55 and `package27-todo.md` 8/31. These counts describe GitHub checkboxes, **not automatically runtime coverage**, and may lag implementation. Codex must re-inventory on its actual working tree before changing these statuses.

## § 6 Execution levels

Distinguish source-accepted, Sema-verified, Semantic-IR-built, Sec-MLIR-emitted, MLIR-verified, native-lowering-supported, LLVM-verified, object-produced, linked/executed, and cross-target-conformant. No step may mark a feature implemented using evidence from an earlier level alone. Keep a per-feature/per-profile capability matrix with explicit `supported`, `unsupported-lowering`, `blocked-dependency`, `not-tested` states.

## § 7 Existing capabilities that must not be duplicated

Preserve existing native `ResultOk/Err/IsErr/Unwrap*` and `UnionConstruct/IsVariant/Unwrap*` patterns in `TaggedValues.cpp`; preserve existing `StructConstruct/Extract/Replace/Spread`, `ArrayConstruct/Fill/Index/Len`, tagged-value storage and their lit tests. Preserve Sema's immutable try-handler, error-pattern and ownership facts; `sec.result`/`sec.union` values are not new in P28. The newest source-to-binary string-in-aggregate cases must remain green.

## § 8 Known unsupported boundaries

Do not confuse `TaggedValues.cpp`'s current eligible type recursion with general aggregate support. Nested string payloads require a profile-selected descriptor, some source operations remain explicitly unsupported (e.g. `sec.array.default` in the current negative lit fixture); P17 cleanup does not yet imply native destruction for every payload; P24 full layout and P25 full call ABI are still unfinished. Leave stage-specific negative fixtures in place until the exact feature gains sound positive coverage.

## § 9 Functional scope A: typed failure

Produce executable, source-to-native, fail-closed paths for ordinary `Result[T,E]` success/error construction, projection, propagation and selected `try` handlers **when both payload representations and cleanup paths are verified**. Include precise enum/union error identities and compatible local recovery. Do not equate an expected error with panic or use hidden error unions.

## § 10 Functional scope B: value aggregates

Extend verified trivial and already-eligible aggregates: structs in declaration order, fixed arrays with exact lengths and guarded index paths, and discriminated `Result`/union values. Support nested compositions only when every leaf has a selected and checked physical representation and operations preserve logical type identity. A native path may use a temporary private carrier, but it does not define the canonical physical type or ABI.

## § 11 Functional scope C: ownership/cleanup

Preserve P17's complete ownership actions, active-variant lifetime, partial initialization, conditional availability and unified defer/destruction order. For nontrivial payloads or cleanups, first implement and verify their actual native sequence; until then reject at the readiness boundary with a precise stage/construct diagnostic. A fake noop destruction or omission is forbidden.

## § 12 Out-of-scope

P28 does not own general `ResolvedLayout` (P24), callable ABI classification and C varargs (P25), safe-reference physical representation (P26), all LLVM handoff gates (P27), new error/sum syntax, generic collection allocation, full Arena execution, raw-pointer conversions, general FFI exports, task/thread exception propagation, or a universal unwinder. It must not silently implement ownerless payload aliasing or invent new string descriptors.

## § 13 Baseline evidence capture

Record `git rev-parse HEAD`, `git status --short`, branch and untracked entries, compiler/LLVM/CMake/lit tool paths and versions, current emitted/accepted schema, package TODOs, and full failing/passing baseline before edits. Capture the precise commit of each related rulebook. Verify whether P27 finalizer work has landed since the audited snapshot.

## § 14 Preflight: P27 hard fail-closed gate

The current `FinalizeForLLVMPass` rejects remaining Sec operations/types but then removes all `sec.*` discardable attributes and argument/result dictionaries. `P27-06` remains unchecked. Before new P28 native acceptance, prove every semantic obligation represented by those attributes is discharged or retained in equivalent verified LLVM metadata; reject otherwise. **P28 may add targeted proof tests**, but must not claim global P27-06 completion unless P27 owner accepts it.

## § 15 No metadata erasure as verification

A value being representable as an `llvm.struct` does not mean its `sec.*` provenance, variant identity, layout requirement, ownership action, failure-kind, source type, or cleanup responsibility can be dropped. Introduce or reuse an explicit pre-finalization *discharge ledger* (can be an analysis-only summary; no new dialect op required) mapping each requirement to `proven`, `runtime-checked`, `physically-realized`, or `unsupported`. Missing proof blocks emission; deleting attributes is never a proof.

## § 16 Existing pass order and insertion points

The registered `sec-lower-to-llvm` pipeline already runs lowering-support check, scalar/core passes, integer enums, floats, decimals, statics, failure endpoints, strings, tagged values, branch pruning, finalizer, then Arith/CF/MemRef/Func-to-LLVM and cast reconciliation. Reuse/extend these passes, primarily `TaggedValues.cpp` and relevant verification; do not introduce a parallel pipeline. Place proof checks **before** the pass that erases/rewrites the corresponding semantic information.

## § 17 Typed Result identity

`Result[T,E]` is an exact semantic type with concrete success and error types. `Ok` and `Err` carry their own distinct ownership state; a result's active arm determines which payload may be read or destroyed. Inactive storage may be physically unspecified but **must never be observed**. Source/type inference is complete in Sema, never reconstructed from discriminator bits.

## § 18 Option and union domain

`Option[T]` uses its canonically resolved `Some`/`None` cases, not a null-pointer shortcut or universal nullable carrier. It may lower through an existing resolved union/result-like tagged representation **only if semantic identity and active-case proof are preserved**. A union uses its declared variant identity; source aliases and payload field selectors must not be guessed from layout position or string matching in the LLVM pass.

## § 19 Exact error identity

The `error` root, concrete enum errors and payload-bearing union errors remain distinct. Pattern matching on an open error channel first proves the concrete error identity, then variant, then payload shape; only the selected typed payload may be projected. Consume Sema's immutable MD-029/MD-042/MD-102 handler and reachability plans. Do not infer anonymous public error unions or over-narrow from a physical tag.

## § 20 Try evaluation and handler order

Evaluate the protected expression exactly once. For a `Result` success, take the implicit success path; for error, test arms in source order. A handler `where` guard false continues to the next eligible arm without prematurely consuming a move-only payload. Untaken handler bodies never run. A reachable unhandled error follows its exact propagation channel and cleanup path.

## § 21 Bodyless try and returning try

Respect the canonical distinctions between expression try, bodyless propagation and `return try expression`, including fallible assignment and block-expression forms added after October. A bodyless `try` forwards the nearest valid enclosing failure channel, not an arbitrary `Result` wrapper. Returning try first secures the returned owned value, then executes required cleanup, then returns. Never convert `try` failure to `panic` for compiler convenience.

## § 22 Internal failure sets

Compiler-internal heterogeneous failure sets are an analysis/control-flow mechanism, not a new source-visible return carrier. Preserve each error's identity and origin through merge/forwarding, including optional local handler narrowing. Avoid implicit `error` widening or a synthesized anonymous union solely to satisfy lowering.

## § 23 Result representation policy

Treat the current LLVM literal-struct discriminator-plus-payload-slots implementation as a verified *interim internal representation* limited to eligible types and target profiles. It is not the final `ResolvedLayout`/`CallABIPlan` contract. P28 adds checks against layout obligations where available, records representation identity/fingerprint in the capability evidence, and blocks unknown/incompatible layouts; it must not copy C union ABI assumptions into Sec native values.

## § 24 Discriminator and payload initialization

Create one correct tag for the selected `Ok`, `Err` or union variant, and initialize **only active payload fields** after validating construction operands. An `llvm.undef`/poisoned inactive slot is harmless only if never read, copied as a meaningful payload, compared as semantic data, serialized, or destroyed. For guarded projections, require CFG dominance by the matching tag test and preservation of the live payload's ownership state.

## § 25 Variant guards and dominance

Use or extend existing union guard/match CFG verification; require every native `extractvalue`/payload access to be dominated by matching variant/error evidence, including block arguments and nested matches. A guard for case A does not authorize case B. Paths with a failed test cannot read fields of that variant. Backedges, branch joins and unreachable arms must preserve validity.

## § 26 Matching and reachability

Preserve Sema's reachability proof provenance, current error domain versus proven reachable subset, match arm source order and exhaustiveness. A statically inactive but well-typed arm is not executed and must not manufacture a runtime error or cleanup. Never rewrite non-exhaustive reachable matches into an arbitrary tag read or undefined control flow.

## § 27 Trivial payload gate

First restrict P28 native expansion to payloads whose full ownership actions are `CopyTrivial`/trivially destructible and whose chosen representation is validated. Existing nested Result/union/struct/fixed-array recursion may be reused. Complex string-bearing aggregates are admitted only for specific already-verified target/profile descriptors, not because `!sec.string` appears in the source.

## § 28 Struct construction

Construct stored fields in declaration order using Sema-resolved field identities and initialization provenance, including defaults/spreads when represented. Preserve exact field positions and evaluation-once order. Physical LLVM `insertvalue` indexing is a backend implementation detail derived from the chosen plan. A by-value cycle or incomplete layout fails before native construction.

## § 29 Struct access/replacement

Projection of one field may use an existing verified `sec.struct.extract` or Place projection. Replacement prepares the new RHS completely before destroying the old value (P17/MD-125); failure leaves old value intact. For nontrivial fields require complete cleanup proof or reject. Do not treat all `struct.replace_field` as a trivial `insertvalue`.

## § 30 Fixed arrays

Preserve exact source extent and element type; index bounds must be proven or checked before addressing. Construction/fill/spread must evaluate each source in canonical order and obey P17 copy/move semantics; an array fill with move-only source cannot be implemented by repeated bitwise copies. Zero-length arrays remain valid according to canonical layout/constructor rules. Existing native index and bounds fixtures are regression inputs.

## § 31 Array defaults and negative boundary

`mlir/test/Conversion/SecToLLVM/aggregates-unsupported.mlir` still expects `sec.array.default` to be rejected. Convert this to a positive case only if all element-default plans, per-element initialization, failure cleanup and selected physical representation are implemented. Until then keep an explicit unsupported diagnostic, not a partial module or a silent zero-init substitute.

## § 32 Source-level calls and returns

Do not assume that `func-to-llvm`'s default treatment of an aggregate return/argument is a locked Sec ABI. For same-module internal by-value trivial cases, use the currently proven internal transport contract and test caller/callee agreement. For cross-module, imported, indirect or foreign calls, require compatible P24 `ResolvedLayout` and P25 `CallABIPlan`/fingerprint or retain explicit unsupported-lowering. Callback and C-varargs work remains P25.

## § 33 No address-only reference shortcut

A struct/union containing `ref T`, `ref mut T`, slices, owning dynamic arrays or Arena dependencies must not enter native aggregate transport until P26 physical reference/descriptors and invalidation/epoch checks are implemented. A temporary pointer-only representation is not a valid discharge of Sec reference semantics.

## § 34 Nontrivial construction failure

On a fallible aggregate constructor, publish no partially initialized owned result. Destroy exactly the successfully initialized owned subobjects in reverse normative order, including nested active variant only. Propagate the original typed failure unless cleanup itself has a separately canonical behavior. No generic `memcpy`/`memset` of nontrivial owners.

## § 35 Cleanup integration

P17 `ResolvedCleanupPlan` owns registration, cancellation, defer LIFO and return/error transfers. P28 may lower a bounded native subset only after matching every cleanup action to an executed semantic effect. Conditional ownership may require verified state/flag representation; MD-154 policy is still open, so P28 must not invent a project/profile switch or silently allow forbidden dynamic bookkeeping.

## § 36 Return/error cleanup matrix

Test normal fallthrough, explicit return, return-try, bodyless try, local recovery, match success, match error propagation, early break/continue where structurally relevant and panic-policy boundaries. Returned owned value must survive callee cleanup; unreturned still-owned values must be destroyed exactly once; moved-from and inactive payload slots must not be destroyed. Root panic cleanup is not promised unless active CompilationPlan guarantees it.

## § 37 Failure versus panic

`Result` and `Option` failures are ordinary typed control flow. Bounds, invalid-reference-generation, assertion and other canonical runtime checks may have panic endpoints selected by `CompilationPlan`; a trap is not a universal substitute for typed errors. Respect `rules/errors/panic.md` and MD-101's still-open implementation choices; do not lock `llvm.trap` as permanent policy.

## § 38 Layout eligibility per feature

P24 currently has scalar/layout foundation work but its complete aggregate/variant layout items remain uncompleted in the canonical TODO. Before native aggregate eligibility, require an exact compatible `ResolvedLayout` or explicitly isolate the tested provisional native shape from any claimed conformance/ABI. Do not independently decide padding, enum width, variant tag placement, field offsets, or tagged payload strategy in P28.

## § 39 ABI eligibility per feature

P25 still lacks canonical native/foreign `CallABIPlan` construction for most aggregates. P28 must not encode calling convention using an ad-hoc `LLVMStructType` and call that source ABI final. Internal same-module tests may proceed with a clearly provisional contract; externally visible, indirect, imported and cross-target ABI cases must be blocked until P25 owns the plan.

## § 40 Target/profile matrix

At minimum inventory hosted amd64, a 32-bit target plan and available freestanding/RTOS profiles. A profile-qualified string descriptor is not valid in an unqualified module; current string-payload negative fixtures intentionally exercise this. A scalar result working on host does not imply 32-bit layout or embedded ABI support. Every successful case records the specific plan fingerprint used.

## § 41 Pass and verification staging

Use existing Sema and Semantic IR verifiers; `--sec-check-lowering-support` must classify unsupported features before mutating IR. Then perform targeted tagged/aggregate lowering, followed by fail-closed finalization and standard dialect conversion. If adding a dedicated verifier is necessary, prefer a narrow implementation pass with tested contracts rather than inventing a source-visible `sec.*` op. Existing named verifier semantics and versions must not be renumbered.

## § 42 Proof obligations for LLVM lowering

For every native tag/payload/field/array operation: validate operand/result type, exact source type identity, active variant, selected layout, index bound, initialization state, ownership action, cleanup obligation, selected target/profile, failure edge dominance, and consistency of any ABI transport. Emit diagnostics for missing proof; no undef payload read, poison branch, unchecked out-of-range GEP or incorrect `nsw`/`nuw`/`nonnull`/`noalias` flags.

## § 43 Error classification

Differentiate invalid Sec source (frontend/Sema), valid-but-unsupported compiler feature (`unsupported-lowering` with owning package/construct), unsupported target/profile, internal verifier defect and actual link/runtime failure. An intentionally unsupported language feature must not be reported as a successful build or an arbitrary compiler crash.

## § 44 Partial compilation and published artifacts

If one function/aggregate cannot be lowered, reject the containing required build before publishing object/LLVM IR as final. Temporary files may be produced for inspection under existing policies but must not leak as successful artifacts. Regenerate deterministic source-to-stage traces; preserve module identity, locations and relevant diagnostics.

## § 45 Native smoke A0: existing baseline

Re-run the existing `mlir/test/Conversion/SecToLLVM/tagged-values.mlir`, `aggregates.mlir`, `strings.mlir`, `test-harness-error-payload.mlir`, `finalize-rejects-unlowered.mlir`, corresponding negative fixtures and the relevant `cmd/compiler` source-to-native tests. They are **baseline**, not new P28 completions. Record exact commands and success counts from the installed toolchain instead of copying historic counts.

## § 46 Native smoke A1: Result direct

Add minimal Sec source programs with `Result[int, E]`, one `Ok`, one `Err`, positive and negative predicate branches and an internal helper call; verify emitted SemIR, Sec MLIR, LLVM dialect and runtime outputs. Assert exact error identity, no panic, and stable caller/callee value. Include one 32-bit plan test where tools exist and a deterministic unsupported case otherwise.

## § 47 Native smoke A2: try and local handlers

Test source-order first-match, `where` guard false, catch-all, typed error-variant payload binding, `return try`, and bodyless `try` under compatible channels. Verify that success and error operands are evaluated once, selected recovery value matches the source type, and unmatched failure propagates correctly. Unsupported forms remain explicit negatives rather than syntactically valid but wrong runtime code.

## § 48 Native smoke B1: aggregates

Test nested trivial `{int, bool, fixed-array}`, variant with two stored fields, struct with Result member, Result of struct and array, and eligible multi-variant union; test copy/move actions exactly. Compare native value observation with source semantics independently. Include padding-insensitive equality and non-read inactive slots where relevant.

## § 49 Native smoke C1: partial/nontrivial

First create negative fixtures for move-only payloads, active-variant destruction, partial aggregate creation and cleanup under current unsupported physical lowering. Convert each fixture into a positive native execution test **only after** the specific P17/P24/P25 prerequisites are present and an independent destructor/ownership oracle is provided.

## § 50 Negative tests

Must reject unguarded `unwrap`, read of inactive union field, wrong tag, mismatched Result payload type, invalid layout assumption, copy of move-only payload, missing cleanup, double-destroy, unproved tag/epoch check removal, unsupported indirect/foreign aggregate ABI, wrong profile string descriptor, and a remaining `sec.*` operation/undischarged attr at finalization. Use correct failure stage and nonzero exit; never accept compiler crash.

## § 51 Differential and metamorphic tests

Compare source/Sema/IR expected behavior with native O0 and O2 across branches, arm reorderings that should be equivalent, nested wrapping/unwrapping and comparable 32-/64-bit target plans. A test oracle must not merely run the same lowering code twice (compiler_testing.md). Test deterministic module dump and branch/phi type consistency.

## § 52 Governance and status

Update existing `frontend.semantic-ir-v2`, `semantic-ir.core-v2`, `lowering.sec-mlir-package17`, `lowering.sec-mlir-package27`, `lowering.compiler-pipeline`, `lowering.abi-model`, P24 layout owners and appropriate `governance/errors.yaml` only to reflect verified work. Add a `lowering.sec-mlir-package28` fragment if required by the existing governance sync mechanism; do not replace root `implementation-status` or create a second canonical record.

## § 53 Decision registry

At audited HEAD `missing-decisions.yaml` has `updated: 2026-12-13` and `last_id: MD-164`. MD-031, MD-019, MD-070 and MD-117 are no longer listed as open: do not reopen them. MD-101 (single-track implementation specifics) and MD-154 (policy for dynamic ownership bookkeeping) are open and relevant. No genuinely new P28-D# was justified by this audit. Consult newer local/uncommitted decision records before generating any decision file.

## § 54 Testing cadence

Implement one numbered TODO at a time; each has a focused positive test, a negative boundary test and an acceptance record. Run focused Go and C++/lit tests before checking a box. After stage completion run `go test ./...`, project-prescribed `check-sec-mlir`, native smoke tests, `llvm-as`/LLVM verification and toolchain consistency; record any unavailable tool rather than claiming success.

## § 55 No false schema promotion

The P28 amendment can be installed as a **version-neutral lowering clarification**. It does not declare schema 23, lowering 24, or acceptance of versions greater than those actually registered. Existing canonical v16 and versioned v17–v22 documents are preserved. If later changes add a genuinely new Sec operation, request an explicit schema decision through the normal chain and add a separate decision file only if no existing MD entry owns the issue.

## § 56 Phase G0: audit/gates

Complete P28-01 through P28-08: reproducible baseline, current rule/decision sync, capability matrix, source-to-LLVM pass map, metadata-discharge proof/negative tests and dependency gates. Stop if P27 finalization cannot guarantee rejection of undischarged P28 semantics.

## § 57 Phase A: typed failure

Complete P28-09 through P28-17: reuse existing Result tagged representation, add exact error-identity/guarded unwrap evidence, source-to-native try/handler/return propagation where safe, target-specific negative fallbacks, and verifiable cleanup boundary for supported trivial types.

## § 58 Phase B: aggregate transport

Complete P28-18 through P28-26: validated struct/fixed-array/union variants, nested representation eligibility, guard dominance, safe array index/default capability, 32-/64-bit plan checks, and explicit P24/P25 API boundaries.

## § 59 Phase C: ownership and cleanup

Complete P28-27 through P28-32: P17 cleanup proof mapping, partial initialization, fallible replacement, returned ownership, conditional state limits, MD-154 dependency, with fail-closed runtime support gating.

## § 60 Phase D: integration and acceptance

Complete P28-33 through P28-40: end-to-end conformance, negative fixtures, O0/O2 tests, publication safety, toolchain version matrix, governance update, final implementation report and P29 handoff. No box may be marked solely because a test *could* run.

## § 61 Required final report

Codex must report HEAD and dirty state; rules and MD versions; compiled toolchain; schema acceptance versus emission; per-feature Sema/IR/MLIR/LLVM/native matrix; reuse and changed files; exact tests and results; known unsupported and target-specific cases; P17/P24/P25/P27 dependencies; verifier/discharge ledger; governance updates; decisions reused/new; deviations; and proposed next work. Include positive and negative evidence anchored to actual file paths and commands.

## § 62 Definition of done

P28 acceptance requires: no parallel backend; no source-semantic change; genuine type-safe Result/Option/union/aggregate paths in **one** compilation track; no invalid tagged-payload reads; no missing required cleanup; P24/P25 ABI assumptions never asserted without proof; P27 finalization cannot erase outstanding obligations; exact errors remain typed and distinct from panic; test coverage across supported plans; unsupported paths fail closed; checklist and governance honestly reflect partial completion. P28 can finish as a *partially executable integration increment* when dependent full ABI/ownership work is blocked, but must be reported partial—not silently marked complete.

## § 63 P29 handoff

After P28, prioritize remaining P24 layout and P25 ABI classification, then P26 validated physical references and P27 verified end-to-end handoff. A future P29 should be selected from the current real gap matrix rather than mechanically assigning a new dialect schema or repeating already-native aggregate code. Registrations for hardware/registers and concurrency remain separate feature owners.

## Reference anchors (pinned)

- [`package27-todo.md`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/package27-todo.md)
- [`package24-todo.md`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/package24-todo.md)
- [`package25-todo.md`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/package25-todo.md)
- [`rules/compiler/semantic_ir.md`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/rules/compiler/semantic_ir.md)
- [`rules/errors/errorhandling.md`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/rules/errors/errorhandling.md)
- [`rules/memory/destruction.md`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/rules/memory/destruction.md)
- [`rules/memory/layout.md`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/rules/memory/layout.md)
- [`rules/platform/abi.md`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/rules/platform/abi.md)
- [`rules/mlir/sec_mlir_dialect.md`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/rules/mlir/sec_mlir_dialect.md)
- [`rules/mlir/sec_mlir_lowering.md`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/rules/mlir/sec_mlir_lowering.md)
- [`cmd/compiler/native_pipeline.go`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/cmd/compiler/native_pipeline.go)
- [`mlir/lib/Conversion/SecToLLVM/SecToLLVM.cpp`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/mlir/lib/Conversion/SecToLLVM/SecToLLVM.cpp)
- [`mlir/lib/Conversion/SecToLLVM/TaggedValues.cpp`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/mlir/lib/Conversion/SecToLLVM/TaggedValues.cpp)
- [`mlir/test/Conversion/SecToLLVM/tagged-values.mlir`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/mlir/test/Conversion/SecToLLVM/tagged-values.mlir)
- [`mlir/test/Conversion/SecToLLVM/aggregates.mlir`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/mlir/test/Conversion/SecToLLVM/aggregates.mlir)
- [`missing-decisions.yaml`](https://github.com/YoePro/sec/blob/80c609d81bc9f8cba2970ad9786e0e4038dfff7b/missing-decisions.yaml)
