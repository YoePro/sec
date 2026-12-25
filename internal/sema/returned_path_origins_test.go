package sema

import "testing"

// A borrow formed below a returned reference depends on what the call's
// reference depends on, exactly as when the reference was bound first.
// Rules: rules/memory/borrowing.md — §§ 5.3, 15.3; rules/memory/reference_model.md — § 14.
func TestReturnedPathBorrowOrigins(t *testing.T) {
	prelude := "type Cell struct { V: int, }\ntype Box struct { X: int, Y: int, M: int[3], C: Cell, Items: int[], }\nfn Pick(b: ref Box) ref Box { return b }\nfn PickM(b: ref mut Box) ref mut Box { return b }\nfn Use(r: ref int) int { return *r }\n"
	local := func(body string) string {
		return "fn F() ref int {\n let mut c := Box{ X: 1, Y: 2, M: [1, 2, 3], C: Cell{ V: 1 } }\n" + body + "\n}"
	}
	checkConformance(t, prelude, []conformanceCase{
		{"field then write", "fn F(b: ref mut Box) int {\n let r := ref Pick(b).X\n b.X = 2\n return *r\n}", "borrowed"},
		{"nested field then write", "fn F(b: ref mut Box) int {\n let r := ref Pick(b).C.V\n b.C.V = 2\n return *r\n}", "borrowed"},
		{"element then write", "fn F(b: ref mut Box) int {\n let r := ref Pick(b).M[0]\n b.M[0] = 2\n return *r\n}", "borrowed"},
		{"mutable then read", "fn F(b: ref mut Box) int {\n let r := ref mut PickM(b).X\n let y := b.X\n *r = 3\n return y\n}", "borrowed"},
		{"returned field of a local", local(" return ref Pick(ref c).X"), "local"},
		{"returned element of a local", local(" return ref Pick(ref c).M[0]"), "local"},
		{"returned binding of a local", local(" let r := ref Pick(ref c).X\n return r"), "local"},
		{"returned field of a parameter", "fn F(b: ref Box) ref int { return ref Pick(b).X }", ""},
		{"returned dynamic element of a parameter", "fn F(b: ref Box) ref int { return ref Pick(b).Items[0] }", ""},
		{"summary reaches the caller", "fn G(b: ref Box) ref int { return ref Pick(b).X }\nfn F(b: ref mut Box) int {\n let r := G(b)\n b.X = 2\n return *r\n}", "borrowed"},
		{"disjoint field", "fn F(b: ref mut Box) int {\n let r := ref Pick(b).X\n b.Y = 2\n return *r\n}", ""},
		{"ended borrow", "fn F(b: ref mut Box) int {\n let x := Use(ref Pick(b).X)\n b.X = 2\n return x\n}", ""},
	})
}
