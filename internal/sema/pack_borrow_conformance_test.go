package sema

import "testing"

// Every argument of a reference pack is borrowed for itself: two exclusive
// positions must be proven disjoint, a shared position never blocks another
// one, forwarding and iteration reborrow the caller's referents, and a fresh
// temporary gets its own call-lifetime Place. A returned reference keeps only
// the position it came from borrowed.
// Rules: rules/memory/borrowing.md — §§ 5.4, 15.2–15.5;
// rules/declarations/functions.md — § 38A(3), (7), (8).
func TestPackBorrowConformance(t *testing.T) {
	prelude := `type Cell struct { v: int, w: int }
type Duo struct { a: Cell, b: Cell }
fn Set(x: ref mut int) void { *x = 3 }
fn P[...Ts](xs: ...ref mut Ts) void { for ref mut x in xs { discard x } }
fn R[...Ts](xs: ...ref Ts) void { for ref x in xs { discard x } }
fn M[...Ts](a: ref mut int, xs: ...ref mut Ts) void { *a = 1
    for ref mut x in xs { discard x } }
fn First[T, ...Ts](first: ref T, rest: ...ref Ts) ref T { discard rest.Len
    return first }
fn Make() int { return 4 }
`
	checkConformance(t, prelude, []conformanceCase{
		{"shared dup", `fn F() void { let a := 1
    R(ref a, ref a) }`, ""},
		{"mut dup", `fn F() void { let mut a := 1
    P(ref mut a, ref mut a) }`, "a"},
		{"mut distinct", `fn F() void { let mut a := 1
    let mut b := 1
    P(ref mut a, ref mut b) }`, ""},
		{"mut fields", `fn F(c: ref mut Cell) void { P(ref mut c.v, ref mut c.w) }`, ""},
		{"mut root and field", `fn F(c: ref mut Cell) void { P(ref mut c, ref mut c.w) }`, "c"},
		{"mut elements distinct", `fn F(a: ref mut int[4]) void { P(ref mut a[0], ref mut a[1]) }`, ""},
		{"mut elements unknown", `fn F(a: ref mut int[4], i: int, j: int) void { P(ref mut a[i], ref mut a[j]) }`, "a"},
		{"mut elements symbolic", `fn F(a: ref mut int[4], i: int) void { P(ref mut a[i], ref mut a[i+1]) }`, ""},
		{"fixed and pack", `fn F() void { let mut a := 1
    M(ref mut a, ref mut a) }`, "a"},
		{"forward twice in sequence", `fn Q[...Ts](xs: ...ref mut Ts) void { P(xs...)
    P(xs...) }`, ""},
		{"forward dup", `fn Q[...Ts](xs: ...ref mut Ts) void { P(xs..., xs...) }`, "xs"},
		{"forward shared dup", `fn Q[...Ts](xs: ...ref Ts) void { R(xs..., xs...) }`, ""},
		{"forward plus own", `fn Q[...Ts](xs: ...ref mut Ts) void { let mut n := 1
    P(xs..., ref mut n) }`, ""},
		{"reuse after call", `fn F() int { let mut a := 1
    P(ref mut a)
    a += 1
    return a }`, ""},
		{"while borrowed", `fn F() int { let mut a := 1
    let r := ref a
    P(ref mut a)
    return *r }`, "a"},
		{"shared while borrowed", `fn F() int { let mut a := 1
    let r := ref a
    R(ref a)
    return *r }`, ""},
		{"implicit borrow", `fn F() void { let mut a := 1
    let mut b := 2
    P(a, b) }`, ""},
		{"implicit borrow dup", `fn F() void { let mut a := 1
    P(a, a) }`, "a"},
		{"carried refs", `fn F(x: ref mut int, y: ref mut int) int { P(ref mut x, ref mut y)
    *x = 1
    return *x }`, ""},
		{"carried ref dup", `fn F(x: ref mut int) void { P(ref mut x, ref mut x) }`, "x"},
		{"immutable", `fn F() void { let a := 1
    P(ref mut a) }`, "a"},
		{"shared of mut read in arg", `fn F() void { let mut c := Cell { v: 1, w: 2 }
    M(ref mut c.v, ref mut c.w) }`, ""},
		{"iterate mutate twice", `fn Q[...Ts](xs: ...ref mut Ts) void { for ref mut x in xs { discard x }
    for ref mut x in xs { discard x } }`, ""},
		{"iterate and forward", `fn Q[...Ts](xs: ...ref mut Ts) void { for ref mut x in xs { P(xs...)
    discard x } }`, "xs"},
		{"iterate and forward one", `fn Q[...Ts](xs: ...ref mut Ts) void { for ref mut x in xs { P(ref mut x) } }`, ""},
		{"iterate and forward one dup", `fn Q[...Ts](xs: ...ref mut Ts) void { for ref mut x in xs { P(ref mut x, ref mut x) } }`, "x"},
		{"shared iteration forward shared", `fn Q[...Ts](xs: ...ref Ts) void { for ref x in xs { R(xs...)
    discard x } }`, ""},
		{"fresh temporary shared", `fn F() void { R(1 + 2, 4) }`, ""},
		{"fresh temporary mut", `fn F() void { P(1 + 2) }`, ""},
		{"spread array dup", `fn F(a: ref mut int[2]) void { P(a..., a...) }`, "a"},
		{"single temp mut", `fn F() void { Set(1 + 2) }`, ""},
		{"single temp mut call", `fn F() void { Set(Make()) }`, ""},
		{"pack temp mut call", `fn F() void { P(Make()) }`, ""},
		{"pack temp ref mut lit", `fn F() void { P(ref mut 3) }`, "temporary"},
		{"nested fields", `fn F(d: ref mut Duo) void { P(ref mut d.a.v, ref mut d.a.w, ref mut d.b) }`, ""},
		{"nested overlap", `fn F(d: ref mut Duo) void { P(ref mut d.a.v, ref mut d.b, ref mut d.a) }`, "d"},
		{"slices disjoint", `fn F(a: ref mut int[4]) void { P(ref mut a[0..1], ref mut a[2..3]) }`, ""},
		{"slices overlap", `fn F(a: ref mut int[4]) void { P(ref mut a[0..2], ref mut a[2..3]) }`, "a"},
		{"holder keeps shared", `fn F() int { let mut a := 1
    let b := 2
    let r := First(ref a, ref b)
    a = 4
    return *r }`, "a"},
		{"holder not rest", `fn F() int { let a := 1
    let mut b := 2
    let r := First(ref a, ref b)
    b = 4
    return *r + b }`, ""},
		{"temp in shared pack retained", `fn F() int { let a := 1
    let r := First(ref a, 1 + 2)
    return *r }`, ""},
		{"temp first retained", `fn F() int { let r := First(1 + 2, 3)
    return *r }`, "tempor"},
		{"read while mutated in arg", `fn F() void { let mut a := 1
    P(ref mut a, a) }`, "a"},
		{"shared and mut mix", `fn W[...Ts](n: ref int, xs: ...ref mut Ts) void { discard n
    discard xs.Len }
fn F() void { let mut a := 1
    W(ref a, ref mut a) }`, "a"},
	})
}
