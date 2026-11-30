# BUG-000066 — Spawn callback requirement leaked into the creator

## Status

Fixed, 2026-11-30.

## Report and reproduction

A callback stored as `fn() void require(task)` and invoked as a task child
could report that ordinary main needed a logical task. Conversely, child
checking depended on discoverable runtime targets instead of the declared
callback contract. Transported inferred callbacks stopped at a separate
execution-contract capability boundary.

`testdata/sema/spawn_execution_requirements/valid/main.sec` contains the
positive regression. A temporary Go overlay disabling the new spawn dispatch
in `recordCallableInvocationRequirements` reproduces the old false diagnostic
at the callback invocation in ordinary main. The overlay does not modify the
checkout. The thread negative also checks a stronger declared callback type
whose concrete implementation needs no task, so known target bodies cannot
weaken the invocation contract.

## Expected behavior and scope

MD-138 § 8 and `rules/concurrency/cancellation.md` § 24A(10) check a spawned
callable against the child identity. Argument, receiver and capture preparation
remain in the creator. Missing static context proof is a compilation error,
not a creation failure variant. Owner: `frontend.cancellation-effect-v1`.

## Resolution

Retain declared or inferred spawn contracts through the mandatory contract
fixed point, excluding child requirements from creator inference. Validate each
spawn site against its kind, selected target proof and declared invocation
contract, independently of runtime target discovery. Ordinary root checking
continues for main/tests; task/thread child checking is now per spawn site.
Compiler-known calls used directly as children follow the same rule.

Source-backed tests cover task acceptance from ordinary main, eager/deferred
thread rejection of task requirements, valid thread/cancellable requirements,
creator-side argument failure, physical identity supported/unknown/unsupported
or absent, and process children without invented task/bootstrap contexts.
Process creation and independent mutex-guard transferability gaps retain their
existing capability boundaries. No runtime, handle type or ABI changes.

Mandatory checks run at every analysis depth, on Analyzer reuse, and for
unreachable spawn statements. CLI/LSP tests retain shared IDs/help; previous
root-oriented tests now expect the primary diagnostic at the spawn boundary
with the callee requirement as related information.
