# Structured compiler oracles and mutation review

Authority: `rules/compiler/compiler_testing.md` §§7,20–22,30–36,53–54,56–58.
These are compiler verification helpers, independent of the source-language
`sec test` harness and its remaining runtime/lowering work.

## Typed facts

`CheckFacts[T]` accepts independently authored `FactExpectation[T]` values.
Select canonical fields directly from Semantic IR, using a local typed projection
when only part of a larger record is relevant. Never build expected values from
the module under test or parse its human-readable dump to recover facts.

`FactsExactly` compares a closed multiset; `FactsContain` requires a multiset and/or
excludes facts while allowing unrelated facts. Duplicates count. Order *inside*
a fact, for example a projection path or ordered generic argument list, is
significant. The order of the selected fact collection is not. For a meaningful
ordered sequence, wrap the whole sequence as one typed fact. Empty closed sets
can prove absence. Empty open expectations, contradictory required/forbidden
facts and unknown modes are errors.

Self-tests deliberately remove, add, duplicate and reorder facts. Semantic IR
checkpoint tests use independent ownership/transfer/replacement identities,
cleanup registrations, Place roots, reference provenance, static availability,
callable effects, source locations and generic specialization facts. Verification
and serialization remain separate gates; a matching selected projection does not
certify any unselected field or physical target representation.

## Verifier fuzzing

The Semantic IR package supplies three independently replayable Go fuzz targets:

| Target | Input and oracle |
| --- | --- |
| `FuzzSemanticVerifierInvariant` | Bounded valid controls with varying constants/graph size; one named schema, type, terminator, CFG, SSA, operation, specialization, availability or cleanup invariant is broken. Verify must reject the named invariant and Serialize must publish no bytes. |
| `FuzzSemanticIRAdmission` | Serialized inputs up to 64 KiB; failed admission publishes no module. Accepted inputs verify and have a stable verified serialization round trip. |
| `FuzzSecMLIRVerifierInvariant` | An explicitly configured real Sec MLIR verifier accepts a concrete integer control before a result-type or SSA-use mutation is rejected for its named invariant. Each subprocess has a five-second deadline. |

Every seed runs during ordinary `go test`. Native seeds skip explicitly when
`SEC_MLIR_BIN` is absent; this is not native verification evidence. Invalid or
broken explicitly configured tools fail. The existing native verifier oracle
rejects crashes, timeouts, truncated output and unrelated diagnostics.

Example bounded campaigns, from the checkout root:

```sh
go test ./internal/ir/semantic -run '^$' \
  -fuzz '^FuzzSemanticVerifierInvariant$' -fuzztime=10s -parallel=2 -timeout=40s
go test ./internal/ir/semantic -run '^$' \
  -fuzz '^FuzzSemanticIRAdmission$' -fuzztime=10s -parallel=2 -timeout=40s
SEC_MLIR_BIN="$PWD/build/sec-mlir/bin" go test ./internal/ir/semantic -run '^$' \
  -fuzz '^FuzzSecMLIRVerifierInvariant$' -fuzztime=10s -parallel=2 -timeout=40s
```

Go saves concrete failing inputs under the target's `testdata/fuzz/<target>`
corpus and prints an exact replay command. Preserve those inputs and the exact
command/tool/plan identity. Reduce without changing the failure predicate and
promote reproducible compiler defects to ordinary curated regression tests.
These bounded campaigns neither finish fuzz exploration nor establish target
ABI/capability support. Source fuzzing retains its separate governance point.

## Mutation outcome and survivor review

Producers submit `MutationResult` records with stable mutant identity, owning
contract, concrete run identity and evidence. A killed observation requires a
passing baseline and the relevant failed assertion. The producer must establish
that baseline and mutant used the intended configuration, plan and tests; the
review helper validates the record, not the truth of an arbitrary evidence string.

`AuditMutationResults` returns an identity-sorted detached ledger with separate
killed, survived, equivalent, unbuildable, timed-out and infrastructure-failure
counts. It does not compute a score. A green mutant stays survived until reviewed;
no automatic equivalence inference exists. Equivalence/irrelevance requires a
reviewer and explicit evidence. A non-equivalent survivor requires a tracked gap
reference. The original observed outcome remains visible after review.

`RequireMutationReview` rejects malformed/empty/duplicate records, missing reviews
and inconclusive operational outcomes. An explicitly tracked survivor gap satisfies
the review requirement while remaining visible in `TrackedGaps` and the ledger;
review completion is not feature conformance or proof that the gap was fixed.
The oracle-fault test runs a deliberately weakened fact-check adapter and checks
that its failed contract is killed, while an identity mutant survives and requires
review. This is consumer acceptance evidence, not completion of the separately
tracked campaigns for every soundness-critical compiler subsystem.

These contracts are in-memory Go test infrastructure. No persistent metadata
schema, automatic source mutation runner or Sec source testing API is introduced.

## Retry, intermittent failure and quarantine

`ClassifyCompilerCase` classifies compiler-test attempts under one stable case and
invocation identity. The producer's invocation identity must cover the concrete
fixture, oracle, compiler/tool configuration, selected plan and declared test
inputs. Attempts cannot be pooled across differing identities; contiguous attempt
numbers retain the original run. Each record keeps its canonical observed-result
identity and concrete evidence/replay reference. These are in-memory contracts,
not a persistent metadata schema or source-language testing outcome type.

| Observation | Classification |
| --- | --- |
| All attempts pass with the same canonical result | Passed |
| All fail with the same canonical result | Failed; not a proof of future determinism |
| Outcomes or canonical results differ | Intermittent; the original failure remains visible |
| Missing declared prerequisite | Skipped; not passing evidence |
| Uniform timeout or infrastructure fault | Separate timed-out/infrastructure-failure classification |
| Explicit quarantine with reason, responsible owner and tracking reference | Quarantined; observed result retained separately, never passing evidence |

A quarantine can hold an applicable case without running it; its observed status
is then not-executed. Quarantine cannot be substituted for an inapplicable skip.
`RequireCompilerCasePass` always reclassifies the original history and admits only
ordinary passing evidence. Later successes, a forged report, timeout or quarantine
cannot erase an earlier failure. Detached reports retain every attempt, the first
failure index and quarantine provenance. Histories are bounded to 4096 attempts.

The caller owns retry scheduling, subprocess deadlines, concrete artifacts and
truthful canonical identities. The classifier does not launch a new execution
path or alter the source `sec test` runner. The real-process acceptance test runs
the exact same bounded verifier invocation three times against a deliberately
stateful fixture, observes failure/pass/pass, and requires intermittent rejection
while retaining the first diagnostic. Table-driven tests additionally cover
pass/fail order, canonical-result drift, skip, quarantine with/without execution,
operational failures, malformed records and plan/input mismatches.

## Required compiler implementation path

`ImplementationPathExpectation` is in-memory compiler-test metadata declaring an
exact required path, ordered completed checkpoints, explicitly forbidden paths
and an optional strict no-fallback requirement. `CheckImplementationPath` consumes
actual observed execution events, independently of the test's semantic/output
oracle. An old path's successful artifact, an empty trace, an attempted-only or
failed checkpoint, missing checkpoints or inverted prerequisites cannot certify
the replacement path. Unknown status values and contradictory metadata fail.
With no fallback required, an alternative path or explicit fallback event fails
even if all required checkpoints also completed.

The event producer owns observation of actual tool/pass execution. It must not
populate evidence merely because the expectation requests a route. The contract
allows auxiliary explicitly non-forbidden routes only when no-fallback is disabled;
this is test infrastructure for migration verification, not an additional Sec
backend or permission for compiler fallback. Stage evidence alone does not prove
Sec behavior or artifact correctness. Tool-location search within the same route
is a separate toolchain provenance concern, not itself another implementation path.

`TestCompilerRequiredImplementationPath` wraps the explicitly selected real
`sec-mlir-opt` and records success only after the actual `--sec-lower-to-llvm`
invocation completes. It builds and executes the existing native add fixture and
independently requires exit 5. A second case deliberately fails that required
invocation: the CLI must reject the build and produce no program. Removing/bypassing
the wrapper or substituting a legacy-only route cannot provide the required
completion event. The transport uses test-owned shell-quoted paths and forwards
argv intact; it does not parse source or trust generated output as path proof.

```sh
go test ./internal/testsupport -count=1 -timeout=60s
SEC_MLIR_BIN="$PWD/build/sec-mlir/bin" go test ./cmd/compiler \
  -run '^TestCompilerRequiredImplementationPath$' -count=1 -timeout=90s
```

The real-driver test requires an explicit `SEC_MLIR_BIN` and clang; missing optional
native prerequisites are skips, never native conformance. Its wrapper transport
is POSIX and explicitly skips Windows. Unit acceptance/fault cases for the path
contract run independently of external tools. No persistent metadata schema or
canonical compiler harness runner is claimed by this point.
