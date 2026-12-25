package sema

import "testing"

// Explicit discard of a Place below an owner: a field at any depth is ended on
// its own, the owner is incomplete afterwards, and a Place that the owner's
// destruction must still reach cannot be emptied.
// Rules: rules/control-flow/discard.md — §§ 5-7, 26, 35.
func TestDiscardPlaces(t *testing.T) {
	prelude := "type Inner struct { Items: int[], N: int, }\ntype Outer struct { In: Inner, Name: string, }\nfn Mk() Outer { return Outer{ Name: \"a\" } }\nfn Use(o: ref Outer) void { discard o.Name.Len }\nfn UseIn(o: ref Inner) void { discard o.N }\nfn Items() int[] {\n let mut a: int[]\n return a\n}\n"
	checkConformance(t, prelude, []conformanceCase{
		{"direct field", "fn F() void {\n let mut o := Mk()\n discard o.In\n}", ""},
		{"nested field", "fn F() void {\n let mut o := Mk()\n discard o.In.Items\n}", ""},
		{"nested read after", "fn F() uint {\n let mut o := Mk()\n discard o.In.Items\n return o.In.Items.Len\n}", "discard"},
		{"parent use after nested", "fn F() void {\n let mut o := Mk()\n discard o.In.Items\n UseIn(o.In)\n}", "o.In"},
		{"owner use after nested", "fn F() void {\n let mut o := Mk()\n discard o.In.Items\n Use(o)\n}", "o"},
		{"sibling after nested", "fn F() int {\n let mut o := Mk()\n discard o.In.Items\n return o.In.N\n}", ""},
		{"nested twice", "fn F() void {\n let mut o := Mk()\n discard o.In.Items\n discard o.In.Items\n}", ""},
		{"nested then parent", "fn F() void {\n let mut o := Mk()\n discard o.In.Items\n discard o.In\n}", ""},
		{"nested then owner", "fn F() void {\n let mut o := Mk()\n discard o.In.Items\n discard o\n}", ""},
		{"parent then nested", "fn F() void {\n let mut o := Mk()\n discard o.In\n discard o.In.Items\n}", ""},
		{"nested reinitialized", "fn F() void {\n let mut o := Mk()\n discard o.In.Items\n o.In.Items = Items()\n Use(o)\n}", ""},
		{"copyable nested", "fn F() int {\n let mut o := Mk()\n discard o.In.N\n return o.In.N\n}", "discard"},
		{"borrowed nested", "fn F() uint {\n let mut o := Mk()\n let r := ref o.In.Items\n discard o.In.Items\n return r.Len\n}", "borrowed"},
		{"borrowed sibling", "fn F() int {\n let mut o := Mk()\n let r := ref o.In.N\n discard o.In.Items\n return *r\n}", ""},
		{"incomplete owner reinitialized", "fn F() void {\n let mut o := Mk()\n discard o.In.Items\n discard o\n o = Mk()\n Use(o)\n}", ""},
		{"incomplete owner twice", "fn F() void {\n let mut o := Mk()\n discard o.In.Items\n discard o\n discard o\n}", ""},
		{"incomplete owner used after", "fn F() int {\n let mut o := Mk()\n discard o.In.Items\n discard o\n return o.In.N\n}", "discard"},
		{"incomplete owner borrowed", "fn F() int {\n let mut o := Mk()\n let r := ref o.In.N\n discard o.In.Items\n discard o\n return *r\n}", "borrowed"},
		{"moved field then owner", "fn Eat(i: int[]) void { discard i }\nfn F() void {\n let mut o := Mk()\n Eat(<-o.In.Items)\n discard o\n}", ""},
		{"through a mutable reference", "fn F(o: ref mut Outer) void { discard o.In.Items }", "still holds it"},
		{"through a shared reference", "fn F(o: ref Outer) void { discard o.In.Items }", "still holds it"},
		{"read through a reference", "fn F(o: ref mut Outer) void { discard o.In.N }", ""},
		{"fixed element", "fn F() void {\n let mut a: Outer[2] := [Mk(), Mk()]\n discard a[0]\n}", "still holds it"},
		{"dynamic element", "fn F() void {\n let mut a: Outer[]\n discard a.Append(Mk())\n discard a[0]\n}", "still holds it"},
		{"field of an element", "fn F() void {\n let mut a: Outer[2] := [Mk(), Mk()]\n discard a[0].In\n}", "still holds it"},
		{"removed element", "fn F() void {\n let mut a: Outer[]\n discard a.Append(Mk())\n discard a.RemoveAt(0)\n}", ""},
		{"conditional nested", "fn F(c: bool) void {\n let mut o := Mk()\n if c { discard o.In.Items }\n discard o.In.Items\n}", ""},
		{"conditional nested read", "fn F(c: bool) uint {\n let mut o := Mk()\n if c { discard o.In.Items }\n return o.In.Items.Len\n}", "may"},
	})
}
