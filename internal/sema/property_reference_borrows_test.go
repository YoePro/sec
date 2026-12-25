package sema

import "testing"

// A getter that returns a reference carries its receiver's borrow to the
// caller, and a receiver whose storage is borrowed mutably is itself mutable.
// Rules: rules/memory/borrowing.md — §§ 5.3, 15.3; rules/memory/reference_model.md — § 14.
func TestPropertyReferenceBorrows(t *testing.T) {
	prelude := "type Inner struct { V: int, }\ntype Acc struct { In: Inner, N: int, M: int[3], }\nfn Inc(x: ref mut int) void { *x += 1 }\nfn Set(x: ref mut int[]) void { x[0] = 7 }\n" +
		"impl Acc {\n property View: ref Inner { get { return ref self.In } }\n property Again: ref Inner { get { return View } }\n property Size: int {\n get { return self.N }\n set value { self.N = value }\n }\n" +
		" fn Up() void { Inc(self.N) }\n fn UpM(i: int) void { Inc(ref mut self.M[i]) }\n fn SetM() void { Set(ref mut M[0..1]) }\n}\nfn Look(a: ref Acc) ref Inner { return a.Again }\nfn Mk() Acc { return Acc{ In: Inner{ V: 1 }, N: 1 } }\n"
	checkConformance(t, prelude, []conformanceCase{
		{"getter then write", "fn F() int {\n let mut a := Mk()\n let v := a.View\n a.In.V = 3\n return v.V\n}", "borrowed"},
		{"chained getter then write", "fn F() int {\n let mut a := Mk()\n let v := a.Again\n a.In.V = 3\n return v.V\n}", "borrowed"},
		{"getter through a call", "fn F() int {\n let mut a := Mk()\n let v := Look(a)\n a.In.V = 3\n return v.V\n}", "borrowed"},
		{"ended getter borrow", "fn F() int {\n let mut a := Mk()\n let x := a.View.V\n a.In.V = 3\n return x + a.In.V\n}", ""},
		{"getter of a local escapes", "fn F() ref Inner {\n let a := Mk()\n return a.View\n}", "local"},
		{"getter of a parameter", "fn F(a: ref Acc) ref Inner { return a.View }", ""},
		{"mutable borrow below a shared getter", "fn F() void {\n let mut a := Mk()\n let r := ref mut a.View.V\n *r = 2\n}", "shared"},
		{"implicit mutable borrow below a shared result", "fn F() void {\n let mut a := Mk()\n Inc(Look(a).V)\n}", "shared"},
		{"property written through a holder", "fn F() int {\n let mut a := Mk()\n let r := ref mut a\n r.Size = 4\n r.Size += 1\n return r.Size\n}", ""},
		{"field passed mutably", "fn F() void {\n let a := Mk()\n a.Up()\n}", "mutable receiver"},
		{"element borrowed mutably", "fn F() void {\n let a := Mk()\n a.UpM(1)\n}", "mutable receiver"},
		{"slice borrowed mutably", "fn F() void {\n let a := Mk()\n a.SetM()\n}", "mutable receiver"},
		{"mutable instance", "fn F() void {\n let mut a := Mk()\n a.Up()\n a.UpM(1)\n a.SetM()\n}", ""},
	})
}
