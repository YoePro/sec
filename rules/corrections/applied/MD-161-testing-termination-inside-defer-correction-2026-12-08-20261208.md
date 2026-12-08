# MD-161 — Testing Termination Inside Defer

- **Status:** Owner-approved design correction; pending normative integration and implementation
- **Created:** 2026-12-08
- **Last updated:** 2026-12-08
- **Document revision:** 1.0
- **Sec language version:** 0.1 (also applicable to 0.1.1)
- **Decision:** MD-161, option A
- **Repository baseline reviewed:** `bba0a494a3af87c79e5e4038af0107d0371968d5`
- **Owning rulebooks:** `rules/tooling/testing.md`, `rules/control-flow/defer.md`
- **Implementation governance:** `governance/testing.yaml` (`tooling.language-testing`, LT-B3c; related LT-B3b)

## § 1. Purpose and scope

**§ 1(1)** Controlled test termination is invocation-level control flow, not a local exit from a deferred cleanup block. The ordinary restrictions on escaping an executing defer apply to testing operations as they do to `return` and error propagation.

**§ 1(2)** This correction resolves MD-161 by choosing option A. It rejects the alternative semantics under which a terminal testing operation would acquire a different meaning during cleanup. No new testing operation, runtime control-flow mechanism or syntax is introduced.

**§ 1(3)** This correction applies to test and subtest invocations. It preserves the independent invocation boundary of `testing.Run` and the existing restrictions on testing operations outside a valid test context.

## § 2. Normative restrictions

**§ 2(1)** A deferred block must not contain a testing operation that can perform controlled termination of the invocation to which the executing defer belongs. The following compiler-known operations are forbidden at that boundary, including every supported overload:

```text
testing.Pass
testing.Fail
testing.Skip
testing.Require
testing.RequireEqual
```

**§ 2(2)** The restriction is based on the resolved operation and its invocation target, not its spelling, arguments or the result of a condition. A statically true condition or equal pair of operands does not legalize `Require` or `RequireEqual` in such a defer. The ordinary semantic validation rules for active source apply; there is no exception for a branch proven unreachable at runtime.

**§ 2(3)** Nested ordinary statement blocks, branches, loops and block expressions do not create an exemption from § 2(1). A local result continuation in a block expression does not change the test invocation targeted by a terminal testing operation.

**§ 2(4)** A separately established legal invocation boundary is not the enclosing defer's invocation. In particular, a valid `testing.Run` child body, where otherwise permitted by existing rules, targets its own test invocation. A termination in the ordinary body of that child is not forbidden merely because an ancestor invocation is executing a defer. The child's own defers obey §§ 2(1)–2(3) with respect to the child. This clause does not newly authorize subtest creation during cleanup, testing operations in ordinary helper functions or lambdas, or any previously forbidden invocation form.

**§ 2(5)** The following examples are invalid, independently of native execution support:

```sec
test "terminal operations in cleanup" {
    defer {
        testing.Pass()
    }
}
```

```sec
test "fatal requirement in cleanup" {
    defer {
        testing.Require(true)
    }
}
```

## § 3. Non-terminal testing operations and outcomes

**§ 3(1)** The following operations remain legal in a defer belonging to a valid test or subtest context, subject to all their ordinary argument, equality and semantic rules:

```text
testing.Expect
testing.ExpectEqual
testing.Log
```

**§ 3(2)** These operations record into the test invocation whose defer is executing. A failed expectation records a failure and does not terminate the defer or change its cleanup continuation. Logging does not change the outcome.

**§ 3(3)** Failure is monotonic (`testing.md` §§ 9.5–9.6). A failure recorded during controlled cleanup makes the final invocation outcome Failed even if the body completed normally or requested Pass or Skip. An already recorded failure cannot be erased by a successful expectation or a log record. Existing handling of abnormal execution faults and unavailable execution is unchanged.

**§ 3(4)** The invocation's final controlled outcome must account for all ordinary deferred cleanup before it is published. A provisional success or skip must not be published as a final result while an applicable defer can still record a failure. The implementation must preserve ordinary source-ordered cleanup and exact-once destruction. This correction does not change panic semantics, cleanup scheduling or the treatment of non-local error propagation.

**§ 3(5)** A child invocation's final outcome is determined after its own cleanup. Existing parent-failure propagation under `testing.md` § 22.7 then applies; a child skip retains the existing meaning in § 22.8.

**§ 3(6)** Example of legal source semantics:

```sec
test "cleanup expectation" {
    defer {
        testing.ExpectEqual(1, 2)
        testing.Log("Cleanup continued")
    }
    testing.Pass()
}
```

The controlled outcome is Failed; the log is recorded and the remaining ordinary cleanup executes. This example specifies required semantics, not an assertion that the current native test backend can execute it.

## § 4. Diagnostics and implementation

**§ 4(1)** Sema must reject each forbidden operation occurrence with a mandatory semantic diagnostic, identifying the operation and its defer boundary. A suitable message is: `testing.Require cannot terminate a test invocation from its defer body`. A related source location may identify the enclosing defer. The diagnostic should explain that a non-terminal expectation can record a cleanup failure without terminating the invocation, where applicable.

**§ 4(2)** Allocate or reuse the appropriate stable semantic diagnostic through the central registry (`rules/tooling/diagnostics.md` §§ 5–6). Do not assign a duplicate or guessed numeric ID. This is a source-semantic violation (`S`), not a configuration error (`C`) or an ordinary test-failure event.

**§ 4(3)** The semantic check must run independently of Semantic IR construction, native execution availability and the selected testing provider. Invalid source must not be accepted by `sec check` in an applicable test compilation context and rejected only by lowering. IDE diagnostics use the same canonical rule.

**§ 4(4)** Preserve the defensive Semantic IR rejection of invalid terminal operations. Do not silently lower them as non-terminal records, synthesize a replacement result or re-enter cleanup. Use resolved testing-operation and invocation facts rather than a textual name check or a separate backend language rule.

**§ 4(5)** LT-B3b remains a separate implementation obligation. At the reviewed baseline, governance records that non-terminal operations inside defer are explicitly rejected by Semantic IR pending cleanup-aware failure-state transport and outcome calculation; the native testing track does not yet support the necessary defer lowering. Implementing § 4(1) closes the semantic gap of LT-B3c, but does not implement LT-B3b. No particular inner-function or post-cleanup dialect representation is selected by this correction.

## § 5. Normative integration and governance

**§ 5(1)** In `rules/tooling/testing.md`, append a new subsection 21.5, "Testing operations during deferred cleanup", containing or incorporating §§ 2–3. Add cross-references to 12, 13, 14, 17, 18.3 and 22 where necessary. Preserve all existing section identities. Extend the regression requirements in § 43 with the test intentions in § 6.

**§ 5(2)** In `rules/control-flow/defer.md`, extend § 34 with the prohibition in § 2 and the non-terminal recording semantics in § 3. Cross-reference § 16 and `testing.md` § 21.5. Do not alter the rules for a return from a separate function or lambda invocation or change the error-propagation rules in § 15.

**§ 5(3)** Update the affected diagnostic definitions, semantic checks and test traceability. Add the correction reference to `governance/testing.yaml`, `tooling.language-testing`. LT-B3c is no longer design-blocked when the correction is integrated; mark its implementation complete only after the actual Sema check and appropriate regression coverage exist. Retain the independent LT-B3b remaining work and its execution limitations until implemented and tested.

**§ 5(4)** Remove MD-161 from `missing-decisions.yaml` only after the owning rulebooks record the decision and affected governance is synchronized, as required by the registry's own purpose. Do not mark the entire testing harness complete on the basis of this correction.

## § 6. Required conformance and regression intentions

| ID | Case | Required result |
|---|---|---|
| T01 | `testing.Pass()` directly inside a test defer | Sema rejection. |
| T02 | `testing.Fail("cleanup failed")` directly inside a test defer | Sema rejection. |
| T03 | `testing.Skip("unavailable")` directly inside a test defer | Sema rejection. |
| T04 | `testing.Require(false)` in a defer | Sema rejection. |
| T05 | `testing.Require(true)` in a defer | Sema rejection, not optimized into legality. |
| T06 | `testing.RequireEqual(1, 2)` in a defer | Sema rejection. |
| T07 | `testing.RequireEqual(1, 1)` in a defer | Sema rejection. |
| T08 | Fatal requirement with optional message in a defer | Same rejection as message-free overload. |
| T09 | Terminal operation nested in a conditional or loop in a defer | Sema rejection. |
| T10 | Terminal operation in an active-source, runtime-unreachable branch of a defer | Sema rejection. |
| T11 | Terminal operation in a block expression nested in a defer (0.1.1) | Sema rejection; block result does not change target. |
| T12 | Each of the five forbidden operations in a subtest's own defer | Sema rejection. |
| T13 | Otherwise legal termination in a separately established child invocation | Ordinary child-local termination semantics; no false enclosing-defer rejection. |
| T14 | Ordinary function or lambda return targeting its own invocation when called from defer | Existing legal return semantics unchanged. |
| T15 | `Expect`, `ExpectEqual` and `Log` with legal arguments in test defer | Sema acceptance; execution according to §§ 3(1)–3(2) when supported. |
| T16 | Failed cleanup expectation after normal completion | Final Failed outcome. |
| T17 | Failed cleanup expectation after `Pass` | Final Failed outcome. |
| T18 | Failed cleanup expectation after `Skip` | Final Failed outcome. |
| T19 | Failed cleanup expectation followed by log and another registered defer | Failure recorded; log and remaining ordinary cleanup execute once in canonical order. |
| T20 | Successful cleanup expectations and logs after an earlier failure | Failure preserved. |
| T21 | Child fails solely because of its own deferred expectation | Child Failed; parent failure propagated under § 22.7. |
| T22 | Cleanup expectation with side-effecting equality operands | Each operand evaluated exactly once in ordinary order; failure records evaluated values. |
| T23 | Invalid terminal operation with native execution unavailable | Same mandatory semantic diagnostic; no backend-only acceptance. |
| T24 | Legal terminal operation outside defer in a test or child body | Existing termination, cleanup and outcome semantics unchanged. |
| T25 | Invalid equality arguments to a non-terminal cleanup expectation | Existing semantic equality validation applies. |

Execution cases requiring LT-B3b are required test intentions, not claims of currently passing execution tests. Record them as open coverage under the appropriate governance entry until the native path can execute the required cleanup semantics. The conditional child-invocation case T13 must not be interpreted as introducing a new permission to create subtests during cleanup.

## Integration clarifications

The owner selected option A after discussion of the ordinary defer boundary and equal treatment of root tests and subtests. The following details are derived from that choice and the existing rulebooks rather than additional independent language features: unconditional semantic rejection of fatal-requirement forms, target-aware treatment of separately established invocations, monotonic cleanup failure and the separation between LT-B3b and LT-B3c. The new subsection number 21.5 and diagnostic allocation procedure are integration choices; existing identifiers remain stable. No repository files or compiler implementation have been modified by this correction.
