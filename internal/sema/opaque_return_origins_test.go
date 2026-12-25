package sema

import "testing"

// A callee without a visible body returns a reference that may depend on every
// input that carries one, so the caller keeps those borrows for as long as the
// result is used.
// Rules: rules/memory/borrowing.md — § 28(3)-(4); rules/memory/lifetime_analysis.md — §§ 14.7, 28.1.
func TestOpaqueReturnOrigins(t *testing.T) {
	prelude := "type Cell struct { V: int, }\ninterface Look {\n fn Mine() ref Cell\n fn Pick(other: ref Cell) ref Cell\n fn Maybe(other: ref Cell) Option[ref Cell]\n fn Try(other: ref Cell) Result[ref Cell, error]\n fn Plain(other: ref Cell) int\n}\ninterface Maker { static fn Of(c: ref Cell) ref Cell\n}\n"
	checkConformance(t, prelude, []conformanceCase{
		{"constraint receiver", "fn F[T: Look](x: ref mut T, y: T) int {\n let c := x.Mine()\n *x = <-y\n return c.V\n}", "borrowed"},
		{"view argument", "fn F(x: ref Look, c: ref mut Cell) int {\n let r := x.Pick(c)\n c.V = 2\n return r.V\n}", "borrowed"},
		{"constraint argument", "fn F[T: Look](x: ref T, c: ref mut Cell) int {\n let r := x.Pick(c)\n c.V = 2\n return r.V\n}", "borrowed"},
		{"constraint static argument", "fn F[T: Maker](c: ref mut Cell) int {\n let r := T.Of(c)\n c.V = 2\n return r.V\n}", "borrowed"},
		{"optional reference", "fn F(x: ref Look, c: ref mut Cell) int {\n let r := x.Maybe(c)\n c.V = 2\n match r {\n Some(v) => return v.V\n None => return 0\n }\n}", "borrowed"},
		{"fallible reference", "fn F(x: ref Look, c: ref mut Cell) Result[int, error] {\n let r := try x.Try(c)\n c.V = 2\n return Ok(r.V)\n}", "borrowed"},
		{"optional local escapes", "fn F(x: ref Look) Option[ref Cell] {\n let c := Cell{ V: 1 }\n return x.Maybe(ref c)\n}", "local"},
		{"known optional reference", "fn K(o: ref Cell) Option[ref Cell] { return Some(o) }\nfn F(c: ref mut Cell) int {\n let r := K(c)\n c.V = 2\n match r {\n Some(v) => return v.V\n None => return 0\n }\n}", "borrowed"},
		{"known fallible reference", "fn K(o: ref Cell) Result[ref Cell, error] { return Ok(o) }\nfn F(c: ref mut Cell) Result[int, error] {\n let r := try K(c)\n c.V = 2\n return Ok(r.V)\n}", "borrowed"},
		{"known fallible local escapes", "fn K(o: ref Cell) Result[ref Cell, error] { return Ok(o) }\nfn F() Result[ref Cell, error] {\n let c := Cell{ V: 1 }\n let r := try K(ref c)\n return Ok(r)\n}", "local"},
		{"handled fallible reference", "fn K(o: ref Cell) Result[ref Cell, error] { return Ok(o) }\nfn F(c: ref mut Cell) int {\n let r := try K(c) { Err(_) => return 0 }\n c.V = 2\n return r.V\n}", "borrowed"},
		{"tried option", "fn K(o: ref Cell) Option[ref Cell] { return Some(o) }\nfn F(c: ref mut Cell) Option[int] {\n let r := try K(c)\n c.V = 2\n return Some(r.V)\n}", "borrowed"},
		{"handled option", "fn K(o: ref Cell) Option[ref Cell] { return Some(o) }\nfn F(c: ref mut Cell) int {\n let r := try K(c) { None => return 0 }\n c.V = 2\n return r.V\n}", "borrowed"},
		{"recovered option", "fn K(o: ref Cell) Option[ref Cell] { return Some(o) }\nfn F(c: ref Cell, d: ref mut Cell) int {\n let r := try K(c) { None => ref *d }\n d.V = 2\n return r.V\n}", "borrowed"},
		{"tried ended", "fn K(o: ref Cell) Result[ref Cell, error] { return Ok(o) }\nfn F(c: ref mut Cell) Result[int, error] {\n let r := try K(c)\n let v := r.V\n c.V = 2\n return Ok(v)\n}", ""},
		{"tried parameter returned", "fn K(o: ref Cell) Result[ref Cell, error] { return Ok(o) }\nfn F(c: ref Cell) Result[ref Cell, error] {\n let r := try K(c)\n return Ok(r)\n}", ""},
		{"value result keeps nothing", "fn F(x: ref Look, c: ref mut Cell) int {\n let r := x.Plain(c)\n c.V = 2\n return r\n}", ""},
		{"ended result", "fn F(x: ref Look, c: ref mut Cell) int {\n let r := x.Pick(c).V\n c.V = 2\n return r\n}", ""},
		{"local escapes", "fn F(x: ref Look) ref Cell {\n let c := Cell{ V: 1 }\n return x.Pick(ref c)\n}", "local"},
		{"function value", "fn F(f: fn(ref Cell) ref Cell, c: ref mut Cell) int {\n let r := f(ref *c)\n c.V = 2\n return r.V\n}", "borrowed"},
		{"function value local escapes", "fn F(f: fn(ref Cell) ref Cell) ref Cell {\n let c := Cell{ V: 1 }\n return f(ref c)\n}", "local"},
		{"function value ended", "fn F(f: fn(ref Cell) ref Cell, c: ref mut Cell) int {\n let r := f(ref *c).V\n c.V = 2\n return r\n}", ""},
		{"captured borrow", "fn F() int {\n let mut a := Cell{ V: 1 }\n let f := capture(ref a) fn() ref Cell { return a }\n let r := f()\n a.V = 2\n return r.V\n}", "borrowed"},
		{"captured local escapes", "fn F() ref Cell {\n let a := Cell{ V: 1 }\n let f := capture(ref a) fn() ref Cell { return a }\n return f()\n}", "local"},
	})
}
