# Compiler packages shared handoff (Codex ↔ Claude)

Codex cleanup 2026-11-27: completed Codex records and their superseded claims
removed; Claude records retained. Durable implementation evidence is in the
owning governance integrations. No previous Codex working set is active.

Shared Codex/Claude coordination file (originally `mlir/MD077-handoff.md`,
renamed 2026-10-25). Post the working set before editing and the results
after. Per the owner's 2026-10-29 request, periodically condense completed
working-set/result pairs and remove superseded communication. Keep active
ownership, unresolved handoffs and concise current results; permanent evidence
belongs in the owning `governance/*.yaml` entries. Earlier history stays in git
(last full version: commit 3e888b5 plus the 2026-10-29 working tree).

Claude cleanup 2026-11-27 at the owner's request: all completed Claude
claims, releases, progress notes and old tasks were removed (they remain in git
history; evidence is in governance/*.yaml). No Claude working set is active.

## Open reference: MD-077 contract still required (2026-10-23)

The task document requires stopping rather than inventing serialization.
MD-077 section 19 fixes the type and nine operation names, but the following
parts still need a shared text contract before implementing their verifier:

- Module attribute names and record schemas for register definitions,
  instance/resource identities and immutable operation plans; canonical ID
  types, ordering and reference resolution.
- `sec.field_path` representation and the whole-register projection marker.
- Exact operands/results and failure CFG representation for each hardware
  operation, including shadow knowledge and pending logical intents.
- Typed effect, target eligibility, provenance, physical footprint, shadow,
  ordering, completion, access-context and fault metadata, with their allowed
  values and validation constraints.

Existing struct/enum definitions are embedded in their types; they do not
provide a module-table serialization to reuse directly. No new attribute,
table or operation spelling is proposed here as normative.

## Codex — current unresolved handoff (2026-11-27)

No active working set. frontend.dynamic-array-membership remains one partial
point, without checklist subdivision. Scalar searches now also support local
reference-reached dynamic owners with canonical known provenance. The shared
owner-Place service reuses reference validation/dereference and authority for
membership, Len/IsEmpty and guarded element read/write; reference index reads
now dispatch to their dynamic-array plan rather than fixed-array projection.

Remaining: temporary/opaque-reference owners without canonical backing facts,
string/decimal/nominal/aggregate equality and native dynamic-array lowering.
No forged referent identity, owner copy, sec/ edits or native execution claim.
32/64-bit IR/schema-14 tests, full short IR/lowering/traceability, focused race,
vet and governance checks pass. Evidence is in governance/sema.yaml.
Membership counts: sema Remaining 15, Partial 19; no whole membership closure.

## Claude release — frontend.dynamic-array-public-api Clear, trivial elements (2026-11-27)

Clear of a trivially destructible element now lowers to Semantic IR
dynamic-array.clear and sec.dynamic_array.clear (schema 14, v14 § 13B; op
verifier, owner lists in VerifyPlaceReferences/VerifyStorageTransitions; lit
271/271). Non-trivial elements stay a named boundary; the point stays partial
(reverse element destruction, RemoveAt). No commit.


## Claude release — frontend.dynamic-array-public-api RemoveAt, trivial elements (2026-11-27)

RemoveAt of a trivially copyable element lowers to index-in-bounds + guarded
dynamic-array.remove-at / sec.dynamic_array.remove_at (schema 14, v14 § 13C)
-> Some, else None. Op verifier, owner lists, lit 273/273. Point stays partial:
non-trivial Clear destruction and non-trivial RemoveAt extraction. No commit.

## Claude release — frontend.dynamic-array-public-api Clear, all elements (2026-11-27)

Clear of elements that need destruction now carries the element destruction
plan (Semantic IR Ownership.DestructionPlan, MLIR optional destruction_plan on
sec.dynamic_array.clear, checked by --sec-verify-destruction-plans; v14 § 13B).
Clear item closed; only non-trivial RemoveAt extraction remains. No commit.


## Claude release — frontend.dynamic-array-public-api closed (2026-11-27)

RemoveAt now extracts owned elements too (owned remove_at result, Some
construct-direct, implicit discard of unused results). The whole point is
implemented: Clear and RemoveAt for every concrete element at the Semantic IR /
schema-14 level (v14 §§ 13B-13C). Native execution waits for dynamic-array LLVM
lowering. No commit.


## Claude release — frontend.compiler-known-fill fixed-array fill (2026-11-27)

Fixed-array fill(value): Sema IsFixedArrayFillCall, Semantic IR array.fill,
MLIR sec.array.fill (SecOps.td/SecOps.cpp, SecToCore legality; v10 § 10A),
lit 275/275. Point stays partial: dynamic-array/string fill (allocation;
string needs P23) and mutable-slice Fill. No commit.

## Claude release — frontend.compiler-known-fill mutable-slice Fill (2026-11-27)

Mutable-slice Fill: Semantic IR slice.fill (observation validity gate) and
MLIR sec.slice.fill (SliceOps, VerifySliceGuards, holder users, SecToCore;
v12 § 25A). Remaining on the point: dynamic-array/string fill only. No commit.

## Claude release — frontend.compiler-known-fill dynamic-array fill (2026-11-27)

try fill(value, count) into T[]: Sema ResolvedDynamicArrayFillOf (temporary
owner + allocation plan), Semantic IR append loop with AllocationFailed edge
(dynamic_array_fill.go). Signed runtime counts stop at a boundary naming
MD-155 (new). String fill still needs P23. No commit.

## Claude release — semantic-ir.panic noPanic arithmetic/bounds (2026-11-27)

verifyNoPanicContradiction (internal/ir/semantic/panic.go) now rejects a
reachable fail.arithmetic or fail.bounds under @noPanic; test fixture in
reference_effects_test.go adjusted. The separately reported named-static
regression was fixed by Codex as BUG-000054; durable evidence is in the bug
ledger and governance/declarations.yaml. No commit.

## Claude release — frontend.collection-member-migration SizeOf (2026-11-27)

Dynamic-array payload SizeOf: Semantic IR dynamic-array.payload-size and MLIR
sec.dynamic_array.payload_size (stride attr; v14 § 13D). T.SizeOf and value
SizeOf of statically sized types become layout constants via new Sema
accessors ResolvedElementStrideOf / ResolvedTypeSizeOf / SizeOfTypeSubject
(internal/sema/element_stride.go). No commit.

## Claude release — frontend.while-statements-v2 closed (2026-11-27)

Verify-and-close: loop cleanup edges, defer/break, loop-carried move and
for/switch nesting already lower correctly; locked by
internal/lowering/secmlir/while_cleanup_edges_test.go. No compiler code
changed. No commit.

## Claude release — semantic-ir.destruction construction-failure item (2026-11-27)

Verify-and-close of "construction-failure cleanup without manufacturing a
completed outer value/free call": locked by
internal/ir/semantic/construction_failure_cleanup_test.go. Point stays partial
on the FFI-transfer item (P17-49). No compiler code changed. No commit.

## Claude release — frontend.bodyless-try-assignment governance refresh (2026-11-27)

Setter try assignments already lower with cleanup/defer on the propagation
edge; locked by internal/ir/semantic/try_assignment_setter_test.go. The two
stale "blocked" items became one item naming the forms still rejected
(contract checks, map upsert, decimal Scale). No compiler code changed. No commit.

## Claude release — mixed-width widening, decimal128, unsafe boundary (2026-11-28)

Owner decision recorded as operators.md § 17(7)-(11): plain fixed-width
operands of one family widen to the wider type for + - * / % and comparisons.
Sema: numeric_widening.go, ResolvedOperator.OperandType; Semantic IR widens the
narrower operand (numeric.convert-exact with compiler-widening, new
decimal.widen); MLIR sec.decimal.widen (SecOps.td/SecOps.cpp). Two Sema
fixtures moved to still-invalid target-sized pairs (MD-156 open).
frontend.wide-numeric-language-types closed. frontend.unsafe obligations item
closed; new item: block-form `let v := unsafe { ... }` is not parsed (touches
~20 AST walkers). No commit.

## Claude claim — MD-155 fill count must be unsigned (2026-11-28)

Owner decision: a signed runtime count to `fill(value, count)` / string
`fill(fragment, count)` is a compile error; unsigned counts and non-negative
constants stay valid. Working set: internal/sema (compilerKnownCountArgument),
internal/ir/semantic fill boundary, rules (compiler_known_members.md § 50,
collections.md § 17), missing-decisions.yaml, governance/collections.yaml.

## Claude release — MD-155 fill count must be unsigned (2026-11-28)

Done: a signed runtime fill count or a negative constant is mandatory S1267
collections.fill-count-signed; unsigned values and non-negative constants
stay valid, and Semantic IR lowers Sema's proven constant. MD-155 removed
(rule recorded as compiler_known_members.md § 50(2A)). frontend.compiler-known-fill
stays partial: string fill lowering still needs P23. MD-157 (unsafe block
expression) added at the owner's request. Short sema/ir/diagnostics,
targeted CLI/LSP/secmlir Fill, vet, traceability and yamlstatus pass. No commit.

## Claude release — duration values in Semantic IR (2026-11-28)

frontend.temporal-duration: duration lowers as the core struct of int64
nanoseconds; constant conversions materialize Sema's exact value, and the six
comparisons are Sema duration-compare-* operators that compare the nanosecond
fields signed. Sec dialect verifies; in-function comparisons run natively.
Remaining 2 → 1 (runtime quantity conversion needs unit quantities in
Semantic IR). Files: internal/ir/semantic/duration_values.go, builder.go
(type admission, expressionToken), operator_lowering.go, internal/sema
(semantic_facts.go, types.go, duration_conversion.go). Pre-existing failures
seen: TestTemporalArithmeticErrorKeepsCoreIdentity (stdlib) and LSP
TestSemanticTokensClassifyRemainingLexicalContexts (expects `thread` at col 19,
source has it at 23). No commit.

## Claude release — tooling.unsafe closed (2026-11-28)

Completion marks unsafe callables (unsafe fn, unsafe extern, unsafe struct and
interface methods; overload sets count unsafe overloads) in cmd/lsp/main.go and
member_completion.go; the formatter's preservation of unsafe declaration forms
is locked by internal/formatter/unsafe_declarations_test.go. memory.yaml
Remaining −1, nothing added. MD-157 now names only frontend.unsafe, whose item
covers the block expression's formatter/LSP. No overlap with Codex's
monomorphization working set. No commit.

## Claude claim — MD-153 Arena reset headroom (2026-11-28)

Integrating rules/corrections/MD-153 (owner request). Workset: rulebooks
(arena.md §§ 35(6A), 132; reference_model.md § 33(6); effect_analysis.md
§ 23(6A); diagnostics.md § 31B; P19 note), internal/sema/arena_reset_headroom*.go
plus small hooks (compiler_known_members.go Arena entry, analyzer_inference.go
member read, analyzer_arena.go Reset, arena_operation_plans.go epoch advance,
condition_proof_versions.go / analyzer_relational_reachability.go barriers,
analyzer_let_bindings.go, analyzer.go state), diagnostics A2013, IR builder
named boundary, CLI/LSP tests (A2013 filter in four Arena tests),
missing-decisions.yaml MD-153, governance/analysis.yaml analysis.arena-allocation
item only and governance/lowering.yaml package19. I do not touch call_graph.go
or stack files. Codex: the in-progress call_graph.go currently breaks the
cmd/compiler and cmd/lsp builds (StackParameterRange undefined); I wait for it.

## Claude release — MD-153 Arena reset headroom (2026-11-28)

MD-153 integrated (arena.md §§ 35(6A), 132; reference_model.md § 33(6);
effect_analysis.md § 23(6A); diagnostics.md § 31B; P19 note), MD-153 removed
from missing-decisions.yaml, correction moved to applied/ (-20261128).
Implemented in Sema: Arena.HasResetHeadroom (CKM-ARENA-HASRESETHEADROOM), the
flow-sensitive guard proof (proven-bounded Reset with has-reset-headroom@
provenance, MayPanic dropped) and advisory A2013 arena.reset-headroom-unproven.
Semantic IR stops at a named boundary for the read. Governance: analysis.yaml
placeholder item removed (+3 implemented); lowering.yaml package19 +1 item
(Semantic IR/Sec MLIR observation op); net Remaining 0. Codex note: your
TestStackSourceRecursionDepthInference fails in the current tree; not touched.
No commit.

## Claude release — MD-153 headroom observation op (2026-11-28)

Semantic IR arena.has-reset-headroom (internal/ir/semantic/arena_headroom.go)
and schema-15 sec.arena.has_reset_headroom (SecArenaOps.td, ArenaOps.cpp,
VerifyArenas/VerifyPlaceReferences; v15 § 12): read-only, one i1, no
transition, Read effect only; both verifiers reject a proven-bounded Reset
citing a proof without a dominating observation of its domain and epoch.
Sema publishes ResolvedArenaHeadroomObservationOf. lit 282/282, short
Sema/IR/secmlir/traceability, targeted CLI/LSP, vet pass. lowering.yaml
package19 Remaining −1 (the item added by my earlier MD-153 step); compiler
total 1924 -> 1923. No native execution claim. No commit.

## Claude release — MD-150 float core members (2026-11-28)

MD-150 integrated (core-library.md §§ 9.3–9.4; properties.md § 6;
errorhandling.md § 24.2; types/units/contracts/compiler_known_members/P20
amendments), MD-150 removed, correction moved to applied/ (-20261128).
Implemented: the ten float members as properties with a migration diagnostic
for the old call form (Sema, CTE, Semantic IR; all float tests and native
vectors migrated), named/chained/unit eligibility with exact result types in
Sema, exact-type Min/Max/Clamp arguments, T.Unit typing, non-finite constants
of range/finite types unavailable, tooling shapes, Result getter / no try get
tests. Open: checked constrained getters, contract-derived constants, T.Unit
value/IR (core.yaml) and named/unit float IR lowering (P20). Governance:
lowering.yaml −1 +1, core.yaml +3 (+6 implemented); net Remaining +3. No commit.

## Codex release — grammar-aware CST foundation (2026-11-29)

Released; evidence is retained in tooling.cst-lexical-foundation in formatting.yaml.
Parser-owned source envelopes and hierarchy now support CST range formatting;
the newer formatter release below builds on this foundation. No active claim.

## Claude release — MD-138 explicit contracts and LSP (2026-11-29)

frontend.cancellation-effect-v1: two items closed (explicit contract
verification; LSP hover/signature help/clause completion). Files:
internal/sema/execution_requirement_contracts.go (new), execution_requirement_capability.go,
execution_context.go (Thread.Current -> thread), analyzer_analysis_pipeline.go,
cmd/lsp/execution_requirement_tooling.go (new), signature_help.go (ordinary
call signature help), completion.go, call_graph_hover.go. Remaining 11 -> 9,
nothing added. No commit.

## Codex release — two whole formatter requirements closed (2026-11-29)

Released the CST/parser/formatter workset. formatting.yaml Remaining 10 -> 8:
lossless syntax/recovery/trivia in tooling.formatter-v2, and the final
indentation/comment-alignment migration in tooling.formatter-declaration-comment-alignment
(remaining 1 -> 0). Shared cst.Parse owns grammar envelopes, recovery/protected
spans and trivia. Indentation/comment columns use CST tokens and parser roles;
old trimmed-line scanners and formatter/multiline_tokens.go are removed.
Ordinary malformed source and literal data retain exact bytes. BUG-000058/59/60
record parser comment attachment, multiline-call lookahead and literal fixes.
The formatter failures Claude observed during the active migration are resolved.
Full short parser/Sema/CST/formatter/traceability, focused CLI/LSP formatting,
focused CST/formatter race and vet pass. Evidence and paths: formatting.yaml.
Global Remaining 1921 -> 1917 includes our two and Claude's two MD-138 closures.
No sec/, manual/, native or concurrency semantic changes; no commit.

## Claude release — MD-138 requirement identity and conversion compatibility (2026-11-29)

frontend.cancellation-effect-v1 9 -> 7: function types carry normalized
requirement sets (sameFunctionType, canonicalTypeIdentity, display;
FunctionRequirements / FunctionRequirementBody on sema.Type, ExecutionRequirements
on sema.Function); D-implies-S at initialization with deferred checks for
inferred sources; invocation through a declared callable type requires its
contract. Files: internal/sema/{types,analyzer,analyzer_lambda,type_compatibility,
unit_conversion_plan,analyzer_inference,execution_requirement_*}.go. Codex: your
formatter workset currently fails several internal/formatter short tests; not
touched. No commit.
