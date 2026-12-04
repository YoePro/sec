# BUG-000071 — Join state leaks from a returning creation-error handler

## Status

Fixed 2026-12-04. Semantic analysis false positive; no normative decision was missing.

## Report

Sema rejects a valid successful creation continuation as an already joined
task. A preceding task is joined inside a thread-creation `Err` handler which
then returns. That handler cannot continue into the success path, where the
task still needs its own join. The handler's closed-resource state nevertheless
leaks into the continuation.

## Reproduction

Analyze `testdata/sema/join_returning_try_handler.sec`.
CLI reproduction:

```sh
go run ./cmd/compiler check testdata/sema/join_returning_try_handler.sec
```

Reconfirmed through the CLI on 2026-12-04: one semantic error at the join on
line 13, referring to the handler join on line 9; compiler exit status 3.
During the source-backed wait analysis work on 2026-12-04, `Analyzer.Analyze`
reported `task taskHandle was already joined` on the second join. The same
shape was reproduced after correcting independent reserved-name errors in
the initial fixture. Splitting the independent creation/join sequences into
separate functions avoids the false positive.

Expected: both the creation-failure exit and creation-success continuation
resolve each handle exactly once on their own path.

## Ownership

- `rules/concurrency/tasks.md` §17, §22: one-shot path-sensitive lifecycle.
- `rules/concurrency/threads.md` §34: thread join.
- `rules/errors/errorhandling.md` §§15,21–22: terminating try handlers and continuation.
- Governance: `concurrency.tasks-v2`, existing remaining item to complete
  path-sensitive task lifecycle analysis across every control-flow construct.

## Resolution

Handler analysis snapshots the incoming closed-resource map. A returning or
terminating handler restores that state after its cleanup and local diagnostics
have been recorded; a continuing handler retains its existing effects. This
also isolates returning sibling handlers and Option None handlers. The original
creation-failure fixture is now a valid Sema, compiler and LSP regression.

`internal/sema/try_handler_lifecycle_test.go` covers Task and Thread joins,
nested returns, panic termination, sibling Err handlers, Option recovery,
continuing handlers, repeated joins inside a handler, pre-existing join state
and unresolved success paths. The broader all-control-flow lifecycle Remaining
is still open; BUG-000072 records the separate unresolved-return false negative.
