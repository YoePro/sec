# SEC-MLIR-P24 implementation report

Physical value representation and layout lowering. All 61 checklist points in
`package24-todo.md` are done. Closed 2026-12-22.

## Snapshot

- Started at `6a0df88e` (inventory P24-02). Most of the work is in `64693450`,
  `be901f2f` and `7a6fdcff`. The closing edits (P24-48 step 5, schema 20 as the
  default, this report) are uncommitted on top of `7a6fdcff`.
- Go 1.26.8, clang 21.1.8, LLVM/MLIR 24.0.0git with assertions, linux-amd64.
- `SEC_MLIR_BIN` is `build/sec-mlir/bin` of the checkout. Without it the
  native tests skip.

## Predecessors

| Package | State |
| --- | --- |
| P13–P22 | Every checklist point closed |
| P23 | Five points open, all on private `_stringFromUtf8` and the string core members; they need P26 references or MD-109 |
| Schemas | 11–20 installed |

## Authority

`rules/memory/layout.md` revision 2.1 decides every size, alignment and
placement; § 47 replaces the package's own §§ 9–14, 47 and 48 where they
differ. The package, dialect v20 and lowering v20 books decide form only.

| Decision | Effect here |
| --- | --- |
| MD-019 | `pack`, `minAlign`, `byteOffset` reach the resolver as validated facts |
| MD-141, MD-142 | bool 1 byte, rune 4 bytes, typed alignment facts, decimal carriers |
| MD-168 | Arena is `{base, cursor, capacity, allocator}` |
| Owner 2026-12-11 | Hosted string is `{data, byte_len}` |
| Owner 2026-12-19 | Bit-backed enum storage; physical references and slices move to P26 |

## Resolver, key and cache

- One service: `internal/layout` (`Resolver`, `ResolvedLayout`,
  `LayoutRequirement`), fed by `sema.LayoutRequirementOf`. Sema, Semantic IR,
  the emitter, LSP hover and `sec analyse` all read it. No second size engine
  exists; the old backends are gone.
- `CompilationPlanLayoutKey` holds OS, architecture, triple, ABI, C ABI model,
  profile, pointer and epoch width, endianness, address domains, scalar
  alignments and the layout revision.
- `LayoutCache` hits only on the exact key, identity and contract. A stale or
  malformed entry falls back to a cold resolve.
- States: complete, incomplete, invalid, unsupported. Every state but complete
  names the missing fact and its owner. Only complete layouts are materialized.

## Supported layouts

| Family | Layout | Runs natively |
| --- | --- | --- |
| Integers, floats, bool, char, rune, byte | complete | yes |
| Decimal, decimal128 | complete | yes |
| Structs, also packed, over-aligned and with explicit offsets | complete | yes |
| Fixed arrays, including `T[0]` | complete | yes |
| Integer enums, named types | complete | yes |
| Bit-backed enums | complete | no |
| Unions, `Option`, `Result` | complete | yes, also with owned payloads |
| Strings, raw pointers | complete | yes |
| Dynamic arrays, Arena | complete | yes, on hosted plans |
| References, slices, string views | policy selected | P26 |
| Atomics | complete | emission refused (`atomics.md` § 47) |
| `register[N]` | unsupported | no; its storage unit is an open question to the owner |

## Semantic IR, schema and passes

- Each module carries a layout table. Storages, Places, constructions, moves
  and projections refer to it by ID.
- `VerifyExecutableLayout` stops emission at the first aggregate or, from
  schema 20, owned descriptor without a resolved record. The obligation ledger
  needs evidence for every bounds, variant, borrow, validity, initialization,
  cleanup and alignment obligation.
- Schema 20 adds `sec.layouts`, `#sec.layout`, `sec.layout.*` and `sec.repr.*`.
  It is now the schema of every CLI route. All 123 native fixtures build and
  exit the same way at schema 14 and schema 20.
- Passes: `sec-resolve-layouts`, `sec-lower-value-representations`,
  `sec-lower-dynamic-arrays`, `sec-lower-destruction` and moved-part states in
  `sec-lower-cleanups`. Verifiers: `sec-verify-resolved-layouts` and
  `sec-verify-representation-lowering`.

## Acceptance (§ 54)

| Criterion | Evidence |
| --- | --- |
| HEAD, dirty state, P15–P23 status | Snapshot and predecessors above; P24-02 |
| Canonical rules cited | Authority above; `Rules:` lines in the code |
| Single service, linked to the plan | P24-10, 11, 31 |
| Cache key and cold fallback | P24-15, `TestResolverWarmHitsAndSnapshotIDsAreStable` |
| Checked arithmetic | P24-12, `size_arithmetic_test.go` |
| 32/64-bit scalars and decimals | P24-16, 17, 52 |
| Structs, padding, arrays, huge counts | P24-19, 20, 29, 53 |
| Enums, unions, validity | P24-21, 22, 54 |
| Recursion and generic layouts | P24-08, 14; S1055 and S1071 with the full path |
| Descriptor policies supported or gated | Table above; P24-23 to 28, 48 |
| Proof, ownership and cleanup kept | P24-35, 36; `TestOwnedAggregatesRunAndReleaseOnce` |
| Layout references in IR and MLIR | P24-31, 39 |
| Schema 20 parser, printer, verifiers | P24-37 to 42 |
| Field, array and variant paths use the layout | P24-34, 43 to 46 |
| Obligations discharged with proof | P24-36, 40 |
| No `reinterpret`, no padding comparison | P24-29, 30, `TestStructEqualityNeverReadsPadding` |
| No ABI classification | P24-50, `TestP24PassesStayOutOfCallABI` |
| MD-019 integrated, P23 contracts unchanged | P24-46, `TestExplicitLayoutStructsRunAtSchema20` |
| Governance | Five `*.layout` entries in `governance/memory.yaml`, no new ID |
| Tooling parity | P24-49, 58 |
| Negative and legacy tests | P24-42, 55 to 57; native tests at schemas 18 and 19 |

## Changes found by the schema change

- The layout table verifier did not know the `register` kind.
- A register value no longer claims a layout it does not have.

## Verification

Run on Linux x86-64 on 2026-12-22 with the repository's own LLVM/MLIR build.

| Check | Result |
|---|---|
| Dialect and lowering tests (`llvm-lit` on `build/sec-mlir/test`) | 390 of 390 pass |
| `internal/ir/semantic`, `internal/lowering/...`, `internal/layout`, `internal/mlir` | pass |
| 354 build and emit tests of `cmd/compiler`, run in six parts with schema 20 | pass |
| 123 native programs built with schemas 14 and 20 | same build result and exit status |
| `yamlstatus check`, `yamlstatus books --check`, `internal/traceability` | pass |

Seven of the 354 tests failed in the first run and pass now. Three expected
the earlier schema or attributes and were updated. The other four could not start
`sec-mlir-opt` while it was being rebuilt, and passed unchanged when run again.

Not run: the complete `cmd/lsp` suite and native programs on other targets.

## Limits

- Bit-backed enums and registers have no native lowering.
- A type that recurs through an owning array (`Tree { children: Tree[] }`) is
  valid but has no recursive type in the Semantic IR.
- A custom `free` is not lowered.
- Runtime string materialization on plans without a hosted provider waits for
  the platform allocator (MD-109, `governance/core.yaml`).

## Handoff to P25

P25 classifies arguments and returns from `ResolvedLayout`. It should read
sizes, offsets and carriers from `sec.layouts`, never from LLVM types. The
native track passes aggregates as LLVM struct values today, which is an
internal convention and not an ABI promise.
