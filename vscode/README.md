# SEC Language Extension

This repository contains a minimal Visual Studio Code extension for the SEC language.

## Features

- Syntax highlighting for `.sec` and `.se` files
- SEC file icons in light and dark VS Code themes
- Comment support for `//` line comments and `/* ... */` block comments
- Keyword highlighting for SEC language constructs
- Current grammar coverage for modules, imports, target directives, functions,
  structs, impl blocks, properties, enums, match/switch/if/for/while, units,
  numeric literal suffixes and common operators
- Unit highlighting for `decimal<m>`, shorthand `<m>`, unit declarations,
  categories (`physical`, `currency`, `other`) and metadata such as `Dimension`,
  `Scale`, `System`, `LongName`, `Symbol`, `BaseUnit`, and `Status`
- Type highlighting for built-in SEC types
- String interpolation highlighting for `$"..."`
- Format on save through the SEC language server.
- Compiler-owned test discovery in the native VS Code Test Explorer.

## Language Highlights

SEC is a compiled language with a strong static and semantic type system. The syntax supports:

- `let` / `let mut`
- `type` declarations with range contracts and units of measure
- generics like `Result[T,E]`, `Vec[T]`, `Map[K,V]`, `Option[T]`
- explicit unsafe code
- properties, methods, interfaces, and delegation
- `void`, `decimal`, `decimal128`, `(u)int128`, `(u)int256`, `rune`, and other primitive types

## Language Server Direction

The extension starts the compiler-owned stdio language server for semantic
editor features alongside TextMate syntax highlighting.

The intended source-code server path is a Sec Language Server Protocol (LSP)
process, for example `sec lsp` or `sec-lsp`, that reuses the compiler's lexer,
parser, formatter, semantic analyzer and diagnostics. The VS Code extension
should talk to that server over stdio instead of reimplementing compiler logic
in TypeScript.

This repository now contains a first server entrypoint at `cmd/lsp`. Build it
with:

```bash
go build -trimpath -o bin/lsp-sec ./cmd/lsp
GOOS=windows GOARCH=amd64 go build -trimpath -o bin/lsp-sec.exe ./cmd/lsp
```

When the extension is installed/copied, put the language-server binaries in the
extension root:

```text
~/.vscode-server/extensions/sec-lang.sec-syntax/bin/lsp-sec
C:\Users\Accountname\.vscode\extensions\sec-lang.sec-syntax\bin\lsp-sec.exe
```

The extension first checks the `sec.languageServer.path` setting. If that is
empty, it looks for `bin/lsp-sec` or `bin/lsp-sec.exe` inside the extension. In
repo-development mode it also checks `../bin/lsp-sec`.

Example user setting on Windows:

```json
{
  "sec.languageServer.path": "C:\\Users\\Accountname\\.vscode\\extensions\\sec-lang.sec-syntax\\bin\\lsp-sec.exe"
}
```

Initial LSP features should be:

- parse and sema diagnostics with file-aware locations
- warnings for deprecated or obsolete units
- document formatting on save through the language server
- hover text for unit metadata such as `LongName`, `Symbol`, `Dimension`, and
  `Scale`
- completion for keywords, units, types, functions, enum values, and metadata
  fields

## Files

- `package.json` - VS Code extension manifest
- `language-configuration.json` - bracket and comment rules
- `images/sec-language.svg` - default language file icon
- `syntaxes/sec.tmLanguage.json` - TextMate grammar for syntax highlighting

## Usage

1. Open the repository in VS Code.
2. Run the `Extensions: Load Extension` command or use the VS Code Extension Development Host.
3. Open a `.sec` file and verify syntax highlighting.

## Contributing

Contributions are welcome. Please open issues or pull requests for grammar improvements, support for additional SEC syntax, or language server integration.

### Optional parameter analysis

`sec.analysis.parameters.hover` selects `off` (default), `concise`, or
`detailed`. Concise hover reports the resolved parameter's access, lifetime,
ownership demand, or incomplete analysis. Detailed hover includes capability
requirements, precision, and the compiler's narrowing candidates and blockers.
This information is available on parameter declarations/uses and callable
hovers; it comes from Sema, including transitive call demand.

`sec.analysis.parameters.advisories` selects `off` (default), `info`, `warning`,
or `error` for A2001 large-value parameter advice. This setting affects LSP
presentation only. Language-safety errors remain visible and compiler validity
is unchanged. Changes take effect without restarting the language server and
refresh diagnostics on open documents. The analysis depth continues to follow
`[analysis].lsp_depth` in `.sec/sec.toml` (`interactive`, `standard`, or `deep`).

Other LSP clients can send the same settings at initialization as
`{"analysis":{"parameters":{"hover":"concise","advisories":"info"}}}`,
or in `workspace/didChangeConfiguration` under `settings.sec`. Partial updates
preserve unspecified choices; unsupported values preserve previous choices.

## Active project target

Run **SEC: Select Project Target** from the Command Palette or click the SEC
status-bar item. The choices come from the project's `.sec/sec.toml` targets
and declared variants. The picker also offers declared build profiles (or the
project default). Selecting a variant/profile immediately refreshes analysis and
platform member completion without restarting the server. Selection is scoped
to the project; an explicit source `#target` keeps precedence for that document.
**Automatic target** restores the existing source/project default resolution.

For target-independent documents, diagnostics also identify the project output
variants on which an issue occurs, including variants sharing the same platform.
These background comparisons refresh on open, save, target switches, and watched
project configuration changes. While editing, retained comparison results are
invalidated until the next save.

Other clients can call `sec/targets` with `{ "uri": "file:///…/main.sec" }` to
receive options containing `logicalTarget`, `variant`, `os`, `arch`,
`pointerWidthBits`, `active`, and declared `profiles`. Call `sec/selectTarget` with the same URI and
the chosen `logicalTarget`, `variant`, and optional `profile` override; empty
strings for all three restore automatic
resolution. Invalid choices return JSON-RPC `-32602` and preserve the selection.
The initialize response advertises `experimental.targetSelection`.

### Target status and comparison

The Explorer's **SEC Target Comparison** view shows the active SEC document's
stored comparison, with one row per logical target/output variant. Rows show
the active analysis target, error/warning counts and expandable diagnostics;
click a diagnostic to open its source range. Target rows also show platform
and pointer-width details. Use the view's target-selection and refresh actions
to switch targets or reread the current results.

An unavailable comparison is shown explicitly, never as zero errors. Results
refresh after a pause in typing, as well as on open/save, target-switch and
project changes. Editing invalidates the view immediately; comparisons use the
latest unsaved source and dependency overlays. Each document has at most one
running comparison and one pending version. A clean row means the stored diagnostics contain no
errors, not that every possible target safety proof or lowering is complete.

Other clients can request `sec/targetStatus` with
`{ "textDocument": { "uri": "file:///…/main.sec" } }`.
The response has `uri`, document `version`, `state` (`current` or `unavailable`),
`active`, canonical target `options`, and `targets`. Each target row contains
its compiler-provided `name`, `active`, `current`, optional canonical `option`
and `diagnostics`. An unavailable row has `current: false` and
`diagnostics: null`; a completed clean row has `current: true` and
`diagnostics: []`. The read-only request neither starts analysis nor selects
a target. Initialize advertises `experimental.targetStatus`.

Run `npm run test:target-status` for the headless client-state regression.


### Native Test Explorer

Opening a SEC document activates the **SEC Tests** controller in VS Code's
Testing view. It requests `sec/tests` module metadata from the language server;
there is no editor-side Sec parser, filename-based test detection, project-wide
source scan, or independent runner. Tests in the open document's module,
including closed and unsaved sibling files, appear under their compiler-provided
source file with their name, category, selected target and UTF-16 source range.
Clicking a test navigates to that source range. Equal display names, slashes,
Unicode and equal module names in different projects retain distinct structured
identities. Duplicate discoveries from open anchors are merged only when the
compiler metadata and selected target agree.

Use the native Testing refresh button or **SEC: Refresh Tests** to refresh.
Text changes, opened/closed documents, watched source/manifest changes, project
Target selection, configuration and language-server lifecycle changes invalidate
the old tree immediately. Requests are debounced and cancellable; late responses
for older source versions or targets cannot repopulate the tree. Discovery is
limited to modules anchored by open SEC documents because the canonical LSP
currently provides file/module discovery, not project-wide enumeration. Closing
all SEC documents clears this discovered view. Older servers without the
advertised discovery capability leave the tree empty and explain why in the
**SEC Tests** output channel.

Run is available for compiler-admitted plans and uses the existing `sec test`
native pipeline. Named Target/Variant/Profile selections use explicit canonical
project file selectors and the compiler-provided project working directory. Before
launch, dirty project documents are saved and the compiler revalidates the selected
snapshot. Changed plans prevent execution; foreign or otherwise unavailable plans
retain their reason without falling back to the host. Results must match the
requested named plan before the UI publishes success.

Run commands do not use a shell. The compiler's JSON reports map passed, failed,
skipped, not-run, unavailable and execution-fault outcomes. Debug remains separately
unavailable until the debugger integration exists. Compilation errors remain in
Problems and the SEC Tests output; no skipped/unavailable result becomes a pass.

Validation:

```sh
npm --prefix vscode run compile
npm --prefix vscode run test:testing
npm --prefix vscode run test:target-status
```

The headless tests exercise the VS Code testing API lifecycle, cancellation,
stale/invalid/malformed/foreign-target responses and an actual `-trimpath` stdio
LSP server. They require the checked-out Go toolchain and extension development
dependencies. With `SEC_MLIR_BIN` configured and clang on linux/amd64, they also
execute actual Sec tests through real LSP metadata, Test Explorer Run and native
CLI execution, including a non-default build profile. They do not launch a
graphical Extension Development Host.
