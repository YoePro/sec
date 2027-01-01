# Compiler-owned test discovery

The server advertises `capabilities.experimental.testDiscovery` during
initialization. It identifies the `sec/tests` request, supported discovery
scopes (`file`, `module`), Run/Debug action metadata, that execution is
available through `sec test --json` (`executionAvailable: true`,
`executionCommand`) and that debugging is not (`debugAvailable: false`). The
server supplies discovery metadata and the canonical command; it never runs
tests itself and there is no second test runner.

Request an open document's current test compilation view:

```json
{
  "textDocument": {"uri": "file:///project/calc/calc_test.sec"},
  "scope": "module",
  "run": "addition"
}
```

`scope` defaults to `file`. `module` includes same-module sibling tests from
both disk and unsaved editor snapshots, including newly opened files. The
anchor may also be a production source file when requesting its module's test
view. The selected target/source directives and source imports use the existing
compiler workspace assembly. Tests from imported or unrelated modules are not
included. `run` is the same regular-expression name filter used by `sec test`;
names containing `/` or Unicode remain single structured identity components.
Project-wide enumeration is not a supported scope: clients must not infer the
project source universe by recursively scanning arbitrary source directories.

The result preserves the existing `compilationValid` and `tests` fields and
adds `compilationMode: "test"`, `scope` and aggregate `actions`. Each test has:

- `module`, `identity`, and `name` from Sema metadata;
- `location.uri` and `location.range`, with zero-based UTF-16 LSP positions
  derived from that source snapshot (including CRLF/Unicode);
- compiler-owned `category`: `white-box` for same-module tests, `integration`
  for tests below the owning project's root `tests/` tree. An ordinary nested
  directory named `tests` does not become an integration module;
- separate `run` and `debug` action records with `available`, `reason`, and
  `selection`.

Per-test selections carry the exact module/path identity, source file and an
anchored, escaped name filter compatible with the existing CLI selector.
Aggregate file/module selections retain the caller's name filter and a sorted
list of selected source files. Selected target OS/architecture are included;
explicit logical Target/Variant/Profile context is retained when it is the
configuration the compiler actually analyzed. A same-platform source directive
does not discard that named configuration. A directive selecting another physical
plan keeps its actual source-selected context instead.

Project selections also carry `projectRoot` (the execution working directory) and
`projectFiles` (canonical root-relative file selectors corresponding to `files`).
The shared compiler project catalog validates ownership and applicability; the
editor does not scan for modules or reconstruct these paths. A Run action carries
exactly the canonical command after the `sec` executable. For example:

```json
["test", "--json", "app", "--variant", "first", "--profile", "checked", "--target", "linux-amd64", "--run", "^(?:addition)$", "--file", "calc/calc_test.sec"]
```

Run this with the supplied `projectRoot`, not the test file's parent directory.
Project commands always use explicit `--file`; standalone non-project sources
retain their existing explicit physical-input command. A client may merge exact
name filters/files only within the same project, Target, Variant, Profile and
semantic module directory. A single selected test uses the exact command the
compiler published. Different plans never merge, even on the same OS/architecture.

`sec/selectTarget` accepts an optional `profile` invocation override; its absence
uses the project default. `sec/targets` exposes declared build `profiles`, and the
extension's target picker offers them. The same profile reaches the shared
compiler plan, observable BuildInfo metadata, cache identity and Run command.

Run availability uses the same native-provider prerequisite and build-option
capability checks as the CLI. A foreign or unsupported plan, stale selection,
unsupported Target source scope, or project snapshot the disk-backed CLI cannot
represent returns a reason with no command. Save an unsaved/new project source
or manifest and rediscover when required; no host/default plan is substituted.
Availability admits an execution attempt, not a proof that lowering or compilation
will succeed. Actual compilation/execution failures retain the CLI result model.

The extension saves dirty project documents before execution, asks `sec/tests`
again and requires the same test identities and plan selections. A changed or
unavailable snapshot prevents launch. It executes without a shell through the
existing `sec test --json` pipeline and maps passed/failed/skipped/not-run and
unavailable/fault outcomes. Named-plan reports must include matching per-module
`plan` fields before any success is published; missing or different plan metadata
is rejected. No alternate runner or semantic parser exists in the editor.

Debug always reports `available: false`
with its reason until debugger integration exists; do not construct debug
flags or launch another runner from this metadata.

The request owns a private analyzer in `CompilationTest` mode. Other editor
queries over test-only documents also select that mode through the shared
analyzer factory. Ordinary production analysis and its import/visibility rules
retain their own analyzers
and are not switched to test mode. Parser/import/Sema errors produce
`compilationValid: false` with empty tests/actions. A valid unmatched selection
produces `compilationValid: true` with empty tests/actions. Invalid parameters,
unsupported scope, invalid filter on a valid compilation, or an unopened
anchor return JSON-RPC `-32602`. A source disappearing before its range can
be mapped produces `-32801` (content modified), requiring rediscovery.
Cancellation uses the existing LSP request
cancellation path and does not publish partial metadata. Close/reopen, rename,
source changes and target changes take effect on the next request; clients
must replace, rather than merge, the old discovery result.

Authority: `rules/tooling/testing.md` §§ 6, 8, 25–28, 39, 43.6 and 46.3.
