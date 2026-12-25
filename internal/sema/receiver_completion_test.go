package sema

import "testing"

// A method may move a field out of self, but not end without giving it a value.
// Rules: rules/memory/ownership.md — § 9.
func TestMethodLeavesNoReceiverFieldEmpty(t *testing.T) {
	const prelude = `type R struct { X: int }
impl R { free { } }
type E enum error { Bad }
type P struct { t: R, o: Option[R] }
fn Eat(r: R) int { return r.X }
fn Check() Result[int, E] { return Err(E.Bad) }
`
	method := func(member string) string { return "impl P {\n" + member + "\n}" }
	checkConformance(t, prelude, []conformanceCase{
		{"passed on", method("fn F() int { return Eat(<-self.t) }"), "method P.F leaves field t without a value"},
		{"returned", method("fn F() R { return <-self.t }"), "leaves field t without a value"},
		{"moved to a local", method("fn F() int { let x :<- self.t\nreturn x.X }"), "leaves field t without a value"},
		{"by its bare name", method("fn F() int { return Eat(<-t) }"), "leaves field t without a value"},
		{"discarded", method("fn F() void { discard self.t }"), "leaves field t without a value"},
		{"on one path", method("fn F(b: bool) void { if b { discard Eat(<-self.t) } }"), "may leave field t without a value"},
		{"refilled on one path", method("fn F(b: bool) void { discard Eat(<-self.t)\nif b { self.t = R { X: 1 } } }"), "may leave field t without a value"},
		{"early return", method("fn F(b: bool) int { let n := Eat(<-self.t)\nif b { return n }\nself.t = R { X: 1 }\nreturn n }"), "leaves field t without a value"},
		{"try passes an error on", method("fn F() Result[int, E] { let n := Eat(<-self.t)\nlet m := try Check()\nself.t = R { X: m }\nreturn Ok(n) }"), "leaves field t without a value"},
		{"in a getter", method("property N: int { get { return Eat(<-self.t) } }"), "without a value"},
		{"refilled", method("fn F() int { let n := Eat(<-self.t)\nself.t = R { X: 1 }\nreturn n }"), ""},
		{"refilled on every path", method("fn F(b: bool) void { discard Eat(<-self.t)\nif b { self.t = R { X: 1 } } else { self.t = R { X: 2 } } }"), ""},
		{"replaced", method("fn F() void { self.t = R { X: 1 } }"), ""},
		{"used under both names", method("fn F() int { let n := Eat(<-t)\nlet m := self.t.X\nself.t = R { X: 1 }\nreturn n + m }"), "use of moved value self.t"},
		{"refilled by its bare name", method("fn F() int { let n := Eat(<-t)\nt = R { X: 1 }\nreturn n + self.t.X }"), ""},
		{"a plain field", "type C struct { n: int }\nimpl C { fn F() void { discard self.n } }", ""},
		{"a generic copy", "type B[T] struct { v: T }\nimpl B[T] { fn Get() T { return self.v } }\nfn G(b: B[int]) int { return b.Get() }", ""},
		{"a generic move", "type B[T] struct { v: T }\nimpl B[T] { fn Get() T { return self.v } }\nfn G() void { let mut b := B[R] { v: R { X: 1 } }\ndiscard b.Get() }", "with type R this call leaves field v without a value"},
		{"an Option set to None", method("fn F() void { self.o = None }"), ""},
	})
}
