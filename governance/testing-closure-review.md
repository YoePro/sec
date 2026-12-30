# Testing closure review — 2026-12-30

`testing.yaml` cannot yet be closed. After MD-160 integration the ledger contains
**6 Remaining and 5 Partial** obligations. The decision is resolved; its shared
selector foundation and explicit `sec test --module/--file` execution are
implemented, while named Target and editor integration remain open. No failed, skipped or unavailable evidence counts as completion.

## Remaining obligations

| Point | Requirement | Current closure prerequisite |
|---|---|---|
| TEST-000054 | Editor Run with a selected logical Target/Variant | MD-160 is decided in cli.md §12. Complete actual Target/Variant/Profile test command execution and generate the same canonical editor command without host fallback. |
| TEST-000055 | Editor Debug of a selected test | Real debug emission and supported debugger execution, including compiler.debug-information-v1. |
| TEST-000057 | Execute the existing MD-090 rune-edit suite | Rerun the complete native suite after the owner's library changes. The earlier failed attempt below is historical evidence, not a current characterization of modified sources. |
| TEST-000089 | Normalized debugger-driven conformance tests | Common normalized debugger harness and actual LineTables/Full emission; metadata models alone cannot demonstrate debugger behavior. |
| TEST-000090 | None/LineTables/Full execution equivalence | Actual supported debug emission at those levels and the relevant optimization classes. Current build support explicitly rejects non-None debug payloads. |
| TEST-000091 | Generic incremental differential and related test infrastructure | A generic cold-versus-incremental/history differential runner integrated with existing matrix, fuzz/mutation, fault, race and regression infrastructure. This is implementation work, not an open language decision; concrete incremental feature semantics remain owned by compiler.incremental-compilation-v1. |

## Partial obligations

| Point | What remains |
|---|---|
| TEST-000056 | Shared planning.ProjectSourceRegistry now produces the disk-backed canonical project/plan catalog. sec test --module/--file resolves scope with internal/project/selection, retains complete module test helpers, unions/deduplicates scope before --run and reports canonical moduleIdentity. Three selected-scope native cases pass; foreign-target execution stays unavailable rather than falling back to the host. Still needed: workspace overlays, check/analyse wiring, named Target graph defaults, Variant/Profile execution, positional-input migration, editor parity and native harness handling of simultaneously selected modules with identical short names. |
| TEST-000085 | Canonical registry/occurrence conformance for every emitted primary diagnostic; raw/legacy paths still exist. |
| TEST-000086 | Complete normative compiler-obligation inventory with stage-local/downstream evidence and sufficient-evidence auditing. |
| TEST-000087 | Common debugger-driving and normalized Sec-observation harness. Some infrastructure can be developed independently; end-to-end debug acceptance still needs physical debug producers. |
| TEST-000088 | Broader real mutation evidence for ownership, borrowing, types/generics, effects, cleanup, atomics, ABI, target capabilities and transactional logic. Existing three detected mutants are not complete coverage. |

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
