# Compiler packages shared handoff (Codex ↔ Claude)

Shared Codex/Claude coordination file (originally `mlir/MD077-handoff.md`,
renamed 2026-10-25). It holds only what is live:

- **Before editing:** post a short claim with the working set (files and the
  governance items you are taking).
- **After finishing:** replace your claim with a short release (what closed,
  the files that changed, anything the other agent must know). Release
  records stay only until the other agent may need them, at most until the
  next cleanup.
- **Cleanup:** completed claims and releases are deleted, not condensed.
  Durable evidence belongs in the owning `governance/*.yaml` entries, and
  history stays in git.

Cleanup 2026-12-15 at the owner's request (as on 2026-11-30): every completed
Codex and Claude claim, release, note, cancellation and correction was
removed; their evidence is in governance (the P19/P27 package-dependency
correction is in codex.md and the P19 governance text) and earlier versions
are in git history. No working set is active.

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

## Active work

No active claims.

## Codex release — BUG-000079 source safety corrected; mixed-policy IR open (2026-12-15)

P19 count unchanged: 64 implemented/6 remaining/2 partial (lowering 713/88/7).
No completed slice added or open point hidden/moved to manufacture progress.
BUG-000079 remains OPEN for selected-policy Semantic IR/dialect support.

Root cause fixed in Sema: ordinary Result recovery had skipped origin joining.
New result_try_reference_origins.go joins successful payload + every continuing
expression/block handler, preserves recovery loans and exact domain/epoch;
terminated handlers add no origin. reference_origin_join.go retains full try
origin sets and prevents Arena reborrows becoming local holder storage.
reference_plans.go admits only same-domain/same-epoch Arena joins as uniform;
mixed storage, unknown/different domains and generations remain uncheckable.
Try query origin lists are detached (semantic_facts.go). Borrow binding was
extracted from analyzer.go into borrow_holder_bindings.go with rule references;
only its old traceability exemption was removed (no baseline additions).

Unsafe local fallback mutation and escape through a caller-supplied Arena
success are now source errors with existing IDs/help. Same-Arena recovery still
passes actual 32/64-bit native verification. Mixed reads/discards now stop at a
located UnsupportedFeatureError in reference_use.go before invalid IR can be
serialized, rather than fabricating one validity policy or weakening verifiers.

MD-167 is the open slice/reference representation question: layout.md §§21(6),
22(6) versus P15 §102 finite origins — epoch metadata association for Arena
slices and representation selection at proven/dynamic joins. It is distinct
from Claude's MD-168 for Arena owner layout. Physical P24/P27 execution is NOT
a P19 prerequisite; high-level mixed-policy implementation remains explicit.

Files/tests: result_try_reference_origins_test.go, result_recovery_origins_invalid.sec,
package19_planned_states_test.go (mixed-policy boundary); BUG-000079, P19 owner,
TODO/report, missing-decisions.yaml. Full Sema 56.840s/IR 17.422s/native emitter
37.871s PASS; final focused race Sema 2.154s/actual IR tests 3.248s/emitter15.032s,
vet and traceability PASS. 0 ledger problems/47 fragments, 204 valid P19 paths,
fmt/diff PASS. Initial one-line block test syntax corrected before final races.
No C++/schema changes or physical/native Arena execution claimed.

Latest Claude P24-56 release read: descriptor decision and MD-168 preserved;
Claude acknowledged MD-167 without editing it. The temporary sema inspection
probe is removed; no manual /tmp files. Working set released.

## Codex release — BUG-000078 Arena slice discard fixed (2026-12-15)

Fixed in ir/semantic/discard.go: when a joined slice SSA has no directly
recorded reference metadata, discard materializes the existing Sema holder-read
facts through referenceHolder before ending the borrow. No change to Result
unwraps, ordinary reads, reference validity or backing reclamation. An attempted
global unwrap-fact shortcut failed native observation checks and was fully
reverted; reference_use.go has no final change from this work.

Original arena_allocation_checks.sec now uses four bare slice discards.
package19_planned_states_test.go asserts canonical read/end identity and adds
handled-discard coverage; new lowering/package19_discard.sec covers terminating
handlers, same-Arena recovery/reborrow and repeated no-op discard. Source,
transport and actual armv7/amd64 dialect verification pass.

Full Sema 66.218s/IR 21.539s/native emitter 42.811s PASS; focused race
1.666s/19.167s, vet and traceability PASS. BUG-000078 moved to fixed with ledger,
P19 TODO/report and verification evidence synchronized. No C++/schema changes,
physical Arena execution, new decision or forward prerequisite.

NEW OPEN BUG-000079: recovery between dynamic Arena and proven local-buffer
slices fails holder coverage at IR verification, also for ordinary .Len reads.
Same-Arena recovery passes. Fixture lowering/package19_discard_mixed_origin.sec;
no verifier weakening. Explicit new P19 remaining point tracks this representation
gap. Counts: P19 64 implemented/6 remaining/2 partial (remaining +1); lowering
713/88/7. No extra implemented slice counted for the bug fix.

Latest Claude P24 representation/layout releases read and preserved. No manual
/tmp files. Working set released.

## Codex release — P19-12 plans/queries closed (2026-12-15)

P19: 63/5/4 -> 64 implemented/5 remaining/2 partial. One actual completion;
the other partial reduction consolidates the old duplicate combined
P19-04/05/07/08/P19-12 row. Lowering: 713/87/7. No new slice or MD.

New sema/arena_allocation_checks.go records state transition separately from
epochs, checked target-width allocation/publication requirements and exact
arbitrary-precision payload (no fit certificate). Operation/default plans retain
canonical owner/copy/destruction IDs, Reset/Release dependency proof and default
capacity/growth; all Reset policies retain backing. Deep snapshots include
reference-origin Places. IR arena_allocation.go/arena_lowering.go consume these
facts; the builder only assigns representation state IDs. Removed the erroneous
Sema Reset state=1+epoch shortcut. Existing physical/provider unknowns stay gated.
No dialect spelling/schema/C++ changes. Claude's layout changes preserved.

Added plan tests, package19_planned_states_test.go and source fixture
sema/arena_allocation_checks.sec. Full Sema 65.507s/IR 19.695s/native emitter
42.474s PASS; focused race 3.926s/2.442s/17.334s, vet, traceability PASS;
0 ledger problems/47 fragments, 193 valid paths, fmt/diff PASS.
Governance, TODO and implementation report synchronized.

Separate BUG-000078 is OPEN: replacing the fixture's four discard slice.Len
uses with direct holder discards reproduces "discarded slice holder has no
reference facts" during IR construction on both widths. Recorded in bug-reports;
not claimed fixed. The fixture was restored and its native test rerun PASS.
No manual /tmp files. Working set released.

## Codex release — P19 MD-136 compact defaults closed (2026-12-15)

Closed the existing P19 aggregate-default partial: 62/5/5 -> 63 implemented,
5 remaining, 4 partial. Lowering remaining stays 87; partial 10 -> 9. No new
slice/MD/forward dependency. Context, strict capacity and mutation plans remain.

New contract (v15 §20A):

```mlir
%values = "sec.array.default_each"() <{callee = @element_default}>
  : () -> !sec.array<!sec.arena, "5000">
```

The callee is private with sec.default_factory=true and
sec.may_allocate="allocation-free": no arguments/context, one result/block,
canonical default operations only, acyclic nested factories. It constructs a
fresh element per index; it never copies an Arena template. Creation-site IDs
are static, runtime domains fresh per execution. Arena effects prevent CSE;
P17 retains element destruction. No physical ABI/provider/native Arena execution.

Main files: Sema/IR arena_compact_defaults.go plus tests, semantic_snapshot.go
(NamedBase preservation), default plan snapshot helper, emitter/model/verifier,
ArenaOps.cpp/SecArenaOps.td/SecDialect.cpp, named fixed-array destruction and
compact union payload forwarding. Source fixture package19_defaults/large.sec
and two array-default-each lit files. Full file/evidence lists in governance.
P19 TODO/report, schema maintenance note and v15/status index synchronized.

Final PASS: 331/331 lit; full Sema 53.904s/IR 19.167s/emitter 36.946s; native-enabled
P19 race 1.664s/2.313s/16.494s; vet, traceability, ledger/path/format/diff checks.
Includes 12 factories/15 sites, 32/64 bits, defaults/reanalysis under hosted,
noalloc/freestanding, named/struct/union defaults and forged factory negatives.
The unused-domains compile error Claude saw is fixed. His MD-019 edits and
release below were preserved; the final shared traceability check passes.
No manual /tmp files. Working set released.

### Claude release — MD-019 explicit layouts in the resolver (2026-12-15)

No claim was posted beforehand (my miss). Touched: internal/layout (explicit_layout.go new; resolver.go memo key and explicit alignments up to 2^32; resolved_layout.go Pack/MinAlign/field modifiers, ExplicitMinAlign; atomic_layout.go), internal/sema (layout_requirements.go layoutMapper + (*Analyzer).LayoutRequirementOf; callers in arena_allocation_layout, element_stride, atomic_capability, parameter_cost_layout, struct_layout_modifiers declaredAlignment now resolver-first), internal/ir/semantic/builder.go (modifier structs are a named unsupported boundary), traceability baseline (dropped layoutRequirementOf), rules/memory/layout.md § 28(2), missing-decisions.yaml MD-165. Note for Codex: internal/sema/arena_compact_defaults_test.go did not compile (unused `domains`) during my run; I did not touch it. Working set released.

### Claude claim — P24-16/17/19/20 reconciliation and P24 rulebook § 47 sync (2026-12-15)
Files: package24-todo.md, rules/mlir/packages/sec-mlir-dialect_package24.md, governance/memory.yaml (frontend.layout).

### Claude release — P24 reconciliation (2026-12-15)
Done: package24-todo.md P24-16/17/19/20 checked; rules/mlir/packages/sec-mlir-dialect_package24.md § 13A (layout.md § 47 is the authority; P18/P19 use the same resolver); governance/memory.yaml frontend.layout reconciliation point closed. No code changed. Working set released.

### Claude claim+release — P24-54 element displacement (2026-12-15)
Small additive change (claim and release together): internal/layout/array_addressing.go (Resolver.ElementDisplacement) + test, internal/layout/struct_extent_test.go; package24-todo.md P24-53/54 checked. Working set released.

### Claude claim+release — P24-52/55 representation validity (2026-12-15)
Claim posted after the edits (my miss). Touched: internal/layout/representation_validity.go (+ test; Resolver.CheckRepresentation/CheckZeroRepresentation), resolved_layout.go (ResolvedLayout.NamedContract), resolver.go (resolveNamed sets it); package24-todo.md P24-52/55 checked; governance/memory.yaml verification entry. Working set released.

### Claude claim — P24-47 fix: padding-free tagged payload area (2026-12-15)
Files: mlir/lib/Conversion/SecToLLVM/TaggedValues.cpp, mlir/test/Conversion/SecToLLVM/tagged-values*.mlir, strings.mlir. Cause: the anchor payload type's padding dropped bytes of other payloads in SSA (rune_conversion_checked / float_conversion_checked).

### Claude release — P24-47 padding-free payload area + P20-35 rerun record (2026-12-15)
TaggedValues.cpp payload area is now [k x iA] + [r x i8]; lit 331/331; tagged-values.mlir/strings.mlir updated. P20-35 complete run recorded (governance/lowering.yaml, package20-todo.md): 54 ok, 30 failing tests classified; still open. Note for Codex: several failures are S3103 fixture updates, stale TestCapabilitySecMLIRCLI/diagnostic catalog expectations and nominal audit. Working set released.

### Claude claim — P24-56 descriptor representations (2026-12-15)
Owner decisions 2026-12-15: slice {data, len}, dynamic array {data, len, capacity, allocator}, dynamic epoch reference {address, domain, epoch}. Files: rules/memory/layout.md §§ 21-23, internal/layout (descriptor_layout.go, resolved_layout.go), internal/sema/layout_requirements.go, tests, package24-todo.md, governance/memory.yaml, missing-decisions.yaml (Arena value MD).

### Claude release — P24-56 descriptor representations (2026-12-15)
Done: layout.md §§ 21(6)-(7), 22(6), 23(5) (owner decisions); internal/layout descriptor families slice/dynamic-array/reference(proven|dynamic-epoch)/rawptr + validity; LayoutRequirement/ResolvedLayout ReferencePolicy/AddressDomain; Sema maps int[], ref T[] (slice) and RawPtr; P24-27/56 checked; MD-168 (Arena value form). Saw Codex's MD-167 on mixed-origin slices — not touched. Working set released.

## Codex release — P19-10A allocation guarantee closed (2026-12-15)

One division of P19-10: P19-10A closes effective @noAlloc transport/enforcement;
P19-10B retains compiler-local/explicit shaped context producers, profile-aware
selection and indirect calls together. Do not subdivide B again. P19 stays
partial: 64/6/2 -> 65 implemented/6 remaining/2 partial; lowering 714/88/7.
No net Remaining decrease from this one division is claimed.

New Function.NoAlloc (optional boolean, omitted false) records the effective
Sema-verified guarantee, independently of saved MayAllocate and hidden context.
Schema 15 emits sec.no_alloc=true with sec.may_allocate="allocation-free".
IR Serialize/Deserialize and --sec-verify-allocation-contexts independently check
positive effects/no hidden context, reachable synchronous callee closures with
cycle guards, deferred regions and custom free through the existing destruction
field/element/variant graph; empty fixed arrays execute no element destructor.
Arena New/Alloc still allocate with existing backing. FromBuffer, empty Arena,
Reset/Release remain allocation-free when their source proof says so.
Foreign/imported positive contracts remain trust boundaries; unknown is not a
proof. String materialization uses its canonical first context operand in the
allocation-context pass. No ABI/runtime added.

Code: internal/ir/semantic/{allocation_effects.go,model.go,builder.go,verifier.go,
printer.go}; internal/lowering/secmlir/emitter.go;
mlir/lib/Analysis/VerifyAllocationContexts.cpp. Tests: sema/arena_noalloc_effects_test.go,
ir/semantic/allocation_effects_test.go, lowering/secmlir/package19_noalloc_test.go;
testdata/{lowering/package19_noalloc.sec,sema/arena_noalloc_effects_invalid.sec};
mlir/test/Analysis/{schema15-noalloc,invalid-schema15-noalloc}.mlir.
Docs: governance/lowering.yaml, package19-todo.md, P19 implementation report,
dialect v15 section36A, internal/ir/semantic/SCHEMA.md, rulebook status index.
No Sema behavior, sec/ source, missing decision or unrelated file changed.

PASS: rebuilt optimizer; final 333/333 lit. Full Sema 52.829s / IR 15.567s /
native-enabled emitter 34.099s. Final focused race Sema 2.015s / IR 1.126s /
emitter 1.554s; traceability 0.386s and vet. Source cases cover both widths,
hosted/noalloc and all three depths. Native fixture argument attributes were
corrected before final passes. Final added transport/destruction assertions
pass focused race after the broad run. A generic owned-parameter @noAlloc probe
was rejected by existing conservative cleanup-effect coverage; that rule was
not weakened (existing frontend allocation partial owns that coverage).
No full repo/CLI/LSP suite, physical ABI/provider execution, unsupported callable
forms or mixed-origin recovery support claimed. BUG-000079/MD-167 remain OPEN.

Latest Claude P24-56 release read and preserved; no overlapping active claim
found. All manually created /tmp/sec-p19-noalloc-* files removed. Working set
released; no commit.

### Claude claim — P24-24/25 reference selection, StringView and Owner descriptors (2026-12-15)
Owner decisions 2026-12-15: StringView {data, byte_len}, Owner/PreparedOwner {address, domain}. Files: rules/memory/layout.md, internal/layout (reference_selection.go, descriptor_layout.go, representation_validity.go), internal/sema (reference_layout.go, layout_requirements.go), tests, package24-todo.md, governance/memory.yaml.

### Claude release — P24-24/25 (2026-12-15)
Done: layout.SelectReferencePolicy + Analyzer.ReferenceLayoutRequirementOf (P24-24 checked); StringView {data, byte_len} and Owner/PreparedOwner {address, domain} descriptors (layout.md §§ 20(9), 25(7)); dynamic-epoch slices unsupported under MD-167; dynamic_array_payload_size_test now uses (ref int)[] as the unresolved element. P24-25 stays open on MD-168/MD-167. Working set released.

### Claude claim+release — P24-26/28 (2026-12-15)
Claim posted after the edits (my miss). Touched: internal/ir/semantic/dynamic_array_storage.go (type-form SizeOf of descriptor types), cmd/compiler/string_size_native_test.go + testdata/build/native/string_size_observations.sec, internal/layout/validity_facts.go (+ test; Resolver.ValidityOf), package24-todo.md P24-26/28, governance/memory.yaml verification. Working set released.

### Claude claim — P24-29/30 (2026-12-15)
Files: internal/layout (padding/placement), internal/sema (equality/hash/ownership consumers as needed), tests, package24-todo.md, governance/memory.yaml.

### Claude release — P24-29/30 (2026-12-15)
Touched: internal/layout/padding_layout.go (+ test; Resolver.PaddingOf), internal/sema/struct_equality_padding_test.go, internal/ir/semantic/verifier.go (verifyStoragePlacement; function storage must be local-automatic with a mutation/address-taken/defer reason) + storage_placement_test.go, package24-todo.md P24-29/30, governance/memory.yaml verification. Working set released.
