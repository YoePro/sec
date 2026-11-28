# BUG-000056 — Specialization work exhaustion classified as unsupported lowering

## Status

Fixed 2026-11-28.

## Evidence and scope

Static audit: `demandSpecialization` checked its implementation budget and
returned `UnsupportedFeatureError`. The diagnostic pipeline classifies that
error as an unimplemented lowering feature. This contradicts
`rules/compiler/monomorphization.md` §§18.7,20.3: a finite program may exhaust
compiler work, and neither non-convergence nor an unsupported source construct
has been established. No pre-fix executable reproduction of the old 4096 limit
is claimed.

Owner: `compiler.monomorphization`. Affected phase: Semantic IR specialization
and pipeline diagnostics. This does not implement general non-convergence
proofs or a new source-language instantiation limit.

## Resolution

A typed `SpecializationLimitError` reports registered S1268
`generics.specialization-resource-limit`, with budget, requested count,
template and source location. The existing structured pipeline adapter keeps
that resource classification under wrapping and supplies no source-invalid
proof. `BuildOptions.SpecializationLimit` controls compiler work; zero retains
the existing default, and no budget is serialized into semantic identity.

Source-backed tests use an intentionally small budget on a finite two-instance
program. It fails as a resource limit at budget 1 and succeeds at budgets 2, 3
and the default with identical semantic output. Repeated calls reuse one
specialization. CLI reporter tests verify human/JSON identity, source evidence,
help and wrapped context independently of non-convergence and unsupported
lowering. Existing generic-recursion and specialization tests remain green.
