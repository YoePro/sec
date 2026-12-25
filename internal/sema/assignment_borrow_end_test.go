package sema

import "testing"

// A borrow whose last use is the value of an assignment has ended when the
// value is stored, and a reborrow suspends its parent only while the child or
// what is derived from it is still used.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 8.1(9), 8.1(12), 9(2), 10(2)-(3), 10(6)-(8), 11.3
func TestAssignmentAndReborrowEnds(t *testing.T) {
	prelude := `
type P struct { X: int, Y: int }
type Two struct { R: ref int, N: int }
fn Put(p: ref mut int) void { *p = 1 }
fn Pick(p: ref int) int { return *p }
`
	body := func(text string) string {
		return "fn F() void {\n let mut a := 1\n let mut p := P { X: 1, Y: 2 }\n p.Y = a\n" + text + "\n}"
	}
	checkConformance(t, prelude, []conformanceCase{
		{"value reads the borrow", body(" let r := ref a\n a = *r + 1"), ""},
		{"value reads an exclusive borrow", body(" let r := ref mut a\n a = *r + 1"), ""},
		{"value calls with the borrow", body(" let r := ref a\n a = Pick(r)"), ""},
		{"value reads an aggregate", body(" let t := Two { R: ref a, N: 1 }\n a = *t.R + t.N"), ""},
		{"field", body(" let r := ref p\n p.X = r.Y"), ""},
		{"element", "fn F() void {\n let mut l: int[2] := [1, 2]\n let s := ref l[..]\n l[0] = s[1]\n}", ""},
		{"used after the assignment", body(" let r := ref a\n a = *r + 1\n discard Pick(r)"), "shared borrowed"},
		{"copied and used after", body(" let r := ref a\n let q := r\n a = *r + 1\n discard Pick(q)"), "shared borrowed"},
		{"compound with a shared borrow", body(" let r := ref a\n a += *r"), ""},
		{"compound with an exclusive borrow", body(" let r := ref mut a\n a += *r"), "mutably borrowed"},
		{"loop", body(" let r := ref a\n for _ in 0..<2 {\n a = *r + 1\n }"), "shared borrowed"},
		{"fresh in every iteration", body(" for _ in 0..<2 {\n let r := ref a\n a = *r + 1\n }"), ""},
		{"deferred use", body(" let r := ref a\n defer { discard Pick(r) }\n a = *r + 1"), "borrowed"},
		{"in a match arm value", body(" let r := ref a\n a = match Some(1) {\n Some(n) => *r + n\n None => 0\n }"), ""},
		{"child finished", body(" let r := ref mut a\n let c := ref mut *r\n *c = 2\n *r = 3\n a = 4"), ""},
		{"child still used", body(" let r := ref mut a\n let c := ref mut *r\n *r = 3\n *c = 2"), "mutably borrowed"},
		{"grandchild still used", body(" let r := ref mut a\n let c := ref mut *r\n let d := ref mut *c\n *c = 3\n *d = 2"), "mutably borrowed"},
		{"shared child and parent read", body(" let r := ref mut a\n let c := ref *r\n let v := *r + *c\n discard v\n *r = 2"), ""},
		{"shared child and parent write", body(" let r := ref mut a\n let c := ref *r\n *r = 2\n discard Pick(c)"), "shared borrowed"},
		{"disjoint children", body(" let r := ref mut p\n let x := ref mut r.X\n let y := ref mut r.Y\n *x = 1\n *y = 2\n r.X = 3"), ""},
		{"parent writes beside the child", body(" let r := ref mut p\n let x := ref mut r.X\n r.Y = 2\n *x = 1"), ""},
		{"parent writes the child", body(" let r := ref mut p\n let x := ref mut r.X\n r.X = 2\n *x = 1"), "mutably borrowed"},
		{"parent passed while suspended", "fn F(r: ref mut int) void {\n let c := ref mut *r\n Put(r)\n *c = 2\n}", "mutably borrowed"},
		{"parent passed after", "fn F(r: ref mut int) void {\n let c := ref mut *r\n *c = 2\n Put(r)\n *r = 2\n}", ""},
	})
}
