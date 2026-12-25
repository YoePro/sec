package sema

import "testing"

// A call inside a loop may not change the structure of the collection the loop
// iterates, however deep below the call the change happens. A call that only
// reads the collection, writes its elements or changes a sibling stays valid.
// Rules: rules/control-flow/flowcontrol_for.md — §§ 7, 8, 16, 41;
// rules/compiler/compiler_analysis.md — §§ 14, 18(2).
func TestStructuralMutationThroughCalls(t *testing.T) {
	prelude := "type Bag struct { L: int[], M: int[], N: int, }\ntype Outer struct { In: Bag, Rows: Bag[], }\ninterface Adder { mut fn Put(v: int) void\n}\n" +
		"fn Grow(l: ref mut int[]) void { l[0] = 1 }\nfn GrowB(b: ref mut Bag) void { discard b.L.Append(1) }\nfn Deep(b: ref mut Bag) void { GrowB(b) }\nfn GrowM(b: ref mut Bag) void { discard b.M.Append(1) }\nfn Replace(b: ref mut Bag) void { b.L = Make() }\n" +
		"fn Make() int[] {\n let mut a: int[]\n return a\n}\nfn Look(b: ref Bag) uint { return b.L.Len }\nfn Even(b: ref mut Bag, n: int) void { if n > 0 { Odd(b, n - 1) }\n}\nfn Odd(b: ref mut Bag, n: int) void {\n if n > 1 { Even(b, n - 1) }\n b.L.Clear()\n}\n" +
		"fn GrowIn(o: ref mut Outer) void { GrowB(ref mut o.In) }\nfn GrowRow(o: ref mut Outer) void { GrowB(ref mut o.Rows[0]) }\nfn GrowAny[T: Adder](t: ref mut T) void { t.Put(1) }\n" +
		"impl Bag {\n property Size: uint {\n get { return self.L.Len }\n set value { if value > 0 { discard self.L.Append(1) }\n }\n }\n fn Add() void { discard self.L.Append(1) }\n fn AddTwice() void {\n Add()\n self.Add()\n }\n fn Bump(i: int) void { self.L[0] += i }\n fn Get() int { return self.L[0] }\n}\n"
	prelude += "type It struct { Src: ref int[], At: uint, }\nimpl It implements Iterator[int] {\n fn Next() Option[int] {\n if At >= Src.Len { return None }\n self.At += 1\n return Some(1)\n }\n}\n"
	const while = "while the enclosing for loop iterates"
	loop := func(body string) string {
		return "fn F(b: ref mut Bag, o: ref mut Outer) void {\n o.In.N = b.N\n for v in b.L { if v > 1 { " + body + " }\n }\n}"
	}
	checkConformance(t, prelude, []conformanceCase{
		{"argument", loop("GrowB(b)"), "cannot call GrowB " + while + " b.L"},
		{"through two calls", loop("Deep(b)"), "cannot call Deep " + while},
		{"mutual recursion", loop("Even(b, 3)"), "cannot call Even " + while},
		{"replacement", loop("Replace(b)"), "cannot call Replace " + while},
		{"method", loop("b.Add()"), "cannot call Bag.Add " + while},
		{"method calling its own methods", loop("b.AddTwice()"), "cannot call Bag.AddTwice " + while},
		{"setter", loop("b.Size = 3"), while},
		{"own field", "impl extends Bag {\n fn All() void {\n for v in self.L { if v > 1 { self.Add() }\n }\n }\n}", while},
		{"own bare field", "impl extends Bag {\n fn All() void {\n for v in L { if v > 1 { Add() }\n }\n }\n}", while},
		{"local owner", "fn F() void {\n let mut b: Bag\n GrowB(b)\n for v in b.L { if v > 1 { GrowB(b) }\n }\n}", while},
		{"enclosing owner", "fn F(o: ref mut Outer) void {\n for v in o.In.L { if v > 1 { GrowIn(o) }\n }\n}", while},
		{"inner loop", "fn F(b: ref mut Bag) void {\n for v in b.L {\n for w in 0..v { if w > 1 { GrowB(b) }\n }\n }\n}", while},
		{"open function value", "fn F(b: ref mut Bag, f: fn(ref mut Bag) void) void {\n for v in b.L { if v > 1 { f(b) }\n }\n}", while},
		{"through a local reference", "fn F() void {\n let mut b: Bag\n for v in b.L {\n let r := ref mut b\n if v > 1 { GrowB(r) }\n }\n}", while},
		{"local collection reference", "fn F(b: ref mut Bag) void {\n for v in b.L {\n let r := ref mut b.L\n if v > 1 { discard r.Append(1) }\n }\n}", while},
		{"iterator over the collection", "fn F() void {\n let mut b: Bag\n let mut it := It { Src: ref b.L, At: 0 }\n for v in it { if v > 1 { GrowB(ref mut b) }\n }\n}", "already borrowed"},
		{"local sibling reference", "fn F(b: ref mut Bag) void {\n for v in b.L {\n let r := ref mut b.M\n if v > 1 { discard r.Append(1) }\n }\n}", ""},
		{"read call", loop("discard Look(b)"), ""},
		{"read method", loop("discard b.Get()"), ""},
		{"getter", loop("discard b.Size"), ""},
		{"element write", loop("b.Bump(v)"), ""},
		{"slice argument", loop("Grow(ref mut b.L[..])"), ""},
		{"sibling field", loop("GrowM(b)"), ""},
		{"other owner", loop("GrowIn(o)"), ""},
		{"inside one element", "fn F(o: ref mut Outer) void {\n for ref row in o.Rows { if row.N > 1 { GrowIn(o) }\n }\n}", ""},
		{"after the loop", "fn F(b: ref mut Bag) void {\n for v in b.L { discard v }\n GrowB(b)\n}", ""},
		{"range loop", "fn F(b: ref mut Bag) void {\n for v in 0..3 { if v > 1 { GrowB(b) }\n }\n}", ""},
	})
}
