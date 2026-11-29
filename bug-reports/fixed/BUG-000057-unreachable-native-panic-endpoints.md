# BUG-000057 — Proven dead panic endpoints survive native lowering

## Status

Fixed 2026-11-29.

## Report and reproduction

`testdata/build/runtime_footprint/panic_free.sec` computes a checked uint8
sum of the known values 3 and 4. Before the fix, `sec emit-llvm` emitted
`br i1 false` leading to a block containing `llvm.trap`, and declared that
intrinsic. `TestPanicFreeNativeFootprint` reproduced this through the configured
native toolchain. The result was correct, but unreachable panic support remained.

Expected: the proven impossible failure edge and its endpoint disappear.
Dynamic conditions and reachable failures must keep their failure behavior.

Owner: `lowering.panic`. Affected phase: standard MLIR CFG to LLVM.
Rules: `rules/errors/panic.md` §§2(4),24(4),29(7), and
`rules/errors/runtime_checks.md`, “Static proof and check elimination”.

## Resolution

A focused native-pipeline pass uses the standard arithmetic fold hooks on
detached operations to establish constant condition bits. It rewrites only
proven CF branches, preserving destination operands and condition producers,
and uses the shared region utility to remove unreachable blocks. Unknown,
effectful or resource-exhausted conditions retain their original branches.
The native support gate still runs first. No source attribute authorizes this
optimization, and general constant movement/canonicalization is not added.

Regression coverage reaches Sec source, LLVM IR, linked ELF machine functions,
imported libraries and execution. The safe sum returns 7 with no trap in Sec
machine functions; a checked overflow retains its trap and terminates by signal.
The dedicated MLIR test retains dynamic guards and calls with possible effects.
All 283 MLIR tests and focused native arithmetic/error/float/tagged-value tests
pass. This changes footprint, not the language's panic semantics or endpoint
policy. Managed containment and selected target panic policy remain separate.
