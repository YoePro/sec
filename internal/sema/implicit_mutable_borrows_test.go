package sema

import "testing"

// A `ref mut` argument needs no marker at the call, so a binding passed that
// way has no constant value afterwards; one passed by value or shared keeps
// it.
//
// Rules:
//   - rules/memory/borrowing.md — § 15.2(3)
//   - rules/control-flow/flowcontrol_if.md — § 20
func TestUnmarkedMutableBorrowEndsConstantValue(t *testing.T) {
	const prelude = `
type Hook struct {
    Run: fn(ref mut int) void,
}
type Tool struct {
    N: int,
}

impl Tool {
    fn Raise(n: ref mut int) void {
        *n += self.N
    }
}

fn Bump(n: ref mut int) void {
    *n += 1
}
fn Look(n: ref int) int {
    return *n
}
fn Take(n: int) int {
    return n
}
fn Both(n: int, m: ref mut int) void {
    *m += n
}
`
	after := func(call string) string {
		return `    let mut z := 0
    ` + call + `
    if z == 1 {
        return 1
    }`
	}
	const never = "unreachable"
	checkConformance(t, prelude, []conformanceCase{
		{"mutable borrow", fnBody("", after("Bump(z)")), ""},
		{"marked mutable borrow", fnBody("", after("Bump(ref mut z)")), ""},
		{"method argument", fnBody("t: Tool", after("t.Raise(z)")), ""},
		{"function value", fnBody("f: fn(ref mut int) void", after("f(z)")), ""},
		{"field function value", fnBody("h: Hook", after("h.Run(z)")), ""},
		{"second parameter", fnBody("", after("Both(1, z)")), ""},
		{"by value", fnBody("", after("discard Take(z)")), never},
		{"shared borrow", fnBody("", after("discard Look(z)")), never},
		{"loop condition", fnBody("", `    let mut z := 0
    while z < 5 {
        Bump(z)
    }
    if z == 5 {
        return 1
    }`), ""},
	})
}
