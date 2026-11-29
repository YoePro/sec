# BUG-000059 — Multiline calls misclassified as declaration groups

## Status

Fixed, 2026-11-29.

## Report

Executable pre-fix formatter tests reported S1047 and P2003 for an ordinary multiline call: newline-only lookahead selected a type-first declaration group.

## Reproduction

The regression fixtures and tests listed below retain the affected cases.
Evidence above distinguishes executed pre-fix failures from static findings.

## Expected and actual behavior

Parser-owned grammar and trivia must distinguish valid calls, detached comments
and terminal comments. Formatting must preserve literal data and uncertain
source bytes. The previous behavior violated the applicable part of this
contract; the resolution below restores it.

## Scope

- Area: parser-call-declaration-disambiguation
- Rulebooks: rules/foundations/grammar.md, rules/tooling/formatter.md
- Governance integration: tooling.formatter-v2
- Affected phase: parser and shared formatter source model.

## Resolution

Declaration-group lookahead now requires the first identifier followed by :=. Newlines alone cannot replace an ordinary call with a declaration. The missing-initializer negative test now establishes declaration intent with its first initialized member.

Validation: full short parser/Sema/CST/formatter/traceability suites and focused
CLI/LSP formatting tests passed on 2026-11-29; focused CST/formatter race tests
and vet passed. No normative language change.

Regression files:

- internal/formatter/lossless_snapshot_test.go
- testdata/formatter/lossless/grouped_calls.sec
- internal/parser/parser_test.go
