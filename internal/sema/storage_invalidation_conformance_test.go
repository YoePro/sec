package sema

import (
	"strings"
	"testing"
)

// TestStorageInvalidationConformance checks every operation that moves, ends or
// replaces storage against the live references into it.
// Rules: rules/memory/borrowing.md — §§ 4(1), 14.5, 22; rules/collections/collections.md — §§ 6.5, 19;
// rules/memory/arena.md — §§ 4.2, 36, 38, 44; rules/memory/lifetime_analysis.md — §§ 8, 9.3, 18.
func TestStorageInvalidationConformance(t *testing.T) {
	prelude := `type Cell struct { v: int, w: int }
type Shelf struct { items: int[], n: int }
impl Shelf { fn Grow() void { discard self.items.Append(1) }
    fn Clear() void { self.items.Clear() }
    fn Count() int { return Num(self.items.Len) }
    fn Bump() void { self.n += 1 } }
fn Num(n: uint) int { if n > 3u { return 3 }
    return 1 }
type Bag struct { L: int[], M: int[] }
fn Push(b: ref mut Bag) void { discard b.L.Append(9) }
fn PushM(b: ref mut Bag) void { discard b.M.Append(9) }
fn Deep(b: ref mut Bag) void { Push(ref mut b) }
fn Touch(xs: ref mut int[]) void { if xs.Len > 0u { xs[0] = 3 } }
fn First(xs: ref int[]) ref int { return ref xs[0] }
`
	body := func(op string) string {
		return `fn F() int { let mut xs: int[]
    discard xs.Append(1)
    let r := ref xs[0]
    ` + op + `
    return *r }`
	}
	cases := []conformanceCase{}
	for _, op := range []string{"discard xs.Append(4)", "xs.Clear()", "discard xs.RemoveAt(0)", "let mut e: int[]\n    xs = <-e", "xs[0] = 2", "Touch(ref mut xs)", "let ys :<- xs\n    discard ys", "if *r > 0 { discard xs.Append(3) }", "for i in 0..<3 { discard xs.Append(i) }"} {
		cases = append(cases, conformanceCase{"array " + op, body(op), "borrowed"})
	}
	add := func(name, src, want string) { cases = append(cases, conformanceCase{name, src, want}) }
	add("len is fine", body("let n := xs.Len\n    discard n"), "")
	add("after last use", `fn F() int { let mut xs: int[]
    discard xs.Append(1)
    let r := ref xs[0]
    let v := *r
    discard xs.Append(v)
    return Num(xs.Len) }`, "")
	add("loop later iteration", `fn F() int { let mut xs: int[]
    discard xs.Append(1)
    let mut sum := 0
    let r := ref xs[0]
    for i in 0..<3 { sum += *r
        discard xs.Append(i) }
    return sum }`, "borrowed")
	add("slice", `fn F() int { let mut xs: int[]
    discard xs.Append(1)
    let s := ref xs[0..<2]
    discard xs.Append(4)
    return Num(s.Len) }`, "borrowed")
	add("returned element", `fn F() int { let mut xs: int[]
    discard xs.Append(1)
    let r := First(ref xs)
    discard xs.Append(4)
    return *r }`, "borrowed")
	add("field method grows", `fn F() int { let mut e: int[]
    let mut s := Shelf { items: <-e, n: 0 }
    s.Grow()
    let r := ref s.items[0]
    s.Grow()
    return *r }`, "borrowed")
	add("field method clears", `fn F() int { let mut e: int[]
    let mut s := Shelf { items: <-e, n: 0 }
    s.Grow()
    let r := ref s.items[0]
    s.Clear()
    return *r }`, "borrowed")
	add("other field method", `fn F() int { let mut e: int[]
    let mut s := Shelf { items: <-e, n: 0 }
    s.Grow()
    let r := ref s.items[0]
    s.n = 3
    return *r + s.n }`, "")
	for _, op := range []string{"Push(ref mut b)", "Deep(ref mut b)", "PushM(ref mut b)", "b.L.Clear()", "b.M.Clear()", "discard b.M.Append(1)"} {
		add("bag "+op, "fn F() int { let mut l: int[]\n    let mut m: int[]\n    let mut b := Bag { L: <-l, M: <-m }\n    let r := ref b.L[0]\n    "+op+"\n    return *r }", map[bool]string{true: "", false: "borrowed"}[strings.Contains(op, "b.M")])
	}
	for _, c := range []conformanceCase{
		{"getter while read", "let r := ref c.v\n    let n := c.Twice\n    return *r + n", ""},
		{"getter while written", "let r := ref mut c.v\n    let n := c.Twice\n    *r = 1\n    return n", "borrowed"},
		{"setter while read", "let r := ref c.v\n    c.Twice = 4\n    return *r", "borrowed"},
		{"method while read", "let r := ref c.v\n    let n := c.Sum()\n    return *r + n", ""},
		{"method while written", "let r := ref mut c.v\n    let n := c.Sum()\n    *r = 1\n    return n", "borrowed"},
		{"mutating method through the holder", "let r := ref mut c\n    r.Add()\n    r.Add()\n    return r.Sum()", ""},
		{"mutating method on the owner", "let r := ref mut c\n    c.Add()\n    return r.Sum()", "borrowed"},
		{"argument reads the receiver", "c.AddN(c.Sum())\n    return c.v", ""},
	} {
		add(c.name, `impl Cell { property Twice: int { get { return self.v * 2 } set value { self.v = value } }
    fn Sum() int { return self.v + self.w }
    fn Add() void { self.v += 1 }
    fn AddN(n: int) void { self.v += n } }
fn F() int { let mut c := Cell { v: 1, w: 2 }
    `+c.source+" }", c.want)
	}
	add("closure appends", `fn F() int { let mut xs: int[]
    discard xs.Append(1)
    let mut g := capture(ref mut xs) fn() void { discard xs.Append(1) }
    let r := ref xs[0]
    g()
    return *r }`, "borrowed")
	add("two level", `fn F() int { let mut xs: int[][]
    let mut e: int[]
    discard xs.Append(<-e)
    let r := ref xs[0][0]
    let mut e2: int[]
    discard xs.Append(<-e2)
    return *r }`, "borrowed")
	add("inner append", `fn F() int { let mut xs: int[][]
    let mut e: int[]
    discard xs.Append(<-e)
    let r := ref xs[0][0]
    discard xs[0].Append(3)
    return *r }`, "borrowed")
	add("sibling append", `fn F() int { let mut xs: int[][]
    let mut e: int[]
    discard xs.Append(<-e)
    let r := ref xs[0][0]
    discard xs[1].Append(3)
    return *r }`, "")
	add("map add", `fn F() int { let mut b: int[1] := [1]
    let mut m: map[int, ref int] := map[int, ref int] {}
    discard m
    b[0] = 2
    return b[0] }`, "")
	add("map clear", `fn F() int { let mut m: map[int, int] := map[int, int] {}
    let r := ref m[1]
    m.Clear()
    return *r }`, "borrowed")
	add("list append", `fn F() int { let mut m: list[int]
    discard m.Append(1)
    let r := ref m[0]
    discard m.Append(2)
    return *r }`, "borrowed")
	add("list clear", `fn F() int { let mut m: list[int]
    discard m.Append(1)
    let r := ref m[0]
    m.Clear()
    return *r }`, "borrowed")
	add("list remove", `fn F() int { let mut m: list[int]
    discard m.Append(1)
    let r := ref m[0]
    discard m.RemoveAt(0)
    return *r }`, "borrowed")
	arena := `type HS struct { r: ref mut int }
type Own struct { a: Arena, n: int }
fn Eat(-> x: Arena) void { discard x }
fn TakeH(h: HS) int { return *h.r }
`
	add("arena discard", arena+`fn A() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    discard a
    return Ok(*r) }`, "after the discard of arena a")
	add("arena replace", arena+`fn B() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    a = try Arena.WithCapacity(64)
    return Ok(*r) }`, "after the replacement of arena a")
	add("arena discard after move", arena+`fn C() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    let q :<- a
    discard q
    return Ok(*r) }`, "after the discard of arena a")
	add("arena reset after move", arena+`fn D() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    let mut q :<- a
    q.Reset()
    return Ok(*r) }`, "after arena a was reset")
	add("arena moved into another owner", arena+`fn E() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let mut b := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    b <- a
    return Ok(*r) }`, "")
	add("arena reset with closure", arena+`fn G() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    let g := capture(<-r) fn() int { return *r }
    a.Reset()
    return Ok(g()) }`, "cannot use g after arena a was reset")
	add("arena replaced by a move", arena+`fn H() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let mut b := try Arena.WithCapacity(64)
    let r := try b.New[int]()
    b <- a
    return Ok(*r) }`, "after the replacement of arena b")
	add("arena consumed by a call", arena+`fn I() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    Eat(<-a)
    return Ok(*r) }`, "after the consuming call of arena a")
	add("arena conditional move", arena+`fn J(c: bool) Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let mut b := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    if c { b <- a }
    b.Reset()
    return Ok(*r) }`, "after arena a was reset")
	add("arena move then reset", arena+`fn K() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let mut b := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    b <- a
    b.Reset()
    return Ok(*r) }`, "after arena a was reset")
	add("arena inner owner", arena+`fn L(c: bool) Result[int, AllocationError] { let mut o := try Arena.WithCapacity(64)
    let mut r := try o.New[int]()
    if c { let mut a := try Arena.WithCapacity(64)
        r = try a.New[int]() }
    return Ok(*r) }`, "after the scope end of arena a")
	add("arena value read before", arena+`fn M() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    let v := *r
    discard a
    return Ok(v) }`, "")
	add("arena held by a struct", arena+`fn N() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let h := HS { r: try a.New[int]() }
    discard a
    return Ok(*h.r) }`, "cannot use h.r after the discard")
	add("arena owner in a struct", arena+`fn O() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    let h := Own { a: <-a, n: 1 }
    discard h
    return Ok(*r) }`, "after the discard of arena a")
	add("arena struct passed on", arena+`fn P() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let h := HS { r: try a.New[int]() }
    discard a
    return Ok(TakeH(<-h)) }`, "cannot use h after the discard")
	add("arena fresh in each iteration", arena+`fn Q() Result[int, AllocationError] { let mut s := 0
    for i in 0..<3 { let mut a := try Arena.WithCapacity(64)
        let r := try a.New[int]()
        *r = i
        s += *r }
    return Ok(s) }`, "")
	add("arena conditional replacement", arena+`fn R(c: bool) Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    if c { a = try Arena.WithCapacity(32) }
    let r := try a.New[int]()
    return Ok(*r) }`, "")
	add("arena copied closure", arena+`fn T1() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    let g := capture(<-r) fn() int { return *r }
    a.Reset()
    let k := g
    return Ok(k()) }`, "cannot use g after arena a was reset")
	add("arena used while the struct lives", arena+`fn T2() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    let h := Own { a: <-a, n: 1 }
    let v := *r + h.n
    return Ok(v) }`, "")
	add("arena receiver", arena+`impl HS { fn Get() int { return *self.r } }
fn F() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)
    let h := HS { r: try a.New[int]() }
    a.Reset()
    return Ok(h.Get()) }`, "cannot use h after arena a was reset")
	add("string view replaced", `fn F() int { let mut s := "abc"
    let v := s[..]
    s = "d"
    return Num(v.Len) }`, "borrowed")
	add("struct replaced", `fn F() int { let mut c := Cell { v: 1, w: 2 }
    let r := ref c.v
    c = Cell { v: 3, w: 4 }
    return *r }`, "borrowed")
	add("option payload replaced", `fn F() int { let mut o: Option[int] := Some(1)
    let mut n := 0
    match o { Some(ref x) => { o = None
            n = *x }
        None => { n = 2 } }
    return n }`, "borrowed")
	add("defer later", `fn F() int { let mut xs: int[]
    discard xs.Append(1)
    let r := ref xs[0]
    defer { Show(*r) }
    discard xs.Append(1)
    return 0 }
fn Show(n: int) void { discard n }`, "borrowed")
	checkConformance(t, prelude, cases)
}
