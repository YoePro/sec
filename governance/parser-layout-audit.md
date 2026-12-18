# Parser layout policy audit — 2026-12-18

Owner: `frontend.parser-long-term` in `parser.yaml`.

This records the completed newline-policy audit. It is not a second checklist.
The canonical basis is lexical_structure.md §§2–4 and grammar.md §46: newlines
are whitespace except where the owning production makes layout relevant.

## Explicit grammar decisions

`internal/parser/layout_policy.go` owns these decisions. Token-kind and grammar
recognition remain with the construct parser; the policy does not infer types.

| Policy | Canonical basis | Meaning |
| --- | --- | --- |
| `layoutJoin` | grammar.md §61A(2) | The handle identifier follows `join` on the same line. |
| `layoutUnsafeCall` | grammar.md §91(2) | A block-less unsafe call begins on the marker's line; a block is a separate production. |
| `layoutRangeUpperBound` | grammar.md §17(3), MD-011 | The optional upper bound starts on the range operator's line. |
| `layoutAttachedExpression` | grammar.md §§69.1,76(2),78(1) | Quantity/bit suffixes and explicit generic-call brackets touch their predecessor. |
| `layoutQuantityBody` | grammar.md §§69.1,78(1) | The complete quantity annotation closes on its opening line. |
| `layoutStructLiteralItem` | grammar.md §21(2) | A line break after the complete preceding field can separate literal fields. |
| `layoutEnumItem` | grammar.md §46(3) | A later-line enum member can follow without a comma. |
| `layoutRegisterItem` | grammar.md §46(3) | A later-line register field can follow without a comma. |
| `layoutUnitDeclarationSuffix` | grammar.md §§25,46(3) | A bare unit declaration does not absorb a following line as its optional carrier/category. |
| `layoutUnitMetadataValue` | grammar.md §26(2) | `TokensUntilLineEnd` ends at the physical line of the value header's colon. |
| `layoutOpaqueDeclarationSuffix` | parser_recovery.md §26 | The existing bodyless compiler-owned declaration boundary stays explicit. |
| `layoutDereferenceStatement` | grammar.md §85(3) | A later-line `*` starts a statement only when structural lookahead proves an assignment target. |

Optional bare-return recovery uses the same canonical expression/statement
start sets as other expression owners. It cannot consume a reliable following
statement, nor reject a valid next-line reference or lambda just because that
token can also begin a statement. Typed declaration groups continue to use
their grammar discriminator (a named initializer), not a newly invented line
terminator. Existing documentation attachment/blank-line semantics remain in
their lexical owner.

## Ordinary whitespace and corrected restrictions

- Contract heads, `regex`/`scale` arguments and ordinary value-contract
  expressions continue across lines. Regex language validation remains MD-010;
  admitting its expression syntax does not implement a regex engine.
- Named reference/function bases, callable return types and declaration type
  parameters continue across lines. Structural lookahead distinguishes a
  callable type (`fn(`) from a named following declaration (`fn Name`).
- Ordinary unit annotations use their token alphabet and enclosing delimiters;
  their type syntax does not inherit the quantity suffix's same-line rule.
- Struct field layout modifiers, interface setter error types, optional literal
  panic messages, postfix mutation aliases and empty inline thread configuration
  with a following callable use ordinary whitespace. Register shadow modifiers
  may also span whitespace; a following colon proves a new identically named
  field and keeps it separate.
- Contextual `unreachable` follows expression continuation/assignment syntax;
  a newline alone cannot turn an ordinary identifier expression into a terminal
  statement. A multiline `match` initializer is not a missing initializer.
- A generic-call bracket separated by whitespace stays indexing. The formatter
  preserves this distinction, including when the indexed value is called.
- Field separation is measured after the last real token of the complete field,
  not after the first token of its expression. Newlines inside raw strings or
  calls do not separate the next field on that same ending line.
- Shallow match fields require commas (grammar.md §58). Later-line adjacency
  records a missing-comma repair and stays erroneous; it is not the struct
  literal exception. Declared fields, arguments, arrays and sets retain their
  existing required-separator diagnostics.

## Source-line comparisons outside the grammar policy

`sameSourceLine`, `startsLaterSourceLine` and `sourceTokensTouch` share the
lexer's exclusive token end positions, with source-file identity. Remaining
physical-coordinate decisions were reviewed in these categories:

| Category | Reviewed responsibilities | Why it is not a new grammar exception |
| --- | --- | --- |
| Recovery | statement/condition tails, rejected interface fields, missing signatures/payloads, enum bodies, generic/member/capture skips, stray braces, legacy extra underlying types and word-move syntax | These paths already diagnose malformed source and use bounded sibling/enclosing recovery; they do not admit a valid program because of a newline. |
| Diagnostic locations | interpolation positions, diagnostic identity/deduplication, source ordering, retained token ranges | Coordinates identify source; they do not select a production. |
| Comments and documentation | first-token columns, trivia attachment, inline block comments and adjacent documentation groups | These implement lexical_structure.md §5 and parser_recovery.md's explicit malformed-brace rules. |

The named-thread-configuration missing-marker lookahead remains a recovery
candidate only: the owning spawn/consuming-argument rules still reject a missing
ownership marker. The successful explicit configuration form has no added line
restriction.

## Validation surface

- `internal/parser/layout_policy_test.go`: parse-shape equivalence under space,
  LF, CRLF and CR; explicit layout exceptions; generic call versus index-call;
  complete-item separator positions and negative required-comma cases.
- `internal/formatter/parser_layout_policy_test.go`: parsed shape preservation
  and formatting fixed points for newly admitted continuations and index calls.
- `cmd/compiler/parser_layout_policy_test.go`: real CLI parse acceptance.
- `cmd/lsp/parser_layout_policy_test.go`: unsaved-source semantic diagnostics and
  following declaration navigation.

Actual runs and checklist counts are recorded in the owning governance entry.

## Changed files for this point

- Policy and grammar: `internal/parser/layout_policy.go`, `grammar_metadata.go`,
  `parser.go`, `expression.go`, `type_contracts.go`, `return_statement.go`,
  `composite_literals.go`, `interface_declarations.go`, `spawn_configuration.go`,
  `struct_layout_modifiers.go`, `unit_annotations.go` (all under internal/parser/).
- Shared recovery geometry: `internal/parser/attributes.go`,
  `expression_failure_recovery.go`, `recovery_specialized.go`,
  `separator_recovery.go`, `set_literal.go`, `struct_field_recovery.go`,
  `union_recovery.go` (same directory).
- New tests: `internal/parser/layout_policy_test.go`,
  `internal/formatter/parser_layout_policy_test.go`,
  `cmd/compiler/parser_layout_policy_test.go`, `cmd/lsp/parser_layout_policy_test.go`.
- Synchronization: this audit, `governance/parser.yaml` and
  `mlir/compiler-packages-handoff.md`.
