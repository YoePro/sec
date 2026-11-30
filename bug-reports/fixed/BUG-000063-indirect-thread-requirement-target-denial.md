# BUG-000063 — Indirect thread contract bypassed target denial

## Status

Fixed 2026-11-30.

## Report and reproduction

`testdata/sema/execution_requirement_roots/physical/main.sec` invokes a
`fn() void require(thread)` parameter from ordinary entry. Its concrete
function has an empty body, so no `Thread.Current()` operation triggers the
existing capability check. Under a selected target explicitly denying physical
thread identity, Sema incorrectly accepted this program.

The pre-fix `TestExecutionRequirementRootThreadProof` failed with
`interactive unsupported []`: the expected mandatory diagnostic was absent.

## Expected behavior

Every invocation must satisfy its callable contract. Target denial must not
be bypassed by indirect calls or an empty body. Unknown language-only target
evidence remains unknown, consistent with direct `Thread.Current` analysis;
no host thread or logical task is fabricated.

## Scope

- Phase: Sema execution-root contract validation.
- Rules: `rules/concurrency/cancellation.md` §§24,24A(6),(9),
  `rules/platform/platform_model.md` §§9,23, MD-138 T22,T39,T45.
- Governance: `frontend.cancellation-effect-v1`.

## Resolution

Program, task, thread and test roots check physical-thread requirements against
the frozen selected-plan capability. Denial and foreign-plan facts produce
the registered physical-thread capability diagnostic. Indirect requirements
retain their introducing source location and target-specific correcting help.
Source-backed regressions cover three analysis depths, Analyzer reuse,
Supported/Unknown/Unsupported states, transport versus invocation, established
task calls, independently forbidden cancellation and CLI/LSP rejection parity.
