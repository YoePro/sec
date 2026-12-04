# BUG-000072 — Returning try handler can abandon a live task

## Status

Fixed 2026-12-04. Semantic analysis now rejects the unresolved lifecycle obligation.

## Report

An Err handler returns while an earlier owning task remains unjoined and
undetached. The success continuation joins that task, but cannot resolve the
obligation of the separate returning failure path.

## Reproduction

```sh
go run ./cmd/compiler check testdata/sema/join_unresolved_returning_handler_invalid.sec
```

Before the fix, Sema accepted a return abandoning the task. Expected: diagnose
the unresolved ownership obligation on this exit. Found while testing BUG-000071; a matching negative control failed
both before and after the closed-resource restoration fix. This report does
not request reverting that fix or reintroducing its false positive.

## Scope

- Phase: semantic analysis.
- Rules: `rules/concurrency/tasks.md` §§17,22; `rules/errors/errorhandling.md` §§15,21.
- Governance: `concurrency.tasks-v2`, existing all-control-flow path-sensitive
  lifecycle Remaining. No new normative decision is required.

## Resolution

The shared exit check now includes direct Task/Thread owners, not just their
creation Results. It runs after return-value ownership transfer and includes
explicit returns, invocation fallthrough and implicit failure propagation.
Pending failure snapshots retain the separate path's obligation even if the
success continuation later joins the handle. Diagnostics use mandatory S1280,
the owning binding's source range and concrete lifecycle guidance, with one
primary error per binding across repeated exit checks.

Regression coverage includes Result and Option returning handlers, ordinary
conditional returns, task and thread owners, implicit propagation, legal return
transfer, borrowed parameters, nested-callable isolation and BUG-000071's valid
creation-failure cleanup. Compiler JSON and LSP share S1280; invalid ownership
prevents IR artifact emission. Existing valid tests now clean up earlier child
owners on later creation failure rather than relying on the old omission.

The broader all-control-flow task lifecycle Remaining stays open; this fix does
not complete conditional-move, loop or executable runtime ownership semantics.
