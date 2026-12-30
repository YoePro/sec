# Sec Command-Line Interface

## Status

Normative tooling rulebook, revision 1.8 (2026-12-30; § 11(4)-(7) command forms and results); revision 1.7 (2026-12-08; § 11 `sec contracts`); revision 1.6 (2026-11-26; § 10 `sec platform target`).

Created by the MD-017 correction
(`rules/corrections/applied/md017-sec-analyse-cli-and-help-correction-20261017.md`),
which made this book the owner of global command syntax, `sec help` and the
`sec analyse` command surface. Analysis semantics, proof obligations and
diagnostic identities stay owned by `rules/compiler/compiler_analysis.md`, the
individual analysis rulebooks and `rules/tooling/diagnostics.md`.

---

# § 1. Scope and separation

§ 1(1) This book defines the user-facing command forms, option spellings, help
behavior, analysis selection, analysis focus, analysis budget, human output,
machine-readable analysis report and exit behavior of the `sec` command.

§ 1(2) It never redefines what an analysis proves. Reporting verbosity and
analysis depth are independent: less output does not mean less analysis, and a
smaller advisory budget never establishes a proof that an omitted analysis
would have established.

§ 1(3) The spellings in this book are canonical. A migration alias exists only
when this book records it; an undocumented synonym is never normative.

# § 2. Canonical spelling

§ 2(1) Command names, analysis names and long options are lowercase ASCII;
multiword names use hyphens. Short options are one letter after `-`.

§ 2(2) A long option that takes a value accepts both `--name value` and
`--name=value`. A short option takes its value as the next argument.

§ 2(3) `--diagnostic-format <human|json>` remains accepted by every
diagnostic-producing command (`rules/tooling/diagnostics.md` § 14).

§ 2(4) `--cpu <name>` selects the processor of the compilation plan for one
invocation of `check`, `analyse`, `build`, `test` and the `emit-*` commands. It
comes before the manifest's `cpu` and must name a CPU of the plan's
architecture (`rules/platform/platform_model.md` § 6).

# § 3. Command registry

§ 3(1) The compiler owns one authoritative command registry: command name,
recorded aliases, synopsis lines, a one-line purpose and command-specific
details. The dispatcher, the usage synopsis, `sec help` and every
command-specific help render from that registry, so parser behavior and
displayed help cannot diverge; a divergence is a defect.

§ 3(2) The analysis-name registry of § 5.2 is part of the same authority: the
`sec analyse` parser, its help, the human report and the JSON report use it.

§ 3(3) The public commands of Sec 0.1 are `check`, `analyse`, `build`,
`test`, `fmt`, `init`, `platform`, `contracts`, `diagnostics`, `emit-ir`, `emit-sec-mlir`,
`emit-mlir`, `emit-llvm`, the debug views `parse`/`ast`/`sema` and
`lex`/`token`, and `help`.

# § 4. Help

§ 4(1) `sec help` and `sec --help` list every public command with its
purpose. `sec help` is a general command, not a mode of another command.

§ 4(2) `sec help <command>` is the canonical explanatory form;
`sec <command> --help` (and `-h`) is its contextual equivalent and prints the
same text.

§ 4(3) Command help explains when and why the command is useful, its
synopsis, options and defaults, common examples and expected output, in
ordinary English and without Semantic IR terminology.

§ 4(4) An unknown command, help topic, option or analysis name is reported
with the nearest valid name when one is unambiguously close and a pointer to
`sec help`; a rejected command is never run.

§ 4(5) `sec diagnostics <ID>` keeps the in-depth explanation of diagnostics;
`sec help` may refer to it and does not duplicate the catalogue.

# § 5. `sec analyse`

## § 5.1 Forms

```text
sec analyse [--all | <analysis>] [-f|--function <callable>]
            [-d|--depth interactive|standard|deep]
            [--info | --verbose | --json] [--target <os-arch>]
            [<file.sec|dir|glob>...]
```

§ 5.1(1) Without source arguments the current directory is analysed.

§ 5.1(2) `sec analyse` and `sec analyse --all` request every available
registered analysis for the selected compilation context. `--all` is the
explicit spelling of the default, not a more expensive mode, and cannot be
combined with an analysis name.

§ 5.1(3) A first positional word that is a lowercase name without path
separator, extension or glob, and is not an existing path, is an analysis
name. A directory whose name equals an analysis name is written as a path
(`./stack`).

Whole-program analysis also reports interface conformance across module platform
sources and configured Project Target Variants, using the same Sema facts as the
LSP conformance lenses (`rules/tooling/lsp.md`, "Interface conformance code lens").
`--target` limits the matrix; `--verbose` shows successful facts and `--json`
includes structured `conformances`. Function-focused and individually selected
analyses keep their existing scope. This is a supplementary compiler-fact report,
not an additional analysis-name selector.

## § 5.2 Analysis names

§ 5.2(1) The canonical names are:

| Name | Analysis family | Owning rulebook |
|---|---|---|
| `isr` | ISR analysis | `rules/analysis/isr_analysis.md` |
| `deadlocks` | Deadlock analysis | `rules/analysis/deadlock_analysis.md` |
| `data-races` | Data race analysis | `rules/analysis/data_races.md` |
| `pitfalls` | Pitfall analysis | `rules/analysis/pitfall_analysis.md` |
| `parameter-usage` | Parameter usage analysis | `rules/analysis/parameter_usage_analysis.md` |
| `stack` | Stack analysis | `rules/analysis/stack_analysis.md` |
| `arena-demand` | Arena demand analysis (byte-accurate peak capacity demand per Arena domain; added 2026-11-26) | `rules/memory/arena.md` §§ 114–115 |
| `closures` | Closure analysis | `rules/analysis/closure_analysis.md` |

§ 5.2(2) No alternate pluralization, shortened alias or flag-based selector
exists. Another analysis family gets exactly
one registered name before it becomes individually selectable; the table is
not an inventory of every fact producer.

§ 5.2(3) An unknown name is rejected with the available names, the nearest
name when unambiguous and a pointer to `sec help analyse`; it never falls
back to `--all`.

§ 5.2(4) A registered family that cannot run on its own in the current
implementation (because it exists only as mandatory compilation diagnostics or
is not implemented) is rejected with an explanation when selected alone; it is
never reported as a clean result (§ 5.6(4)).

## § 5.3 Function-focused analysis

§ 5.3(1) `--function` and `-f` are exact synonyms. They select a callable
analysis root, not a text filter.

§ 5.3(2) The focused result covers the root and every callable transitively
reachable from it through the canonical call graph (direct and indirect
targets; cycles converge under the interprocedural rules). Findings in a
reachable callee are reported with the call path from the root.

§ 5.3(3) Facts the focused analysis depends on — callers, shared state,
concurrency peers, interrupt contexts, profiles, foreign contracts — are not
omitted; an implementation may prune unrelated work only when the pruning is
provably safe. Unresolved, unavailable or only contractually trusted
dependencies are explained, and open call targets keep their declared
contracts with conservative unknown handling.

§ 5.3(4) The selector resolves to exactly one canonical callable: a canonical
callable ID, a `Type.Method` name or a unique short name. An ambiguous name
(overloads, specializations) is rejected with the candidates; nothing is
chosen by guesswork.

## § 5.4 Human-readable output

§ 5.4(1) The default output shows the actionable diagnostics and findings at
their effective severity, in deterministic order. A successful run without
reportable findings or required limitations prints nothing and exits 0.

§ 5.4(2) The default output never prints the call graph, every examined
function, proof facts or progress.

§ 5.4(3) `--info` adds a short summary: analyses run (and families that
cannot run alone), scope, depth, target, result counts and limitations.

§ 5.4(4) `--verbose` adds the detailed facts, provenance, call paths and
evidence and includes the `--info` summary once; supplying both never repeats
output. It does not enable compiler-debug or IR dumps.

§ 5.4(5) `--info` and `--verbose` are presentation options, not the `INFO`
diagnostic severity; diagnostic severities and project promotions are
unchanged by them.

§ 5.4(6) `--json` (§ 6) replaces the human layout and cannot be combined with
`--info` or `--verbose`.

§ 5.4(7) Unknown facts, errors and incomplete analysis are never presented as
"no problems found": an incomplete result prints its limitation even in the
default output.

## § 5.5 Depth

§ 5.5(1) `--depth` and `-d` are synonyms with the values `interactive`,
`standard` and `deep`. The default is `deep`.

§ 5.5(2) A reduced depth may limit advisory refinement and cross-procedure
exploration as `compiler_analysis.md` § 62 permits. It never suppresses a
mandatory error, never reports `Unproven` as valid and never relaxes a
profile or `CompilationPlan` requirement; the report names the reduced depth
as a limitation.

## § 5.6 Exit status

§ 5.6(1) A completed analysis without reportable failures exits 0.

§ 5.6(2) Invalid command use, an unresolvable or ambiguous focus, an unknown
analysis name and a selected analysis that cannot run exit with the usage
failure status (1); rejected source and proven errors exit with the
diagnostic failure status of the compiler (3). No new numeric exit-code
taxonomy is introduced.

§ 5.6(3) Advisory findings do not fail the command unless configuration or
the owning analysis/profile contract requires it.

§ 5.6(4) An unavailable or incomplete analysis is never turned into success
when the request requires it to complete.

# § 6. Machine-readable analysis report

§ 6(1) `sec analyse --json` writes exactly one JSON document to standard
output: format `sec.analysis-report`, version `1`.

§ 6(2) Version 1 has these fields, none of which is reinterpreted within the
version:

```text
format        "sec.analysis-report"
version       1
status        "complete" | "incomplete" | "rejected"
target        canonical target name
depth         interactive | standard | deep
analyses      [{ name, status: "executed" | "not-selectable", complete, note? }]
focus         null | { selector, callable (canonical ID), name, reachable [IDs] }
diagnostics   [canonical emitted occurrences, rules/tooling/diagnostics.md § 14]
findings      [{ analysis, class, rule, location { file, start, end },
                 message, callable?, path?, actions [] }]
stack?        [{ callable, name, semantic_own_frame { kind, bytes? },
                 semantic_maximum { kind, bytes? }, finite_semantic_proof,
                 machine_available, cause [{ callable, location, detail }] }]
limitations   [text]
summary       { errors, unproven, warnings, advisory, information }
```

§ 6(3) A run without findings still writes a valid report; an empty findings
list never implies complete proof when `status` or `limitations` say
otherwise. A rejected program writes a report with `status: "rejected"` and
its diagnostics.

§ 6(4) Diagnostics reuse the canonical emitted-occurrence representation, so
stable IDs, severities after project promotion and proof states are
preserved. Findings and diagnostics are ordered deterministically.

§ 6(5) A later version must change `version`; producers never silently
reinterpret published fields.

§ 6(6) The optional `stack` inspection field is present for default/all and
stack-only analysis when selected callable facts exist. Semantic bound kinds
are `Exact`, `UpperBound`, `Unknown` and `Unbounded`; only finite bounds carry
`bytes`, as a decimal string. Missing evidence is never numeric zero.
`finite_semantic_proof` applies to the represented callable's semantic frame
and composed maximum, not a physical stack domain or a machine budget.
`machine_available: false` records that no applicable machine measurement is
available. Machine measurements must never be inferred from semantic bounds.

§ 6(7) Stack inspection is optional insight, shown in human output with
`--verbose` and structurally with `--json`. Completion of the inspection run
does not establish a finite stack proof; the stack analysis entry explains
this distinction and each callable retains its proof state. Unknown optional
frame facts alone do not create a budget diagnostic or default-output noise.
Required budget failures and mandatory compiler diagnostics remain unaffected.

# § 7. Required tests

§ 7(1) Tests cover: silent clean output and exit 0; default versus `--all`;
every canonical analysis name and the unknown-name diagnostic; `-f` versus
`--function` including callee paths and ambiguous selectors; `-d` versus
`--depth` and invalid values; `--info`, `--verbose` and their combination;
JSON with no findings, with findings, with a focus and for a rejected
program; `sec help`, `sec --help`, `sec help analyse` and `sec analyse --help`
agreeing; and mentor suggestions for unknown commands and topics.

§ 7(2) The remaining conformance obligations of the MD-017 correction § 11 —
recursion and generic specialization under focus, open indirect targets,
cold/incremental/parallel agreement and optimized builds — are tracked by the
owning governance entry until implemented.

# § 8. `sec platform c-bindings` (MD-021)

Integrated 2026-11-20 from `rules/corrections/applied/MD-021-c-binding-environment-complete-proposal-20261120-20261121.md` (owner accepted 2026-11-20). The correction holds the full normative text; this section is its owning summary.

**§ 8(1)** The command family `sec platform c-bindings` creates, reads, validates, resolves and edits `.sec/platform/c-bindings.toml`: `init`, `show`, `package set`, `validate [--variant]`, `resolve --variant`, `environment add|set|remove`, `module add|remove (--common | --environment NAME)`, each with `--file` and `--json`; mutations accept `--if-match SHA256`. It is registered in the command registry and documented by `sec help`.

**§ 8(2)** `show --json` returns the complete model and `file_sha256`. A mutation with `--if-match` rechecks the file hash immediately before an atomic replacement and rejects a mismatch without writing; a missing file never matches. Edits are syntax-aware and minimal and preserve comments; failures leave the file unchanged.

**§ 8(3)** Identical repeated `module add` and `environment add` are no-ops (`changed: false`); a differing existing environment needs `environment set`; removing an absent element reports `changed: false`; such a no-op carries `reason` `already-present`, `not-present` or `unchanged`. A `--json` command prints exactly one JSON document (`format` `sec.c-bindings-cli` or `sec.c-bindings-resolution`, `version` 1; successful change proposals use the format in § 8(7)) with stable diagnostics.

**§ 8(4)** `validate` without `--variant` is structural (`scope: "structural"`; a zero-environment draft is `resolvable: false`); with `--variant` it runs full resolution (`scope: "variant"`). `show`, `validate` and `resolve` never write. The CLI never invents alias targets, reads host headers or generates foreign signatures.

**§ 8(5)** An edit is accepted only when the edited text parses, validates and equals the expected model with exactly the requested element changed; otherwise it is rejected with `c-bindings.unsupported-edit` and nothing is written (for example an environment written as an inline table cannot be removed by the CLI). The file hash is rechecked immediately before every replacement, with or without `--if-match`, and the replacement keeps the file's permission bits. Environment `os` and `arch` must name a registered target (`c-bindings.unknown-target`); an alias such as `darwin` is reported as `c-bindings.noncanonical-target`. New environment names use the bare-key grammar `[a-z][a-z0-9_-]*`.

**§ 8(6)** Compilation commands resolve the C binding environment before Sema with the same resolver as the LSP. `sec build <Target>` resolves each selected Variant. A command that analyzes a source for a bare `--target` (for example `sec check file.sec`) uses the one Variant of the governing manifest whose `os`/`arch` equal that target, and no binding environment when none or several match. A Variant with a `c_bindings` selector whose environment does not resolve fails with its `c-bindings.*` diagnostics (exit 3); a Variant without a selector uses the project's unique compatible environment or none, so its `c::namespace::name` uses report S1078.

**§ 8(7)** A `package set`, `environment add|set|remove` or `module add|remove`
command with `--plan` prepares a read-only proposal through the same owning edit
engine. `--plan --json` emits one `sec.c-bindings-change-plan`, version 1,
document containing the exact target file, typed operation, input and proposed
output SHA-256, changed/no-op state, patch, validation consequences and
`plan_sha256` binding those fields. Human output presents the same proposal.
The caller may save and review it, then use
`sec platform c-bindings apply-plan PLAN.json --approve PLAN_SHA256 [--json]`.
Approval comes from this separate caller input, never a field in the proposal;
the digest is an integrity identifier, not an authorization credential.
Application revalidates the exact proposal and rejects modified plans or changed
inputs without overwriting. The last input check and atomic replacement follow
§ 8(5); no portable cross-process hash-conditional rename is implied. A fresh
approved no-op does not rewrite the file. Successful application uses the ordinary
mutation result; rejected plans exit 2, invalid arguments/documents or I/O
failures exit 1. Structural planning does not establish target capability or
replace Variant resolution. This workflow realizes the harness design notes
§§ 5(2)–(7) and introduces no separate parser, editor or language rule.


# § 9. Project configuration workspace (MD-139 tooling)

§ 9(1) The optional workspace workflow uses the following command forms:

```text
sec platform project inspect --project ROOT [--json]
sec platform project resolve --project ROOT --target TARGET --variant VARIANT [--json]
sec platform project plan --project ROOT --operation JSON [--json]
sec platform project diff --project ROOT --plan PLAN.json [--json]
sec platform project apply-plan --project ROOT --plan PLAN.json --approve SHA256 [--json]
```

These commands emit one JSON result. `--project` names an explicit root containing
`.sec/sec.toml`; no parent search or host-derived target selection applies.
`sec platform project --help` lists the complete syntax; `sec help platform`
registers the command family. Unknown fields, extra JSON documents and options
unrelated to the selected operation are errors.

§ 9(2) `inspect` validates the canonical manifest and profile/allocation selections.
`resolve` requires a declared Target and Variant and reports their selected
profile/allocation facts, the CPU with its features, scope provenance, `provenance` with the value, origin, source and mutability of every plan fact, target triple/ABI and canonical
C-binding environment, modules, source layers and fingerprint when selected.
The owning project, target-profile and binding-plan resolvers remain the same
ones used for compiler and LSP analysis. Missing capabilities stay missing;
a manifest selection cannot create a provider or qualify an implementation.

§ 9(3) A `plan` operation JSON object may contain `target`, `variant`, `profile`,
`mode` and `provider`. It must name an existing Target, reusable Variant or both,
and at least one selection field. Both names select a Target-specific Variant
scope. Omitted selection fields preserve local keys; an empty string removes
a local key and restores the existing inheritance rule. Target profiles remain
independent of build-option profiles. Values and precedence are defined by
`rules/projects/projects.md` §19(11)–(15) and
`rules/platform/target_profiles.md` §41, not by this tooling workflow.

§ 9(4) Planning and diff never write. The `plan` response contains a
`sec.project-config-plan`, version 1, object binding the selected project,
fixed manifest file, typed edit, input/output hashes, patch and resolved profile
facts under `plan_sha256`. Save that object, rather than the response wrapper,
for `--plan`. Only the separate exact `--approve` input authorizes application;
JSON fields cannot grant authority or redirect its root/file. Application
regenerates and validates the canonical proposal, rejects stale/modified plans,
preserves unrelated text and permissions, and uses the shared rooted atomic
replacement of §8(5),(7). An approved no-op never rewrites the manifest. Reusing
a changed plan is rejected; prepare a fresh plan after any input change.

§ 9(5) Success exits 0, schema/selection or stale-plan rejection exits 2, and
invalid arguments/documents, missing approval, invalid review artifacts or I/O
failure exit 1. Failure never commits a partial edit. The service is shared
with the optional local stdio MCP adapter; ordinary compiler/LSP builds require
neither that adapter's SDK nor an AI client or account. The adapter's protocol
and launch setup are documented in `cmd/sec-mcp/README.md`.

# § 10. `sec platform target` (plan and target inspection)

Added 2026-11-26 (owner choice of command surface; `tooling.compiler-core`).

§ 10(1) `sec platform target list [--json]` lists every registered target
with its canonical `os-arch` name, LLVM triple, profile and registry status.

§ 10(2) `sec platform target info [--target <os-arch>] [--json]` reports the
frozen resolved CompilationPlan of one target (the host target when `--target`
is omitted): canonical identity and triple, ABI and C ABI data model,
profile and profile family, registry status, pointer width and endianness,
the verified data layout, the typed scalar alignments, the atomic storage
minima (`rules/memory/layout.md` § 47.6), the logical epoch width with the
Arena exhaustion outcome (`rules/memory/arena.md` § 39), address-domain count,
allocation capabilities, the counts of atomic, IPC and mutex capability facts,
the physical-thread capability, the compiler's stage support and the plan's
semantic fingerprints (`rules/compiler/compiler.md` § 64(3);
`rules/platform/platform_model.md` § 23).

§ 10(3) The command reads canonical registry and plan facts only. It resolves
no project configuration (that is `sec platform project resolve`, § 9),
consults no host capability, guesses no missing fact and never mutates the
plan: a missing fact is reported as unresolved and an invalid plan as an
error. `--json` emits the same facts as one JSON document.

§ 10(4) Success exits 0; an unknown subcommand or argument, an unregistered
target or a target without a valid resolved plan exits 1.


# § 11. `sec contracts` (analysis-contract metadata)

§ 11(1) `sec contracts generate` and `sec contracts validate` produce and check the analysis-contract metadata of `rules/platform/ffi.md` § 57.5 (`analysis-contracts.toml`). Both are registered in the command registry (§ 3) and documented by `sec help`, use the canonical option spelling of § 2 and the structured diagnostic and reporting conventions of `rules/tooling/diagnostics.md`, and accept `--json` for one machine-readable document.

§ 11(2) `generate` derives the canonical contract and operation identities and declaration fingerprints from the resolved declarations or runtime/platform operation identities of an explicitly selected plan. The author supplies the library and version coverage, the attestation details and, where applicable, source-less claims. An incomplete generated file is a draft and never usable evidence. Generation never fabricates proof, never grants trust and never edits project authorization (`rules/projects/projects.md` § 54).

§ 11(3) `validate` checks schema, identities, compatibility and trust against an explicitly selected plan without executing foreign code. It reports configuration (`C`) diagnostics for invalid metadata and never writes.

§ 11(4) Both commands take one source file or declared Target name and select
the plan as `sec build` does. `--variant NAME` selects a Variant and is
required when a named Target has several for the requested platform;
`--target <os-arch>` selects the platform.

§ 11(5) `generate` requires `--library NAME`. It writes one record for every
foreign declaration of the plan that states a stack bound or `@noReentry`;
`--module NAME` limits it to one Sec module. `--library-versions RANGE` and
`--provenance TEXT` supply the attested versions and the evidence reference;
without one of them its field is written empty, the result is reported as a
draft, and `validate` rejects the file. `--id ID` and `--version VERSION` name
the contract package and belong together; without them the project's C-binding
package that the plan selected gives both. The file goes to standard output
and every note to standard error. A project that already authorizes the
package can generate it.

§ 11(6) `validate` reads the contract file of the plan's selected C-binding
package, or the file of `--file FILE`, which always counts as external. For
each record it reports one of: `attests`; `other target`, `not in the program`
and `claims nothing`, which are not problems; `stale`, when the declaration is
no longer the one that the record attests to; `undefined operation`, when the
plan defines no such runtime or platform operation; and `ambiguous`, when two
records cover some of the same library versions. The last three are invalid
metadata. It also reports whether the compiler or the project's configuration
trusts the package. A package that is not authorized is not a problem in the
file.

§ 11(7) Success, including a draft, exits 0. A usage or input error, or a plan
without a contract file, exits 1. Invalid metadata or trust configuration
exits 2 for `validate`. A program with errors ends as `sec check` does.


## § 12. Canonical project module, file and test selectors (MD-160)

### § 12.1 Scope

MD-160 resolves the module/path selection syntax delegated by testing.md
§ 28.3 to the canonical CLI/project model and the named project Target
selection needed by § 26.4 and editor testing.

Use options C and D together: positional logical Target selection,
explicit module selection by canonical import path, and the separately
approved explicit file selection. These choices do not change source
module identity, visibility, import rules, testing semantics, or the
ordinary production build model.

### § 12.2. Canonical project selector syntax

#### § 12.2.1 Logical Target

A positional Target name in `sec test` denotes a declared logical project
Target, as it does in `sec build <Target>`.

```bash
sec test
sec test MyApp
sec test MyApp --variant linux-amd64 --profile debug
```

A Target name is not implicitly looked up as a module, directory, file,
or filesystem glob. Unknown Target names are configuration/selection
errors with actionable help; no fallback to a similarly spelled module
or physical directory is permitted.

#### § 12.2.2 Explicit module selector

```bash
sec test --module compiler/parser
sec test --module compiler/...
sec test MyApp --module compiler/parser
```

The repeatable `--module <selector>` flag accepts:

- An exact canonical project import path, identifying one module.
- A canonical project import-path prefix followed by `/...`, selecting
  project modules under that prefix recursively (including the prefix
  module itself if it exists).

An intermediate organizational directory need not itself be a source
module for its recursive selector to find descendant modules. Matching
uses complete path segments, not textual substring matching.

Follow modules.md § 7 and projects.md § 13: canonical paths use slash
separators, are case-sensitive independently of host filesystem folding,
and do not contain absolute/host paths or dot/traversal components.
The recursive suffix is CLI selector syntax, not a valid new import path
component in Sec source. No arbitrary glob or regular-expression grammar
is added to the module selector.

Resolve selectors through the compiler-owned active project module
registry, not a competing filesystem scan or a short module-name lookup.

#### § 12.2.3 Explicit file selector

```bash
sec test --file compiler/parser/test1_test.sec
```

The repeatable `--file <project-relative-path>` flag selects an exact
source file belonging to the active project. For sec test, the selected
file must be an applicable test source file under the existing
`*_test.sec` and test-discovery rules.

The path is relative to the project root, not to whichever subdirectory
the CLI was invoked from. Use canonical relative paths, with no absolute
or rooted forms and no parent traversal. Verify actual resolved ownership
and containment, including symbolic links, equivalent platform path
mechanisms and nested project boundaries. A file outside the active
project cannot be selected through a relative alias.

This flag filters the tests to be run, not the semantic module boundary.
Compile the selected test module and its required production/test support
and dependencies according to the existing TestCompilationPlan rules.
Do not pretend that the selected file is an independent module or omit
required helper declarations in other applicable files.

### § 12.3. Default scope and explicit selection

#### § 12.3.1 Project default

With neither a named Target nor an explicit selector, preserve the
existing project test scope in testing.md § 28.2:

- white-box tests in project production modules;
- integration-test modules under the project's tests/ tree.

Continue to exclude imported standard-library and other external
dependencies' own tests from default discovery.

#### § 12.3.2 Named Target default

With a named Target and no module/file selector, select the white-box
tests of the project's production modules in that Target's resolved
production import graph, for the applicable selected Target/Variant
plans. The scope is based on canonical module identity and the selected
source graph, not on physical directory similarity.

Do not infer integration tests from imports or automatically include
all tests/ modules merely because they import a module in the graph.

#### § 12.3.3 Explicit scope and Target context

When explicit module or file selectors are supplied, they define the
requested project test scope rather than the implicit project/Target
default. A named Target still selects the applicable compiler configuration
and TestCompilationPlan context. For example:

```bash
sec test MyApp --module tests/parser
```

This explicitly selects the integration-test module tests/parser using
MyApp's configuration. The integration module need not be a member of
the Target's production import graph. The same explicit-scope principle
applies to other selected project modules: do not infer an unrelated
default test set or silently switch compilation plans. All selected
modules must be valid in the requested plan; report actual incompatibility.

Preserve the existing distinction between production-graph validation
and the selected test graph, including the prohibition on test-only
declarations satisfying production references.

#### § 12.3.4 White-box and integration identity

```bash
sec test --module compiler/parser
sec test --module tests/parser
```

These select distinct project module identities even if the source
module declarations have the same short name. The tests/ path remains
part of the integration-test module's canonical identity.

Do not infer related integration tests by scanning imports from a
selected production module (testing.md § 28.5). Selecting an integration
module does not automatically run the white-box tests of its imported
production modules either.

#### § 12.3.5 External dependency boundary

Explicit and recursive module selectors, and exact file selectors, may
select only test sources belonging to the active project. Imported
standard-library, platform and other external dependencies may be
compiled/loaded as necessary, but their own tests are not selected,
even by an explicit selector in the importing project.

To test a dependency as its own test scope, select its own governing
project. Do not bypass project ownership, source selection or visibility
by naming a physical file or alias outside the project.

### § 12.4. Composition and filtering

Allow repeatable module and file flags. Form the union of their resolved
test identities, then apply the existing `--run` name/identity filter.

```bash
sec test MyApp \
    --module compiler/parser \
    --file compiler/lexer/lexer_test.sec \
    --run "Token"
```

- Overlapping selectors do not duplicate test execution.
- Each selected test executes at most once per applicable resolved
  Target/Variant/Profile test compilation.
- Preserve deterministic selection, identity ordering, result aggregation
  and existing name-filter semantics.
- Do not silently ignore malformed, non-project, or unresolved selectors.
  A valid selector whose applicable test set is empty is handled by
  the existing deterministic no-tests/result policy, not by expanding
  the scope or running unrelated tests.

The exact `--run` pattern language remains tooling-versioned under
testing.md § 28.6. This decision does not change it or introduce runtime
test registration. Select before final linking when practical, as
already required by § 28.7.

### § 12.5. Target, Variant, Profile and execution

(1) Resolve a named Target using the ordinary project Target/Variant
and build-option profile model (projects.md §§ 18–22, 25 and MD-164).
Use the same applicable filtering conventions as a named build:

```bash
sec test MyApp --variant linux-amd64 --profile debug
sec test MyApp --variant windows-amd64 --profile release
```

Without a Variant filter, select every Variant belonging to the named
Target, as for the ordinary named build. Existing applicable OS/architecture
filters restrict the declared Variant set; they do not create new Variants.

(2) A selected build profile is independent of test vs production
compilation. Test execution uses a TestCompilationPlan with the chosen
canonical Target, Variant, Profile, ABI, platform, configuration and source
facts. No manifest Target of kind test is required merely to run ordinary
language tests (projects.md § 18).

(3) Without a named Target, keep the already established project/default
test-plan resolution behavior and applicable existing physical target
selection. MD-160 does not invent an implicit logical Target from the
host or a new standalone Variant selector. In a named Target invocation,
physical-target selection must not override its resolved Variant plan.

(4) A selected Variant must be executed in a valid available test
environment for that plan, or reported explicitly as unavailable/failed
under the existing test-runner result model. Do not silently recompile
for the host, skip unsupported selected configurations without reporting
them, or substitute another Target, Variant or Profile.

### § 12.6. Shared CLI model and migration

The project module/file selector grammar belongs to the common CLI/project
selection model. Implement the same selectors where applicable to checking
and analysis:

```bash
sec check --module compiler/parser
sec analyse --module compiler/...
sec check --file compiler/parser/parser.sec
```

The meaning of the selected file depends on the command's ordinary source
scope. For check/analyse it need not be a test file; the existing semantic
module and dependency rules remain applicable.

Do not conflict with existing analysis-name/function/depth selectors,
ordinary build Target selection or existing independently defined explicit
source-file commands. This correction does not make an arbitrary module a
standalone build artifact, add a new module-product model, or remove
unrelated established command forms.

For sec test, the canonical new project syntax is the named Target
positional argument and explicit --module/--file selectors. Migrate
existing positional filesystem-directory/glob/test-file usages and
generated editor commands to the explicit selection forms. Do not
silently guess whether a positional name denotes a logical Target or
an old physical input; report ambiguous/obsolete usages with migration
guidance.

### § 12.7. Editor and implementation

The compiler workspace remains the sole authority for discovery and
test/module identities. An editor may generate the exact canonical
CLI invocation, including the selected logical Target/Variant/Profile,
file/module selectors, name filter and structured JSON output.

Continue to use the same test compilation and result semantics as
the CLI. A selected logical Target/Variant must not trigger an
alternate host/default plan. Update the previously unsupported
editor Run boundary only after the actual command can execute
the requested plan, and retain unavailable reasons otherwise.
Debug actions remain subject to the existing independent LT-K work.

Complete the existing LT-F2 and LT-J2 obligations, reusing a shared
project selector resolver rather than duplicating selector logic in
the compiler, test runner, LSP or editor.

Required positive and negative regression coverage includes:

- default project scope unchanged; named Target production-graph scope;
- exact and recursive canonical module selectors, including a prefix
  that is not itself a source module and short-name collisions;
- file selection from any project subdirectory, containment, nested
  project and symlink escape rejection, wrong test file kind, unresolved
  selector and invalid canonical module path;
- distinct same-module and tests/ integration selection; dependencies
  compiled/loaded but never their own tests;
- explicit project test scope combined with a Target configuration,
  including integration modules outside the production import graph;
- multiple repeated selectors, overlapping identities, --run intersection,
  deterministic selection/no duplicate execution and existing empty policy;
- all named Target Variants, selected Variant and Profile, invalid
  selection, incompatible source plan and unavailable execution without
  host fallback;
- same grammar in check/analyse, unchanged production build model;
- CLI and editor command/report parity, including editor logical
  Target/Variant/Profile selection and no alternate runner.
