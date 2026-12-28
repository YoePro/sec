# SEC-MLIR-P26 implementation report

Physical references, slices and their validity. Written 2026-12-22 with two
points of `package26-todo.md` open: P26-08 and P26-16. P26 is therefore not
accepted as complete; the open representations are listed under Limits.

## Snapshot

- Baseline `7a6fdcff`. The P24 and P25 closing edits and all P26 work are
  uncommitted on top of it.
- Go 1.26.8, clang 21.1.8, LLVM/MLIR 24.0.0git with assertions, linux-amd64.
- `rules/memory/reference_model.md`, `rules/memory/references.md`,
  `rules/memory/arena.md` and `rules/memory/layout.md` § 22 decide the
  semantics. MD-070, MD-084 and MD-109 are applied. MD-167 is open; MD-108 was decided 2026-12-28 (Package 29).

## Predecessors

| Package | State |
| --- | --- |
| P13–P22, P24, P25 | Every checklist point closed |
| P23 | Five points open |
| Schemas | 11–21 installed; every CLI route emits 21 |

## Representations

| Value | Representation |
| --- | --- |
| Proven reference | One address |
| Proven slice | `{address, length}` |
| Reference from `Arena.New` | `{address, location of the Arena's current epoch, expected epoch}` |
| Arena-backed slice | None selected (MD-167) |
| Interface view | Decided in interfaces.md § 7.2; lowered by Package 29 |

The epoch is 64 bits on 32-bit and 64-bit plans. `layout.SelectReferencePolicy`
chooses the representation from the reference facts. The choice is stored as a
layout record that the producing operation names.

`Module.ReferencePhysicalPlanOf` derives the read-only plan of a reference: its
layout record, one discharge per guarantee, and a cache key. The key covers
target, domain, epoch, origin and proof. No plan is stored between runs.

## Guarantees and checks

| Guarantee | Discharged by |
| --- | --- |
| Lifetime | Sema's borrow and origin proof, or the unsafe caller's contract for `AsRef` |
| Epoch | A proof, or `sec.ref.is_valid` before each access |
| Bounds | A proof, or an index or range test before the element Place |

- A stale reference ends in `panic.invalid-reference-generation`. A failed bound
  ends in its own bounds panic.
- Reset tests the full epoch before its first write and traps at the maximum.
- Reset, Release, a storage transition, and a call that receives the Arena each
  end every earlier validity test.
- An access path such as `r.a.b` is tested once, in the analysis and in the
  build. The build has one test the analysis does not list: `Arena.New` writes a
  non-zero default through its new reference. That test cannot fail.

## Schema and passes

No schema 22 is installed. Sections 40 and 41 of the specification list the
existing operation or pass that serves each proposed name.

New verifiers: `sec-verify-physical-references`,
`sec-verify-physical-descriptors`, `sec-verify-reference-discharges`. They run
in every build.

## Diagnostics and tools

| Cause | Reported as |
| --- | --- |
| The source uses a stale reference | `S1222`, with creation, Reset or Release, and remedies |
| No representation is selected yet | `unsupported-lowering`, never a source error |
| A module breaks an invariant | Verifier error naming the missing test, the origin and each operation that may end the epoch |

The Lifetime hover and `sec analyse --verbose` print the same lines. They state
the guarantee and the selected representation separately.

## Acceptance (§ 58)

| Criterion | Evidence |
| --- | --- |
| Checkout, predecessors, decisions | Snapshot and predecessors above |
| Reference policy and layout query reused | `reference_physical_plan_test.go` |
| Obligations modelled; source and physical identity distinct | Same test; `invalid-physical-references.mlir` |
| Address-only references | `reference_places.sec`, `place_assignment.sec`, `raw_references.sec` |
| Epoch-carrying references | `arena-new/main.sec`, `arena_new_values.sec`, `arena_reference_rebinding.sec` |
| 64-bit epoch on a 32-bit plan | `TestReferenceProfileMatrix` |
| No torn concurrent epoch reads | Not applicable: no plan lowers a task or thread (`TestConcurrentUseOfReferencesIsRefused`) |
| Stale reference panics; epoch overflow | `arena-new/main.sec`, `TestArenaEpochLimitRuns` |
| Checks dominate access; barriers kept | `invalid-reference-discharges.mlir` |
| No raw-to-safe fabrication | `invalid-physical-references.mlir`, `invalid-raw-pointer-references.mlir` |
| Slices of fixed and dynamic storage | `slice_branches.sec`, `slice_zero_sizes.sec`, `slice_range_trap.sec` |
| Slices of Arena storage | **Open**, MD-167 |
| Single owner and P17 cleanup | `owned-aggregate/*.sec`, `construction_failures.sec`, `custom-free.mlir`, `TestImportedCustomFreeRuns` |
| P25 handoff | `foreign_references.sec`, `arena_reference_arguments.sec`; `arena_returned_references.sec`, `arena_returned_arguments.sec` |
| Schema 22 and its passes | Resolved without new names, §§ 40–41 |
| Three verifiers, negative modules | The three `invalid-*` files above |
| Analysis equals build | `TestReferenceChecksMatchAnalysis` |
| Constrained targets | `TestReferenceProfileMatrix`: no object emission, refused by name |
| Cache mutations | `reference_physical_plan_test.go` |
| No mandatory runtime | `TestReferenceProfileMatrix`: proven references call no runtime symbol |
| Governance | `lowering.reference-model`, `platform.reference-model`, `tooling.reference-model`; no new ID |

## Verification

Run on Linux x86-64 on 2026-12-22.

| Check | Result |
| --- | --- |
| `go vet ./...` | clean |
| `go test ./internal/...` | pass, except one timeout (below) |
| `llvm-lit` on `build/sec-mlir/test` | 416 of 416 pass |
| 162 native source programs | 160 build; `enum_representability` and `unsupported_arena_buffer` are refused by name |
| `cmd/compiler`, all tests in 24 parts | pass, except four tests that compile `sec/stdlib` and also fail on an older baseline |
| `cmd/lsp`, all tests in twelve parts | pass |

`TestFloatCoreNativeDifferential` exceeded a 30-second tool limit while all
packages ran at once. Alone it passes, in about 23 seconds per width. Its module
holds thousands of checks, and each pass costs about 0.4 seconds on it; the six
verifiers added by P25 and P26 account for about 2.5 seconds. The test now
allows three minutes. The limit for ordinary builds is unchanged.

The diagnostics, hover text and one-test-per-path change came after the complete
run. After them, `internal/sema`, `internal/ir/semantic`,
`internal/lowering/...`, the full lit suite and the affected `cmd/compiler` and
`cmd/lsp` tests were run again and pass.

Not run: the complete `go test ./...` in one command, and native programs on
other targets.

## Limits

- P26-08: an Arena reference cannot be stored in an aggregate or share a
  variable with an ordinary reference (MD-167). A function that receives one can
  return it, but not inside a `Result`.
- `Owner[T]` has no Semantic IR yet and is tracked in `semantic-ir.arena`.
- P26-16: the Arena-backed slice waits for MD-167.
- Handles, module-lifetime borrows (MD-081) and Arenas over caller-supplied
  memory at the epoch limit are tracked in `lowering.reference-model`.

## Recommendation for P27

P27 can start on everything built from proven references and from local Arena
references. It should treat the open representations as named boundaries
and must not add stronger LLVM attributes than the recorded proof allows.

## Addendum 2026-12-22: calls and Arena references

Attributes and one lowering-internal operation were added; no schema changed.

| Name | On | Meaning | Checked by |
| --- | --- | --- | --- |
| `sec.preserved_arenas` | `sec.call.direct` | Operands that lend a mutable Arena the callee does not reset | `--sec-verify-reference-discharges`, against the callee's body |
| `sec.result_validity = "dynamic-epoch"` | `func.func` | The success value of the returned `Result` carries its domain and epoch | Dialect attribute verifier |
| `sec.lowered.rebase_reference` | Lowering only | A new address in the domain and epoch of an existing reference | Its verifier |

A direct reference returned by a call that received a call-bounded reference is
accepted only when `sec.return_origins` of the callee either never names that
argument, or names only it and the result has the argument's domain and epoch.
