# Testing closure review — updated 2027-01-01

`testing.yaml` cannot yet be closed. The current ledger has **83 Implemented,
3 Remaining and 5 Partial** obligations. TEST-000054 editor Run is now complete
for compiler-admitted explicit scope, including named Target/Variant/Profile.
TEST-000091 generic incremental differential infrastructure is also complete.
TEST-000057 now passes all 56 original rune-edit tests natively. Named Target
production-graph defaults are implemented; the other TEST-000056 obligations
remain Partial. Historical sections below retain their earlier observed counts and
boundaries. No failed, skipped or unavailable evidence counts as completion.

## Remaining obligations

| Point | Requirement | Current closure prerequisite |
|---|---|---|
| TEST-000055 | Editor Debug of a selected test | Real debug emission and supported debugger execution, including compiler.debug-information-v1. |
| TEST-000089 | Normalized debugger-driven conformance tests | Common normalized debugger harness and actual LineTables/Full emission; metadata models alone cannot demonstrate debugger behavior. |
| TEST-000090 | None/LineTables/Full execution equivalence | Actual supported debug emission at those levels and the relevant optimization classes. Current build support explicitly rejects non-None debug payloads. |

## Partial obligations

| Point | What remains |
|---|---|
| TEST-000056 | Shared planning.ProjectSourceRegistry now produces the disk-backed canonical project/plan catalog. sec test --module/--file resolves scope with internal/project/selection, retains complete module test helpers, unions/deduplicates scope before --run and reports canonical moduleIdentity. Three selected-scope native cases pass; foreign-target execution stays unavailable rather than falling back to the host. Shared check/analyse wiring is now implemented. Named Target defaults now use the canonical project-owned production import graph. Still needed: workspace overlays, positional-input migration and native harness handling of simultaneously selected modules with identical short names. |
| TEST-000085 | Canonical registry/occurrence conformance for every emitted primary diagnostic; raw/legacy paths still exist. |
| TEST-000086 | Complete normative compiler-obligation inventory with stage-local/downstream evidence and sufficient-evidence auditing. |
| TEST-000087 | Common debugger-driving and normalized Sec-observation harness. Some infrastructure can be developed independently; end-to-end debug acceptance still needs physical debug producers. |
| TEST-000088 | Broader real mutation evidence for ownership, borrowing, types/generics, effects, cleanup, atomics, ABI, target capabilities and transactional logic. Existing three detected mutants are not complete coverage. |

## Completed MD-090 native acceptance (2027-01-01)

TEST-000057 now completes after Claude's released case, normalize and whitespace
implementations removed the earlier library blockers. The original, unchanged
`sec/stdlib/str/edit_test.sec` ran against the complete real `str` module through
`sec test --json`, using the configured native toolchain. The report contains one
successfully compiled module, zero compiler diagnostics and **56 selected,
56 passed**, with zero failed, skipped, not-run, unavailable or execution-failed
tests. No replacement module, name filter or modified library test was used.

`cmd/compiler/rune_edit_execution_test.go` keeps this complete-suite acceptance
as a compiler regression. It checks every invocation, its source module/file,
unique test names, the exact summary and representative required Unicode,
bounds/error precedence and immutable-source cases. Native execution is
qualified on linux/amd64; this does not assert universal target execution or
close CORE-000082's remaining net/http library work.

The CLI invocation used the same 2 GiB/no-swap, GOMAXPROCS=2 and
GOMEMLIMIT=384MiB limits as the historical attempts below. No library source or
library test was changed for this acceptance.

The final compiler regression passed in **53.119s**. Full traceability, including
the updated testing matrix, passed in **1.286s**; compiler vet passed. The owning
point retains both historical failures and the fresh successful verification.

## Historical MD-090 native attempt, before later library changes

Command, from the checkout root with the configured local native toolchain:

```bash
SEC_MLIR_BIN="$PWD/build/sec-mlir/bin" go run -trimpath ./cmd/compiler test --json sec/stdlib/str/edit_test.sec
```

The command ran under systemd MemoryMax=2G, MemorySwapMax=0, GOMAXPROCS=2 and
GOMEMLIMIT=384MiB. The CLI returned compilation-failure status 3 (`go run`
reports `exit status 3`). Its JSON reports one compilation-failed module,
**0 selected, 0 passed and 0 executed tests**. No native rune-edit conformance
is established, and TEST-000057 remains Remaining.

The six actual mandatory diagnostics are:

| File and location | Diagnostic | Binding |
|---|---|---|
| sec/stdlib/str/whitespace.sec:310:9 | S3101 | Unused pattern binding `character` |
| sec/stdlib/str/whitespace.sec:393:9 | S3101 | Unused pattern binding `character` |
| sec/stdlib/str/whitespace.sec:481:9 | S3101 | Unused pattern binding `character` |
| sec/stdlib/str/case.sec:110:12 | S3103 | Unused `value` parameter of `ToTitle` |
| sec/stdlib/str/normalize.sec:54:14 | S3103 | Unused `value` parameter of `Normalize` |
| sec/stdlib/str/normalize.sec:54:29 | S3103 | Unused `form` parameter of `Normalize` |

These are complete-module semantic validation failures, before harness execution.
The review does not establish a compiler defect. No Sec library source/test was
changed, no declarations or diagnostics were suppressed, and no subset module
was substituted for the actual `str` module. A temporary positive probe exposed
the same failures and was removed rather than leave a deliberately failing or
silently skipped conformance test in the ordinary suite. The direct CLI command
above records that invocation. CORE-000082 tracks the library work; this review
does not assert that the later modified library still has those diagnostics.

## Testing-matrix repair

`internal/traceability/testing_matrix_test.go` still looked for legacy LT-J2 and
LT-K scalars after the schema-v2 cutover. It now references TEST-000054/055 and
uses the shared `governance.ParseV2Fragment` model to inspect canonical Remaining
membership. Descriptions, historical labels, Implemented and Partial entries
cannot masquerade as remaining obligations. A new regression covers folded and
Unicode prose, state separation, unsupported schemas, malformed state lists
and duplicate point identities. No parallel governance decoder was introduced.

Actual results: full `go test ./internal/traceability` **PASS 1.526s**, full race
**PASS 14.137s**, and vet **PASS**, under the same resource limits. This repairs
the existing matrix gate; it does not close an unimplemented test facility or
restate existing implemented points as new work. At that matrix repair Remaining
stayed **7** and Partial stayed **4**. MD-160's subsequent decision removes the
selector design blocker; its remaining implementation, library execution, debug
implementation and generic incremental infrastructure still prevent file closure.

## MD-160 explicit CLI scope execution

`sec test --module <path|prefix/...>` and `--file <project-relative_test.sec>`
are repeatable and compose as a union before `--run`. Files are relative to the
project root even when invoked in a subdirectory. Selected files restrict which
tests run; other applicable module test files still supply semantic helpers.
Production dependencies do not contribute their tests. JSON includes the
canonical module identity independently of its short display name.

Actual checks under the documented resource limits:

- Configured native toolchain: `go test -p 1 ./cmd/compiler -run
  '^TestProjectTestSelectors' -count=1 -timeout=90s` **PASS 0.762s**. Includes
  three real native runs (file scope, union plus name filter, integration scope),
  each with one selected/passed test and zero skipped/unavailable tests. Other
  cases cover recursive segment scope, empty modules, deduplication, bad paths,
  symlink escape, file-target applicability and foreign-target rejection.
- Full planning and selector race suites **PASS 1.348s / 1.156s**; vet of planning
  and compiler **PASS**.
- Focused existing test-command/help regression **PASS 50.005s**. An earlier
  broader compiler test selection exceeded its cumulative 90-second limit in
  `TestProjectTestsTreeIsTestOnly`; no full compiler-suite pass is claimed.

TEST-000056 stays Partial and TEST-000054 stays Remaining. The existing native
harness still rejects simultaneously selected modules sharing a short module
name, although listing reports their distinct canonical identities. No new
execution engine or host fallback was introduced. Fragment counts remain
**6 Remaining and 5 Partial**.

## Current MD-090 retry and explicit slice-borrow repair

The complete original command was rerun against current sources. The first
attempt reports three bare `rune[]` arguments where `ref rune[]` is required in
case.sec: ToLower's _AppendLowercase and ToTitle's NextWordBoundary and
_AppendLowercase calls. With explicit owner authorization those three arguments
now read `ref runes[..]`, following collections.md §7.3. No implicit conversion,
parameter signature or unrelated library implementation was changed.

The second complete attempt no longer emits those mismatches. It still returns
compilation exit 3, selected/passed/executed **0**, on four existing diagnostics:
S3101 in whitespace.sec at 389:9 and 477:9, and S3103 for Normalize.value/form in
normalize.sec at 54:14/29. TEST-000057 stays Remaining. Earlier results above are
historical; this paragraph is the current observed boundary.

## MD-160 shared frontend command scope

`sec check` and `sec analyse` now consume the same project catalog adapter and
selector resolver as `sec test`. Module selection excludes test sources for a
production frontend plan; an explicit test-file selector points to `sec test`.
Files remain relative to the project root, even from a subdirectory. Scope union
and deduplication do not remove mandatory module siblings or dependencies.

Analysis family, function focus, depth and JSON presentation compose with the
selectors. Conformance analysis resolves the original selectors again for each
physical target, so source paths from one target do not replace another target's
applicable files. Legacy explicit source commands retain their existing form;
mixing them with project selectors is rejected.

Actual checks under the documented resource limits:

- Combined new frontend and existing test-selector suites, configured with the
  native toolchain: **PASS 1.707s**, including the three actual native runs.
- Full selector/planning race suites: **PASS 1.214s / 1.419s**.
- Existing check, analyse CLI, conformance and help regression: **PASS 68.639s**.
- Vet of compiler and selectors: **PASS**.

TEST-000056 stays Partial: named Target graph defaults, overlays,
legacy test-input migration and the equal-short-name native
harness boundary remain. This completes the existing check/analyse portion of
that point without creating new subpoints. Counts stay **6 Remaining, 5 Partial**.

## MD-160 named Target context with explicit test scope

`sec test TargetName --module path` (or `--file path_test.sec`) now resolves the
Target's declared Variants and build profile, compiles each selected plan and
runs it through the existing native test harness. `--variant` chooses one member
of that set; `--target` filters its physical platforms; neither invents a Variant
or replaces an unavailable target with the host. With no Variant filter, every
declared Variant receives its own deterministic result. JSON adds `plans` and
an optional per-module `plan` with Target, Variant, profile and platform.

Explicit integration scope can be outside the Target's production graph. The
Target's own production module and dependencies are nevertheless validated
independently, so a valid integration test cannot hide invalid Target production
code. A rejected or unsupported build option is checked before name filtering,
even when no test would run. Test execution reads stored version fields and
never reserves build numbers or writes the manifest. Each plan's CLI context is
restored before the next plan or command.

The shared BuildInfo resolver now receives the invocation's BuildProfile instead
of always using [build].profile. A native test verifies an override distinct from
the manifest default; a shared planning regression also covers an override when
the manifest has no default profile.

Actual checks under the documented resource limits:

- New named-plan, existing selector/frontend and CLI help suites: **PASS 2.858s**
  with the native toolchain configured. Named-plan cases execute two same-platform
  Variants, report a foreign Variant unavailable, run a separate integration
  module, and execute an explicit profile override; the earlier three native
  selector cases also pass. No skipped/unavailable result counts as passed.
- Full shared planning/BuildInfo/selector race suites: **PASS 1.484s / 1.065s /
  1.183s**.
- Existing test-command/plan-boundary regression: **PASS 66.557s**.
- LSP overlay BuildInfo regression **PASS 0.007s**, traceability **PASS 0.797s**,
  vet of compiler/planning/BuildInfo **PASS**.

TEST-000056 stays Partial. Named Target default production-graph test selection,
workspace overlays, legacy test-input migration, editor command/execution parity
and the equal-short-name native harness boundary remain. Named Target source
modules must be representable in the existing canonical project catalog; no
source-path guessing or alternative Target model was added. TEST-000054 remains
Remaining until the editor consumes the now-executable explicit named context.
Counts remain **80 Implemented, 6 Remaining, 5 Partial**.

## TEST-000054 completed — editor Run in named compiler context

Run now uses the compiler's exact Target, Variant, build Profile and canonical
project file selectors. The selected profile reaches the shared compiler plan,
BuildInfo snapshot and cache identity. The target picker exposes compiler-owned
profile options. Module/file/name selection stays compiler-owned; batching only
unions exact file/name selections within one project and plan. Single-test Run
uses the exact published command and supplied project working directory.

Before launch the extension saves dirty project documents, re-requests compiler
discovery and checks the selected identities and plan again. Changed/stale
snapshots prevent launch. Native provider prerequisites and unsupported build
option checks are shared with CLI execution. Foreign, unsupported or presently
unrepresentable disk scopes retain their unavailable reason, with no executable
command or host fallback. Reports from a different Target/Variant/Profile are
rejected before publishing success. Debug remains separately unavailable.

Fresh acceptance evidence (resource-scoped):

- TypeScript compilation PASS with tracked JavaScript/maps synchronized.
- Full headless testing suite with native tools configured: **11/11 PASS,
  zero skipped/cancelled, 118.990s**. Includes actual stdio LSP discovery, native
  CLI execution and Test Explorer outcomes for both ordinary and named Run; the
  named case executes a non-default profile and verifies exact arguments/cwd,
  then verifies that its foreign Variant is unavailable without a command.
- Stale-plan and wrong-result-plan negative tests PASS. Profile picker, grouping
  separation and exact single-command parity tests PASS.
- Go LSP named/metadata/cache group **87.488s**, full discovery-metadata test
  **48.998s**, target-selection tests **53.301s**, unsupported production-scope
  test **0.027s**: PASS. A broader combined LSP selection first exceeded its
  cumulative 120s limit; these final groups passed separately. No full Go LSP
  suite pass is claimed.
- CLI named/selector/build-option regression **2.587s** PASS; shared provider and
  planning full race suites **2.147s / 1.482s** PASS; target-status UI PASS;
  traceability **1.236s** and vet PASS.
- An initial combined Node attempt was incomplete; an isolated named native
  rerun and two subsequent complete 11-test suites passed. Incomplete evidence
  is not counted as success. The test harness now rejects pending requests on
  server exit instead of leaving them unresolved.

These are headless VS Code API tests with real compiler/LSP/native binaries;
no graphical Extension Development Host or debugger acceptance is claimed.
TEST-000054 moves Remaining to Implemented; TEST-000056 stays Partial for Target
production-graph defaults, currently unsupported catalog source forms, workspace
overlays, old positional-input migration and equal-short-name native harness
support. Counts: **Remaining 6 to 5; Partial 5 to 5; Implemented 80 to 81**.


## TEST-000091 completed — generic incremental differential infrastructure

`IncrementalCompilerObserver` adds cold, named prior-state histories and repeated
final queries to the existing CompilerSuite observer boundary. It retains the
same independently authored oracle, matrix selection, canonical artifact pins,
isolation/scheduling, fault-injection and regression/evidence contracts. The
existing isolated implementation-mutation runner can target these tests without
a separate suite format. TEST-000088's broad mutation campaign remains Partial.

Each session has a fresh lifetime, explicit cleanup and isolated work directory
when supplied by the existing isolation runner. Metadata, prior fixtures and
observations are detached; incomplete execution, invalid evidence, session errors
and divergence cannot pass. A bounded JSON trace retains reproducible history
fixture identities/digests, final source digest, seed/repeat, actual canonical
facts and artifact digests. Equality alone is insufficient: identically wrong
cold/incremental results still fail the ordinary independent oracle.

Fresh evidence under the unchanged 2 GiB systemd memory cap:

- Full testsupport race suite: **PASS 17.410s**.
- Final full normal testsupport/traceability: **PASS 0.597s / 1.266s**.
- Final focused incremental/traceability race: **PASS 1.035s / 3.389s**.
- Stateful-history fuzz campaign: **PASS 5,156 executions in 3.058s**.
- Real LSP cache versus fresh Sema: **PASS 20.435s**. Covers value edit/revert,
  a rejected type-error intermediate, recovery and actual final-state reuse.
- Vet of testsupport/traceability/LSP: **PASS**.
- Two LSP race attempts (384 MiB and then 128 MiB Go heap limits) were killed
  by the scope's 2 GiB OOM limit. Neither is successful evidence; the real LSP
  adapter has normal-run acceptance, not race acceptance. No full LSP suite is
  claimed. The memory cap was not raised.

The first traceability run found a stale TEST-000054 Remaining reference from
its earlier closure. The existing required Run row now cites the named-context
and unavailable-snapshot tests and no longer labels that completed work open;
the final complete traceability suite passes.

The existing TEST-000091 moves intact from Remaining to Implemented; no checklist
subpoints were created. Counts: **Remaining 5 to 4, Partial 5 unchanged,
Implemented 81 to 82**. Incremental feature correctness/coverage, dependency and
invalidation semantics, persistent/shared caches and feature-specific histories
remain owned by `compiler.incremental-compilation-v1`. No language rule or Sec
library implementation changed.
