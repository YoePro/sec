# Compiler-owned test discovery

The server advertises `capabilities.experimental.testDiscovery` during
initialization. It identifies the `sec/tests` request, supported discovery
scopes (`file`, `module`), Run/Debug action metadata, and the current absence of
execution/debug support. This extension supplies discovery metadata; it does
not implement the VS Code test UI or a second test runner.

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
explicit logical Target/Variant context is retained when it resolves in the
workspace and has not been superseded by a source target directive. A client must preserve this context and revalidate the current
snapshot before execution; it must not join identity components into a display
string, treat the name filter as a module selector or substitute a host build.
The selection is metadata, not a new CLI argument grammar or a transportable
proof that the compiled artifact exists.

Both actions currently report `available: false`, with the outstanding
editor-to-`sec test` execution wiring stated in `reason`. Debug also names
its missing debugger integration. Do not construct debug flags, launch another
runner or display an enabled execution control from this metadata. `sec test`
now builds the compiler-generated static harness and runs it through the
hosted execution provider; editor execution must use that canonical
compilation/result path (`sec test --json`), never a second runner.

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
