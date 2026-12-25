package sema

import "testing"

// A call holds the references of its arguments, and of its receiver, at the
// same time. Evaluating a later argument may use storage an earlier one refers
// to, but not relocate or end it; the receiver borrow starts when every argument
// is ready.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 8.2, 14.5(1), 15.2-15.4
//   - rules/declarations/impl.md — § 8
func TestCallBorrowEffects(t *testing.T) {
	prelude := `
enum E error { Bad }
type P struct { A: int, B: int, L: int[3] }
impl P {
 fn Sum() int { return A }
 fn Bump() int {
  A += 1
  return A
 }
 fn Set(a: int, b: int) void { A = a + b }
 fn Take(r: ref mut int) void { *r = A }
 fn Give(r: ref mut int) void {
  *r = A
  A = 0
 }
 fn Look(r: ref int) void { A = *r }
 fn Compare(r: ref int) bool { return A == *r }
 fn OwnOther(other: ref int) void { Look(other) }
}
type Item struct { V: int }
impl Item {
 fn Put(a: int) void { V = a }
 fn Get(a: int) int { return V + a }
}
type M struct { S: ref mut int[] }
type R struct { S: ref int[] }
fn Two(a: ref mut int, b: int) void { *a = b }
fn Pair(a: ref mut int, b: ref mut int) void {
 *a = 1
 *b = 2
}
fn Sh(a: ref int, b: int) int { return *a + b }
fn Fail(x: int) Result[int, E] {
 if x > 1 { return Err(E.Bad) }
 return Ok(x)
}
fn Grow(xs: ref mut list[int]) int {
 discard xs.Append(1)
 return 1
}
fn Empty(xs: ref mut list[Item]) int {
 xs.Clear()
 return 1
}
fn Fill(a: ref mut int[3]) int {
 a[0] = 9
 return 1
}
fn Next(r: ref mut int) int {
 *r += 1
 return *r
}
fn Eat(o: list[int]) int {
 discard o
 return 1
}
fn Len(o: ref list[int], b: int) uint {
 discard b
 return o.Len
}
fn Count(xs: ref list[int]) int {
 discard xs.Len
 return 1
}
fn MM(a: M, b: M) void {
 a.S[0] = 1
 b.S[0] = 2
}
fn MR(a: M, b: ref int[]) void { a.S[0] = b[0] }
fn RR(a: R, b: ref int[]) int { return a.S[0] + b[0] }
`
	fn := func(text string) string {
		return "fn F(xs: ref mut list[int], es: ref mut list[Item]) void {\n let mut p := P { A: 1, B: 2, L: [1, 2, 3] }\n let mut a: int[3] := [1, 2, 3]\n p.A = 1\n a[0] = 1\n discard xs.Len\n discard es.Len\n" + text + "\n}"
	}
	const overlap = "borrow"
	checkConformance(t, prelude, []conformanceCase{
		// The receiver and the arguments.
		{"mutating receiver and its field", fn(" p.Give(ref mut p.B)"), overlap},
		{"mutating receiver and a shared field", fn(" p.Look(ref p.B)"), overlap},
		{"reading receiver and an exclusive field", fn(" p.Take(ref mut p.B)"), overlap},
		{"reading receiver and a shared field", fn(" discard p.Compare(ref p.B)"), ""},
		{"receiver and other storage", fn(" p.Look(ref a[0])\n p.Give(ref mut a[1])"), ""},
		{"receiver without a marker", fn(" p.Give(p.B)"), overlap},
		{"receiver and its values", fn(" p.Set(p.A, p.B)"), ""},
		{"receiver and its own calls", fn(" p.Set(p.Bump(), p.Sum())"), ""},
		{"own method", "impl extends P { fn Do() void { Give(ref mut B) } }", overlap},
		{"own method with self", "impl extends P { fn Do() void { self.Give(ref mut self.B) } }", overlap},
		{"own method and a parameter", "impl extends P { fn Do(r: ref mut int) void { Give(r) } }", ""},
		{"receiver through a reference", "fn F(p: ref mut P) void { p.Give(ref mut p.B) }", overlap},
		{"element receiver and another element", fn(" es[0].Put(es[1].Get(1))"), ""},
		{"element receiver moved by an argument", fn(" es[0].Put(Empty(es))"), "holds the receiver"},
		{"reading element receiver moved by an argument", fn(" discard es[0].Get(Empty(es))"), "holds the receiver"},

		// Evaluating a later argument.
		{"exclusive then changing call", fn(" Two(ref mut p.A, p.Bump())"), ""},
		{"shared then changing call", fn(" discard Sh(ref p.A, p.Bump())"), ""},
		{"changing call first", fn(" discard Sh(ref a[0], p.Bump())"), ""},
		{"exclusive then reading call", fn(" Two(ref mut p.A, p.Sum())"), ""},
		{"exclusive then a read expression", fn(" Two(ref mut a[0], a[0] + 1)"), ""},
		{"exclusive then the value itself", fn(" Two(ref mut a[0], a[0])"), overlap},
		{"exclusive then a nested borrow", fn(" Two(ref mut p.A, Sh(ref p.A, 1))"), ""},
		{"element then growth", fn(" discard Sh(ref xs[0], Grow(xs))"), overlap},
		{"exclusive element then growth", fn(" Two(ref mut xs[0], Grow(xs))"), overlap},
		{"element then marked growth", fn(" Two(ref mut xs[0], Grow(ref mut *xs))"), overlap},
		{"element then a read", fn(" Two(ref mut xs[0], Count(xs))"), ""},
		{"fixed element then a change", fn(" discard Sh(ref a[0], Fill(ref mut a))"), ""},
		{"holder then its own change", "fn F(r: ref mut int) void { Two(r, Next(r)) }", ""},
		{"reference then a move", fn(" let o: list[int] := []\n discard Len(ref o, Eat(<-o))"), overlap},
		{"nested in an operator", fn(" Two(ref mut xs[0], 1 + Grow(xs) * 2)"), overlap},
		{"handler that grows it", fn(" Two(ref mut xs[0], try Fail(3) { Err(_) => Grow(xs) })"), overlap},
		{"handler that changes it", fn(" Two(ref mut p.A, try Fail(3) { Err(_) => p.Bump() })"), ""},
		{"handler that reads it", fn(" Two(ref mut p.A, try Fail(3) { Err(_) => p.Sum() })"), ""},
		{"handler that changes another", fn(" Two(ref mut a[0], try Fail(3) { Err(_) => p.Bump() })"), ""},

		// References inside temporary aggregates.
		{"two aggregates", fn(" MM(M { S: ref mut a[..] }, M { S: ref mut a[..] })"), overlap},
		{"two aggregates beside each other", fn(" MM(M { S: ref mut a[0..0] }, M { S: ref mut a[1..] })"), ""},
		{"aggregate and reference", fn(" MR(M { S: ref mut a[..] }, ref a[..])"), overlap},
		{"shared aggregate and reference", fn(" discard RR(R { S: ref a[..] }, ref a[..])"), ""},

		// Calls whose body is not known at the call.
		{"function value", fn(" let f := Pair\n f(ref mut p.A, ref mut p.A)"), overlap},
		{"function value beside", fn(" let f := Pair\n f(ref mut p.A, ref mut p.B)"), ""},
		{"function value then change", fn(" let f := Two\n f(ref mut p.A, p.Bump())"), ""},
		{"lambda", fn(" let f := fn(x: ref mut int, y: int) void { *x = y }\n f(ref mut xs[0], Grow(xs))"), overlap},
	})
}
