package sema

import "testing"

// A mutable slice moved into a field keeps its borrow through construction,
// moves and returned aggregates, and a reborrow written as a call argument is
// granted by the holder it goes through.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 11.4, 12-14, 15.3
//   - rules/memory/lifetime_analysis.md — § 28
func TestMovedSliceFieldKeepsItsBorrow(t *testing.T) {
	prelude := `
type M struct { P: ref mut int[] }
type Outer struct { In: M }
fn Put(s: ref mut int[]) void { s[0] += 1 }
fn Two(a: ref mut int[], b: ref mut int[]) void {
    a[0] = 1
    b[0] = 1
}
fn Make(s: ref mut int[]) M { return M { P: <-s } }
fn Nest(s: ref mut int[]) Outer {
    let m := M { P: <-s }
    return Outer { In: <-m }
}
fn Pass(-> m: M) M { return <-m }
`
	checkConformance(t, prelude, []conformanceCase{
		{"owner write while a made value lives", `fn F() void {
    let mut a: int[3] := [1, 2, 3]
    let mut m := Make(ref mut a[0..1])
    a[0] = 7
    m.P[0] = 3
}`, "mutably borrowed"},
		{"owner write while a nested value lives", `fn F() void {
    let mut a: int[3] := [1, 2, 3]
    let mut m := Nest(ref mut a[0..1])
    a[0] = 7
    m.In.P[0] = 3
}`, "mutably borrowed"},
		{"owner write while a passed value lives", `fn F() void {
    let mut a: int[3] := [1, 2, 3]
    let mut m := Pass(M { P: ref mut a[0..1] })
    a[0] = 7
    m.P[0] = 3
}`, "mutably borrowed"},
		{"owner write after the holder's scope", `fn F() void {
    let mut a: int[3] := [1, 2, 3]
    if true {
        let mut m := Make(ref mut a[0..1])
        m.P[0] = 3
    }
    a[0] = 7
}`, ""},
		{"reborrow through a holder as an argument", `fn F() void {
    let mut a: int[3] := [1, 2, 3]
    let mut p := ref mut a[0..1]
    Put(ref mut p[1..1])
    p[0] = 4
}`, ""},
		{"reborrow through a field as an argument", `fn F() void {
    let mut a: int[3] := [1, 2, 3]
    let mut m := M { P: ref mut a[0..1] }
    Put(ref mut m.P[1..1])
    m.P[0] = 4
}`, ""},
		{"two overlapping reborrows in one call", `fn F() void {
    let mut a: int[3] := [1, 2, 3]
    let mut p := ref mut a[0..2]
    Two(ref mut p[0..1], ref mut p[1..2])
}`, "overlaps"},
		{"owner borrow while the holder lives", `fn F() void {
    let mut a: int[3] := [1, 2, 3]
    let mut p := ref mut a[0..1]
    Put(ref mut a[0..1])
    p[0] = 4
}`, "already borrowed"},
		{"field of a moved parameter", `fn F(-> m: M) void {
    let mut held :<- m
    Put(held.P)
}`, ""},
		{"moved parameter used again", `fn F(-> m: M) void {
    let mut held :<- m
    held.P[0] = 1
    Put(m.P)
}`, "moved"},
	})
}
