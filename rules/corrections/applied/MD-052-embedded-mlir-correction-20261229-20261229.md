# MD-052 — Embedded MLIR function bodies

- **Status:** Owner-approved design decisions; normative integration and implementation pending.
- **Created:** 2026-12-29
- **Document revision:** 1.0
- **Decision:** MD-052 (D1–D12, including the subsequent D4 and D9 decisions)
- **Language version:** Preserve the existing MD-052 target, Sec 0.1.0, as recorded in the reviewed registry. Do not silently retarget it; implementation occurs on the current development branch.
- **Repository baseline reviewed:** `666435d7a80d2d578c3e1816d67bc035960e072f` (main, 2026-12-29)
- **Integration:** merge into the owning rulebooks and the existing governance fragments; this document is not a permanent normative dependency.
- **Decision owner:** Sec language owner.
- **Companion:** MD-052 governance sync bundle, containing schema-v1 additive integration fragments and instructions for updating the existing Core migration entry.

## § 1. Purpose and supersession

**§ 1(1)** Sec permits native functions whose implementations are authored in MLIR. The language provides an explicit, unsafe escape hatch for operations not otherwise supported by Sec, including third-party dialects. Core is an important consumer, not the exclusive beneficiary.

**§ 1(2)** This supersedes the earlier Core-exclusive design, including the 2026-11-23 checkpoint and the existing MD-052 description. The earlier prohibition on raw LLVM IR as an MLIR function body remains. A separate owner decision permits direct LLVM IR only in the `asm` construct; its actual syntax, operand/result binding, verification and lowering are not specified by MD-052 (§ 12).

**§ 1(3)** The authoritative path remains Sec → Semantic IR → MLIR (Sec dialect and appropriate standard/external dialects) → LLVM dialect/LLVM IR → native target. An embedded body is not an alternate compiler pipeline. No new public compiler-known operation is implied simply by authoring MLIR.

**§ 1(4)** All rulebooks must be complete within their owning domains, with cross-references to other normative rulebooks where required. Do not make a historical correction document a normative dependency. Preserve existing paragraph numbers; use stable appended paragraphs or subsections as necessary. Update metadata, related rulebooks and governance references.

## § 2. Source declaration and body (D1, D2, D3, D8.1, D10.2)

**§ 2(1)** Canonical source form:

```sec
unsafe fn Add(a: int32, b: int32) int32 mlir {
    %result = arith.addi %a, %b : i32
    func.return %result : i32
}
```

This example demonstrates syntax and bindings for concrete primitive types, **not** ordinary Sec checked-add semantics. Raw integer MLIR addition does not automatically implement Sec arithmetic overflow behavior. A safe wrapper promising checked Sec addition must establish that promise.

**§ 2(2)** The complete Sec signature is normative. The compiler constructs the MLIR callable declaration and entry arguments, resolves its language identity, symbol, return representation and ABI. The programmer provides only the body. A second function header/declaration or embedded module that replaces the compiler-owned callable is not permitted as a body.

**§ 2(3)** The contextual spelling `mlir` introduces the alternate body immediately after the complete function signature (including any otherwise legal execution-requirement suffix). It is not a hard keyword, attribute, standalone expression or new function type. Existing ordinary Sec function bodies are unchanged. The extension applies to existing native function and method forms, including generics, with legal modifiers and implicit receiver handling. It does not by itself extend the grammar for extern declarations, lambdas, properties, lifecycle declarations or arbitrary nested blocks.

Grammar integration (adapt the existing § 32/§ 36 productions rather than creating duplicate callable syntax):

```text
MLIRFunctionBody ::= Contextual("mlir") "{" MLIRBodyText "}"
```

Here MLIRBodyText is a body payload delimited by the matching closing brace under MLIR lexical rules, including nested regions, quoted text and comments. Only the unsafe native-function/method production may select this body. It is not a Sec statement block. The ordinary parser must not attempt to interpret MLIR instructions as Sec syntax. Source-level Sec and MLIR statements do not mix inside one body.

**§ 2(4)** All handwritten MLIR bodies are unsafe by definition, independent of their contents. An explicit `unsafe fn` (or the corresponding canonical unsafe native-method form) is mandatory for clarity. Omitting `unsafe` is invalid, not an implicit reclassification. The `mlir` body marker is the explicit unsafe operation boundary for the entire foreign body; it does not turn the ordinary Sec body of an unsafe function into an implicit unsafe context. Callers must satisfy Sec's existing unsafe-call rules. A normal safe Sec wrapper may establish the obligations and invoke the unsafe helper using the existing explicit unsafe syntax.

**§ 2(5)** The feature is available to ordinary Sec projects and Core. Neither module loading nor the MLIR marker grants Core privileges, source-file-private access, privileged intrinsic authority, or permission to redefine compiler-known members. Core's existing loader-proven authority in unrelated domains is unchanged. MLIR provides low-level power rather than a runtime sandbox: deliberately bypassing language guarantees via physical operations is the author's responsibility.

## § 3. Function boundary and name binding (D4.1–D4.4, D9.4)

**§ 3(1)** The signature is declared exactly once in Sec. Each declared source parameter becomes a corresponding MLIR entry SSA name: `a` → `%a`, `value` → `%value`. For native instance methods, the ordinary implicit receiver is `%self`. Use the source spelling, not an exposed mangled ABI position. Where an otherwise legal source spelling needs a representation in MLIR syntax, the implementation must define a deterministic non-colliding encoding and preserve source identity.

**§ 3(2)** Bind the semantic signature at the MLIR entry. One source parameter corresponds to its source-visible semantic value, not to an arbitrary list of physical ABI components. Hidden ABI, allocation-context and lifetime metadata are compiler-owned; normal source parameter names must not be displaced or silently acquire a different meaning.

**§ 3(3)** Normal return uses MLIR's `func.return`. A returning path must supply exactly the result type generated from the Sec signature. No implicit cast or redundant Sec return syntax is provided. A `void` normal exit has an explicit operandless return:

```sec
unsafe fn NoOp() void mlir {
    func.return
}
```

Non-returning control flow is governed by the callable contract and applicable IR verification, not by inserting fabricated return values. Obligatory cleanup cannot be bypassed by a normal return (§ 7).

**§ 3(4)** Ordinary function scope, name resolution and visibility apply. MLIR may operate at representation level on values made available to the function, including its inputs and ordinary accessible callable/symbol references. No expanded ambient source scope arises from MLIR. MLIR-local SSA names obey MLIR's region/block scoping; they do not introduce Sec declarations outside the body.

**§ 3(5)** Provide a Sec-dialect semantic call facility for calling ordinary Sec callables from a body. Resolve the visible callable, overload, specialization, argument modes, result, execution requirements and ABI using the ordinary Sec model. Preserve the resolved semantic identity and transitively applicable effects. Do not require the author of a semantic call to know an internal mangled symbol name.

**§ 3(6)** Physical MLIR calls remain possible and are the author's responsibility for actual ABI, safety, effects, ownership and accessible symbols. Physical pointer/symbol mechanisms are not a security sandbox; the compiler must not mistake their use for a verified Sec call or grant extra ordinary source visibility. No new stable physical symbol-name ABI is promised.

## § 4. Representation and generics (D4.5, D5.1–D5.3)

**§ 4(1)** Both semantic and physical representations are available. At the callable boundary the compiler's canonical semantic MLIR representation applies, using standard MLIR types when they already suffice. The programmer can explicitly enter the physical representation inside the body.

**§ 4(2)** The Sec dialect owns type-dependent representation transitions, including reconstruction of semantic values from physical values. The compiler supplies actual layout and ABI. A bitcast or address calculation alone does not establish semantic validity, nominal identity, contracts, UTF-8 validity, ownership, borrow rights or correct backing-store lifetime. Invalid/proven-broken transitions are refused. For unverifiable conditions in unsafe physical code the author carries the proof obligation; the compiler must not manufacture a proof.

**§ 4(3)** The semantic interface is stable according to the language-version contract. No stable physical MLIR type, layout, operation encoding, representation ABI or compiler-internal symbol format is promised across compiler versions or targets. Core and external authors must use compatible compiler/dialect versions. Detect incompatibility at compile time where identifiable; never silently reinterpret obsolete physical IR. This is not a promise to detect every semantically wrong but structurally valid raw body.

**§ 4(4)** Generic native functions may have MLIR bodies. The compiler applies ordinary Sec generic checking and monomorphization. The Sec dialect provides typed bindings for generic parameters; concrete specialization supplies concrete semantic types and plan-dependent physical layouts. No text substitution, preprocessing or parallel macro language is introduced. Each concrete specialization must pass the applicable verification and lowering requirements. A template with no valid specialization must not acquire an invented default representation.

**§ 4(5)** Exact Sec-dialect operations, argument and result types, attributes, verifiers and version envelopes must be specified in the dialect/lowering books before those operations are implemented. Prefer existing canonical operations (including the existing semantic call family) when they satisfy the contract. Do not invent a second ownership model, type registry, ABI or layout system. No illustrative new operation spelling in this document is a ratified IR operation.

## § 5. CompilationPlan and target selection (D6.1–D6.3)

**§ 5(1)** Target knowledge comes solely from the selected CompilationPlan and its canonical platform/layout/ABI facts: OS, architecture, endianness, pointer/address-space widths, layout/alignment, ABI, features and permitted target capabilities. The host is not substituted for the target.

**§ 5(2)** Expose needed target information through typed Sec-dialect operations/types. Value queries resolve to compile-time results at the relevant stage; type/layout queries use canonical type and layout mechanisms, not runtime SSA integers as type constructors. No text substitution, preprocessing, runtime query overhead or modification of the selected target/ABI is permitted. A missing required fact is diagnosed.

**§ 5(3)** The body supports compile-time target-conditioned code selection. The unselected alternative remains syntactically valid MLIR, but is not required to be semantically/loweringly valid for the active target; select before target-specific validity checks and lowering of that alternative. Applicable syntax/dialect parsing and selected-region verification still apply. A runtime conditional subsequently optimized away is not an implementation of this requirement.

**§ 5(4)** Define the typed target-query and early-selection representation in the implementation package, with syntax/structural verification separated from selected-target checks. Do not introduce a textual preprocessor or a new ordinary Sec conditional construct. Existing Sec target/source selection remains unchanged.

## § 6. Ownership, borrowing and lifetime (D7.1–D7.3)

**§ 6(1)** Sema and the caller's Semantic IR own the ordinary analysis of parameter transfer, borrowing, availability, returned provenance and lifetime obligations. The called body receives the exact obligations of the signature and the caller's verified facts. The body does not waive them by being unsafe.

**§ 6(2)** Use semantic Sec-dialect operations to record ownership transitions, borrow origins/authority, destruction and state changes wherever semantic obligations remain tracked. The compiler verifies every obligation for which sufficient semantic information exists. Statically established violations are errors. Copying physical bits or an address does not confer additional semantic ownership or access rights.

**§ 6(3)** At the physical boundary unverifiable operations are the unsafe author's responsibility. An absence of semantic information is an unknown, not proof of freedom from aliasing, writes, escapes, invalidation, resource leaks or double destruction. Safe callers and wrappers may rely only on established contracts; unsafe code violating them may break the guarantees of the program.

**§ 6(4)** A physical reference/pointer retains the original lifetime limits. Shared reference authority does not permit forbidden writes; exclusive reference authority is not duplicated. No physical conversion prolongs an allocation, original storage lifetime or Arena epoch. Only a source-permitted returned reference with valid origin/lifetime may return through a semantic boundary. The programmer must uphold equivalent obligations where physical operations cannot be analyzed.

## § 7. Effects, destruction and exits (D8.2–D8.3)

**§ 7(1)** Use the existing effect model. Collect analyzable MLIR operations, calls, memory effects and declared/verified contracts; propagate known effects transitively through the ordinary call graph. Where facts are unavailable, conservatively represent unknown effects/targets and enforce the existing consequences for effect guarantees, target profiles, analysis and optimization. No unsupported default of purity, noAlloc, noPanic, noReentry, non-aliasing or safe mutation is inferred.

**§ 7(2)** The compiler must not remove/reorder operations based on unsubstantiated semantic/effect facts. An external dialect's own trusted operation definitions, effects and passes are part of the selected compiler environment; authors who provide incorrect external implementation/contracts are responsible for that. Mandatory compiler checks and operation verification are not disabled by `unsafe`.

**§ 7(3)** Compiler-generated cleanup is responsible for known owned parameters and known semantic resources the body creates. Ownership transferred into the returned value or already consumed/destroyed must not be destroyed again. Every normal return performs required scope cleanup in the existing Sec order, with the result and ownership facts preserved. The implementation must account for control-flow joins and conditional availability.

**§ 7(4)** Resources created/handled solely in physical MLIR are the programmer's responsibility, unless explicitly transferred to the semantic cleanup system through a supported boundary. Physical code must not invalidate compiler-maintained cleanup facts without a corresponding tracked transition. Panic, abnormal termination and non-returning paths retain the existing Sec policy; no new unconditional unwind/cleanup guarantee is introduced.

## § 8. Dialects and extensibility (D9.3–D9.7, D3 revision)

**§ 8(1)** A dialect is usable if supported by the active compilation environment. There is no permanent exclusive allowlist, Core-only restriction, or extra project/module/file visibility system for supported dialects. Built-in and explicitly registered external dialects are both eligible. Unavailable or incompatible required dialects/operations are diagnosed rather than treated as arbitrary unknown instructions.

**§ 8(2)** The approved provisional source registration syntax is:

```sec
module compute

import "math"

mlir import "vendor/accelerator"
```

`mlir import` declares a dialect dependency, not an ordinary Sec module, namespace alias or exposure of Sec members. It is a contextual declaration at source module scope, distinct from ordinary import bindings. A dialect already supported by the environment need not be imported. Registration is resolved before parsing/verification of dependent bodies; supported dialect availability does not become file-local or module-local.

**§ 8(3)** The dialect identity and selected version belong to CompilationPlan and relevant cache/compatibility identities. External dialects must participate in the ordinary MLIR verification and lowering framework; the compiler does not warrant their semantics or provide a second backend path. An unavailable lowering for a required operation is a named capability failure.

**§ 8(4)** Source registration (option B) is expressly provisional: a future owner decision may move registration to project configuration (option A). Do not implement A as the current required user-facing model or require a duplicate per-file declaration. Exact external artifact resolution, executable plugin discovery/loading/trust, distribution format, version selection and compatibility metadata are not ratified here. Source selection is not itself a specification for automatically downloading or executing arbitrary host plugins. Define these details in a separate implementation specification, and bring any new externally observable policy choice back to the owner.

## § 9. Compiler pipeline and verification (D9.1, D10.1)

**§ 9(1)** Lexer/parser/CST retain the signature and original body payload with complete source locations. Semantic analysis creates the ordinary callable identity and boundary facts, with an explicit body-kind distinction. Semantic IR records the function signature, parameters/ownership, return and origin contracts, unsafe status, effects/call facts and payload provenance. Do not duplicate every MLIR instruction as a Semantic IR operation.

**§ 9(2)** Required body analysis facts must be available before any earlier analysis consumes them, including the call graph, effects, ownership at the boundary, specialization and cache keys. Parse/inspect the body through MLIR-supported infrastructure at the appropriate stage; use conservative unknown results if a fact cannot be determined. Do not publish an optimistic analysis merely because final lowering occurs later.

**§ 9(3)** During the canonical native pipeline, build the compiler-owned MLIR callable from these facts, integrate the body, implement canonical semantic/physical boundaries and cleanup, then perform relevant verification and ordinary lowering. No AST-to-LLVM alternate path or raw LLVM function-body injection is introduced.

**§ 9(4)** Four mandatory verification levels:

1. Sec: source declaration, scope, signature, unsafe and boundary obligations.
2. MLIR: syntax, types, SSA, region/control-flow and operation verification.
3. Sec dialect: tracked ownership, lifetime, representation, effect/cleanup facts.
4. Target: layout, ABI, dialect and target capability after early target selection.

Reverify at appropriate lowering/transformation stages. Release optimization may not disable any required verification level. This does not claim decidability of arbitrary physical code safety; unverifiable unsafe obligations remain with the author.

**§ 9(5)** CTE is not expanded by this feature. The existing `compile_time_evaluation.md` § 23 rule requires defined CTE semantics for unsafe operations. An embedded body does not thereby authorize host execution or arbitrary target/foreign effects at compile time. No automatic compile-time JIT feature is introduced.

## § 10. Diagnostics, formatter and LSP (D9.2, D10.2–D10.3)

**§ 10(1)** Report author errors against exact original .sec source ranges, including the function, relevant operation, dialect and target when applicable. Retain the MLIR diagnostic and supplement it with Sec boundary context. Preserve available related-source provenance through translation, inlining and optimization. Classify invalid IR introduced by a compiler transformation as an internal compiler failure rather than attributing it to the source author; distinguish that from an author error or unsupported capability.

**§ 10(2)** Use existing diagnostic registry, CLI/LSP protocol and severity model. No second diagnostic system, silent fallback, or requirement to inspect generated temporary files. Allocate actual diagnostic IDs using the current registry during integration, not in this correction.

**§ 10(3)** The formatter owns the containing Sec declaration, contextual marker and ordinary Sec spacing. Preserve authored body payload, indentation, line breaks and comments byte-for-byte; delegate any explicitly requested MLIR formatting to suitable MLIR tooling. CST/recovery must retain malformed bodies and their ranges without accidentally consuming surrounding declarations where recovery is possible.

**§ 10(4)** Sec LSP owns source signature, types, scope/name resolution, and cross-boundary navigation. Delegate MLIR syntax highlighting, completion and hover to suitable MLIR tooling when available. Diagnostics use common source positions. Rename of a source parameter updates its actual bound SSA uses, not matching strings, comments or distinct SSA bindings; if this cannot be established, do not claim a sound rename. Missing dialect-specific LSP tooling is not a compilation restriction.

## § 11. Core migration and compiler-known authority (D11.1–D11.2)

**§ 11(1)** Prefer ordinary Sec implementations, then handwritten MLIR for representation, performance or missing low-level operations. Compiler-known identity is used only when the compiler must own semantic existence, lookup, analysis, language guarantees or lowering identity. Implementation location is independent of semantic authority. Retain MD-016 declaration authority and the single registry.

**§ 11(2)** The existing example is the private owned-string descriptor helper, not the public StringView constructor. At the reviewed commit, `sec/core/string.sec` has several uses of the temporary compiler-known `__StringSliceUnchecked` but no ordinary helper definition. Public string.Slice migration and native StringView support are already recorded as implemented; do not reopen them.

**§ 11(3)** Migrate the internal helper to the existing file-private source identity in `sec/core/string.sec`. Its resolved signature is:

```sec
unsafe fn __StringSliceUnchecked(value: string, start: uint, end: uint) string
```

The displayed signature is a contract, not a bodyless source definition. Supply a real `mlir { ... }` body once the required concrete representation operations are specified and implemented. Its caller establishes `start <= end <= value.SizeOf` and both byte endpoints at UTF-8 scalar boundaries (existing core-library §§ 1.5, 5.7). The private helper does not validate, allocate or scan, and the represented byte range is [start, end). Its result is an owned `string`, not a `StringView`, and the finalized backing storage/lifetime invariants must be established, including after destruction or move of the original string. Do not assume that merely sharing a naked address satisfies this contract.

**§ 11(4)** Update all helper call sites to the normal explicit unsafe invocation after establishing the applicable preconditions; public APIs remain safe as specified. Validate empty/full ranges, UTF-8 boundaries, lifetime and cleanup, current checked failures and native behavior. Do not reintroduce string.Slice or replace the public rune-indexed borrowed StringView model.

**§ 11(5)** Retire the temporary compiler-known compatibility identity CKF-STRING-SLICE-UNCHECKED, temporary owner-file metadata and all name-specific special cases only after the actual source helper preserves the existing contract and equivalent native/conformance coverage succeeds. Audit current code before deleting cases; stale historical AST-LLVM paths in governance may no longer exist. Preserve ordinary private-helper frontend evidence. Temporary migration coexistence does not authorize two permanent pipelines or competing semantic identities.

## § 12. Direct LLVM IR in asm — separate scope

**§ 12(1)** The owner's direction is that direct LLVM IR may be used only within `asm { ... }`, not as an alternate `mlir` function-body language and not as an ordinary direct LLVM code generation track.

**§ 12(2)** Existing inline_assembly.md §§ 4–5 and its exclusions must be synchronized: MLIR bodies are now a distinct supported source construct, not inline assembly; direct LLVM IR in asm is the only intended exception to the raw LLVM IR prohibition. Existing target assembly remains unchanged.

**§ 12(3)** The LLVM-IR-in-asm form, delimiters/dialect distinction, inputs/outputs/clobbers, result/ownership/effect contracts, verification and native-track insertion point still require a separately defined normative contract. Neither this document nor the established target assembly syntax alone grants a usable raw LLVM IR grammar. Record this as separately tracked design/specification work; do not invent the syntax or implementation, or keep MD-052's ordinary MLIR-body work blocked on it.

## § 13. Required conformance and negative tests (D12)

Assign each test obligation once to its owning integration. The following are acceptance criteria, not claims that tests already exist.

| ID | Coverage |
| --- | --- |
| T01 | Valid unsafe native function, method/receiver, void and generic syntax; missing unsafe; ordinary identifier named mlir; no body on extern and prohibited body forms. |
| T02 | Nested braces/regions, quoted braces/comments, malformed bodies, following Sec declarations, precise source spans and recovery. No duplicate MLIR callable header. |
| T03 | Exact parameter SSA bindings, receiver, argument modes, result category, mismatched type/arity, missing normal terminator, non-returning versus normal return. |
| T04 | Ordinary file-private/module visibility and overload resolution; semantic calls and explicit unsafe caller; physical calls do not fabricate verified call facts. |
| T05 | Primitive and semantic aggregate representations; typed transitions and forward/reverse validation; wrong representation, invariant and target layout; no implicit bitcast-to-semantic proof. |
| T06 | Generic specialization on multiple concrete types, invalid specialization, plan-specific typed layout; no text preprocessing; distinct cache identities. |
| T07 | Linux amd64 versus Linux arm64 and Windows amd64 target facts/ABI; 32/64-bit where supported; no host substitution; missing target fact; early selected code, inactive target-only operation. |
| T08 | Owned parameter and local, move into return, explicit consume/destroy, conditional availability, exact-once cleanup and LIFO order; shared/exclusive references, escaping local/reference and invalid lifetime. |
| T09 | Physical operations with unknown ownership/effects are not proof; transitive calls, unknown effect treatment, existing effect restrictions, ordering/optimization and release verification. |
| T10 | Built-in and external supported dialects, provisional mlir import, availability across files/modules, unavailable/incompatible dialect/operation, missing lowering, cache invalidation when registered extension identity/version changes. |
| T11 | Verify all four levels; malformed authored IR vs compiler-generated invalid IR; selected target and precise spans in CLI/LSP; diagnostic provenance through inlining. |
| T12 | Native builds and execution of supported bodies through the one track; verify after required transformations; debug/source mapping; no raw LLVM alternate function-body path. |
| T13 | Preserve body bytes/CST and formatter idempotence; repair diagnostics; MLIR tooling unavailable without blocking a supported build; binding-aware rename, hover/completion and no edits to comments or shadowed SSA names. |
| T14 | Existing unsafe CTE restrictions: no automatic raw-body host execution or expanded CTE capabilities. |
| T15 | Private string helper: exact owner scope, checked wrapper, byte/scalar boundaries, empty/full/non-ASCII ranges, owned backing lifetime after source destruction/move, no allocation path, native regression coverage; compatibility identity retired only after equivalence. |
| T16 | Inline assembly remains a distinct construct. Raw LLVM IR outside asm is rejected. Test the future permitted asm IR form only after its separate specification. |

## § 14. Rulebook integration map and governance handoff

The paths below were checked against the reviewed baseline, except where a referenced existing domain rulebook is only named as a consumer. Use current stable paragraph numbers; the correction's numbers are not permanent destination paragraph numbers.

| Owner | Required synchronization |
| --- | --- |
| rules/foundations/grammar.md, lexical_structure.md | § 9 imports/top-level contextual registration; §§ 28, 32, 36 body and unsafe method grammar; § 32(5) execution-requirement suffix; contextual mlir, payload boundaries and recovery. |
| rules/projects/modules.md, projects.md | Distinguish dialect dependency from ordinary file-local module import; plan and cache identity (§§ 21, 34 in projects). Provisional registration and no automatic source-scope privilege. |
| rules/foundations/names_scopes_visibility.md; rules/memory/unsafe.md | Ordinary scope and unsafe callable contract; unsafe.md §§ 6–8, 13, 15, 28–30: explicit alternate whole-body unsafe boundary, verified obligations and author responsibility. |
| rules/library/core-library.md | §§ 1.1, 1.2, 1.5, 5.7 and 22: general MLIR mechanism instead of privileged direct MLIR/LLVM; safe public wrapper and private helper lifetime contract. |
| rules/compiler/compiler_known_members.md | §§ 5.7, 19–21, 113C: keep authority model; update helper declaration/contract, no blanket Core exclusivity; do not reopen MD-016. |
| rules/declarations/generics.md; rules/compiler/monomorphization.md | Typed generic bindings and concrete specialization; preserve ordinary constraints, effect/ownership analysis. |
| rules/compiler/semantic_ir.md; compiler_pipeline.md | Function record, calls/effects/cleanup, body-kind boundary, verification and single track. Remove stale conflicting legacy-direct-path claims only to extent already closed by MD-101; no change to unrelated initialization or panic rules. |
| rules/mlir/sec_mlir.md; sec_mlir_dialect.md; sec_mlir_lowering.md | Own explicit representation transitions, target facts and selection, body integration, semantic calls, verifiers, lowering and operation schemas. Register future dialect/lowering version modules under existing numbering policy; do not assign an unverified next schema number here. |
| rules/analysis/effect_analysis.md; compiler/compile_time_evaluation.md | Known and unknown MLIR effects, call graph and existing CTE boundary; coordinate lifetime/ownership/destruction rules without redefining them. |
| rules/platform/inline_assembly.md; abi.md; target_profiles.md | Separate MLIR and assembly; record raw LLVM-only-in-asm direction and outstanding separate specification. Canonical ABI/target facts remain the authority. |
| rules/tooling/diagnostics.md; formatter.md; lsp.md; rules/compiler/parser_recovery.md | Source mapping, structured diagnostics, CST payload preservation, delegated tooling and safe rename. |

**§ 14(1)** Add the new integrations from the companion YAML bundle to the corresponding existing registered schema-v1 fragments; do not replace entire files or register duplicate owning fragments. Keep all new work planned and do not claim conformance evidence. Use the actual active governance schema on merge; this reviewed main still uses v1 despite yamlstatus v2 tooling.

**§ 14(2)** Reconcile existing `core.string-slice-helper` in place exactly as described in the bundle README. The syntax/body implementation becomes the new cross-cutting owners' responsibility; keep the three concrete migration/removal/lifetime requirements in Core and its existing evidence. Once defined in the owning rulebook, mark the syntax-definition point resolved as normative integration, not as compiled implementation.

**§ 14(3)** Remove MD-052 from missing-decisions.yaml only after the owning rulebooks incorporate all approved normative material, all action points have governance owners, and all required tests are documented. Do not decrement last_id. The old deleted correction reference is not to be restored. For still-unratified externally observable details (§§ 4(5), 5(4), 8(4), 12), record narrower follow-up decisions if required, using the then-current registry's IDs; do not falsely close a genuine outstanding language decision as an implementation detail. Exact IR operation catalog, dialect version, and physical ABI specifics are specification gates in their respective implementation packages, not permission to improvise language semantics.

**§ 14(4)** The tests and compiler implementation do not need to be complete or green for normative integration. The three migration points remain open until working code and evidence exist. The original implementation blocker is replaced by the explicit staged dependencies, not erased by documentation alone.

## Appendix A — Decision trace

| Decision | Disposition | Owning correction section |
| --- | --- | --- |
| D1 | MLIR only as alternate body; LLVM dialect allowed; raw LLVM only in asm direction | 1, 12 |
| D2 | mlir body suffix, no second function header | 2 |
| D3 | Initial Core-only decision superseded; ordinary projects permitted | 2, 8 |
| D4.1–D4.3 | compiler-generated declaration, named SSA parameters, func.return | 3 |
| D4.4 | semantic Sec calls plus author-responsible physical calls | 3 |
| D4.5 | generics and typed specialization | 4 |
| D5.1–D5.3 | semantic/physical levels, explicit transitions, unstable physical interface | 4 |
| D6.1–D6.3 | authoritative plan, typed target facts, early target selection | 5 |
| D7.1–D7.3 | ownership boundary, partial verification, borrow/lifetime duties | 6 |
| D8.1–D8.3 | mandatory explicit unsafe, conservative effects, cleanup | 2, 7 |
| D9.1–D9.2 | mandatory verification stages and source diagnostics | 9, 10 |
| D9.3–D9.4 | extensible support, ordinary scope, physical freedom without extra visibility | 3, 8 |
| D9.5–D9.7 | provisional source registration, no dialect scope, mlir import | 8 |
| D10.1–D10.3 | single pipeline, body payload/CST/formatter, delegated LSP | 9, 10 |
| D11.1–D11.2 | prefer ordinary code, separate authority/implementation, migration | 11 |
| D12.1–D12.2 | test families and existing governance/closure routine | 13, 14 |

End of correction. The repository has not been changed by this handoff.
