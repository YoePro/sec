# Sec Command-Line Interface

## Status

Normative tooling rulebook, revision 1.7 (2026-12-08; § 11 `sec contracts`); revision 1.6 (2026-11-26; § 10 `sec platform target`).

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

# § 3. Command registry

§ 3(1) The compiler owns one authoritative command registry: command name,
recorded aliases, synopsis lines, a one-line purpose and command-specific
details. The dispatcher, the usage synopsis, `sec help` and every
command-specific help render from that registry, so parser behavior and
displayed help cannot diverge; a divergence is a defect.

§ 3(2) The analysis-name registry of § 5.2 is part of the same authority: the
`sec analyse` parser, its help, the human report and the JSON report use it.

§ 3(3) The public commands of Sec 0.1 are `check`, `analyse`, `build`,
`test`, `fmt`, `init`, `diagnostics`, `emit-ir`, `emit-sec-mlir`,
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
profile/allocation facts, scope provenance, target triple/ABI and canonical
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
