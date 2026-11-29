# BUG-000060 — Formatter normalizes bytes inside multiline literals

## Status

Fixed, 2026-11-29.

## Report

Static pre-fix audit only: global CRLF and tab replacements applied to complete source lines, including raw string token contents. No executable pre-fix reproduction is claimed for this finding.

## Reproduction

The regression fixtures and tests listed below retain the affected cases.
Evidence above distinguishes executed pre-fix failures from static findings.

## Expected and actual behavior

Parser-owned grammar and trivia must distinguish valid calls, detached comments
and terminal comments. Formatting must preserve literal data and uncertain
source bytes. The previous behavior violated the applicable part of this
contract; the resolution below restores it.

## Scope

- Area: formatter-lossless-source
- Rulebooks: rules/tooling/formatter.md, rules/foundations/lexical_structure.md
- Governance integration: tooling.formatter-v2
- Affected phase: parser and shared formatter source model.

## Resolution

Line-ending normalization now operates outside literal tokens. CST-owned physical-line layout treats multiline literal continuations as opaque. Ordinary output is validated against the exact original literal-token multiset. Regression covers raw CRLF, tabs, trailing spaces, blank lines, widths 2/4/6 and idempotence.

Validation: full short parser/Sema/CST/formatter/traceability suites and focused
CLI/LSP formatting tests passed on 2026-11-29; focused CST/formatter race tests
and vet passed. No normative language change.

Regression files:

- internal/formatter/lossless_snapshot_test.go
- testdata/formatter/lossless/sensitive.sec
- internal/formatter/vertical_spacing_test.go
