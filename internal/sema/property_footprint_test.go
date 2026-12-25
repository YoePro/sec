package sema

import "testing"

// A property reaches only the stored fields its accessors can touch, so a
// borrow of another field does not conflict with it. An accessor whose reach
// is unknown stands for the whole receiver.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 13.1(1), 13.3(1)-(2)
//   - rules/declarations/properties.md — §§ 4, 8
func TestPropertyFootprintBorrows(t *testing.T) {
	prelude := `
type P struct { A: int, B: int, C: int[3], N: Inner }
type Inner struct { X: int, Y: int }
fn Plus(a: int, b: int) int { return a + b }
fn Peek(p: ref P) int { return p.B }
impl Inner {
 property Left: int { get { return X } set value { X = value } }
}
impl P {
 property Twice: int {
  get { return A * 2 }
  set value { self.A = value }
 }
 property Second: int { get { return B } }
 property Total: int { get { return self.A + self.B } }
 property Chained: int { get { return Twice + self.Twice } }
 property ByMethod: int { get { return Sum() } }
 property ByOwnMethod: int { get { return self.Sum() } }
 property ByFunction: int { get { return Plus(A, 1) } }
 property Whole: int { get { return Peek(ref self) } }
 property Text: string { get { return try $"{B}" { Err(_) => "" } } }
 property Bumped: int { get {
  A += 1
  return A
 } }
 property Nested: int { get { return N.Left } }
 property Loop: int { get {
  if A > 0 { return A }
  return self.Loop
 } }
 fn Sum() int { return A + B }
}
fn Two(a: ref mut int, b: int) void { *a = b }
`
	fn := func(text string) string {
		return "fn F() void {\n let mut p := P { A: 1, B: 2, C: [1, 2, 3], N: Inner { X: 1, Y: 2 } }\n p.A = 1\n" + text + "\n}"
	}
	read := func(field, property string) string {
		return fn(" let r := ref mut p." + field + "\n let x := p." + property + "\n discard x\n *r = 1")
	}
	const overlap = "borrow"
	checkConformance(t, prelude, []conformanceCase{
		{"getter beside", read("B", "Twice"), ""},
		{"getter of the field", read("A", "Twice"), overlap},
		{"element beside", read("C[0]", "Total"), ""},
		{"second field", read("B", "Total"), overlap},
		{"through properties", read("B", "Chained"), ""},
		{"through properties of the field", read("A", "Chained"), overlap},
		{"through a method", read("C[0]", "ByMethod"), ""},
		{"through a method of the field", read("B", "ByMethod"), overlap},
		{"through its own method", read("B", "ByOwnMethod"), overlap},
		{"function on a field", read("B", "ByFunction"), ""},
		{"self as a value", read("C[0]", "Whole"), overlap},
		{"interpolated text", read("B", "Text"), overlap},
		{"mutating getter beside", read("B", "Bumped"), ""},
		{"mutating getter of the field", read("A", "Bumped"), overlap},
		{"nested property", read("B", "Nested"), ""},
		{"nested property of the field", read("N.X", "Nested"), overlap},
		{"property of a nested value", read("N.Y", "N.Left"), ""},
		{"recursive", read("B", "Loop"), ""},
		{"setter beside", fn(" let r := ref p.B\n p.Twice = 3\n discard *r"), ""},
		{"setter of the field", fn(" let r := ref p.A\n p.Twice = 3\n discard *r"), overlap},
		{"compound beside", fn(" let r := ref p.B\n p.Twice += 3\n discard *r"), ""},
		{"compound of the field", fn(" let r := ref p.A\n p.Twice += 3\n discard *r"), overlap},
		{"whole receiver", fn(" let r := ref mut p\n let x := p.Second\n r.A = x"), overlap},
		{"argument beside", fn(" Two(ref mut p.B, p.Twice)"), ""},
		{"setter through a reference", "fn F(p: ref mut P) void {\n let r := ref p.B\n p.Twice = 1\n discard *r\n}", ""},
		{"setter through a reference of the field", "fn F(p: ref mut P) void {\n let r := ref p.A\n p.Twice = 1\n discard *r\n}", overlap},
		{"whole receiver borrowed by a setter", fn(" let r := ref p\n p.Twice = 1\n discard r.A"), overlap},
		{"inside the type", "impl extends P { fn Do() void {\n let r := ref mut B\n let x := Twice\n *r = x\n} }", ""},
		{"inside the type with self", "impl extends P { fn Do() void {\n let r := ref mut self.B\n let x := self.Twice\n *r = x\n} }", ""},
		{"inside the type of the field", "impl extends P { fn Do() void {\n let r := ref mut A\n let x := Twice\n *r = x\n} }", overlap},
		{"inside the type of the field with self", "impl extends P { fn Do() void {\n let r := ref mut self.A\n let x := self.Twice\n *r = x\n} }", overlap},
		{"setter inside the type", "impl extends P { fn Do() void {\n let r := ref B\n Twice = 1\n discard *r\n} }", ""},
		{"setter inside the type of the field", "impl extends P { fn Do() void {\n let r := ref A\n Twice = 1\n discard *r\n} }", overlap},
		{"field inside the type", "impl extends P { fn Do() void {\n let r := ref A\n B = 1\n discard *r\n} }", ""},
		{"same field inside the type", "impl extends P { fn Do() void {\n let r := ref A\n A = 1\n discard *r\n} }", overlap},
		{"same field inside the type with self", "impl extends P { fn Do() void {\n let r := ref self.A\n A = 1\n discard *r\n} }", overlap},
		{"setter inside the type of the field with self", "impl extends P { fn Do() void {\n let r := ref self.A\n self.Twice = 1\n discard *r\n} }", overlap},
		{"through a reference", "fn F(p: ref mut P) void {\n let r := ref mut p.B\n let x := p.Twice\n *r = x\n}", ""},
		{"through a reference of the field", "fn F(p: ref mut P) void {\n let r := ref mut p.A\n let x := p.Twice\n *r = x\n}", overlap},
	})
}
