# SEC-MLIR-P25 implementation report

Callable ABI classification and the foreign representation boundary. Every
point in `package25-todo.md` is done. Closed 2026-12-22.

## Snapshot

- Baseline `7a6fdcff`. The P24 closing edits and all P25 work are uncommitted
  on top of it.
- Go 1.26.8, clang 21.1.8, LLVM/MLIR 24.0.0git with assertions, linux-amd64.
- `rules/platform/abi.md` revision 1 decides physical calls.
  `rules/platform/ffi.md` revision 2.0 decides foreign legality.

## Predecessors

| Package | State |
| --- | --- |
| P13–P22, P24 | Every checklist point closed |
| P23 | Five points open; they need P26 references or MD-109 |
| Schemas | 11–21 installed; every CLI route emits 21 |

Before P25, `internal/abi` held identities and convention resolution only.
Calls passed aggregates as LLVM struct values, and foreign calls accepted
scalars and raw pointers.

## Model, classification and plan

- `abi.Model` is resolved once from the `CompilationPlan`. It names the Sec, C
  and system families, the ABI schema and the compiler ABI. A target without a
  registered model is refused.
- `ClassificationRequest` always names a position: parameter, return or
  vararg. The answer, `ABIArgInfo`, is direct (one or more parts), indirect or
  ignored. It has no LLVM types.
- Sizes and offsets come from the P24 layout. There is no second layout engine.
- `BuildCallPlan` classifies the result, adds return storage, classifies
  parameters and varargs, adds the allocation context, and then assigns
  registers and stack for the whole call.
- `Signature` leaves out names and source locations. Its fingerprint and the
  plan are stored in Semantic IR (`Module.CallABIs`) and in schema 21.
- `ClassificationCache` keys every input. A missing entry is computed again,
  and a stored record is recomputed when it is read.

| Family | Models |
| --- | --- |
| x86-64 | SysV, Win64 |
| AArch64 | AAPCS64, Darwin |
| ARM 32-bit | AAPCS32 |
| RISC-V | 32 and 64 bits |
| WebAssembly | basic C ABI |

## Schema 21 and passes

- Attributes: `sec.abi.model`, `sec.abi.call_plans`, `#sec.abi.call_plan`.
- Type: `!sec.c_signature`, only behind a raw pointer.
- Operations: `pack_arg`, `unpack_arg`, `prepare_indirect`, `prepare_return`,
  `pack_return`, `unpack_return`, `vararg_promote`, `callback_bridge` and
  `callback_address`, all under `sec.abi`.
- Passes, in order: `sec-expand-c-variadics`, `sec-resolve-call-abi`,
  `sec-lower-call-abi`, `sec-lower-abi-transport`, `sec-bind-foreign-symbols`,
  `sec-attach-call-transport`.
- Verifiers: `sec-verify-call-abi-plans`, `sec-verify-abi-lowering`,
  `sec-verify-ffi-boundaries`, `sec-verify-abi-compatibility`.

`sec.abi.call` and `sec.abi.func` from the specification were not added. The
ordinary function and call operations carry the plan reference instead.

## Acceptance (§ 63)

| Criterion | Evidence |
| --- | --- |
| HEAD, dirty state, predecessors | Snapshot and predecessors above |
| One ABIModel per plan | `TestUnregisteredModelIsRejected`, `TestIndependentConventionResolution` |
| Positional classification | `TestForeignPositions` |
| Direct, indirect, ignored, parts | `argument_test.go`, `TestCallPlanPlacesWholeCalls` |
| P24 layout reused | Plans refer to layout records; the C++ verifier compares them |
| Scalars, wide values, C scalars, aggregates | `TestCTransportMatchesClang`: the clang-supported targets, with 200 random aggregate shapes |
| Safe reference and RawPtr kept apart | `TestForeignPositions`; the physical reference argument is refused until P26 |
| Whole-call registers and stack | `TestCallPlanPlacesWholeCalls` |
| Hidden return storage and context | Same test; `call_transport.sec`; negative cases in `invalid-ffi-boundaries.mlir` |
| Source-to-ABI correspondence | `sec.abi.lowered_inputs`, `call-abi.mlir` |
| Immutable plan, signature, fingerprint | `TestSignatureIdentity`, `TestDamagedPlansAreRejected` |
| Caller and callee agree | `TestStructuresCrossModulesByValue`, `TestCallTransportMatchesHostCCompiler` |
| Cache depends on the plan | `TestClassificationCacheIsTransparent` |
| Schema 21 parser, printer, verifiers | Ten lit files |
| Native calls and returns | `call_transport.sec` |
| C and system calls, varargs | `foreign_scalars.sec`, `foreign_variadics.sec`, `TestCVariadicCallsPerTarget` |
| `c::fn` and `c::callback` | `foreign_callbacks.sec`, `TestCFunctionPointersPerTarget`, `TestCCallbackOfAnotherModule` |
| No general C export | None added; callback bridges are private |
| `extern` and `unsafe extern` | Unchanged Sema rules; C varargs only in `unsafe extern` and `c::fn` |
| No unwind across the boundary | Sec panics end the process; foreign calls get no unwind edge |
| P17, P19 and P24 facts kept | Transfers happen before transport; a foreign call never has a hidden context |
| MD-019, MD-021, MD-045 | Named under Limits |
| Older schemas | Native tests at schema 20 |
| Governance | `lowering.abi-model`, `frontend.ffi-v2`, `compiler.platform-model`, no new ID |

## Problems found on the way

- A `c::` scalar that was copied without its plan lost its width and stayed in
  the layout memo. Call plans for that type were then left unresolved without
  a message. Fixed in `internal/sema/layout_requirements.go`.
- Function names of imported modules could not be used as values. They can now.
- Raw pointers inside aggregates and under named types had no native lowering.
  They have one now.

## Verification

Run on Linux x86-64 on 2026-12-22.

| Check | Result |
| --- | --- |
| `llvm-lit` on `build/sec-mlir/test` | 404 of 404 pass |
| `internal/abi`, `internal/sema`, `internal/ir/...`, `internal/lowering/...`, `internal/layout`, `internal/formatter` | pass |
| 130 native source programs | 125 build and run; 5 are refused as before |
| Build and emit tests of `cmd/compiler`, in six parts | 357 of 357 pass |
| LSP tests for symbols, hover and signature help | 148 of 148 pass |
| `yamlstatus check`, `yamlstatus books --check`, `internal/traceability` | pass |

Not run: the complete `go test ./...` in one command, the complete `cmd/lsp`
suite, and native programs on other targets. windows-amd64 and linux-riscv64
have no object output yet, so those targets are checked as LLVM IR.

## Limits

- C structs, unions, enums, bitfields and flexible arrays have no source form
  yet (`frontend.ffi-v2`; layout modifiers in them are MD-019). The classifier
  covers their shapes.
- Binding packages for `c::` names are MD-021 work.
- Foreign stack and reentry contracts are MD-045 work. Until then every foreign
  call is unknown to those analyses.
- Native callable values and indirect native calls have no Semantic IR.
- Lambdas, methods, generic functions and functions that need an allocation
  context cannot be C callbacks.
- Exports with an allocation context wait for a source export form.

The four small source questions of this package were answered by the owner in
December 2026, and the answers are in the rulebooks.

## Handoff to P26

P26 can lower references and slices as physical values and pass them through
the plans that exist. A foreign `ref` parameter is already planned as one
address, so P26 only has to supply that address and keep the borrow for the
call.
