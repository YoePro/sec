# BUG-000074 — `Ok`/`Err` rejected in Result-producing match arms

- Status: fixed (2026-12-05)
- Owner: `frontend.match-v2`
- Rules: `rules/corrections/applied/return-context-ownership-forwarding-correction-20260903.md` § 6;
  `rules/control-flow/flowcontrol_match.md` § 20(1)–(3), § 21; `rules/errors/errorhandling.md` § 5.

## Finding

```sec
fn Has() Result[bool, EnvError] {
    let found := try Find()
    return match found {
        Some(_) => Ok(true)
        None    => Ok(false)
    }
}
```

was rejected with `Ok can only be returned from Result-returning function` on
both arms (found in `sec/stdlib/os/env/env.sec`). The return statement passed
its Result type to the match, but arm results were inferred without context,
so `Ok`/`Err` fell to the context-free inference path.

## Resolution

A value-producing match with an expected `Result` type (a Result return or a
typed Result initializer) now analyzes each continuing arm result — expression
arm or final value of an arm block — against that Result, like a direct
`return Ok(...)`. Payload checks are unchanged (`Ok(1)` for
`Result[bool, E]` is rejected), and `Ok` without a Result context remains
rejected. Other expected types are not affected.

## Verification

`TestMatchArmsConstructExpectedResult` in
internal/sema/match_result_arms_test.go (return with `try`, typed initializer,
mixed expression/block arms; wrong payload and untyped context rejected).
Full internal/sema passes (35 s); CLI/LSP match selections pass.
