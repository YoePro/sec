# Verifying resolved target profiles

Run the following commands from the checkout root. They verify the implemented
`ResolvedTargetProfile` slice owned by `platform.target-profiles` in
[governance/platform.yaml](../../../governance/platform.yaml), against
[target_profiles.md](../../../rules/platform/target_profiles.md) §§12–23,
28–29, 33–34 and 41. The governance entry records dated outcomes; this document
keeps the commands and their acceptance boundaries together.

## Resolution and profile facts

```sh
go test -race ./internal/platform/... ./internal/project ./internal/layout -count=1 -timeout=120s
```

This runs complete package suites for canonical family selection, manifest
scope precedence, provider-catalog resolution, validation before publication,
availability versus activation, typed resource limits and policies, independent
stack models, mandatory safety policy, context restrictions, fingerprints and
detached snapshots. Synthetic catalogs and runtime contracts test the resolver;
they do not qualify a real provider, resource capacity or runtime implementation.
Target layout probes can skip when their external toolchain is unavailable;
inspect Go's test output when relying on those probes as target evidence.

## Compiler and LSP consumers

```sh
go test -race ./cmd/compiler ./cmd/lsp -run '^(TestPlatformTargetProfileFingerprints|TestPlatformTargetInspection|TestPlatformTargetAliasIdentity|TestValidateCLIPlanSelection|TestPlanSelectionDiagnosticsOnManifest|TestLSPTargetAliasIdentity)$' -count=1 -timeout=120s
```

This checks CLI inspection, human/JSON fingerprints and safety policy,
canonical target aliases, and CLI/LSP manifest-selection diagnostics. It is a
focused consumer suite, not a complete compiler/LSP pass or a claim that the
shared CompilationPlan/workspace and all incremental invalidation are complete.

## Source-to-IR policy evidence

```sh
go test -race ./internal/sema ./internal/ir/semantic ./internal/lowering/secmlir -run '^(TestAtomic|TestContextCapability)' -count=1 -timeout=120s
```

This checks the current atomic consumer of context/global profile policy:
known global denial produces S1261 even without layout evidence, while unknown
activation remains an unproven obligation through analysis IR and executable
emission rejects it as S1265. Physical implementation availability stays
separate from global permission. Positive fixtures supply explicit synthetic
qualified facts. They do not establish complete task/thread/interrupt reachability.

The registered atomic facts and their native lowering have their own checks:

```sh
go test ./internal/platform/target -run '^(TestAtomicFactsMatchCodeGeneration|TestRegisteredAtomicFacts)$' -count=1
SEC_MLIR_BIN="$PWD/build/sec-mlir/bin" go test ./cmd/compiler -run '^TestNativeAtomic' -count=1
```

## Static and ledger checks

```sh
go vet ./internal/platform/... ./internal/project ./internal/layout ./internal/sema ./internal/lowering/secmlir ./cmd/compiler ./cmd/lsp
go test ./internal/traceability -count=1
go run ./cmd/yamlstatus check
go run ./cmd/yamlstatus fmt -check governance/platform.yaml
go run ./cmd/yamlstatus -paths -id platform.target-profiles
git diff --check
```

The canonical ledger is the governance fragment collection; do not recreate
the retired root `implementation-status.yaml`. This recipe deliberately leaves
the independent MCP module to its own
[acceptance instructions](../../../cmd/sec-mcp/README.md).

## Completion boundary

Passing these commands verifies the represented profile slice, not all of
target_profiles.md §38. Qualified providers/target runs, complete capability
baselines, derived-profile composition, further downstream consumers and
dependency-based invalidation retain their separate governance points. A test
timeout is incomplete evidence and must be recorded separately from passing
commands; do not turn an unknown target fact into support to make a test pass.

## Platform model

`compiler.platform-model` in the same governance file is owned by
[platform_model.md](../../../rules/platform/platform_model.md). These commands
cover its implemented slice: target identity and fingerprints, one plan per
Variant, source selection, separation from the host, the link environment, and
the plan snapshots of the editor.

```sh
go test ./internal/platform/target ./internal/project ./internal/sourceimports ./internal/linking -count=1 -timeout=120s
go test ./cmd/compiler -run '^(TestFourVariantsHaveFourPlans|TestSecTestUsesTheProjectPlan|TestCLISourceSelection|TestPlatformTargetInspection|TestWallClockNeedsTargetCapability|TestVariantsLinkIndependently)$' -count=1 -timeout=120s
go test ./cmd/lsp -run '^(TestPanicPlanInvalidation|TestAllocationProfileInvalidation|TestInvalidManifestDropsPlanFacts)$' -count=1 -timeout=120s
```

`TestCLISourceSelection` and the native part of `TestSecTestUsesTheProjectPlan`
need `SEC_MLIR_BIN` and clang. The real links run only for linux-amd64; the arm64
link in internal/linking also needs lld.
