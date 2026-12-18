# Recovery-aware Sema admission

Owner: `frontend.parser-long-term` in `governance/parser.yaml`.
Rules: `rules/compiler/parser_recovery.md` §§11,14–15,76.1–76.4,82.2–82.3,82.8.

The original Sema traversal requirement is implemented as one admission policy,
not a separate ledger of per-node implementation points.

## Admission boundaries

- `Program.RecoveredSyntax` preserves diagnosed production identities without
  replacing their retained AST shapes. It is always produced, including when
  optional formatter syntax ranges are disabled. This covers virtual call/group/
  literal delimiters as well as invalid-node placeholders. Parser checkpoints
  roll back speculative entries; publication filters unreachable and duplicate
  identities. CLI/LSP source assembly and detached LSP parse-cache copies retain
  the metadata on their own syntax pointers.
- Sema seeds a request-local admission cache from that provenance. Structural
  admission also recognizes every retained `Invalid` flag, recovery placeholder,
  invalid type argument and missing callable/parameter/binding identity.
  Cancellation is polled during traversal; semantic metadata and lexer token
  contents are not recursively interpreted as AST syntax.
- Ordinary and context-shaped inference check the complete expression before
  visiting its operands. An invalid later argument therefore cannot leave an
  earlier call, move, borrow, allocation or unsafe authorization committed.
  Invalid lambda/block/spawn creation includes its owned body in admission.
  Original invalid expression pointers receive internal `InvalidType` facts;
  public resolved-type queries continue to withhold those as usable types.
- Executable statements are admitted before mutation, transfer, cleanup and flow
  recorders. Stable binding names retain poisoned symbols with no resource
  responsibility. Statement bodies are separate traversal regions when their
  surrounding production is valid; ordinary function/impl/interface declaration
  recovery keeps its specialized member boundaries and valid siblings.
- Invalid callable headers do not become shortened overloads. Their stable names
  can retain poisoned tooling symbols, and dependent calls do not become unknown
  function/type cascades. A valid overload of the same name remains usable.
- Invalid statements publish no validated continuation fact. Invalid returns
  cannot establish termination/return-cleanup; following independent statements
  remain analyzable. Missing-return diagnostics are withheld when recovery makes
  the function body's return coverage unknown.
- The lexer/parser retain ownership of already emitted root diagnostics. Tests
  that formerly expected a second Sema character-literal diagnostic now require
  only the independent operator error. The Sema storage-contract validator is
  still tested separately with unattributed AST inputs; canonical recovered
  storage syntax produces no duplicate Sema error or constrained storage.

## Acceptance and limits

Regression coverage includes nested owning calls, typed/inferred bindings,
assignments, reference creation, unsafe calls, arrays/structs, condition heads,
lambda captures, virtual call/group/array closers, invalid signatures and valid
overloads, ErrorType publication, continuing flow, cache cloning, sibling source
assembly, unsaved LSP diagnostics/navigation, and CLI IR rejection/no artifact.
The owning YAML records the commands and actual validation results.

Batch parsing errors still prevent code generation. This does not claim new
executable lowering support. The two existing partial parser-retention items
remain partial: productions still dropped by specialized parser paths are not
silently counted as retained syntax by this policy. The user-deferred fuzz
campaign remains a separate open requirement. No new normative decision or
P20–P24 dependency was introduced.

## Changed files for this point

Production:

- `internal/ast/ast.go`
- `internal/parser/parser.go`
- `internal/parser/syntax_ranges.go`
- `internal/parser/recovery_checkpoint.go`
- `internal/sema/recovery_admission.go`
- `internal/sema/analyzer.go`
- `internal/sema/analyzer_inference.go`
- `internal/sema/analyzer_let_bindings.go`
- `internal/sema/analyzer_function_body.go`
- `internal/sema/generic_scopes.go`
- `internal/sema/type_references.go`
- `internal/sema/statement_flow_facts.go`
- `internal/lsp/server/module_sources.go`
- `cmd/lsp/main.go`
- `cmd/lsp/import_sources.go`
- `cmd/compiler/module_sources.go`
- `cmd/compiler/import_sources.go`

Tests:

- `internal/parser/sema_recovery_provenance_test.go`
- `internal/sema/recovery_admission_test.go`
- `internal/sema/analyzer_test.go`
- `internal/lsp/server/recovery_provenance_test.go`
- `cmd/lsp/parser_sema_recovery_test.go`
- `cmd/compiler/parser_sema_recovery_test.go`

Governance and coordination:

- `governance/parser.yaml`
- `governance/parser-sema-recovery-audit.md`
- `mlir/compiler-packages-handoff.md`

Pre-existing and concurrent changes in these files remain attributed to their
owners; this inventory identifies files touched by this point, not ownership of
their entire current worktree diffs. No manual `/tmp` files were created.
