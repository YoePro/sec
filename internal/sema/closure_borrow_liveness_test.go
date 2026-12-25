package sema

import "testing"

// A closure borrows what it captured by reference, and what the references it
// captured by value refer to, until its last required use.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 8.1(4), 8.1(7)-(9), 8.2, 20
//   - rules/declarations/lambda-functions.md — §§ 20, 23
func TestClosureBorrowsEndAfterItsLastUse(t *testing.T) {
	prelude := `
type H struct { F: fn() int }
type Freed struct { S: ref int }
impl Freed { free { if *self.S == 3 { panic "x" } } }
fn Flag() bool { return true }
fn Keep(f: fn() int) fn() int { return f }
fn Pack(f: fn() int) H { return H { F: f } }
fn Maybe(f: fn() int) Option[fn() int] { return Some(f) }
`
	body := func(text string) string {
		return "fn F() void {\n let mut n := 1\n\n" + text + "\n}"
	}
	const read = " let f := capture(ref n) fn() int { return *n }\n"
	checkConformance(t, prelude, []conformanceCase{
		{"finished", body(read + " discard f()\n n = 2"), ""},
		{"used later", body(read + " n = 2\n discard f()"), "borrowed"},
		{"mutable finished", body(" let mut f := capture(ref mut n) fn() void { *n += 1 }\n f()\n n = 2"), ""},
		{"mutable used later", body(" let mut f := capture(ref mut n) fn() void { *n += 1 }\n n = 2\n f()"), "borrowed"},
		{"copied", body(read + " let g := f\n discard f()\n n = 2\n discard g()"), "borrowed"},
		{"in a struct", body(read + " let h := H { F: f }\n discard f()\n n = 2\n discard h.F()"), "borrowed"},
		{"stored in a field", body(" let mut h := H { F: fn() int { return 1 } }\n" + read + " h.F = f\n n = 2\n discard h.F()"), "borrowed"},
		{"returned by a call", body(read + " let g := Keep(f)\n n = 2\n discard g()"), "borrowed"},
		{"packed by a call", body(read + " let h := Pack(f)\n n = 2\n discard h.F()"), "borrowed"},
		{"payload", body(read + " match Maybe(f) {\n Some(g) => {\n n = 2\n discard g()\n }\n None => { }\n }"), "borrowed"},
		{"appended", body(read + " let mut l: list[fn() int] := []\n discard l.Append(f)\n n = 2\n let g := l[0]\n discard g()"), "borrowed"},
		{"loop", body(read + " for _ in 0..<2 {\n discard f()\n n = 2\n }"), "borrowed"},
		{"deferred", body(read + " defer { discard f() }\n n = 2"), "borrowed"},
		{"reference captured by value", body(" let r := ref n\n let f := capture(r) fn() int { return *r }\n n = 2\n discard f()"), "borrowed"},
		{"reference captured by value finished", body(" let r := ref n\n let f := capture(r) fn() int { return *r }\n discard f()\n n = 2"), ""},
		{"reference captured by value lost in a call", body(" let r := ref n\n let g := Keep(capture(r) fn() int { return *r })\n n = 2\n discard g()"), "borrowed"},
		{"reference captured by value in a defer", body(" let r := ref n\n defer {\n let f := capture(r) fn() int { return *r }\n discard f()\n }\n n = 2"), "borrowed"},
		{"reference used in one closure and captured by reference in another", body(" let r := ref n\n let f := capture(r) fn() int { return *r }\n let g := capture(ref r) fn() int { return **r }\n discard f()\n n = 2\n discard g()"), "borrowed"},
		{"nested closure", body(read + " let g := capture(f) fn() int { return f() }\n n = 2\n discard g()"), "borrowed"},
		{"owner with cleanup", body(" let o := Freed { S: ref n }\n let f := capture(o) fn() int { return *o.S }\n discard f()\n n = 2"), "borrowed"},
	})
}
