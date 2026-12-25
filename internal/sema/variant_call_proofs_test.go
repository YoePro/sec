package sema

import "testing"

// A proven active variant survives a call that cannot reach the binding and
// ends at every call that can: a mutable borrow, a capture
// or a reference the binding itself is.
//
// Rules:
//   - rules/declarations/unions.md — §§8.1, 8.3, 8.4
//   - rules/errors/panic.md — §15.8(1)
//   - rules/memory/borrowing.md — mutation authority
func TestVariantProofsAcrossCalls(t *testing.T) {
	const prelude = `
type State union {
    Idle,
    Running(int),
}

impl State {
    fn Code() int {
        return 1
    }
}

static let mut Shared: State := State.Idle

fn Use(v: int) void {
    discard v
}
fn Log() int {
    return 1
}
fn Read(s: ref State) int {
    return s.Code()
}
fn Halt(s: ref mut State) void {
    *s = State.Idle
}
fn ByValue(s: State) int {
    if s is Idle {
        return 2
    }
    return 1
}
fn Hold(s: ref mut State) ref mut State {
    return s
}
fn Bump(n: ref mut int) void {
    *n += 1
}
fn Next() State {
    return State.Running(2)
}
`
	const match = `
    match s {
        Running(v) => {
            Use(v)
        }
    }`
	const param = `s0: State`
	proven := func(call string) string {
		return fnBody(param, `    let mut s := s0
    if s is Idle {
        s = State.Running(1)
    }
    `+call+match)
	}
	const lost = "non-exhaustive match"
	checkConformance(t, prelude, []conformanceCase{
		{"unrelated call", proven("Log()"), ""},
		{"nested unrelated calls", proven("let n := Log() + Log()\n    Use(n)"), ""},
		{"shared borrow", proven("Read(ref s)"), ""},
		{"by value", proven("ByValue(s)"), ""},
		{"shared receiver", proven("s.Code()"), ""},
		{"call in condition", proven("if Log() == 1 {\n        Log()\n    }"), ""},
		{"loop of calls loses at entry", proven("for i in 0..3 {\n        Log()\n    }"), lost},
		{"mutable borrow", proven("Halt(ref mut s)"), lost},
		{"unmarked mutable borrow", proven("Halt(s)"), lost},
		{"unmarked shared borrow", proven("Read(s)"), ""},
		{"held unmarked mutable borrow", proven("let r := Hold(s)\n    Halt(r)"), lost},
		{"scalar after an unmarked mutable borrow", fnBody("n: int", `    let mut k := n
    if k > 3 {
        Bump(k)
        if k < 2 {
            return 1
        }
    }
    let mut z := 0
    Bump(z)
    if z == 1 {
        return 2
    }`), ""},
		{"held mutable borrow", proven("let r := Hold(ref mut s)\n    Halt(r)"), lost},
		{"assigned from a call", proven("s = Next()"), lost},
		{"captured by a closure", proven("let mut f := capture(ref mut s) fn() void {\n        *s = State.Idle\n    }\n    f()"), "missing Idle"},
		{"by-value parameter", fnBody("s: State", `    if s is Idle {
        return 0
    }
    Log()`+match), ""},
		{"immutable binding", fnBody(param, `    let s := s0
    if s is Idle {
        return 0
    }
    Log()`+match), ""},
		{"mutable reference parameter", fnBody("s: ref mut State", `    if s is Idle {
        return 0
    }
    Log()
    match ref s {
        Running(ref v) => {
            Use(v)
        }
    }`), lost},
		{"static storage", fnBody("", `    if Shared is Idle {
        return 0
    }
    Log()
    match Shared {
        Running(v) => {
            Use(v)
        }
    }`), lost},
		{"impossible test after a call", fnBody(param, `    let mut s := s0
    s = State.Running(1)
    Log()
    if s is Idle {
        return 1
    }`), "unreachable"},
		{"scalar comparison after a call", fnBody("n: int", `    let mut k := n
    k = k + 0
    if k > 3 {
        Log()
        if k < 2 {
            return 1
        }
    }`), "unreachable"},
	})
}
