# BUG-000077 — LSP loaded core test files into production analysis

- Status: fixed (2026-12-06)
- Owner: `frontend.ownership-v2` (LSP ownership quick fixes)
- Rules: `rules/tooling/testing.md` §§ 4.3–4.4, 28.4; `rules/library/core-library.md`.

## Finding

The LSP loaded implicit core with every `sec/core/*.sec`, including
`sec/core/types_test.sec`. Since the production-compilation check for test
declarations landed (commit 9b6b7ad6), each analysis that assembled core
reported "test declarations require a TestCompilationPlan; this is a
production compilation" for core's own tests. The ownership quick fixes
re-analyze the edited document and require zero errors, so they were never
offered (TestOwnershipCodeActions* failed on a clean HEAD). The CLI was not
affected: parseCoreLibrary already filters with productionDependencySources.

## Resolution

resolveCoreSources in cmd/lsp/main.go keeps only production core sources
(no `_test.sec`), matching the CLI.

## Verification

TestLSPImplicitCoreExcludesCoreTests (cmd/lsp/core_test_sources_test.go);
the TestOwnershipCodeActions* tests pass again.
