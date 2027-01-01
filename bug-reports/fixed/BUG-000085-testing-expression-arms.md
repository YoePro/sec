# BUG-000085 — Testing operations in direct match arms

## Status

Fixed 2027-01-01; reproduced and verified in the same checkout.

## Report

Claude reported that `Ok(_) => testing.Fail("message")` stops native lowering
with "unresolved function call", while a block around the same call works.
The ordinary expression call path handles only `testing.Run`, although Sema
has already resolved the other compiler-known operations and their terminal flow.

## Reproduction

```sh
SEC_MLIR_BIN="$PWD/build/sec-mlir/bin" go run -trimpath ./cmd/compiler test --json testdata/tooling/testing_expression_arms/expression_test.sec
```

The original minimal probe matched an ordinary Result and invoked Pass, Fail or
Skip directly as a statement-arm expression. Sema accepted it. Its initial result
had 3 selected tests,
0 passed/failed/skipped and 3 execution-unavailable, due to Semantic IR's
"unresolved function call" boundary. The native CLI returns 4.

## Expected and actual behavior

Pass, Fail and Skip terminate their current invocation with the ordinary cleanup
and outcome rules in testing.md §§ 12–14, 21 and 33.2. The direct expression
spelling must preserve the same resolved operation as a block statement. A
terminal arm in a value-producing match must not invent a value/merge argument.

## Scope

- Area: compiler testing operations and match arm lowering.
- Rules: rules/tooling/testing.md §§ 12–14, 21, 33; rules/control-flow/flowcontrol_match.md §§ 18–21.
- Governance: tooling.language-testing (existing TEST-000030).
- Phase: Semantic IR, followed by native harness conformance.
- No missing language decision or Sec library change required.

## Resolution

The ordinary call-expression path now dispatches Sema-resolved testing
operations through the same invocation/cleanup producer as statements.
`testing.Run` retains its existing value-producing path. No namespace or function
spelling is used as a substitute for the canonical operation fact.

The expanded regression also exposed rejection of terminal calls in value-match
arms: their `void` spelling incorrectly entered result-type inference. Sema now
uses the canonical arm flow to exclude noncontinuing arms; a continuing void arm
still fails. This join was extracted from analyzer.go into match_arm_result.go.
Semantic IR lowers terminal arms without a fabricated match merge argument.

Validation under MemoryMax=2G, MemorySwapMax=0, GOMAXPROCS=2 and
GOMEMLIMIT=384MiB:

- Sema matches/testing/boundaries/subtests/deferred-operation regressions passed
  (1.206s), including 32/64-bit and Interactive/Standard/Deep source checks and
  the invalid continuing-void arm.
- Corresponding Semantic IR regressions passed (1.512s); focused arm verification
  passed (0.064s).
- Native regression passed (13.280s): 11 selected invocations, 4 expected Passed,
  5 expected Failed and 2 expected Skipped, with no unavailable/execution-failed
  result. Verifies direct/value arms, normal value merge, monotonic prior failure,
  exactly-once deferred logs and a child exit that does not terminate its parent.
- Existing native harness/subtest/deferred-expectation regressions passed
  (82.447s); traceability passed (0.703s) and vet passed.

The failure/skip counts are deliberate fixture outcomes, not regressions or
incomplete execution. No Sec library source/test changed. Existing TEST-000030
receives verification evidence; no new governance obligation was invented and
Remaining/Partial counts do not decrease for this repair.
