package sema

import "testing"

// A closure keeps what it borrows until its last use, wherever it is copied,
// stored, passed or returned, and not until the end of its scope.
// Rules: rules/memory/borrowing.md §§ 8.1(7), 8.1(9), 8.2, 15.4;
// rules/declarations/lambda-functions.md §§ 18, 20, 23-24.
func TestClosureBorrowLivenessConformance(t *testing.T) {
	prelude := `type Holder struct {
    Run: fn() int,
}
fn Call(f: fn() int) int {
    return f()
}
fn Same(f: fn() int) fn() int {
    return f
}
`
	body := func(text string) string {
		return "fn F(flag: bool) int {\n    let mut x := 1\n    let f := capture(ref x) fn() int { return *x }\n" + text + "\n    if flag { return 1 }\n    return x\n}"
	}
	checkConformance(t, prelude, []conformanceCase{
		{"write after the last call", body("    let v := f()\n    x = v + 1"), ""},
		{"write before the last call", body("    x = 2\n    discard f()"), "borrow"},
		{"never called", body("    discard f\n    x = 2"), ""},
		{"copy used later", body("    let g := f\n    x = 2\n    discard g()"), "borrow"},
		{"copy finished", body("    let g := f\n    discard g()\n    x = 2"), ""},
		{"struct used later", body("    let h := Holder { Run: f }\n    x = 2\n    discard Call(h.Run)"), "borrow"},
		{"struct finished", body("    let h := Holder { Run: f }\n    discard Call(h.Run)\n    x = 2"), ""},
		{"array used later", body("    let h: (fn() int)[1] := [f]\n    x = 2\n    let g := h[0]\n    discard g()"), "borrow"},
		{"array finished", body("    let h: (fn() int)[1] := [f]\n    let g := h[0]\n    discard g()\n    x = 2"), ""},
		{"passed to a call", body("    discard Call(f)\n    x = 2"), ""},
		{"returned and used later", body("    let g := Same(f)\n    x = 2\n    discard g()"), "borrow"},
		{"returned and finished", body("    let g := Same(f)\n    discard g()\n    x = 2"), ""},
		{"option used later", body("    let o := Some(f)\n    x = 2\n    if o is Some(g) { discard g() }"), "borrow"},
		{"option finished", body("    let o := Some(f)\n    if o is Some(g) { discard g() }\n    x = 2"), ""},
		{"used on one path only", body("    if flag {\n        discard f()\n    } else {\n        x = 2\n    }"), ""},
		{"used by the next iteration", body("    for i in 0..3 {\n        discard f()\n        x = i\n    }"), "borrow"},
		{"used in defer", body("    defer { discard f() }\n    x = 2"), "borrow"},
		{"captured by another closure", body("    let g := capture(f) fn() int { return f() }\n    x = 2\n    discard g()"), "borrow"},
		{"other closure finished", body("    let g := capture(f) fn() int { return f() }\n    discard g()\n    x = 2"), ""},
		{"mutable capture blocks reads", "fn F() int {\n    let mut x := 1\n    let mut f := capture(ref mut x) fn() void { *x += 1 }\n    let y := x\n    f()\n    return y\n}", "borrow"},
		{"mutable capture finished", "fn F() int {\n    let mut x := 1\n    let mut f := capture(ref mut x) fn() void { *x += 1 }\n    f()\n    let y := x\n    return y\n}", ""},
	})
}
