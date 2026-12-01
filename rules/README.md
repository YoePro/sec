# Sec rulebooks

- **Implementation governance:** `governance/governance.yaml`

This directory contains the normative Sec language and compiler rulebooks.
`language-rulebook-status.md` in the repository root is the canonical inventory
of written, planned, living, and deferred documents. Implementation progress
belongs in the applicable canonical fragment under `governance/`.

## Directory map

| Directory | Scope |
|---|---|
| `foundations/` | Language philosophy, lexical structure, grammar, names, operators, and attributes. |
| `types/` | Core type rules, contracts, defaults, and units. |
| `declarations/` | Declarations, functions, generics, interfaces, implementations, and properties. |
| `control-flow/` | Branching, loops, match, defer, and discard. |
| `collections/` | Collections and shaped values. |
| `memory/` | Ownership, borrowing, references, storage, layout, allocation, and unsafe code. |
| `errors/` | Error handling, panic, and runtime checks. |
| `concurrency/` | Tasks, threads, processes, IPC, synchronization, scheduling, and the concurrency memory/runtime models. |
| `analysis/` | Compiler analyses and their shared semantic contracts. |
| `compiler/` | Compiler architecture, pipeline, parser recovery, canonical Semantic IR, compiler verification, incremental compilation, debug information, linking, and final artifacts. |
| `mlir/` | Sec MLIR governance, dialect, lowering, version history, amendments, and implementation packages. |
| `platform/` | Target profiles, platform resolution, interrupts, inline assembly, FFI, fixed-address and volatile access, hardware-register access, and ABI rules. |
| `projects/` | Project and build organization. |
| `tooling/` | Diagnostics, formatter, source-level testing/toolchain integration, and LSP/editor integration. |
| `library/` | Core-library and standard-library contracts. |
| `versions/` | Normative version-delta books: the new language functionality a language version adds over its base; one cumulative book per minor line (`sec-0.1.x.md` collects every 0.1.x step and is renamed for 0.2 when all steps are in place). Detailed semantics stay in the feature rulebooks they name. |

## MLIR layout

The MLIR documentation is intentionally subdivided because it has several
different lifecycles:

| Path | Meaning |
|---|---|
| `mlir/sec_mlir.md` | Governance and the high-level Sec MLIR boundary. |
| `mlir/sec_mlir_dialect.md` | Current canonical dialect specification. |
| `mlir/sec_mlir_lowering.md` | Current canonical lowering specification. |
| `mlir/mlir.txt`, `mlir/mlir-optimize.txt` | General and living optimization notes. |
| `mlir/packages/` | Bounded implementation packages and their separate YAML status files. |
| `mlir/dialect-versions/` | Superseded dialect snapshots retained for history and compatibility. |
| `mlir/lowering-versions/` | Superseded lowering snapshots retained for history and compatibility. |
| `mlir/semantic-ir/` | Package-specific Semantic IR amendments. |
| `mlir/normative-sync/` | Package-specific amendments to non-MLIR rulebooks. |

New documents should be placed in the narrowest applicable directory and use
`.md` unless they extend an existing `.txt` rulebook.

## Implementation traceability

Compiler code that implements a normative language decision should cite the
canonical rulebook path in a nearby file- or function-level English comment.
When a correction document drives the change, cite that correction while it is
active; after archival, the canonical rulebook remains the durable authority.

Comments should identify the semantic reason for non-obvious parser, Sema,
ownership, control-flow, diagnostic, Semantic IR, lowering, ABI, target, or
formatter behavior. Generic infrastructure and self-explanatory mechanics do
not need artificial rule citations. Tests should carry the same traceability
where it clarifies the contract being protected. Rulebook moves require code
references to be updated in the same change.

The rule was introduced after much of the compiler existed. `go test
./internal/traceability` checks the semantic packages (parser, Sema, Semantic
IR, lowering, layout/ABI and diagnostics): a new or renamed function there must
cite a rulebook in its doc comment (a rulebook path, a `Rules:` block, a §
reference or an MD ID). Functions written before the rule are listed in
`internal/traceability/testdata/baseline.txt`. References are added to them
over time where the governing rule can be derived; code is never removed
because a reference is missing. After adding references, shrink the baseline
with `go test ./internal/traceability -run TestRulebookTraceability -update`,
which only ever removes entries. Infrastructure without a governing rule may
stay on the baseline.
