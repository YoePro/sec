# MD-160 — canonical project module, file and test selectors

- Date: 2026-12-30
- Revision: 1.0
- Status: Owner-approved decision; normative correction and implementation handover
- Target version: 0.1.1
- Repository baseline: `079c010b0cefc6ca352a1110265e77e2c2749a44`
- Governance: `tooling.language-testing`, TEST-000054 (LT-J2), TEST-000056 (LT-F2)

## § 1. Scope

MD-160 resolves the module/path selection syntax delegated by testing.md
§ 28.3 to the canonical CLI/project model and the named project Target
selection needed by § 26.4 and editor testing.

Use options C and D together: positional logical Target selection,
explicit module selection by canonical import path, and the separately
approved explicit file selection. These choices do not change source
module identity, visibility, import rules, testing semantics, or the
ordinary production build model.

## § 2. Canonical project selector syntax

### § 2.1 Logical Target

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

### § 2.2 Explicit module selector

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

### § 2.3 Explicit file selector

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

## § 3. Default scope and explicit selection

### § 3.1 Project default

With neither a named Target nor an explicit selector, preserve the
existing project test scope in testing.md § 28.2:

- white-box tests in project production modules;
- integration-test modules under the project's tests/ tree.

Continue to exclude imported standard-library and other external
dependencies' own tests from default discovery.

### § 3.2 Named Target default

With a named Target and no module/file selector, select the white-box
tests of the project's production modules in that Target's resolved
production import graph, for the applicable selected Target/Variant
plans. The scope is based on canonical module identity and the selected
source graph, not on physical directory similarity.

Do not infer integration tests from imports or automatically include
all tests/ modules merely because they import a module in the graph.

### § 3.3 Explicit scope and Target context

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

### § 3.4 White-box and integration identity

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

### § 3.5 External dependency boundary

Explicit and recursive module selectors, and exact file selectors, may
select only test sources belonging to the active project. Imported
standard-library, platform and other external dependencies may be
compiled/loaded as necessary, but their own tests are not selected,
even by an explicit selector in the importing project.

To test a dependency as its own test scope, select its own governing
project. Do not bypass project ownership, source selection or visibility
by naming a physical file or alias outside the project.

## § 4. Composition and filtering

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

## § 5. Target, Variant, Profile and execution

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

## § 6. Shared CLI model and migration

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

## § 7. Editor and implementation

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

## § 8. Normative and governance integration

1. Amend cli.md with the shared canonical project module/file selectors,
   named sec test Target form, accepted scopes and command distinctions.
2. Cross-reference these selections in projects.md §§ 13, 18, 20–22,
   25, modules.md § 7, and testing.md §§ 26.4, 28.2–28.7, 39.5–39.7.
   Preserve existing stable paragraph numbering and reference authority.
3. Update governance-v2 points TEST-000056 and TEST-000054 under
   tooling.language-testing in governance/testing.yaml, using the
   accompanying merge supplement. Reconcile existing CLI and editor
   consumers, including the previously implemented LT-J historical
   evidence; do not duplicate the work or mark new behavior implemented
   based on the old command evidence.
4. Remove MD-160 from missing-decisions.yaml only after normative
   integration and governance synchronization. The design decision is
   closed; the remaining implementation points stay open until verified.
