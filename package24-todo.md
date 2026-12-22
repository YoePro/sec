# SEC-MLIR Package 24 — implementation TODO

Package: `SEC-MLIR-P24` — Physical Value Representation and Layout Lowering  
Primary rulebook: `rules/mlir/packages/sec-mlir-dialect_package24.md`  
Package contract: `rules/mlir/packages/sec-mlir-dialect_package24.yaml`

Normative inputs:

- `rules/mlir/normative-sync/sec_layout_sync_package24.md`
- `rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md`
- `rules/mlir/dialect-versions/sec_mlir_dialect_v20.md`
- `rules/mlir/lowering-versions/sec_mlir_lowering_v20.md`
- `rules/mlir/packages/sec-mlir-dialect_package24_decision-index.md`
- `rules/memory/layout.md`, `rules/memory/storage.md` and
  `rules/memory/reference_model.md`

This is an implementation plan, not a completion report and not an ABI design.
P24 builds one canonical, target-resolved storage-layout service and carries its
facts through Semantic IR and the single Sec MLIR lowering track. Physical
value layout is not calling-convention classification, ownership, a universal
descriptor or permission for another backend.

## Inventory snapshot — 2026-10-18

Audited HEAD:

```text
831f6e1
```

The working tree contained 144 changed entries when this package was audited.
Those intended predecessor changes, including Package 20–23 TODO documents,
must be captured before P24 acceptance can be reproduced.

| Area | Current implementation | P24 consequence |
|---|---|---|
| Target facts | `layout.ResolvedScalarPlan` provides target OS/arch, pointer width, endian, C ABI, reference and atomic facts; platform targets construct these facts. | Reuse it as a starting input, then define the complete plan key required for storage layout. |
| Source scalar semantics | Sema resolves target-sized `int`/`uint` and platform-width plain `float`; fixed widths remain distinct. | Preserve this source truth and extend it with physical size/alignment facts rather than re-inferring host widths. |
| Existing layout analysis | Sema detects by-value struct/union/wrapper/generic recursion and preserves deterministic witness paths. | Retain this validation as an input to concrete layout resolution; it is not a `ResolvedLayout` calculator. |
| Existing physical lowering | Current Sec MLIR supports target scalar resolution (including plain `float` by plan width), ordinary integer enums lowered to their carrier integer, statics as LLVM globals and P15 high-level places/references; installed rulebooks remain schema/lowering v11. | There are no P24 typed layout refs, schema-v20 operations, layout verifiers or general representation-lowering pass. |
| Compiler-known facts | `SizeOf`, `Len`, `Bits` and related surfaces are typed in Sema; string value byte size is distinct from its scalar length. | Route actual target-resolved values through the canonical service and shared tooling rather than hardcoded helpers. |
| Governance | `frontend.layout`, `lowering.layout` and `platform.layout` are partial; Semantic IR/tooling layout are planned. | Update these existing IDs with real evidence only; do not create a parallel namespace. |

Primary implementation anchors:

```text
internal/layout/scalar_plan.go
internal/layout/reference_policy.go
internal/platform/target/target.go
internal/codegen/targetplan/plan.go
internal/sema/analyzer_target_plan.go
internal/sema/analyzer_struct_layout.go
internal/sema/generic_layout_paths.go
internal/sema/compiler_known_members.go
internal/ir/semantic/builder.go
internal/ir/semantic/model.go
internal/lowering/secmlir/emitter.go
internal/lowering/secmlir/target_scalar_parity_test.go
governance/memory.yaml
```

## Current arithmetic preflight — 2026-10-30

HEAD `aa59b4c18c91ed04eef69c7dd0028e41630067f5`, with the shared source overlay
recorded by the P15-75 revalidation (manifest
`e9a65f8e08c1fd606ac7b9cc7efb3a6bb4791cea4261e8c2cb0adf180e5f036a`).
That frozen baseline passes full Go (43 packages), full vet and native lit
191/191; the implementation/test sources remain the same before this P24 work.
Default emitter schema is 11, selectable schema 12; P24 schema 20 is planned.
P15/P16 are partial high-level reference/slice implementations, not physical
reference layouts; P17–P23 planning and implemented subsets do not establish
P24 representation readiness. P25 CallABIPlan and P26 physical reference
lowering are still prerequisites for the full MD-061 optimization matrix.

Actual shared target inputs are `internal/layout/scalar_plan.go` and
`internal/platform/target/target.go`; source type/recursion facts are in
`internal/sema/types.go`, `semantic_facts.go`, `analyzer_struct_layout.go` and
`generic_layout_paths.go`. `internal/ir/semantic/` publishes high-level typed
facts; `internal/lowering/secmlir/` emits the represented scalar/aggregate
subset. The native target scalar/integer passes consume selected widths.
There is no complete ResolvedLayout service, plan-complete layout cache,
canonical field-offset table or public executable AlignOf/StrideOf service.
Compiler-known SizeOf typing is not a shared physical layout calculator.

The arithmetic foundation accepts an explicit resolved maximum byte extent,
supported alignments and selected minimum element stride. It must not derive
these from the Go host, pointer width, C ABI or display spelling. It computes
only exact checked numbers, not type identity, layout completeness, descriptor
selection, an ABI or pointer arithmetic for zero-sized elements. Complete P24
preflight and canonical resolver integration remain separate TODOs.

## Authority and dependency constraints

1. **One canonical service:** Sema, Semantic IR, MLIR, lowering, LSP and
   `sec analyse` consume one immutable `ResolvedLayout` keyed by concrete type,
   complete compilation-plan identity and representation contract. No layer may
   recompute offsets/sizes from Go-host data or create a second layout engine.
2. **Layout is not ABI:** P24 determines storage representation only. It must
   not choose sret, register/stack classification, argument splitting, C
   compatibility, symbol shape, foreign wrappers or final LLVM ABI lowering.
3. **MD-014 is settled:** plain `float` is binary32 for 32-bit plans and
   binary64 for 64-bit plans. Fixed `float32`/`float64` keep their widths; old
   P20 binary64-always wording is compatibility debt, not authority.
4. **Canonical decimal carrier layout is fixed:** `decimal` is `{i64,i32}` and
   `decimal128` is `{i128,i32}`; offsets/alignment/padding remain plan facts.
   P21's unresolved precision/scale/API work can gate dependent behavior but
   cannot silently alter those physical carriers.
5. **Representation validity is independent of layout:** aligned bytes are not
   automatically a valid bool/rune/enum/named value/reference/active variant.
   Padding is not semantic data, and zeroing is not a generic constructor.
6. **MD-019 remains open:** P24 may accept already validated layout constraints
   from a plan/FFI metadata source, but cannot invent source syntax for packing,
   alignment or explicit field offsets.
7. **Reconcile stale P23 references before implementation:** current authority
   resolves MD-050, MD-071 and MD-072 for valid UTF-8, public position units
   and core materialization boundaries; MD-073 (byte-preserving `ToCharArray`)
   was decided 2026-10-31. MD-109 (stdlib materialization) remains gated. Descriptor selection must not alter
   any of these source contracts.
8. **One track only:** accepted work is Sema → Semantic IR → Sec dialect MLIR
   → standard MLIR → LLVM dialect → LLVM IR → `llc` object (same LLVM build) → clang link
   (2026-10-18). P24 cannot restore a
   legacy generator or declare schema 20 complete while current executable
   schema/lowering remains v11.

## Completion boundary

P24 is complete only when one deterministic, plan-keyed `ResolvedLayout`
service resolves supported concrete scalar, aggregate, variant and selected
descriptor storage layouts with checked exact arithmetic; Semantic IR and
schema-v20 refer to those facts immutably; eligible representation operations
lower through the single native track; and every omitted high-level obligation
has an explicit static, runtime or lower-level discharge proof.

P24 does not implement final callable/foreign ABI, a universal physical
reference/slice/string/Arena descriptor, a global allocator ABI, source
packing syntax, MMIO/volatile access strategy, raw serialization, implicit
`reinterpret`, final LLVM lowering or MD-109.

## A. Establish baseline and synchronize authority

- [x] P24-01 — Record exact HEAD, dirty/untracked inventory, installed schema
  and lowering versions, toolchain versions, `SEC_MLIR_BIN` setting and actual
  P15–P23 executable status. Do not equate planning documents with installed
  predecessors.

  Recorded 2026-12-19: HEAD `6a0df88efd51db22521ad8fd942eba44caa78912` with 41 uncommitted entries (10 untracked: new string/fixed-array loop builders, bit-enum and inferred-int tests, native fixtures `fixed_array_for`, `string_traversal`, `try_discard_heterogeneous`, `print_numbers/`, and `array-default.mlir`). Installed rulebooks: dialect v20–v22 and lowering v21–v23 under `rules/mlir/`; the emitter default stays schema 11 with schema 18 named contracts, schema 20 layout refs and inline assembly selectable. Toolchain: Go 1.26.8 linux/amd64, LLVM 24.0.0git (assertions) under `/home/jonas/mlir/llvm-project/build`, `SEC_MLIR_BIN=build/sec-mlir/bin`. Executable truth: the native track lowers Semantic IR up to package 14 (`nativeTrackMaxPackage`); P15 references/registers, P16 slices, P17 ownership and P18 dynamic arrays are built and verified in IR/MLIR but not lowered physically. P15–P19 and P21 TODOs are closed; P20 has P20-35, P22 has 11 open items and P23 has 9 (split/trim, materializers, runtime concat). The capability matrix is P24-05.
- [x] P24-02 — Run and record focused layout/target/Sema/IR/lowering tests,
  `go vet`, dialect controls and full repository checks; separate existing
  failures from P24 failures.

  Recorded 2026-12-19 on the P24-01 snapshot (GOTMPDIR/TMPDIR on disk, `SEC_MLIR_BIN=build/sec-mlir/bin`, `go test -p 4`): `go vet ./internal/... ./cmd/...` clean; `./internal/layout/...`, `./internal/sema/...` (14 packages), `./internal/ir/semantic`, `./internal/lowering/...`, `./internal/mlir/...`, `./internal/platform/...` pass; `./cmd/compiler -run 'Layout|Enum|Arena|Repr|SizeOf|Struct|FixedArray|Union|Option|Result'` passes (215 s); lit 376/376. Existing failures, not from P24: `internal/ir/semantic/nominal` TestCoreRepresentationAudit and TestQuantityBoundaryAppliesToRawAndAnalyzedAPIs; cmd/lsp TestArenaHover (shown pre-existing with `go -overlay` to the pre-P24-21 files); `TestStringMaterializationConsumers/url|io` (stdlib, not a compile target). Not run: the full cmd/compiler and cmd/lsp suites (owner rule: targeted subsets only) and `go test ./...`.
- [x] P24-03 — Map actual repository paths for memory/layout/storage/reference,
  target plan, type identity, defaults, ownership/destruction, Semantic IR,
  Sec MLIR tablegen/pass registration, codegen and platform ABI documentation.
  Do not invent a missing rulebook or assume a file name.

  Mapped 2026-12-19 (all paths verified to exist). Rules: `rules/memory/{layout,storage,reference_model,ownership,destruction,arena}.md`, `rules/platform/{abi,target_profiles,platform_model}.md`, `rules/declarations/struct.md` § 15A. Target plan: `internal/layout/scalar_plan.go`, `internal/platform/target/target.go`, `internal/codegen/targetplan/plan.go`, `internal/sema/analyzer_target_plan.go`. Resolver: `internal/layout/{resolved_layout,resolver,resolver_cache,layout_cache,enum_layout,variant_layout,descriptor_layout,explicit_layout,padding_layout,representation_validity,size_arithmetic}.go`. Type identity: `internal/sema/type_carrier_identity.go` and `instantiation_identity.go` feed `TypeIdentity`; requirements come from `internal/sema/layout_requirements.go`. Defaults/ownership/destruction: `internal/sema/{defaults,destruction_plans,static_destruction,deferred_ownership}.go` and `internal/ir/semantic/{defaults,ownership_ops,ownership_state,static_ownership}.go`. Semantic IR layout: `internal/ir/semantic/{layout_refs,layout_projection,layout_obligations}.go`. Emission: `internal/lowering/secmlir/{emitter,layout_emit}.go`. Sec MLIR: `mlir/include/sec/Dialect/Sec/SecLayoutOps.td`, `mlir/lib/Dialect/Sec/{LayoutOps,LayoutTable}.cpp`, `mlir/lib/Analysis/{VerifyResolvedLayouts,LowerValueRepresentations,VerifyRepresentationLowering}.cpp`; passes are registered by `mlir/tools/sec-mlir-opt/sec-mlir-opt.cpp`; conversions in `mlir/lib/Conversion/{SecToCore,SecIntegerToArith,SecToLLVM}`. The native driver is `cmd/compiler/native_pipeline.go`. No platform ABI rulebook beyond `rules/platform/abi.md` exists and none is assumed.
- [x] P24-04 — Reconcile P24's package documents and governance wording with
  October corrections: MD-014/MD-012 authority, P21 mapped decisions and the
  settled P23 MD-050/071/072 state. Keep only MD-019 and MD-109 (MD-073 decided 2026-10-31) as
  string/layout-adjacent decision gates where their behavior actually matters.

  Reconciled 2026-12-19: every gate this package named is decided and absent from `missing-decisions.yaml` (MD-019 2026-11-05; MD-050/071/072 2026-10-17; MD-073 2026-10-31; MD-109 2026-10-25; P21-D1–D3 = MD-066–068; MD-012/MD-014 October authority). Added dated status notes, without renumbering, to `sec-mlir-dialect_package24.md` (header, §§ 28 and 40, acceptance checklist), `sec-mlir-dialect_package24.yaml` (`previous_decisions`, `deferred`), `sec_layout_sync_package24.md` §§ 7–8 and the decision index §§ 3–6. The open decision that now gates P24 work is MD-167 (dynamic-epoch slices); MD-168 (Arena value) was decided later the same day (`layout.md` § 21(8)). The owner's bit-enum storage choice is `layout.md` § 14(3a).
- [x] P24-05 — Define the preflight predecessor/capability matrix: scalar and
  fixed aggregate first; P15 refs/P16 slices/P17 ownership/P18 arrays/P19 Arena
  /P21 decimal/P22 contracts/P23 strings only when their exact plan facts and
  lowering prerequisites are executable.


  Matrix 2026-12-19 (layout = canonical `ResolvedLayout`; native = runs through `sec build`):

  | Capability | Layout | Native | Gate |
  |---|---|---|---|
  | Scalars, fixed widths, plain `int`/`uint`/`float` | complete | yes | — |
  | Structs, fixed arrays `T[N]` | complete | yes (trivial values, places, `for`) | — |
  | Integer enums, named carriers | complete | yes | — |
  | Bit-backed enums | complete (P24-21) | yes, 2026-12-22 (`bit_enum.sec`) | lowering |
  | Unions/`Option`/`Result` | complete | yes, tagged values, with destruction of owned payloads (2026-12-22) | — |
  | P21 decimal/decimal128 | complete | yes | — |
  | P22 named contracts | complete | yes | — |
  | P23 strings (static/value descriptor) | complete | yes: search, positions, size, traversal | runtime concat P27 |
  | Raw pointers | complete | yes | — |
  | P15 refs/places | descriptor policy selected | no (package 15 > 14) | P24-48 → P26 |
  | P16 slices | proven-epoch selected | no | MD-167, P26 |
  | P17 ownership/destruction | facts | defers, owned Arenas and every structural plan over them, with partial and conditional moves (2026-12-22); custom `free` and per-execution registrations no | memory.yaml `lowering.destruction` |
  | P18 dynamic arrays | descriptor | yes (2026-12-22), except elements with a custom `free`: growth, reads, writes, range append, RemoveAt, Clear, fill, membership, moves, payloads, element fields | P26 |
  | P19 Arena values | complete (§ 21(8), decided 2026-12-19) | owned WithCapacity/Growable and default Arena{}, also received by value or through ref/ref mut Arena (P26-07 slice), with Reset, HasResetHeadroom, Release, destruction (2026-12-21); New of a scalar, integer enum, fixed array or struct of them on a fixed, growable, default, received or caller-supplied Arena (P26-08/16 slice, 2026-12-21); FromBuffer, New of unions/strings/other T, Alloc (MD-167) no | `lowering.arena`, P26 |
## B. Credit existing target and frontend foundations

- [x] P24-06 — Use `layout.ResolvedScalarPlan` and platform target definitions
  as authoritative existing target facts for pointer width, endian, selected C
  ABI, reference epoch policy and atomic capability snapshots. Its validation
  already rejects incomplete/inconsistent basic plans.

  Current anchors: `internal/layout/scalar_plan.go`,
  `internal/layout/reference_policy.go` and `internal/platform/target/target.go`.

- [x] P24-07 — Resolve source-level target-sized `int`/`uint` and plain
  `float` from the selected scalar plan, keeping fixed scalar widths distinct.
  Existing parity tests exercise 32-/64-bit target-sized source behavior.

  Current anchors: `internal/sema/analyzer_target_plan.go`,
  `internal/sema/types.go` and
  `internal/lowering/secmlir/target_scalar_parity_test.go`.

- [x] P24-08 — Reject by-value layout cycles across structs, tagged unions,
  wrappers, fixed arrays and generic carriers with deterministic source witness
  paths; indirections terminate the source containment graph.

  Current anchors: `internal/sema/analyzer_struct_layout.go`,
  `internal/sema/generic_layout_paths.go` and their focused tests. This does
  not calculate concrete offsets, sizes, stride, padding or representation.

- [x] P24-09 — Maintain compiler-known semantic surfaces for type/value size
  and sequence facts, including the distinction between string value UTF-8
  payload size and string descriptor type size.

  This is a typed frontend contract, not evidence that the query has a single
  executable `ResolvedLayout` implementation yet.

## C. Build the canonical layout resolver

- [x] P24-10 — Introduce immutable `LayoutRequirement`, `LayoutContract`,
  `CompilationPlanLayoutKey`, stable snapshot-scoped `LayoutID`,
  `ResolvedLayout` and `ResolvedFieldLayout` records. Include concrete semantic
  TypeID/generic substitution, plan key, exact size/align, kind, fields, array,
  variant, descriptor, validity, stability and provenance without using display
  names or pointer addresses as identity.

  Implemented 2026-11-18 (`internal/layout/resolved_layout.go`, `resolver.go`, `layout_cache.go`; tests in `resolved_layout_test.go`; `go test -race ./internal/layout` and vet pass). Records carry semantic type identity (with
  generic substitution spelled by the caller), plan key, contract, kind, scalar
  provenance, exact `big.Int` size/alignment, validity predicate, field, array,
  variant and descriptor slots, stability and the named missing facts. IDs are
  resolver-snapshot ordinals and every read returns a detached copy. Mapping
  Sema types to requirements is not wired yet (see P24-16).
- [x] P24-11 — Converge `ResolvedScalarPlan`, target data-layout facts,
  alignment/address-space capabilities, representation policy, explicit
  validated constraints and compiler layout revision into a complete immutable
  layout key. An incompatible cache entry must be a miss/recompute, never a
  fallback or authority.

  Implemented 2026-11-18: `LayoutKeyOf` validates the plan and folds in
  target OS/arch/triple, ABI and C ABI model, profile, pointer width,
  endianness, logical epoch width, address domains, power-of-two scalar
  alignment facts and `LayoutRevision`. Explicit contracts are part of the
  requirement identity. A key mismatch is a cache miss, never a fallback.
- [x] P24-12 — Implement checked arbitrary-precision nonnegative arithmetic:
  `CheckedAdd`, `CheckedMul`, `AlignUp`, `StrideOf` and array-size calculation.
  Delay APInt/index/host-size casts until target representability is proven;
  diagnose the exact overflowing field/count/instantiation and target bound.

  Implemented 2026-10-30 in `internal/layout/size_arithmetic.go`.
  `SizeArithmetic` copies the explicitly resolved maximum byte extent and
  supported alignments. All five operations use exact nonnegative `big.Int`
  arithmetic and return no value on failure. `StrideOf` consumes the selected
  target/policy minimum stride instead of selecting a zero-sized-element
  policy; zero count does not hide an invalid element stride, while zero stride
  retains an arbitrary-precision logical count. Errors retain the operation,
  field/count/instantiation path, target label, requested extent and maximum.
  Inputs/results and target snapshots do not alias across concurrent readers.
  Tests cover explicit 32/64-bit-size bounds, successful and overflowing values
  beyond 256 bits, padding, target-specific nonbinary alignment support,
  unsupported/missing facts and zero-sized/zero-length arrays. Full layout tests,
  focused target tests and vet pass; `go test -race ./internal/layout -count=1`
  passes (1.015s). This is the arithmetic foundation, not executable `T.SizeOf`,
  complete ResolvedLayout/plan identity or schema-20/physical reference lowering;
  P24-10/11/13 onward retain those integration responsibilities. P24 checklist
  remaining 57 → 56; existing governance resolver points stay open.
- [x] P24-13 — Establish resolver states for complete, incomplete, invalid and
  unsupported layouts. Target-independent requirements may remain incomplete;
  no layout-sensitive materialization/lowering may proceed from one.

  Implemented 2026-11-18: complete/incomplete/invalid/unsupported with the
  missing fact and its owner named (MD-141, MD-019, P24-17, P24-19). Only
  `Complete()` layouts may be materialized; nothing is guessed.
- [x] P24-14 — Add deterministic worklist/memoization and an `in-progress`
  containment stack for concrete generic resolution. Reuse existing source
  recursion diagnostics where applicable, but report concrete substituted
  layout paths and keep valid indirect cycles distinct.

  Implemented 2026-11-18: memoization by identity and contract, an in-progress
  stack that reports a by-value cycle as invalid with its concrete path
  (`main::A -> main::B -> main::A`), descriptor/reference fields that do not
  recurse (indirect cycles stay valid), and IDs that are stable across runs.
- [x] P24-15 — Add cold-versus-warm cache tests and diagnostics for width,
  endian, alignment, address space, reference/descriptor policy, explicit
  contract and generic-substitution changes. Reject malformed/stale cache
  entries fail-closed and ensure stable IDs/printer ordering across runs.

  Implemented 2026-11-18: `LayoutCache` warm hits only on the exact plan key,
  identity and contract. Pointer width, endianness, alignment facts, address
  domains, reference policy, explicit contract and generic substitution each
  miss; a stale or malformed entry is dropped and counted in `Rejected`.

## D. Resolve scalar and aggregate storage layouts

- [x] P24-16 — Resolve bool, byte, char, rune, fixed signed/unsigned 8–256-bit
  integers, target-sized integers, fixed floats and plain target-width float.
  Preserve source scalar kind/provenance and separately record valid bit-pattern
  requirements; do not lower semantic sign/type identity to raw bits early.

  Implemented (reconciled 2026-12-15; MD-141 implemented 2026-11-20):
  `resolveScalar` resolves bool (1 byte, IntegerStorage(8), `0x00`/`0x01`
  only), byte/char, rune (4 bytes, IntegerStorage(32), no surrogates),
  signed/unsigned 8–256 bits, int/uint/float at plan width and
  float32/float64, with alignment from the plan's typed representation facts
  (layout.md § 47.1–47.2), the scalar kind kept and validity recorded
  separately. A missing fact stays incomplete. Tests: `TestScalarLayouts`
  (32/64-bit), `TestScalarAlignmentIsKeyedByRepresentation`,
  `TestLayoutRequirementOf`, `TestTargetIntegerLayoutConsistency`.
- [x] P24-17 — Resolve decimal/decimal128 carrier layouts as `{i64,i32}` and
  `{i128,i32}` under the same plan, including field offsets, aggregate alignment
  and tail padding. Distinguish public decimal scale from its physical i32
  field and reject obsolete/truncating generator shapes.

  Implemented (reconciled 2026-12-15; MD-142): `resolveDecimal` places
  `coefficient` (int64/int128) then `scale-storage` int32 with the ordinary
  struct rule (layout.md § 47.4(2)); any other carrier width is invalid.
  Tests: `TestDecimalCarriers` (offsets [0 8]/[0 16], sizes 16/32, and
  decimal128 size 24 with an 8-byte i128 alignment fact).
- [x] P24-18 — Resolve named and constrained types as carrier layout plus exact
  nominal/contract validity provenance. Representation reuse cannot bypass P22
  validation or erase nominal identity/debug facts.

  Implemented 2026-11-19: `LayoutNamed` with a `Carrier` requirement.
  `resolveNamed` copies the carrier's size, alignment, state and fields. It
  keeps the type's own canonical identity and layout ID and records
  `Carrier` and `named over <carrier>` provenance. The carrier's validity
  predicate is combined with the type's contracts, never replaced. The Sema
  mapping produces it from `NamedBase` and `Contracts`. Layout performs no
  value validation, so P22 validation is untouched.
  Tests: `TestNamedLayouts` and `TestLayoutRequirementOf`.
- [x] P24-19 — Resolve structs in declared stored-field order: recursively
  resolve field layout, align each offset, record padding, calculate aggregate
  alignment/final size and preserve `FieldIdentity` independently of offset.
  Exclude methods/properties/static/nested declarations and never reorder.

  Implemented (reconciled 2026-12-15; MD-142): stored fields from
  `Type.Fields` are placed in declaration order with
  `Offset = AlignUp(C, A[i])`, interior/tail padding, aggregate alignment
  `max(1, A[i])` and checked size (layout.md § 47.3); zero-sized fields share
  offsets with their identity kept; an empty struct is size 0/alignment 1
  (§ 24(6)); by-value cycles report their path. MD-019 modifiers go through
  `resolveExplicitStruct`. Tests: `TestStructLayouts`,
  `TestExplicitStructPlacementFailsClosed`, Sema
  `TestExplicitStructLayoutsResolve`, `TestStructLayoutCyclesAreRejectedWithPath`.
- [x] P24-20 — Resolve `T[N]` as exactly N inline slots using checked canonical
  stride/count arithmetic. Support zero-length and zero-sized-element layouts
  without manufacturing addresses; avoid N-way construction/destruction
  expansion for huge counts.

  Implemented (reconciled 2026-12-15; MD-142): `resolveArray` uses
  `SizeArithmetic.StrideOf`/`ArraySize` (stride `AlignUp(Size, Align)`, zero
  for zero-sized elements, `N × stride`), keeps the exact `big.Int` count and
  never expands it; over-extent arrays are invalid with requested extent and
  target maximum. Tests: `TestArrayLayouts` (N=0/1/3, padded stride,
  zero-sized element, nested arrays), `TestMaximumExtent`,
  `TestSizeArithmetic*`.
- [x] P24-21 — Resolve fieldless/bit-backed/string-backed enum representation
  from canonical definitions and record discriminant validity. Do not hardcode
  i32, truncate values or treat zero-filled storage as automatically valid.

  2026-12-19: bit-backed enums resolve under the owner decision recorded as
  layout.md § 14(3a) (smallest unsigned 8..256-bit storage holding N, low N
  bits, open domain 0..2^N-1; `resolveBitEnum`, `OpenBitWidth`), and enums
  over a named integer carrier use its base storage (Sema already proves the
  declared values against any carrier contract, S1068). Left: the
  Arena/MD-167/MD-168 descriptors.

  Partial 2026-12-14: string-backed enums resolve over the selected string
  descriptor with their closed declared string values as validity
  (`resolveStringEnum`; enums.md § 19). Bit-backed enums stay unsupported:
  `bit[N]` storage outside hardware layouts is not selected (Sec 0.5 track).

  Partial 2026-11-24: ordinary closed primitive-integer enums now resolve via
  the canonical carrier layout (`internal/layout/enum_layout.go`), with enum
  identity, exact declared values/aliases and a closed validity summary. Sema
  publishes detached requirements; arrays/structs and Arena consume that same
  result. Missing alignment stays incomplete, malformed or unrepresentable
  discriminants are invalid, and cache graphs retain the carrier and values.
  Bit-backed, string-backed, payload and nonprimitive carrier representations
  remain unsupported here; no native string/tag ABI or bit alignment is guessed.

  Closed 2026-12-19: fieldless, bit-backed and string-backed enums and enums over named carriers all resolve. The descriptor leftovers once listed here belong to P24-25: the Arena value is done (§ 21(8)) and the dynamic-epoch slice waits on MD-167.
- [x] P24-22 — Resolve tagged unions, `Result` and `Option` with one selected
  discriminator/tag encoding, maximal aligned payload, total padding and
  active-state validity. Permit niche/tag elision only when selected and proven
  in `ResolvedLayout`; otherwise retain explicit tag plus payload.

  Done 2026-12-14 (owner decision, layout.md §§ 15(9), 16(5)):
  `internal/layout/variant_layout.go` resolves the smallest IntegerStorage(8/16/32)
  tag first (value = declaration index), one shared payload area of maximal
  size/alignment at AlignUp(tag, payloadAlign), no niche. Sema maps source
  unions (single and multi-field payloads), `Option[T]` and `Result[T,E]`
  (void Ok has no payload). Recursive by-value payloads are invalid and
  unsupported payloads keep the union unsupported. MLIR consumption is P24-47.
- [x] P24-23 — Accept already validated packing/alignment/offset constraints
  from a layout contract, validate impossible combinations and model unaligned
  value access requirements. Do not parse or document new user syntax before
  MD-019 is resolved.

  Done 2026-12-15: the resolver consumes Sema's validated MD-019 modifiers
  (`internal/layout/explicit_layout.go`), places fields under § 47.3(4)/§ 28(6)
  including verified atomic minima, rejects contradictory offsets/alignments
  and records `ExplicitMinAlign`; explicit alignments up to 2^32 on verified
  targets (layout.md § 28(2); MD-165). Unaligned value access in lowering:
  P24-46 (done 2026-12-18).

## E. Selected descriptors, placement and validity

- [x] P24-24 — Attach selected P15 safe-reference representation policy, not
  `RawPtr` layout. An address-only shape is permitted only after all temporal,
  spatial, provenance, alignment, address-space, borrow/relocation and
  concurrency obligations are proven; dynamic epoch needs an actual protection
  path and retains 64 logical bits unless a canonical proof permits otherwise.

  Implemented 2026-12-15 (owner decision, layout.md § 22(6)):
  - The resolver lays out a "reference" descriptor for a selected policy:
    proven = {address}; dynamic-epoch = {address, domain, epoch} with the
    plan's logical epoch width (64 bits on 32-bit too; never narrowed).
    Policy and domain are part of the memo/cache key.
  - `layout.SelectReferencePolicy` (`internal/layout/reference_selection.go`)
    chooses from the copied P15 facts. Address-only needs:
    - a named closed proof;
    - a known origin;
    - known address stability;
    - the ordinary address space.
    Dynamic-epoch needs its protection path (invalidation domain and epoch
    dependency). Anything else selects nothing and stays unsupported; a
    RawPtr layout is never substituted.
  - `(*Analyzer).ReferenceLayoutRequirementOf(facts)` attaches the policy to
    every resolved reference plan/use. A bare `ref T` type stays
    unselected.
  - Tests: `TestReferenceLayoutSelection` (lexical borrow, caller slice and
    Arena references on amd64/armv7: 8/16/24 and 4/8/16 bytes) and
    `TestReferencePolicyRequiresClosedFacts`. The Arena-backed
    (dynamic-epoch) slice stays unsupported under MD-167, tracked in P24-25.
- [x] P24-25 — Add P16 non-owning slice, P18 owning dynamic-array, P19 Arena
  and P23 string descriptor layouts only for explicit selected plan policies.
  Keep descriptor size separate from backing storage/ownership and reject
  missing policies instead of selecting universal pointer tuples.

  Partial 2026-12-14: the P23 string descriptor {data, byte_len} resolves on
  hosted, freestanding and rtos plans (layout.md § 20(6)–(8);
  `internal/layout/descriptor_layout.go`), using the verified data-layout
  address-space-0 pointer fact (`AddressStorage`). Another profile, slices,
  dynamic arrays, StringView, Owner and Arena descriptors stay unsupported.
  Extended 2026-12-15 (owner decisions, layout.md §§ 20(9), 21(6)–(7),
  25(7)). Resolved on the same plans and mapped from Sema:
  - slices `ref T[]` as {data, len};
  - owning dynamic arrays as {data, len, capacity, allocator};
  - StringView as {data, byte_len};
  - Owner/PreparedOwner as {address, domain}.
  Validity covers null data with a count, len > capacity, backing without
  an allocator, a null Owner and a missing domain. Every registered target
  profile is covered (only the planned rtems/zephyr targets have none).
  Remaining:
  - ~~the Arena value descriptor and its identity test (MD-168; moved here
    from P24-56)~~ done 2026-12-19: owner decision layout.md § 21(8); Arena
    is {base, cursor, capacity, allocator}, the separate `arena-domain`
    record {epoch} at the start of the backing is the domain identity a
    dynamic reference or Owner holds; validity and source placement tested
    (TestDescriptorPolicies, TestDescriptorRepresentationValidity,
    TestSourceArenaValueLayout). The former empty-struct mapping gave
    `Arena.SizeOf` = 0;
  - ~~the dynamic-epoch Arena-backed slice (MD-167), which stays unsupported
    rather than widening {data, len}~~ moved to P26-16 2026-12-20 (owner
    decision 2026-12-19: Arena-backed refs/slices are P26). Its descriptor is
    the representation of an Arena-backed slice, so it follows that slice;
    the resolver keeps rejecting a complete dynamic-epoch slice until then.

  Closed 2026-12-20: every P24-owned descriptor policy resolves.
- [x] P24-26 — Preserve P23's distinctions: string type `SizeOf` is descriptor
  bytes; value `SizeOf` is UTF-8 payload bytes; `Len` is scalar count. A byte
  pointer in a descriptor is not a C NUL-string guarantee, and concat retains
  MD-004 one checked materialization.

  Implemented 2026-12-15:
  - The type form `string.SizeOf`/`StringView.SizeOf` folds to the resolved
    descriptor size (16 bytes on amd64, 8 on armv7). Semantic IR
    `buildStaticSizeOf` now handles the type form of descriptor types; the
    value form stays the payload observation.
  - Value `.SizeOf` lowers to `string.byte-len` (UTF-8 bytes) and `.Len` to
    `string.rune-len` (scalars).
  - New native `TestStringSizeObservationsBuildAndRun`
    (`testdata/build/native/string_size_observations.sec`):
    `string.SizeOf == 2 * uint.SizeOf`, `"Hej π"` is 6 bytes/5 runes,
    `"åäö"` is 6/3.
  - Already covered:
    - no NUL guarantee: string cannot cross the C ABI
      (`TestExternFunctionValidation`, `foreign_ownership_boundary_test.go`;
      ffi.md § 28);
    - MD-004 one checked materialization
      (`TestStringConcatenationAcceptsCanonicalTextOperandMatrix`,
      `TestMD039*`, `TestSchema13FoldedStringTry`).
- [x] P24-27 — Resolve raw pointer/address-space representation only from plan
  facts. No implicit safe-ref↔RawPtr conversion, host-word assumption or
  truncation on capability/richer-pointer targets.

  Implemented 2026-12-15 (layout.md § 23(5)): `RawPtr[T]` resolves as the
  plan's data address (data-layout `p0` fact) in the default space. In a
  plan address domain it resolves as an unsigned integer of exactly that
  domain's width. A width without integer storage (e.g. 24 bits) and an
  unknown domain stay unsupported, never truncated or widened. Profiles
  without a recorded descriptor stay unsupported. Sema maps `RawPtr[T]` to
  the default space. Implicit `ref`↔`RawPtr` conversion stays rejected
  (`TestRawPointerReferenceConversionsRejectMisuse`). Tests:
  `TestDescriptorPolicies` and `TestDescriptorRepresentationValidity`
  (a null RawPtr is valid; a null reference is invalid).
- [x] P24-28 — Define representation validity separately from physical shape:
  initialized field/payload masks, bool/rune/char domain, enum discriminant,
  named contract, safe-reference facts, active variant, alignment and
  provenance. A load from arbitrary bytes needs proof or validation.

  Implemented 2026-12-15: `Resolver.ValidityOf`
  (`internal/layout/validity_facts.go`) publishes a `ResolvedValidity`
  record separate from the shape. It holds:
  - the semantic byte mask (fields, tags and carriers, without padding;
    arrays as strided runs, never expanded);
  - the variant-dependent payload areas;
  - the sorted obligations: bool/rune domain, enum discriminant, named
    contract, active variant, descriptor invariant, and the
    UTF-8/backing/reference liveness/alignment/provenance/epoch/Owner
    authority proofs;
  - the storage alignment;
  - the load admission: trivial, validate (`CheckRepresentation` decides
    from the bytes) or proof.
  char is trivial (all patterns valid).
  `TestValidityRecords` covers scalars, decimal (12 semantic bytes),
  padded/dense arrays, enum, named contract, union, all descriptors and
  trivial-implies-valid. Consuming the record at Sema/Semantic IR loads
  remains the frontend.layout "complete representation-validity analysis"
  point.
- [x] P24-29 — Record padding ranges and prevent semantic equality/hash/
  serialization/safe loads from observing them. Do not universally zero padding
  or use ordinary copy as an FFI/shared-memory leak proof.

  Implemented 2026-12-15: `Resolver.PaddingOf`
  (`internal/layout/padding_layout.go`) publishes a `ResolvedPadding` record
  (struct/descriptor interior and tail padding, the tag-to-payload gap and
  tail of tagged unions, repeated per element in fixed arrays; the variant
  payload area itself stays with `ValidityOf`). For unrepeated layouts it
  partitions the bytes together with the semantic mask
  (`TestPaddingRecords`).
  Observation:
  - struct equality is field-wise (`TestStructEqualityLowersFieldByField`,
    new `TestStructEqualityNeverReadsPadding` on amd64 and armv7);
  - no aggregate hash or serialization is lowered;
  - `CheckRepresentation` reads only semantic bytes;
  - construction is undef + insertvalue, so nothing zeroes padding and no
    copy is used as a leak proof.
- [x] P24-30 — Integrate placement with existing ownership/destruction facts:
  retain SSA for eligible non-address-observable trivial values; materialize
  storage only for required identity/borrow/mutation/cleanup/target facts;
  preserve static/TLS/Arena/automatic/allocator origins distinctly.

  Implemented 2026-12-15: the Semantic IR verifier
  (`verifyStoragePlacement`) admits function storage only as
  `local-automatic` with a reason:
  - mutation;
  - address identity (`AddressTaken`: ref mut, owned cleanup, materialized
    results);
  - a defer instance.
  Immutable non-address-taken storage is rejected as "must stay SSA".
  Static, TLS, Arena and allocator-backed storage keep their own constructs
  and Sema `StorageOrigin`s; they are never a function Storage class.
  `TestStoragePlacementKeepsTrivialValuesSSA` checks the source picture:
  - immutable scalar/struct lets and a module `let` stay SSA;
  - a shared borrow of an immutable local uses `place.value-root`;
  - `let mut` gets storage, and `ref mut` gets address-taken storage.
  `TestStoragePlacementVerifierRejectsUnjustifiedStorage` covers the
  rejections.

## F. Semantic IR layout facts and operations

- [x] P24-31 — Add typed immutable `LayoutRequirementRef` and
  `ResolvedLayoutRef` with plan linkage, completeness and proof state. Attach
  them to materialized storage, field/array/variant places, descriptors,
  layout-sensitive copy/move and object construction without re-running Sema.

  Implemented 2026-12-16 (`internal/ir/semantic/layout_refs.go`):
  - Sema publishes `ResolvedLayoutFactOf` (requirement identity, plan key,
    detached resolver record).
  - At the end of `Build`, Semantic IR copies the fact into
    `Module.Layouts`, one immutable `LayoutRecord` per type under
    `Module.LayoutPlan`. A record holds:
    - the requirement;
    - the plan;
    - the layout ID and kind;
    - the completeness;
    - the proof state, resolved or unresolved, with missing facts;
    - size, alignment, stride and field offsets, only when resolved.
  - `LayoutRefID` refs are attached to:
    - every storage;
    - the element of every Place, including field, element and variant
      projections;
    - construction ops (struct, union, array, default, fill, dynamic-array
      empty/allocate);
    - descriptor creation (ref/slice borrow and reborrow, string view,
      string materialize);
    - copy and move (own.*, ref.copy/move, slice.copy/move).
  - Without a selected plan nothing is attached.
  - The verifier checks:
    - the table order;
    - one record per type;
    - the plan of every record;
    - that the proof state agrees with completeness;
    - that every ref names a record of exactly its type, and only on
      layout-sensitive ops.
  - It is a compatible extension (`SCHEMA.md`); the printer and JSON transport
    carry it.
  - Tests:
    - `TestLayoutRefsAttachPlanScopedRecords` (amd64/armv7, no plan);
    - `TestLayoutRefsVerifierRejectsInconsistentRefs`.
- [x] P24-32 — Add or reuse exact Semantic IR facts/ops for require/resolve,
  size/align/stride/field-offset queries, representation materialize/project/
  load/store/check-validity and obligation discharge. Prefer analysis tables
  for static facts; `LayoutResolve` is a compiler stage, never runtime work.

  Implemented 2026-12-16 (`internal/ir/semantic/layout_refs.go`):
  - Require/resolve are the compile-time layout table (P24-31), never
    operations.
  - Static queries `Module.LayoutSizeOf`, `LayoutAlignOf` (the internal
    AlignOf of compiler_known_members.md § 51), `LayoutStrideOf` and
    `LayoutFieldOffset` (by exact field identity) answer from the table and
    return `UnresolvedLayoutError` with the state instead of a guess.
  - `RepresentationEquivalents` maps each canonical representation operation
    to existing operations:
    - materialize: storage declare/init and by-value construction;
    - project field/element/variant: Places plus value-form array
      extract/replace and union unwrap;
    - load/store: typed Place and storage reads/writes;
    - check validity: enum from integer, checked numeric conversion, named
      conversion, register bits;
    - discharge: bounds, reference-validity and active-variant guards. Their
      outcome classification is P24-36.
  - `RepresentationLayoutOf` finds the governing ref of each equivalent;
    validity checks and value-form projections now carry the ref of their
    result.
  - Reference and slice results resolve under the policy that
    `layout.SelectReferencePolicy` picks from the operation's P15 facts
    (Sema `ResolvedReferenceLayoutFactOf`), with one record per type and
    policy.
  - `TestLayoutStaticQueriesAndRepresentationEquivalents`.
- [x] P24-33 — Gate every layout-sensitive IR path on a complete compatible
  layout ref. Preserve source semantic type and Place authority even when a
  physical representation is selected; reject wrong plan, cache or field ID.

  Implemented 2026-12-16:
  - `semantic.VerifyExecutableLayout`, applied by `secmlir.EmitWithOptions`
    (`executable_layout.go`), works on modules that carry a layout table:
    - it rejects a table of another plan than the emission plan;
    - every storage, Place and construction, copy, move or projection site
      of a by-value aggregate (struct, fixed array, union, Result) must name a
      resolved record, or emission stops with an unsupported-lowering error
      naming the state and missing facts.
  - The verifier rejects:
    - a record reusing another record's resolver layout with different facts
      (stale cache);
    - struct/union records whose field or variant identities differ from the
      definition;
    - a field or variant projection outside its base layout.
  - Refs never replace the TypeID, and Place metadata is copied, not
    shared, so source type and Place authority stay intact.
  - The gate found and fixed a bug: detached snapshot `float32`/`float64` had
    width 0 in `LayoutRequirementOf` (`TestFloatLayoutWidthFromSnapshotTypes`).
  - `TestDynamicArrayPayloadSizeVerifiesWithRealDialect` now emits under the
    plan it was analyzed for.
  - Tests: `TestExecutableLayoutGate`,
    `TestLayoutTableRejectsStaleCacheAndIdentityDrift`.
  - Descriptor sites (references, slices, strings, dynamic arrays, Arena)
    join the gate with their physical lowering in P24-48.
- [x] P24-34 — Model field and array projection from exact field identity/
  recorded offset and base/index/bounds proof; retain zero-sized identities but
  never manufacture an element address for `N=0` or nonaddressable storage.

  Implemented 2026-12-16: `ProjectionModelOf` in
  `internal/ir/semantic/layout_projection.go` derives a `LayoutProjection`
  from the resolved base record and the projection's existing proof.
  - Field projection: the exact field identity and its recorded offset,
    never the ordinal. A zero-sized field keeps its own identity (S{e: E,
    n: int64}: both at offset 0, distinct fields).
  - Element projection (`place.array-element`, `array.extract`/`replace`):
    - a proven constant index gives the exact offset index × element stride;
    - a dynamic index gives index/stride with its runtime bounds guard or
      static proof;
    - N = 0 and zero-sized elements are `NoElement`: no element address;
    - a static proof into N = 0, a constant index outside the array and a
      runtime check without a guard are rejected.
  - Array records now carry the element count and stride, verified as
    Size = N × stride.
  - The attach pass records every projection's base aggregate, also one
    reached only through a parameter or reference.
  - `VerifyExecutableLayout` requires every projection to model against its
    base.
  - Tests: `TestProjectionModelsUseRecordedLayout` (amd64/armv7),
    `TestProjectionModelsRejectUnprovenProjections`.
- [x] P24-35 — Model variant projection from active-variant/tag proof, layout
  payload position and P17 ownership facts. Inactive payload bytes never become
  a semantic value; use selected layout only after P12/P22 guards are valid.

  Implemented 2026-12-16 (same model):
  - Variant projections (`place.union-payload`, `union.unwrap-payload`/
    `unwrap-field`) take the tag value and payload offset of the selected
    variant from the resolved tagged layout. Figure.Line gives tag 1,
    payload 8.
  - The model records the active-variant proof and the P17 payload action
    (copy-trivial/move).
  - A payload Place without `VariantProven` and a variant outside the layout
    are rejected.
  - The existing verifier already confines every unwrap and payload Place to
    the true edge of a `union.is-variant` for the same value and variant, so
    inactive payload bytes never become a value and the layout is used only
    under that guard.
- [x] P24-36 — Establish verifier-visible obligation outcomes:
  `StaticallyDischarged`, `RuntimeMaterialized` and
  `TransferredToLowerLevel`. Link each to exact source/IR identity and plan;
  never erase borrow/epoch, bounds, active-state, validity, initialization,
  cleanup, address-space or alignment obligations merely because bits changed.

  Implemented 2026-12-16: `ObligationLedgerOf` in
  `internal/ir/semantic/layout_obligations.go` derives one `ObligationRecord`
  per obligation of every operation of a module analyzed under a plan. Each
  record has function, block, operation position, kind and source location,
  and is scoped to `Module.LayoutPlan`. The ledger is computed from the
  operations' own proofs and guards and is not stored separately. A pass that
  drops a guard or proof therefore leaves an obligation without outcome, and
  later IR edits cannot leave a stale copy.
  - Bounds: proven-safe accesses carry their proof kind; runtime checks
    carry the `ArrayGuard`.
  - Active variant: `place.union-payload` carries its `VariantGuard`.
    Value-form unwraps carry the `union.is-variant` whose true edge dominates
    them.
  - Borrow/epoch:
    - a `ReferenceGuard` is runtime-materialized;
    - a proven reference is statically discharged by its proof provenance;
    - a dynamic-epoch reference without a use guard is transferred to its
      Sec reference op with its epoch dependency.
  - Representation validity:
    - `numeric.convert-checked` uses its own failure flag;
    - `register.value.from-bits` uses its fit basis or the dominating
      `fits-bits` guard;
    - `enum.from-integer` is discharged by a constant case value or an open
      (bit-backed) domain;
    - `named.convert` into a type with declared contracts relies on the Sema
      contract plan.
  - Initialization: `storage.load` is discharged by definite initialization.
  - Cleanup: `cleanup.*` and `own.move-from-place` are transferred to their
    P17 cleanup or moved-source contract.
  - Address space and alignment: every Place with a layout ref is discharged
    by its resolved record. A Place with an unresolved record is transferred
    to the typed Place op.
  - `VerifyObligationLedger`, called from the `VerifyExecutableLayout` gate,
    rejects:
    - an obligation without outcome;
    - a static outcome without proof;
    - a runtime outcome without a guard, or with a guard produced by a
      physical `storage.load`/`store`/`place.read`/`write`;
    - a transfer without a lower op and contract.
  - The printer shows the ledger (`obligations { ... }`).
  - Tests: `TestObligationLedgerRecordsOutcomes` (amd64/armv7),
    `TestObligationLedgerRejectsErasedDischarge`.

## G. Schema 20, emission and verification

- [x] P24-37 — Install schema 20 only after executable schema-19 predecessor
  reconciliation. Add typed plan-scoped `#sec.layout<...>`/`sec.layout_ref`
  metadata and an optional internal transition wrapper only where essential;
  do not create a source/runtime type or duplicate field lists in MLIR.

  Implemented 2026-12-18: schema 20 is installed (SecDialect.cpp accepts 20,
  `emissionSchema` admits explicit 20, default unchanged, 21 rejected). The
  typed `#sec.layout<id, plan>` attribute (SecAttributes.td) names one record
  of the module table `sec.layouts`, which is copied from the Semantic IR
  `LayoutRecord`s under `sec.layout_plan` and its SHA-256 fingerprint
  `sec.layout_plan_id` (mlir/lib/Dialect/Sec/LayoutTable.cpp,
  internal/lowering/secmlir/layout_emit.go). No `!sec.layout_value` wrapper
  is needed yet (package24.md § 33, implemented spelling).

- [x] P24-38 — Add the minimal verified operation family:
  `sec.layout.size_of`, `.align_of`, `.stride_of`, `.field_offset`, and
  `sec.repr.materialize`, `.project_field`, `.project_element`,
  `.project_variant`, `.load_validated`, `.store_validated`,
  `.check_validity`, `.discharge`.

  Implemented 2026-12-18 (mlir/include/sec/Dialect/Sec/SecLayoutOps.td,
  mlir/lib/Dialect/Sec/LayoutOps.cpp): all twelve operations exist from
  schema 20. Each names a complete `sec.layouts` record through its `layout`
  attribute and repeats the fact it relies on, which the verifier checks:
  - queries: the recorded size/align/stride, field offset by field identity,
    as `!sec.uint`;
  - `repr.materialize` keeps the value type of its layout;
  - `project_field`: recorded offset, field type, base authority;
  - `project_element`: recorded element stride, bounds metadata, no element
    of a zero-length array;
  - `project_variant`: recorded tag and offset, `active_proof` guarded or
    proven, Result payload type;
  - `load_validated`: the recorded load admission; `store_validated`: a
    read/write Place of the layout's type; `check_validity`: only for a
    layout that is not trivially valid;
  - `discharge`: the Semantic IR ledger vocabulary and outcomes (static with
    proof, runtime with one guard, transferred with lower op and contract).
  The operations are produced by representation lowering (P24-43); the
  high-level emitter keeps the earlier Place/value operations.

- [x] P24-39 — Emit schema-20 layout refs only from complete canonical facts.
  Preserve plan ID, semantic type, field/variant identity, selected descriptor
  policy, alignment/address space, validity and outstanding obligations as
  typed metadata—not free-form backend guesses.

  Partial 2026-12-18: every layout-sensitive operation result in the table
  carries `sec.layout` and the table preserves plan, semantic type,
  declaration-order field offsets, variant index/tag/offset, reference
  policy, address domain, admission and obligations (TestLayoutsEmitAndRunAtSchema20).
  Implemented 2026-12-18: `--sec-resolve-layouts` gives every storage
  identity, Place root/projection and aggregate result without a reference
  the complete record of the type it denotes, from the same table (one
  complete record per type and plan, else an error); a region operation's
  reference comes from that pass instead of the emitter (layout_emit.go no
  longer fails). `--sec-verify-resolved-layouts` checks a Place/storage
  reference against its element type (lower-value-representations.mlir,
  invalid-lower-value-representations.mlir,
  TestLayoutPlacesLowerToRepresentationsAtSchema20).

- [x] P24-40 — Register `--sec-verify-resolved-layouts`,
  `--sec-verify-representation-lowering` and
  `--sec-verify-layout-obligations` after prior place/ownership/guard
  verifiers and before high-level metadata is discarded.

  Implemented 2026-12-18: all three verifiers are registered and run in the
  shared chain after the place/ownership/guard and string verifiers
  (internal/mlir/toolchain.go): `--sec-verify-resolved-layouts`,
  `--sec-verify-representation-lowering` (guarded element/variant
  projections on their test's edge) and `--sec-verify-layout-obligations`
  (a discharge record for every erased obligation; runtime guards are tests,
  not raw reads) — mlir/lib/Analysis/VerifyResolvedLayouts.cpp,
  VerifyRepresentationLowering.cpp.

- [x] P24-41 — Verify plan/type/cache identity, completeness, exact arithmetic,
  declaration order, non-overlap where required, stride/count, tag/payload
  fit, descriptor policy, validity/provenance, projection guards, alignment,
  address space and no premature ABI metadata.

  Partial 2026-12-18: plan identity (fingerprint, references of one plan),
  type identity of each reference, completeness, power-of-two alignment,
  stride, declaration-order offsets within the extent, array size/count,
  variant tag/payload fit, projection offsets/strides/tags against the
  record, projection guards and discharge records are verified. Remaining:
  field non-overlap (needs field sizes in the record), descriptor policy,
  validity/provenance of references, alignment and address space of
  places, premature ABI.
  Done 2026-12-18: struct records carry the resolver's `field_sizes`
  (sema ResolvedLayoutFact.FieldSizes → LayoutRecord.FieldSizes → emitter);
  Semantic IR and `--sec-verify-resolved-layouts` reject a field that runs
  into the next one or past the extent. The record verifier checks the
  descriptor policy (policy/address domain only on descriptors, known
  policies, a complete ref/slice names its policy, no complete
  dynamic-epoch slice, MD-167). `--sec-verify-resolved-layouts` derives
  the proven alignment and address space of each borrowed Place chain
  from the records and rejects a safe reference below the referent's
  alignment or outside ordinary memory, and rejects llvm.* call-ABI
  attributes on schema-20 functions, arguments and results. Reference
  validity/provenance stay with the P15 reference verifiers
  (`--sec-verify-reference-guards`, borrow semantics), which run in the
  same chain.

- [x] P24-42 — Add deterministic parse/print plus negative fixtures for
  wrong/missing LayoutID, stale plan, incomplete layout, wrong field offset,
  invalid N=0 projection, non-dominating validity/tag/bounds guard, unaligned
  safe reference, erased obligation, malformed descriptor policy and ABI data
  applied at this stage.

  Partial 2026-12-18: schema20-layouts.mlir and schema20-layout-ops.mlir
  round-trip; negatives cover wrong stride, out-of-order field offsets,
  wrong array size, an incomplete layout, a layout of another type, a
  dangling LayoutID, another plan, a forged plan fingerprint, guessed facts,
  a pre-20 table (invalid-resolved-layouts.mlir), a wrong field offset,
  N=0 projection, wrong stride/tag, a missing active-variant proof, a
  skipped validation, a read-only store, an erased obligation and a
  transfer without contract (invalid-schema20-layout-ops.mlir), and
  missing or non-dominating bounds/variant guards and raw-read discharge
  guards (invalid-representation-lowering.mlir,
  invalid-layout-obligations.mlir). Remaining: unaligned safe reference,
  malformed descriptor policy and ABI data applied at this stage.
  Done 2026-12-18: invalid-resolved-layouts.mlir adds overlapping fields,
  mismatched field_sizes, five malformed descriptor policies, an unaligned
  safe borrow of a packed field, an mmio borrow and an llvm.byval
  argument; resolved-layouts-references.mlir is the accepted counterpart.

## H. Lower through the single native track

- [x] P24-43 — Add `--sec-resolve-layouts` to resolve/attach/verify canonical
  facts and `--sec-lower-value-representations` for eligible intra-procedural
  representation lowering. Keep unsupported operations high-level with an
  explicit capability/deferred marker.

  Implemented 2026-12-18 (mlir/lib/Analysis/LowerValueRepresentations.cpp):
  `--sec-lower-value-representations` turns `place.field`,
  `place.array_element`, `place.union_payload`, `place.read` and
  `place.write` into `sec.repr.project_field` / `project_element` /
  `project_variant` / `load_validated` / `store_validated` with the
  recorded offset, stride, tag and admission, and writes a
  `sec.repr.discharge` for each erased bounds/active-variant obligation
  (runtime-materialized on the dominating test, statically discharged by a
  proven bounds proof). Operations it cannot lower keep their high-level
  form with `sec.repr_deferred` = `no-layout`, `zero-length-array`,
  `no-dominating-guard` or `validating-load` (dialect-verified, schema 20).
  The shared rule for an active-variant test (RepresentationFacts.h) also
  accepts the emitted match roots: `place.value` over the tested value and
  `place.storage` over a storage whose whole value is never replaced.
  Schema < 20 modules are unchanged. On the compiler's own output
  (testdata/codegen/layout_places/places.sec, a reference fixture and the
  five schema-20 fixtures) every Place operation lowers and passes the three
  layout verifiers.
- [x] P24-44 — Lower scalar representations using plan-selected widths and
  decimal composites; preserve semantic validity/provenance until explicit
  discharge and never derive values from compiler-host integer sizes.

  Implemented 2026-12-18: the passes that resolve types on the native track
  (scalar layout, integer enums, decimals, strings, unit dimensions) keep
  each `sec.layouts` record's type in step with the IR
  (`convertLayoutTableTypes`, ScalarContainers.cpp). `sec-lower-tagged-values`
  then requires every complete scalar record, including decimal
  `{coefficient, scale}` composites, to be realized exactly by its physical
  type under `sec.target_data_layout` (alignment and stride); a difference,
  or a table without a target data layout, is refused. Semantic
  signed/unsigned kinds stay on the IR until the existing checked-integer
  lowering (layout-realization.mlir, invalid-layout-realization.mlir,
  TestLayoutsEmitAndRunAtSchema20).
- [x] P24-45 — Lower eligible trivial value structs/arrays using exact resolved
  offsets, alignment and stride. Retain typed storage for address-observable or
  nontrivial values until P15/P17 authority and physical placement are proven;
  no field reorder, hidden length/capacity or large-array unroll.

  Implemented 2026-12-18: the native literal struct/array/tagged
  representation is used only when it realizes the resolved record exactly:
  each field at its recorded offset (declaration order, no reorder), arrays
  at the recorded count and element stride (no hidden length), and each
  variant at its recorded tag with its payload at the recorded offset
  (package24 § 35: standard aggregates where representation is exactly
  equivalent). A 64-bit record on a 32-bit target, a moved field, a wrong
  element stride, tag or payload offset are refused before lowering
  (invalid-layout-realization.mlir); the 32/64 matrix and all five
  schema-20 native fixtures run (layout-realization.mlir,
  TestLayoutsEmitAndRunAtSchema20, which also refuses a tampered field
  offset). Address-observable Places keep their typed form (P24-43
  `sec.repr.*`; Place operations are not native yet, P24-46).
- [x] P24-46 — Lower verified field/element address/place computation only
  after matching bounds, provenance, address-space and alignment facts. For
  packed/unaligned storage, use target-supported unaligned value access or
  reject; never create a falsely aligned safe `ref`.

  Partial 2026-12-18: from schema 20 the native track admits Place
  projections, bounds tests, reads and writes rooted in ordinary local
  storage of a represented aggregate (SecToLLVM.cpp
  `isAddressablePlaceOperation`). `sec-lower-value-representations` runs
  right after the support gate, while types are semantic; the type passes
  carry the `repr.*` types (SecToCore, integer enums, decimals), and
  `sec-lower-tagged-values` lowers storage Places to their slot address,
  `repr.project_*` to byte GEPs at the recorded offset / index x recorded
  stride on the verified bounds edge, and `repr.load_validated` (trivial
  admission) / `repr.store_validated` to loads and stores. Each access
  claims only the alignment the chain proves (slot ABI alignment reduced by
  each offset and stride, at most the type's own), so it is never falsely
  aligned. Value/static/reference roots, schemas below 20, string-carrying
  values and operations deferred by representation lowering stop at a
  capability error with their reason. A linked program writes through
  struct-field, array-element, Result-payload and enum-field Places and
  reads the same storage back through the value path
  (representation-address-execution.mlir, TestRepresentationAddressesRunNatively;
  invalid-representation-addresses.mlir).
  Done 2026-12-18 (MD-019 structs): Semantic IR admits modifier structs and
  marks them `ExplicitLayout`; the emitter writes their records with
  `placement = "explicit"` (dialect verifier: complete struct records only)
  and refuses them below schema 20 or without a layout plan, so nothing
  falls back to natural placement. `sec-lower-tagged-values` realizes an
  explicit record (and a natural record whose natural placement around an
  explicit field the target's literal struct does not give) as a packed
  literal struct with explicit `[n x i8]` padding and an ordinal-to-element
  mapping used by construct/extract/replace/spread; storage slots keep the
  record alignment; tagged payloads use the placed alignment; a natural
  record the target does not realize is still refused, and overlapping
  explicit offsets are refused. A field below its natural alignment is
  accessed with the alignment the chain proves (`align 1` for `uint32` at
  offset 1). explicit-layout-execution.mlir (also linked and run,
  TestExplicitLayoutRecordsRunNatively), invalid-layout-realization.mlir,
  testdata/codegen/explicit_layout/packed.sec
  (TestExplicitLayoutStructsRunAtSchema20). Reference roots are P26.
- [x] P24-47 — Lower selected union/Result/Option tag and payload layouts with
  guards, active payload initialization and P17 destruction facts. Preserve
  explicit discriminant unless `ResolvedLayout` contains a complete selected
  niche proof.

  Partial 2026-12-14: `sec-lower-tagged-values` uses the § 15(9) placement
  from the target data layout carried as `sec.target_data_layout` (the same
  facts as the resolver): `{iN tag, anchor, bytes}`, one shared payload area,
  explicit tag, no niche; payload writes/reads go through the area on the
  guarded edge. ~~Remaining: payloads needing P17 destruction (not admitted by
  the SecToLLVM gate yet).~~

  Closed 2026-12-20: every payload type with a native representation is
  placed and runs (scalars, enums, decimals, strings, structs, fixed arrays,
  nested Result/union/Option; native probe of Option[int] and
  Result[struct, E] exits 0). The gate rejects only payload types that have
  no native representation at all (owning dynamic arrays, Arena, Owner,
  references, slices), and only those carry P17 destruction. Their tagged
  placement and destruction move with their own physical lowering: owning
  dynamic arrays and the Arena value to P24-48, Owner/owned backing to
  P26-15, references and slices to P26-07/08/14/16.
- [x] P24-48 — Lower refs, slices, dynamic arrays, strings and Arenas only when
  their selected descriptor policy plus runtime protection/lifetime/provider
  form exists. Do not synthesize `(ptr,epoch)` or `(ptr,len)` defaults, hidden
  heap allocation or C-string contracts. Extend `VerifyExecutableLayout` to
  these descriptor sites as each lowers physically (P24-33 gates the
  by-value aggregates).

  Moved from P23 (2026-12-18; packages build only on earlier packages):
  - P23-33: native execution of `ToByteArray`, `ToCharArray`, `ToRuneArray`
    and `FromRuneArray` once owning dynamic arrays lower physically (their
    Semantic IR and Sec MLIR walk is done);
  - P23-22: native calls of the core string members (`Trim`, `TrimStart`,
    `TrimEnd`, `Split`, `SplitToArray`, `SplitOnce`, `SplitLines`), which
    stop at the package-14 native ceiling ("instance method call") until
    references lower physically.

  Reference part moved to P26 (owner decision 2026-12-19): physical refs,
  slices, string views and Arena-backed refs/slices are P26-07/08/14/16/17,
  and the core string member calls above follow them (P26-17;
  `lowering.reference-model`). P24-48 keeps the owning P18 dynamic-array
  descriptor with the P23-33 conversions, materialized string descriptors
  that need no reference, and the Arena value descriptor (MD-168, with
  P24-25).

  Moved from P24-47 (2026-12-20): a Result/union/Option payload that is an
  owning dynamic array or an Arena value lowers, with its P17 destruction on
  the active variant, together with that descriptor.

  Remaining steps (2026-12-20), each tracked by one governance item:
  1. [done 2026-12-21] Arena value natively, creation: `Arena.WithCapacity`/`Growable` in
     Semantic IR over the MD-151 system heap, and LLVM lowering of
     create_owned_fixed/create_growable/create_default to {base, cursor,
     capacity, allocator} (allocation.yaml `lowering.allocation`, split
     from 2/5 on 2026-12-20).
     Semantic IR part done 2026-12-20 (TestOwnedArenaCreationEmission).
     WithCapacity/Growable done natively 2026-12-21 (TestOwnedArenaRuns,
     lit arena-owned.mlir); create_default done natively 2026-12-21
     (TestNativeDefaultArenaWithoutContext, also noalloc/freestanding).
  2. [done 2026-12-21] Arena value natively, lifecycle: Reset with the
     MD-140 exhaustion panic, HasResetHeadroom, Release and implicit
     destruction freeing every backing exactly once (allocation.yaml split
     3/5, closed).
  3. [done 2026-12-22] Owning dynamic arrays natively over {data, len, capacity, allocator}
     (collections.yaml `frontend.collections`, the array/slice/list lowering
     item); explicit New/Alloc stays P26 (allocation.yaml split 2/5).
     Pass `sec-lower-dynamic-arrays` (sec_mlir_dialect_v20.md § 14); also as
     Result/Option/union payload, struct field, owned parameter and return.
     Tests: TestDynamicArraysRun, TestDynamicArrayRefusedAllocation,
     TestDynamicArrayNativeBoundaries, lit dynamic-arrays.mlir.
  4. [done 2026-12-22] The P23-33 string-to-array conversions on top of step 3 (memory.yaml
     `frontend.layout`).
  5. [done 2026-12-22] Elements, fields and payloads that need their own
     destruction (an Arena in an array, struct, union, Result or Option), and
     `VerifyExecutableLayout` over the owned descriptors (string, dynamic
     array, Arena) from schema 20; references and slices join it in P26.
     Pass `sec-lower-destruction` and the moved-part flags of
     `sec-lower-cleanups` (sec_mlir_dialect_v20.md § 15); reads and writes
     below an owning array's element (`grid[0][1]`, `points[0].X = 1`).
     Tests: TestOwnedAggregatesRunAndReleaseOnce (exit status and allocation
     balance), TestExecutableLayoutGateCoversOwnedDescriptors, lit
     owned-destruction.mlir. Outside this item, tracked in governance:
     recursive types through an owning array (lowering.yaml
     `semantic-ir.compiler-pipeline`), Arena members on a field Place
     (memory.yaml `frontend.arena`) and custom `free` (memory.yaml
     `lowering.destruction`).
- [x] P24-49 — Fold plan-resolved static type layout queries to exact `uint`
  constants and route LSP/`sec analyse` through the same facts. Preserve the
  semantic distinction between string value payload size and descriptor type
  size.

  Done 2026-12-19. Semantic IR already folded `T.SizeOf` to an exact `uint` constant through `Analyzer.ResolvedTypeSizeOf` (P24-26 kept string's descriptor size apart from value SizeOf). New `sema.LayoutQueryFact` (`internal/sema/layout_query_tooling.go`) answers each recorded `T.SizeOf` from the same resolver with size, alignment, stride, struct field offsets, plan os-arch and stability, or `unresolved (no target plan is selected)` / the missing facts. LSP hover on the `SizeOf` token and the new `layout queries` section of `sec analyse --verbose` print its `Display()`; no new public member was added (book § 45). Generic `T.SizeOf` in modifiers is not a static query and is not listed. Tests: TestLayoutQueryFactsFollowThePlan, TestLayoutQueryHover, TestAnalyseLayoutQueriesMatchTheFold (fixture `testdata/tooling/analyse_cli/layout_queries.sec`).
- [x] P24-50 — Keep call ABI, foreign ABI/FFI marshalling, sret/register/stack
  decisions, final LLVM lowering, MMIO/volatile strategy and source packing
  syntax out of all P24 passes.


  Audited 2026-12-19: `internal/layout`, `internal/ir/semantic/layout_*.go`, `internal/lowering/secmlir/layout_emit.go` and the MLIR passes `LowerValueRepresentations`, `VerifyResolvedLayouts`, `VerifyRepresentationLowering`, `LayoutOps`, `LayoutTable` contain no call-argument classification, CallABIPlan, FFI marshalling, MMIO/volatile strategy or source parsing; `c_abi.go` only publishes `c::` scalar facts that enter the plan key. MD-019 modifiers reach the resolver as validated Sema facts. `TestP24PassesStayOutOfCallABI` (internal/layout) keeps it that way.
## I. Required test matrix

- [x] P24-51 — Test plan keys, snapshot IDs, cache invalidation and cold/warm
  equivalence across 32/64-bit widths, endian, pointer alignment/address space,
  descriptor/reference policy, explicit contract, generic substitution and
  malformed cache injection.

  Done 2026-12-19: `TestResolverCacheIsolation` (P24-15) covers plan-key misses for width, endian, target, ABI, profile, reference policy, address domain, alignment, generic substitution, field order and explicit contract, each equal to a cold resolve, plus corrupted graph injection and incomplete graphs. New `TestResolverWarmHitsAndSnapshotIDsAreStable` adds warm-hit = cold equality and stable IDs/printer order across identical runs on 32/64-bit plans for struct, bit-backed enum, fixed array and tagged union.
- [x] P24-52 — Test scalar sizes/alignments/validity for bool/byte/char/rune,
  signed/unsigned 8–256 bits, target-sized ints, plain/fixed floats, decimal/
  decimal128 and named carriers. Include invalid bool/rune/enum/reference bit
  patterns and reject generic all-zero validity assumptions.

  Implemented 2026-12-15: sizes/alignments in `TestScalarLayouts`,
  `TestDecimalCarriers`, `TestNamedLayouts`. Validity is now a checkable
  resolver query, `Resolver.CheckRepresentation`/`CheckZeroRepresentation`
  (`internal/layout/representation_validity.go`, verdict
  valid/invalid/unproven in the plan's byte order).
  `TestScalarRepresentationValidity` rejects bool 0x02/0xff, rune surrogates
  and values beyond U+10FFFF, and undeclared enum discriminants (signed,
  little- and big-endian). The all-zero pattern of an enum without a zero
  member is invalid. A named contract stays unproven (P22). Byte/char/int/
  float/decimal accept all patterns. `TestAggregateAndDescriptorValidity`
  covers the reference-metadata pattern available before P24-24/P26: a
  string descriptor with null data and a nonzero byte_len, or a byte_len
  beyond the extent, is invalid. An unresolved reference descriptor is never
  valid (unproven).
- [x] P24-53 — Test struct field declaration order, empty/nested/zero-sized
  fields, mixed alignment, interior/tail padding, field identity, validated
  metadata constraints and checked overflow diagnostics.

  Implemented 2026-12-15: `TestStructLayouts` (declaration order, empty,
  nested, zero-sized and all-zero-sized fields, mixed alignment,
  interior/tail padding, field identity); validated MD-019 metadata in
  `TestExplicitStructPlacementFailsClosed`, Sema
  `TestExplicitStructLayoutsResolve` and `TestStructLayoutModifier*`; new
  `TestStructExtentOverflow` (two fitting fields exceed the 32-bit extent:
  invalid with path, requested 3221225472 and maximum 2147483647; complete on
  64-bit).
- [x] P24-54 — Test fixed arrays N=0/N=1, padded stride, zero-sized elements,
  huge-count overflow and exact index displacement without element address
  creation for zero length.

  Implemented 2026-12-15: `TestArrayLayouts` (N=0/1/3, padded stride,
  zero-sized element, nested arrays), `TestMaximumExtent` (huge-count
  overflow on 32-bit) and new `TestElementDisplacement` over
  `Resolver.ElementDisplacement` (`internal/layout/array_addressing.go`):
  checked `index × stride` (0/8/16 for a padded element, 0 for zero-sized
  elements, 6 for a nested row, exact for a 2^40-element array); N=0, a
  negative or out-of-bounds index and a non-array layout yield no
  displacement.
- [x] P24-55 — Test enum/union/Option/Result tag/payload layout, unit and
  mismatched payload alignment, inactive-payload protection, chosen niche
  proof and negative unproven optimization paths; test direct/indirect and
  generic recursive containment paths.

  Implemented 2026-12-15: tag widths, payload offsets and negative facts in
  `TestTaggedUnionTagWidthAndNegativeFacts` and Sema
  `TestSourceTaggedUnionLayouts` (Option/Result/Result[void,E]). New
  `TestTaggedUnionPayloadValidity` covers:
  - a bool/int64/unit union (size 16, payload at 8);
  - only the active payload is checked, so the bytes of an inactive or
    larger payload are never read as another type;
  - an undeclared tag is invalid;
  - Result[Unit,Unit] is 1 byte;
  - no niche: Option[bool] keeps an explicit tag (size 2, zero = Some's tag
    0 with false), and tag 2 is invalid rather than a niche.
  Recursive containment, direct, indirect and generic:
  `TestStructLayoutCyclesAreRejectedWithPath`,
  `TestStructLayoutIndirectionBreaksRecursion`,
  `TestByValueLayoutGraphCoversUnionsTaggedPayloadsAndInstantiation`,
  `TestGenericStorageDependencyPaths`, `TestOwnerLayoutBoundary`.
- [x] P24-56 — Test each enabled descriptor policy: proven/dynamic epoch refs,
  zero-length slices, move-only dynamic arrays, Arena identity and known-valid
  strings. Include rich pointer/address-space plans, relocation/reclamation
  conflicts and rejection rather than metadata truncation.

  Implemented 2026-12-15:
  - `TestDescriptorPolicies` covers every enabled policy on 32- and 64-bit
    plans:
    - string;
    - slice;
    - dynamic array;
    - proven and dynamic-epoch references (the 64-bit epoch is kept on
      32-bit, size 16; a proven 32-bit epoch gives size 12);
    - RawPtr in the default space and in a 16-bit domain.
    Rejection instead of truncation: a 24-bit domain, an unknown domain, an
    unselected reference policy, an unrecorded profile and the arena family
    all stay unsupported. Different policies for one identity never share
    a memoized layout.
  - `TestDescriptorRepresentationValidity` covers zero-length slices, move-
    only dynamic-array invariants and null references/domains.
  - `TestSourceDescriptorLayouts` maps source `int[]`/`ref int[]`.
  - Already tested: known-valid strings in `TestStringDescriptorLayout`;
    relocation conflicts in `TestPackage18BorrowAndElementMatrix`;
    reclamation conflicts in `TestCalleeArenaResetInvalidatesCallerAllocations`
    and the Arena Reset suites.
  - Arena identity has no selected representation (MD-168). It moves to
    P24-25 together with the Arena descriptor implementation.
- [x] P24-57 — Test schema-20 parse/print/verifiers and lowering negatives for
  layout mismatch, missing proof, wrong guard/offset/address space/alignment,
  moved-source cleanup, premature ABI and erased obligation.

  Partial 2026-12-18: schema-20 parse/print and verifier negatives exist
  for layout mismatch, missing proof, wrong guard/offset and erased
  obligation (see P24-42). Lowering negatives 2026-12-18: two complete
  records for one type, a Place reference of another type, an invalid or
  misplaced `sec.repr_deferred`, and the deferrals no-layout,
  no-dominating-guard (including a storage replaced after its test) and
  validating-load (invalid-lower-value-representations.mlir,
  lower-value-representations.mlir, invalid-representation-lowering.mlir).
  Remaining: address space/alignment, moved-source cleanup and premature ABI.
  Done 2026-12-18: address space, alignment and premature ABI as in
  P24-42; invalid-moved-source-representation.mlir runs representation
  lowering on a moved-from field (its Place becomes
  `sec.repr.project_field`) and the ownership verifier still refuses the
  second destroy.

- [x] P24-58 — Test source/LSP/`sec analyse` layout-query parity, deterministic
  printer output and target mock matrix. Run focused Go/vet/dialect/lowering/
  lit suites plus full repository checks, recording exact commands/results and
  clearly marking work not run.


  Done 2026-12-19. Parity: `TestLayoutQueryParityAcrossTargets` (cmd/compiler) runs `sec analyse --verbose` and `sec emit-ir` on linux-amd64, linux-arm64 and linux-armv7 and requires every reported `T.SizeOf` to equal the Semantic IR `uint` constant at the same position, with the target label, and two runs to print identical reports; `TestLayoutQueryHover` (cmd/lsp) shows the same `LayoutQueryFact.Display` text; `TestLayoutQueryFactsFollowThePlan` (internal/sema) covers amd64/armv7 and the planless case. Deterministic printing: P24-42 parse/print fixtures and `TestResolverWarmHitsAndSnapshotIDsAreStable`. Mock target matrix: the internal/layout tests use `layoutTestPlan` with 32/64-bit, big-endian, address-domain, alignment and reference-policy variants (P24-15/51). Commands run 2026-12-19: see P24-02 plus `go test ./internal/sema -run TestLayoutQueryFacts`, `./internal/layout`, `./cmd/compiler -run 'Analyse|SizeOf|StringSize|LayoutQuery'`, `./cmd/lsp -run 'Hover|Layout|SizeOf|Analyse'`, traceability and vet. Not run: full cmd/compiler, full cmd/lsp and `go test ./...` (owner rule: targeted subsets only).
## J. Acceptance, governance and handoff

- [x] P24-59 — Reconcile P24 acceptance by phase. Existing scalar-plan and
  recursive-layout source analysis do not satisfy the canonical resolver,
  layout-sensitive IR, schema 20 or representation-lowering boundary.

  Includes (added 2026-12-18): the native CLI track still emits its default
  schema 14, which has no `sec.layouts`; the layout realization check of
  P24-44/45 applies to schema-20 modules (explicit, test-selected).
  Promoting the native default to schema 20 belongs to this acceptance.
- [x] P24-60 — Update only `frontend.layout`, `semantic-ir.layout`,
  `lowering.layout`, `platform.layout` and `tooling.layout` in
  `governance/memory.yaml`, plus `language-rulebook-status.md`, with exact
  evidence, capability boundaries and no duplicate IDs.
- [x] P24-61 — Produce the required implementation report: snapshot,
  predecessor truth, source authority, resolver/key/cache inventory, supported
  layouts/policies, IR/schema/pass behavior, verifier and test evidence,
  unresolved MD-019/MD-109 gates, deviations and P25 handoff.

  Evidence (2026-12-22): `rules/mlir/packages/sec-mlir-dialect_package24-implementation-report.md`
  (P24-59 acceptance by phase, P24-61 report), the five `*.layout` entries of
  `governance/memory.yaml` and the layout row of the rulebook status (P24-60).
  Every CLI route emits schema 20.

## Recommended execution order

1. A: capture the real execution baseline, reconcile stale P24/P23 decision
   prose and map existing target/layout code before adding a service.
2. B/C: converge plan facts into one immutable resolver with exact arithmetic,
   deterministic identity and cache safety; finish scalar, struct and fixed
   array layouts before descriptor policies.
3. D/E: add variants, validity and only explicitly selected descriptor policies
   while retaining all ownership/borrow/contract boundaries.
4. F/G/H: attach verified layout refs, then schema 20 and one native-track
   representation lowering for individually eligible operations.
5. I/J: prove target/cache/tooling parity and leave ABI, MD-019,
   MD-109 and unsupported descriptor policies explicit rather than speculative.
