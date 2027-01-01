# Canonical project selector resolver

`Registry` implements MD-160 scope resolution against module facts supplied by
the compiler for **one** project and CompilationPlan. It does not scan module
directories, interpret short module declarations or choose a host/default plan.

Provide each canonical `ModuleInstance` and its complete applicable source set
to `New`. External modules are excluded from selectable scope. `Select` accepts
exact or trailing-`/...` module paths and exact project-root-relative files.
Results are detached, sorted by canonical identity and deduplicated. A known
module with no applicable tests stays empty; an unresolved selector is an error.

`Scope.ModuleSources` always retains the whole applicable semantic module,
including support and other test files. `Scope.SelectedSources` filters the test
identities to run. Consumers must not compile the selected file alone. The caller
applies `--run` after resolving the union of module/file scope.

File ownership is checked lexically and after symlink resolution using the
shared project scope/layout rules. Nested project boundaries and stale support
file ownership fail closed. This initial adapter validates existing disk files;
workspace overlays remain with the compiler workspace integration.

`planning.Request.ProjectSourceRegistry` now produces the catalog using the
canonical module resolver, source-layout rules, file-target selection and plan
facts. `sec test --module/--file` consumes it, retains all test support files and
applies `--run` after scope union. The existing static harness executes the
selection; no alternate runner is introduced.

`check` and `analyse` use the same command adapter and registry, selecting
production sources (`ProductionOnly`) while `test` selects test sources
(`TestsOnly`). Explicit frontend file scope still checks mandatory module
siblings. Analysis family/function/depth filters compose with source scope.
When conformance analysis visits another physical target, it resolves the
original selectors again against that target's catalog.

TEST-000056 remains Partial. Remaining work includes workspace overlays,
named Target graph defaults, positional-input migration and TEST-000054 editor
Run parity. Named Target/Variant/Profile execution with explicit module/file
scope is implemented through the ordinary plan configuration and native runner.
Existing default/legacy filesystem discovery remains a compatibility path.
Listing distinguishes canonical identities with equal short module names; the
existing native harness still rejects selecting those modules together.

Authority: `rules/tooling/cli.md` §12; `rules/tooling/testing.md` §§26.4,28.3–28.7.
