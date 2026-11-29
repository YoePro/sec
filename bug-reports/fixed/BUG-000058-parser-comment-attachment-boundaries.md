# BUG-000058 — Parser comment groups cross blank-line boundaries

## Status

Fixed, 2026-11-29.

## Report

Executable pre-fix TestParserOwnedTriviaPlacement failure: a detached heading was classified as leading and a terminal one-line block comment as inline.

## Reproduction

The regression fixtures and tests listed below retain the affected cases.
Evidence above distinguishes executed pre-fix failures from static findings.

## Expected and actual behavior

Parser-owned grammar and trivia must distinguish valid calls, detached comments
and terminal comments. Formatting must preserve literal data and uncertain
source bytes. The previous behavior violated the applicable part of this
contract; the resolution below restores it.

## Scope

- Area: parser-comment-trivia
- Rulebooks: rules/tooling/formatter.md, rules/foundations/lexical_structure.md
- Governance integration: tooling.formatter-declaration-comment-alignment
- Affected phase: parser and shared formatter source model.

## Resolution

Comment groups now stop at blank lines. Same-line classification uses token end positions; terminal one-line block comments are trailing, while comments followed by code remain inline.

Validation: full short parser/Sema/CST/formatter/traceability suites and focused
CLI/LSP formatting tests passed on 2026-11-29; focused CST/formatter race tests
and vet passed. No normative language change.

Regression files:

- internal/cst/trivia_ownership_test.go
- testdata/formatter/trivia_ownership.sec
