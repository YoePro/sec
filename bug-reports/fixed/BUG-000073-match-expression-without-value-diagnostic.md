# BUG-000073 — Unregistered match-expression-without-value diagnostic

- Status: fixed (2026-12-05)
- Owner: `errors.diagnostics`
- Rules: `rules/tooling/diagnostics.md` § 12; `rules/control-flow/flowcontrol_match.md` § 20(1)–(3), § 39(2).

## Finding

`match expression must produce a value` was emitted without an ID or help text.
It was also a cascade: in `sec/stdlib/os/env/env.sec` `Has` it followed two
`Ok can only be returned from Result-returning function` errors on the arms
(BUG-000074). An exhaustiveness error produced the same cascade.

## Resolution

Registered **S1283**, `control-flow.match-expression-without-value`, family
`control-flow`, mandatory Error, with guidance to give every continuing arm a
value of one common type or to end it with return, break or continue. The
diagnostic is now reported only when no arm or exhaustiveness diagnostic was
reported for the same match.

## Verification

`TestMatchExpressionWithoutValueHasRegisteredID` (S1283 with help and registry
lookup) and `TestMatchExpressionWithoutValueIsNotACascade` in
internal/sema/match_value_diagnostic_test.go; the existing
`TestMatchAnalysisRejectsNilRecoveredArmWithoutPanic` still passes. Full
internal/sema, internal/diagnostics and the CLI/LSP diagnostic registry
selections pass.
