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

## Regression provenance and faithful reduction

`Regression` retains a stable case ID, tracking reference, original and permanent
input identities, exact failure predicate, configuration/plan/replay, current
canonical oracle and fix evidence. Practical pre-fix evidence is preserved; if
it cannot be obtained, its absence needs an explicit reason. Historical output
never replaces the current owning rule. These are in-memory harness contracts,
not a new persistent schema or Sec source test numbering scheme.

`ReduceRegression` deterministically removes contiguous line groups within an
explicit attempt budget. The observer must still report the same phase, contract
and invariant. Parser errors, crashes and other invariants do not qualify merely
because the process failed. Observer errors/cancellation abort without a verified
result. The original and callback buffers are isolated; the original artifact is
never overwritten. A budget-exhausted result retains the last proven candidate
and reports incomplete minimization. Perfect minimality is not promised.

The actual BUG-000070 parser/Sema regression uses this machinery and its ordinary
positive/negative lifetime assertions. Its pre-fix hook-disable evidence remains
in the fixed bug report. Reduction candidates run through the real parser and
Sema; unrelated failures are excluded. `AuditRegressionRetirement` requires a
reason/review and exposes obligations that have no remaining replacement case.
Producers must supply real remaining case identities and track reported gaps;
the helper cannot certify the truth of a supplied evidence reference.

## Distinct corpus roles and promotion

`CorpusCatalog` installs and returns detached, stable-ID-sorted inventories for
conformance, regression, generated/property, exploration and external inputs.
`Select` can run regressions independently while the same stable case remains in
its ordinary conformance suite. Exploration membership supplies no normative
oracle. `Promote` requires a demonstrated failure, retained artifact, original
input identity and a separate permanent fixture with current oracle/provenance.
It preserves the exploration entry; later seed pruning cannot delete that curated
case. Generated inputs need not each become permanent files. No fuzz campaign or
source-language fuzz facility is added.

External cases additionally require origin, content pin, license and storage
policy references. The pin uses SHA-256 in this helper; `CheckExternalCorpusContent`
checks the actual imported bytes. An intentionally moving external input has an
explicit probe role and cannot be admitted as reproducible conformance/regression.
External expected behavior remains subordinate to the Sec oracle. Licensing and
storage approval come from the producer, never from the existence of a digest.

## External infrastructure identity and drift

`CaptureExternalTool` queries an explicitly selected executable under a deadline,
records successful bounded version output and hashes the executable bytes before
and after capture. Missing, empty, failed, excessive or timed-out queries publish
no positive record. Logical tool identities are independent of install paths.
Categories cover LLVM, link drivers, debuggers, emulators/simulators, hardware
probes, execution providers, sanitizers and analysis tools. Capture is provenance,
not proof that any target capability is present.

`CheckExternalTools` compares exact tool/version/content identities independent
of order and location. Added, removed, replaced or rebuilt tools are explicit
drift even if version text is unchanged. `CheckExternalVersionMatrix` requires
intentional variation to have an `external-version/<tool ID>` dimension whose
value is the executable SHA-256; conflicting version records for identical
executable bytes fail. This checks concrete matrix records, not expansion of the
separately tracked full matrix engine.

The existing native float fixture helper captures the selected Sec MLIR driver,
MLIR translator, LLVM object compiler and clang link driver before and after real
lowering/linking/execution. Its independent runtime oracle still checks the
program's exit result. Optional missing native prerequisites skip explicitly;
configured broken tools fail. Evidence contains full version records in memory;
logs print logical IDs and digests, avoiding tool installation paths. This does
not inventory transitive dependencies hidden inside an opaque external driver;
producers that depend materially on those must supply additional evidence.

## Shared compiler-case harness and persistent metadata

`CompilerSuite` is the shared case/oracle/matrix model. `RunCompilerSuite` reads
exact fixture bytes from a caller-owned filesystem, selects stable semantic case
IDs independently and executes only ready matrix cells. The observer receives
concrete source and configuration, never the expected facts. Observations must
explicitly complete; failures, panics, deadline expiry and missing inputs cannot
satisfy an empty oracle. Observers own actual compiler/subprocess execution and
must honor their context. The harness does not add a compiler backend or execute
source-language `sec test` declarations.

Independently authored `CompilerFact` projections cover registered diagnostic IDs,
proof classifications, named invariants and scalar values. `exactly` compares a
closed multiset; `contain` supports required and/or forbidden facts. Duplicates
matter. Exact empty sets explicitly test absence. Unknown kinds/diagnostic IDs,
contradictions and vacuous open expectations fail before execution. Existing typed
`CheckFacts[T]` remains available for richer projections such as Place paths.

`RequireCompilerSuitePass` recomputes the required selection from the authoritative
suite and checks every observed cell, completion, fact assertion and required
artifact. Missing cells, duplicates, forged pass labels, blocked/omitted cells,
wrong configuration and missing artifacts cannot certify the suite. Non-applicable
cells remain visible and do not provide positive passing evidence. Scheduling and
feature-closure decisions retain their separate governance owners.

Failures retain detached concrete source, actual facts and bounded observer
artifacts. `WriteCompilerFailureArtifacts` publishes these in a fresh directory
under a caller-owned output root. It never overwrites an earlier failure and rolls
back partial publication. Producers choose retention and privacy policy; no files
are written into the source fixture tree. Metadata errors are infrastructure errors,
not ordinary expected compiler rejections.

The persistent format is JSON schema `sec.compiler-tests/v1`, decoded by
`DecodeCompilerSuite` and written deterministically by `EncodeCompilerSuite`.
Root keys are `schema` and `cases`; cases require `id`, `fixture`, `contract`,
`expect` and `matrix`, with optional required `artifacts` names, sidecar `markers`
and independent golden `artifact_sha256` content identities. Expectations require
`mode`, `required` and `forbidden`; each fact requires `kind` and `value`. Fixture
paths are relative to the supplied filesystem. Exact tag spelling is enforced at
every level; unknown fields/versions, missing required fields, duplicate keys
(including escaped aliases), null values, trailing input and malformed UTF-8 fail
without a partial suite. There is no permissive old-format fallback. A future
format change must explicitly migrate old assertions rather than ignore them.

The real `TestReferenceStoreLifetimes` consumes
`testdata/compiler_testing/reference_stores.json` and the existing valid/invalid
Sec fixtures. Its separately authored oracle requires exactly eleven S1129s for
the invalid case and no diagnostics for the valid case, across Interactive,
Standard and Deep. The observer additionally checks canonical proof/help/origin
facts. Removing diagnostics or introducing cascades makes this ordinary regression
fail; it does not regenerate the oracle from the compiler under test.

## Contract-driven matrix expansion

`ExpandCompilerMatrix` expands only the dimensions named by each explicit owning
obligation, over complete producer-supplied plan identities. It never invents
Target/Variant/ABI combinations or copies host facts into a target-independent
frontend case. Relevant optimization, debug, implementation-path, capability,
pointer-width, endianness, atomic-width, alignment, analysis-depth and external
version classes remain inspectable. Distinct relevant value combinations expand;
unrelated dimensions are absent. Overlapping obligations share a concrete cell
while retaining each reason. IDs and output ordering ignore map/input ordering.

Plans provide immutable logical ID, Target, Variant, ABI, explicit capability
truth values and relevant fixed facts. A missing capability fact is unknown,
not unsupported. `execute` cells require supported prerequisites;
`reject-unavailable` cells require explicitly unsupported capabilities and retain
the independently authored rejection oracle. Missing facts are blocked, explicit
plan-filter exclusions or inapplicable capabilities carry their reason, and no
such state becomes passing evidence. A requested pointer width or endianness
that differs from a known plan fact is excluded; missing fixed facts block it.

Mode dimensions describe configuration the observer must actually apply. The
observer remains responsible for proving the actual implementation path with
`CheckImplementationPath` where relevant; declaring a path value is no execution
proof. Similarly, plan metadata comes from the real plan producer, not a harness
claim of native target capability. Human/machine tooling can inspect `MatrixCell`
records directly or marshal their typed JSON representation.

Limits are explicit infrastructure admission limits, not Sec language rules:
metadata/source inputs at most 1 MiB, nesting at most 32, 1024 semantic cases,
128 plans/obligations per case, 12 relevant mode dimensions, 32 values per
mode and 4096 concrete obligation cells. Excess work fails rather than silently
truncating required coverage. Observer facts are capped at 4096 and artifacts at
16 payloads of 64 KiB each. A suite needing more must be deliberately partitioned;
feature-specific native conformance campaigns and authoring a complete inventory
of sufficient normative obligations remain separate from this expansion service.


## Obligation-to-execution evidence graph

`AuditCompilerEvidence` binds canonical obligation IDs, owning integration IDs and
rule references to case/requirement pairs. It expands the actual required cells
from the suite instead of accepting a raw passing-test count. Many-to-many
relationships are explicit: one case can serve several obligations and one
obligation can require several positive/negative/boundary cases and matrix cells.
The typed report has JSON field names for inspection; it is not a persistent
cross-version execution-admission format or an automatic governance updater.

Each concrete cell retains its complete retry history. Passing records are
rechecked against the original independent oracle and artifact requirements;
changed source inputs cannot be pooled into one invocation. Retry classification
preserves first failure and intermittent results. Quarantine remains non-passing.
Unknown cases/cells/requirements, duplicate histories/bindings, false pass labels
and malformed observations abort without a partially positive graph. Missing
executions appear as not-run, unavailable facts as blocked, and explicit
non-applicability retains its reason. An obligation needs passing evidence and
no required non-passing gaps; an entirely non-applicable set is insufficient.

Graph installation and reports are deterministic and detached. Retiring a case
or narrowing its matrix causes existing bindings to fail or expose missing
coverage, rather than inheriting an old pass. Authors still own completeness and
sufficiency of the declared normative requirements. This graph closes the shared
traceability machinery, not every feature's conformance inventory. Admission is
bounded to 1024 obligations, 4096 bindings per obligation, 16384 concrete cells
and 4096 attempts per history; excess work fails rather than truncates.

The ordinary reference-store Sema regression now uses the graph: the real
`frontend.destruction` lifetime obligation binds both valid/invalid cases and all
three mandatory analysis-depth cells. Twelve actual observations from two
seeded repetitions supply six distinct required cells, not twelve independent
normative obligations.

## Isolated scheduling, resources and replay

`PlanCompilerSchedule` declares shard count/index, repeat count, random-order
mode, effective seed, environment and per-case resource identities. Stable case
IDs determine shard membership independently of input order, seed and worker.
A deterministic hash permutation gives reproducible randomized order without
ambient random state. Repetition and shard information are provenance, not new
semantic case identities. Empty shards are legitimate scheduling results and
never by themselves imply passing feature evidence.

`RunIsolatedCompilerSuite` creates fresh per-repeat and per-matrix-cell output
folders under an explicit caller-owned root. Every cell receives a concrete
`input.fixture` copy, declared environment, normalized temporary directory,
seed and repeat number. Source bytes and results remain captured by the common
harness. `CompilerCommand` uses only an already resolved absolute executable,
the cell directory and its declared environment; it never mutates global cwd or
environment or implicitly inherits locale/configuration variables. Locale defaults
to C unless explicitly declared. Producers must use the invocation configuration
and honor its context; the harness cannot sandbox arbitrary callback code.

Named kernel-backed resource locks coordinate goroutines, workers and processes
sharing the explicitly selected lock root. Resources are acquired in sorted order
and released on failure/exit, avoiding global serialization of unrelated cases.
The kernel releases locks when a process dies; an existing lock file is not stale
ownership. Retention and creation of work/lock roots belong to the caller. The
roots are local configuration and output paths are omitted from serialized run
records. Scheduling is bounded to 1024 shards, 128 repetitions, 4096 scheduled
jobs and 16 declared resources per case.

Acceptance includes a real subprocess with an intentionally polluted parent
environment: only declared variables reach it, cwd/temp storage stay isolated,
and each repeat writes its own output. A separate process first observes the
parent's actual shared-resource lock, then acquires it after an explicit release;
unrelated resources remain available. Channels/pipes and real locks coordinate
these tests rather than wall-clock sleeps. The real Sema adopter also runs under
seed 117, shuffled case order and separate output folders for both repetitions.

## Fail-closed harness self-tests

Direct self-tests cover strict expectation decoding, Exact/Require/Forbid and
multiplicity, unknown identities, matrix selection/permutation and fixed-plan
facts, unexecuted/blocked/failed/skip/quarantine/intermittent classification,
deadlines before and after observation, observer faults, path bypass, pinned
artifact drift, required-artifact absence and transactional failure publication.
Deliberately wrong expected/actual pairs must be detected, independently of
producer-supplied passed labels. Separate existing suites cover verifier process
crash/timeout/launch faults and mutation-result classification; this does not
claim the separately tracked full semantic fault-injection/mutation campaigns.

Sidecar `CompilerSourceMarker` metadata selects a specified one-based occurrence
of exact source text. `ResolveCompilerMarker` resolves original UTF-8 bytes to
half-open byte/scalar spans without rewriting the compiler input. Missing markers,
invalid occurrences/UTF-8 and split CRLF boundaries fail explicitly. Independently
written coordinates in `locations.txt` exercise Unicode, LF, CRLF and bare CR.
Observers receive resolved spans; invalid anchors fail before execution, and a
claimed pass is rechecked against its retained concrete source.

Golden artifacts use independently authored SHA-256 content identities in case
metadata. The actual artifact must exist and match those bytes' identity; its
name, completion status or passed label is insufficient. The test corpus is never
rewritten to bless observed output. Self-tests deliberately replace, omit and
mislabel artifacts, then inspect the retained failure payloads and rerun the
canonical pass gate to prove those faults cannot become passing evidence.

## Verified generated programs and metamorphic variants

`GenerateIntegerCases(seed, count)` produces a bounded concrete corpus (1–64
cases), with stable `integer-v1/<seed>/<index>` identities. Requesting the same
seed and `index+1` cases replays a selected case. This is ordinary deterministic
compiler testing, not a fuzz campaign. Failure output includes the concrete source.

The supported grammar is pure `int32` literals, two parameter slots and binary
`+`, `-`, `*`, with no calls/effects inside the expression, no mixed types,
allocation or floating point. Inputs are explicit. A separate `math/big` evaluator
checks the tree structure and every intermediate against signed 32-bit bounds,
including subexpressions whose overflow would later cancel. The proof applies to
the emitted concrete invocation, not every possible call to its function. Unknown
operations, missing/extra children, cycles and depth/node-budget exhaustion reject
before transformation or printing. Bounded generation failure returns no corpus.

`Variants()` produces the original, commuted addition/multiplication, addition of
zero and parameter-renamed source. Commutation never touches subtraction and
cannot reorder effects because none are admitted. Adding zero preserves the full
int32 range. Renaming addresses parameter slots in a closed function with no other
bindings, so capture/shadowing is excluded by construction. Every transformed tree
is independently checked again, including its intermediate bounds and expected
answer. Expected output is calculated before compilation; compiler output is never
used as the oracle or to approve a transformation.

`TestGeneratedMetamorphicPrograms` compiles and executes all four variants of five
cases covering negative, zero and positive inputs, using the canonical `sec build`
track. Each program checks its actual result against the independent exact answer.
A deliberately inverted result guard must instead exit 1, proving that successful
builds and mutual agreement cannot silently become passing semantic evidence.
Build and execution have explicit deadlines and isolated temporary source/artifact
paths. Missing optional native tools cause an explicit skip; broken configured tools,
build failures, signals, timeouts and wrong answers fail. This representative domain
does not certify unrelated language features or every target/optimization class.

```sh
go test ./internal/testsupport -run TestGeneratedInteger -count=1
SEC_MLIR_BIN="$PWD/build/sec-mlir/bin" go test ./cmd/compiler \
  -run TestGeneratedMetamorphicPrograms -count=1 -timeout=180s
```

## CompilationPlan isolation evidence

`cmd/compiler/plan_isolation_test.go` supplies interacting-plan regressions under
`testing.compiler-verification-v1.plan-isolation` (compiler_testing.md § 49):

- A single real layout cache is shared across Linux AMD64, Windows AMD64, Linux
  ARM64 and Linux ARMv7, then earlier plans are revisited. Each answer must match
  a cold resolver and independent 32/64-bit word and LP64/LLP64 size expectations.
  Different plans must miss; an exact repeated plan must reuse. Registry-selected
  ABI, OS and hosted-profile facts are checked explicitly against the test table.
- Identical source is reanalyzed in one process under alternating Linux/Windows
  plans. `3000000000` fits Linux `c::long` but must overflow Windows `c::long` at
  the same source location; intervening successful plans cannot change the error.
- One project invocation builds two concrete Variants with real lowering and
  linking. Both executables observe build 11, their retained LLVM artifacts have
  distinct identities, and intervening ARM64/AMD64/ARM64 LLVM emissions carry the
  exact selected triple without changing either Variant artifact. Rebuilding the
  project produces build 12 in both executables and refreshed artifacts. The
  manifest counter remains scoped to the logical Target, not each Variant or
  cross-emission command.
- ARM64 object/LLVM emission does not authorize native linking: the registered
  unsupported link request must fail ordinarily for its named target/capability,
  publish no host/fallback executable and preserve the existing Variant outputs.

The native portion explicitly requires Linux AMD64, clang and configured
`SEC_MLIR_BIN`; skips are not native or cross-execution conformance. Cross artifacts
are inspected, never executed on the host. Builds have 30-second deadlines and
programs five seconds, with a temporary project and separate output paths. The
canonical-path integration test additionally observes the real lowering driver and
checks that failure cannot route through a fallback. These tests cover existing
layout caching; they do not claim a persistent compiled-artifact cache exists.

```sh
SEC_MLIR_BIN="$PWD/build/sec-mlir/bin" go test ./cmd/compiler \
  -run 'TestCompilerPlanIsolation|TestCompilerRequiredImplementationPath' \
  -count=1 -timeout=90s
```

## Deterministic fault injection

`RunFaultInjection` implements compiler_testing.md §§26,53–54 for test adapters.
It first runs a fresh control and checks an independently authored structured
oracle. A `FaultPlan` selects a domain, an adapter-owned site and its one-based
occurrence. The control must actually reach that occurrence. The second run must
reproduce the exact hook prefix up to the injection; only then does `Check`
return `*InjectedFault`, exactly once. Failure-path cleanup may have a different
trace after that point. Each run has a separate controller; no global flags,
random host failures or source-language hooks are used.

Domains are allocation, process, ipc, io, resource, mapping, peer and other.
A hook name identifies an operation, not a program location or a new language
rule. The adapter translates the typed injected error into the failure result of
that operation. It must reset its state between runs, honor the supplied context,
join workers before returning, and establish deterministic ordering for hooks
from concurrent workers. The controller does not change scheduler semantics or
turn an unsupported runtime facility into an implemented one.

The observer receives no expected facts. It returns a completed
`CompilerObservation`; its ordinary error channel is reserved for infrastructure
failure. Expected operation failures are projected into explicit facts, including
the outcome, state left after rollback and cleanup counts/order where relevant.
Control and injected expectations use the shared `FactExpectation[CompilerFact]`
oracle and must contain required facts. Their slices are snapshotted before
execution. Merely returning from an operation or recording that the injector
fired is not a semantic oracle. Correct injection plus wrong rollback facts must
fail, including when both runs incorrectly agree.

Unknown domains, malformed sites/occurrences, invalid or contradictory facts,
missed injection, control-prefix drift, ignored invalid hooks, incomplete runs,
panics and cancellation fail closed. Hook traces are bounded to 4096 visits;
selected occurrences and facts are bounded too. Actual facts and traces are
returned as detached evidence, including available observations on failure.
Completed controllers cannot be reused. Context deadlines remain the observer's
subprocess responsibility; the runner never abandons a still-running callback.

`fault_injection_test.go` verifies all adapter domains, the second occurrence
amid unrelated hooks, single-shot delivery, independent parallel cases, bounded
traces, wrong oracles and broken observers. `internal/linking/` additionally
exercises the real `RunDriver` transaction using an actual subprocess test
double: selected launch failure or partial-output refusal must preserve previous
artifact bytes and remove staging files. The ordinary control must publish new
bytes. A deliberately incorrect rollback oracle must be rejected. These are
shared-infrastructure and linker-boundary tests; they do not certify native Sec
allocation, IPC or resource behavior without corresponding feature adapters.

```sh
go test ./internal/testsupport ./internal/linking -count=1
go test -race ./internal/testsupport ./internal/linking \
  -run 'Test(FaultInjection|LinkPublicationFaultInjection)' -count=1
```

## Inspectable matrix selection and execution

`PlanCompilerSelection(suite, selectedCaseIDs)` is the shared case-selection
boundary for compiler_testing.md §§44–54. It reuses `ExpandCompilerMatrix` and
validates the whole suite, including excluded cases, before returning a bounded,
detached plan. Both `RunCompilerSuite` and `RequireCompilerSuitePass` use this
same authority; preview, execution and pass validation do not maintain separate
case-selection models.

The returned output schema is `sec.compiler-test-selection/v1`. `json.Marshal`
exposes the complete plan, and `plan.String()` renders its human view. Both show
selected and excluded case identities, fixture and owning contract, exact plan,
Target/Variant/ABI, required implementation path and other relevant dimensions,
capability prerequisites, obligations and selection/exclusion reasons. Case and
cell ordering is stable under metadata and map permutation. Only the dimensions
chosen by the owning obligation are expanded; no arbitrary global Cartesian
product or host capability inference is added. A whole plan may contain at most
16384 concrete cells; exceeding the limit fails without publishing a partial
plan or dropping required work.

A case excluded by explicit case selection retains its required matrix cells.
This exclusion is scheduling metadata, not proof that its obligations became
not-applicable. Likewise a ready cell is only a candidate for execution. The
existing evidence graph retains not-run, blocked, not-applicable, failed, passed,
intermittent and quarantined outcomes; missing, blocked or quarantined required
executions cannot close an obligation. Selection output is not an executable
certificate, a persistent cache or another source of target semantics.

`TestCompilerMatrixSelectionConformance` connects the common plan and runner to
actual parser/Sema executions. The same C-long fixture is checked on Linux
AMD64, Windows AMD64, Linux ARM64 and Linux ARMv7 fixture plans, with independent
LP64/LLP64/32-bit width and diagnostic-location expectations. Four applicable
executions and four selector exclusions are inspected against the preview and
fed into the shared obligation audit. Deliberately substituting the AMD64 LP64
plan for every target must fail; dropping one required observation must also
leave the obligation unsatisfied. This is frontend target/ABI evidence without
cross-target execution, debug emission or a native-runtime capability claim.

```sh
go test ./internal/testsupport -count=1
go test ./cmd/compiler -run '^TestCompilerMatrixSelectionConformance$' -count=1
```

## Unified regression selection, evidence and retirement

`CompilerRegressionAudit` joins the existing `CorpusCatalog`, preserved
`Regression` provenance, ordinary `CompilerSuite`, obligation bindings and
actual per-cell histories (compiler_testing.md §§53–54,60,62–66,68–70).
`FixtureRoot` is the repository-relative root used by suite fixtures, for
example `testdata`. It is a logical input identity, not a local installation
path. Each curated regression must have exactly one binding to its affected
current obligations. Each obligation must include the preserved fixture with
its current canonical oracle. Historical failure/fix descriptions do not act
as execution results or override current rules.

`PlanCompilerRegressionSelection` accepts historical regression IDs and maps
them through these bindings to the ordinary `PlanCompilerSelection` authority.
Controls required by the affected obligations remain included. The historical
identity can survive a runner/test-layout refactoring without becoming a second
duplicate fixture. Unknown or repeated selectors, unbound regressions and
fixture/oracle drift fail before exposing a partial selection. Planning uses no
execution history and never certifies a pass.

`AuditCompilerRegressions` requires actual current evidence for the preserved
input and all declared obligation cells. Missing, blocked, failed, intermittent
or quarantined required runs remain gaps. A passed control alone cannot stand in
for the preserved reproducer, even when both share an obligation. Returned
provenance and obligation evidence are detached and deterministically ordered.
This audits declared obligations; feature owners still review their sufficiency.

`AuditCompilerRegressionRetirement` extends the existing retirement review by
checking actual current-suite evidence. Its previous regression audit supplies
the complete affected scope; the review cannot omit or rename an obligation.
Replacement names must refer to current cases serving that obligation. Every
named replacement needs applicable passing evidence, and the complete affected
obligation must remain satisfied. An old satisfied flag, unknown/unrelated test,
quarantine, unexecuted replacement or missing depth cannot silently authorize
retirement. Returned gaps require review/tracking. The operation itself removes
no corpus entries, fixtures or bug reports, and a legitimate canonical rule
change need not preserve obsolete historical expectations.

`TestReferenceStoreRegressionSuite` exercises the real BUG-000070 workflow:
its unchanged historical identity maps to the existing valid/invalid
reference-store fixtures at Interactive, Standard and Deep. Actual parser/Sema
observations feed ordinary pass validation, regression auditing and hypothetical
retirement checks. Removing one depth must leave both audits unsatisfied.
`TestReferenceStoreRegressionReduction` still reduces the original 1490-byte
fixture to 249 bytes while preserving the exact Sema/contract/invariant failure
predicate. Unit tests additionally reject metadata drift and replacement-only
claims. No real repository regression is retired by these tests.

```sh
go test ./internal/testsupport -run 'TestRegression' -count=1
go test ./internal/sema \
  -run '^TestReferenceStore(Lifetimes|RegressionReduction|RegressionSuite)$' -count=1
```


## Isolated implementation mutation campaigns

`RunGoImplementationMutations` runs deliberate production-code faults against
unchanged tests (compiler_testing.md mutation-testing requirements). Its Linux
adapter creates a private snapshot of `go.mod`, optional `go.sum`, `internal/`
and `testdata/`, including current working-copy inputs. It does not copy `sec/`
or `manual/`. Symlinks and oversized snapshots are rejected. Only production
Go files under the selected internal package may be mutated, and each edit must
match exactly once. Go overlays change the compiler input without editing the
shared checkout or the frozen test/oracle files.

Each case first compiles and runs the unmodified baseline, then separately
compiles and runs its mutant. Compilation uses `-trimpath`, read-only module
metadata and a cleared overlay environment. The previous executable is removed
before each build, so a package with no tests cannot reuse another case's binary.
Framed `go tool test2json` events must identify the exact selected test and a
complete package result. A mutation is killed only when that test fails with the
specified assertion after a passing baseline. Skipped/missing tests, unrelated
assertions, panic, malformed output, output limits and infrastructure failures
cannot count as detections. Build errors and timeouts are separate outcomes.

The runner requires an explicit deadline and phase budget, bounds output and
snapshot sizes, and cancels Linux process groups. Other hosts explicitly lack
this execution adapter. Evidence records the snapshot digest and verified Go
tool identity. `AuditMutationResults` retains the existing review requirements:
a survivor needs review and is never automatically equivalent; inconclusive
runs do not establish coverage. This is not a mutation-score acceptance gate.

`TestImplementationMutationCampaign` currently detects three actual source
mutations: omitted layout padding, acceptance of an empty linked artifact, and
bypassed Semantic IR verifier admission. Each has an independent existing test
and a passing baseline. This initial evidence leaves the governance point
Partial: ownership, borrowing, types/generics, effects, cleanup, atomics,
physical ABI, target capabilities and further transactional classes still need
applicable campaigns. No native Sec execution coverage is inferred from this
Go implementation campaign.

The opt-in self-test uses a tiny independent Go module to exercise killed,
survived, unbuildable, skipped, wrong-assertion and missing-test outcomes. Normal
tests additionally check event validation and process cancellation.

```sh
SEC_GO_MUTATION_SELFTEST=1 go test -race -p 1 ./internal/testsupport -count=1
SEC_MUTATION_CAMPAIGN=1 go test -p 1 ./internal/testsupport \
  -run '^TestImplementationMutationCampaign$' -count=1 -v
```

## Cold, edit-history and repeated-final comparison

`IncrementalCompilerObserver` is the generic adapter owned by
`compiler_testing.md` §87. Use an ordinary `CompilerSuite`, fixture filesystem,
per-case `CompilerHistory` lists and a `CompilerSessionFactory`. Pass the returned
observer to `RunCompilerSuite` or `RunIsolatedCompilerSuite`; selection, matrices,
independent expectations, artifact pins, scheduling and regression evidence keep
using their existing models.

Each invocation creates one fresh cold session at the final fixture. Each named
history gets a separate fresh stateful session: its prior fixtures, the same
final invocation and a repeated final invocation run in order. All final paths
must agree on canonical fact multisets and the case's declared canonical
artifacts/pins. Other producer artifacts may contain incidental differences.
The ordinary independent suite oracle still decides correctness, so identical
wrong cold and warm answers fail. This helper cannot certify a feature merely
because its two implementations agree.

The factory receives concrete input/configuration without expected facts; its
boolean argument selects fresh cold (`true`) or stateful incremental (`false`)
execution. It must create independent state and provide a cleanup callback.
The observer must honor the deadline and explicitly report completed execution.
A completed rejection is represented by canonical diagnostic facts; a process,
I/O, cancellation or other infrastructure failure is returned as an error.
Adapters own snapshot interpretation (a fixture can describe source, project or
plan edits), canonical projections and artifact normalization. Test-specific
reuse/invalidation assertions remain in the adapter, not in this harness.

Construction freezes metadata and fixture bytes and rejects unknown cases,
missing/duplicate histories, missing/unsafe fixture paths and excessive input.
Bounds are 16 histories per case, 32 prior states per history and 8 MiB total
fixture bytes. At least one edit history per case is required; immediate
repetition alone is insufficient. Fact/artifact admission uses the ordinary
harness bounds, reserving one of its 16 artifact slots for
`incremental.trace.json` (64 KiB maximum). That trace retains the concrete history
paths and SHA-256 digests, final source digest, schedule seed/repeat, actual
cold/incremental/repeated facts and artifact digests. The ordinary failure writer
retains it alongside the final input and matrix cell. Keep the matching fixture
revision for replay. Histories and artifacts exceeding bounds fail explicitly.

When the isolation runner supplies a working directory, every session receives
its own child directory and temporary-directory environment. Sessions close on
all paths, including partial factory failure and panic. Observations are detached
before later edits can mutate producer-owned buffers. Context cancellation,
incomplete prefixes/final queries, malformed facts, cleanup errors and divergence
prevent success. One installed adapter can serve independent concurrent runs;
production cache state must stay session-owned.

`compiler_incremental_test.go` exercises two matrix cells, seeded repetitions,
independent directories, shared fault injection, concurrent/race execution,
aliasing, stale/wrong observations and a replayable state-history fuzz target.
`cmd/lsp/incremental_harness_test.go` is a real adapter: it compares fresh Sema
analyses with enabled LSP request caching over value edit/revert and type-error
recovery histories, and separately checks actual final-state cache reuse.
The existing implementation mutation runner and regression/evidence audit accept
these ordinary suite cases/results unchanged; broad mutation campaign coverage
remains tracked separately by TEST-000088. Generic infrastructure completion does
not close any dependency, invalidation, persistence, history-independence or
feature-matrix obligation of `compiler.incremental-compilation-v1`.
