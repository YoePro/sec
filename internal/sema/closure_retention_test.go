package sema

import "testing"

// TestClosureKeptByCalleeConformance checks that storage a callee puts a
// closure in keeps every borrow of that closure alive, and no other storage.
// Rules: rules/memory/borrowing.md — §§ 8.1(7), 12-14, 28(3)-(4);
// rules/memory/lifetime_analysis.md — §§ 12.1, 14, 28; rules/declarations/lambda-functions.md — §§ 23-24.
func TestClosureKeptByCalleeConformance(t *testing.T) {
	prelude := `type Btn struct { cb: fn() int, n: int }
impl Btn { fn On(f: fn() int) void { self.cb = f }
   fn Fire() int { return self.cb() } }
type View struct { r: ref int }
type Holder struct { v: View }
fn Zero() int { return 0 }
fn Put(b: ref mut Btn, f: fn() int) void { b.cb = f }
fn PutTwo(b: ref mut Btn, f: fn() int) void { Put(ref mut b, f) }
fn Use(f: fn() int) int { return f() }
fn PutList(b: ref mut list[fn() int], f: fn() int) void { discard b.Append(f) }
fn Swap(b: ref mut Btn, o: ref mut Btn) void { b.cb = o.cb }
`
	checkConformance(t, prelude, []conformanceCase{
		{"method stores", `fn F() int { let mut n := 1
    let mut b := Btn { cb: Zero, n: 0 }
    b.On(capture(ref n) fn() int { return *n })
    n = 2
    return b.Fire() }`, " n"},
		{"function stores", `fn F() int { let mut n := 1
    let mut b := Btn { cb: Zero, n: 0 }
    Put(ref mut b, capture(ref n) fn() int { return *n })
    n = 2
    return b.Fire() }`, " n"},
		{"through two", `fn F() int { let mut n := 1
    let mut b := Btn { cb: Zero, n: 0 }
    PutTwo(ref mut b, capture(ref n) fn() int { return *n })
    n = 2
    return b.Fire() }`, " n"},
		{"escape through ref", `fn F(b: ref mut Btn) void { let n := 1
    Put(ref mut b, capture(ref n) fn() int { return *n }) }`, " n"},
		{"escape through self", `impl extends Btn { fn G() void { let n := 1
    On(capture(ref n) fn() int { return *n }) } }`, " n"},
		{"list", `fn F() int { let mut n := 1
    let mut b: list[fn() int] := []
    PutList(ref mut b, capture(ref n) fn() int { return *n })
    n = 2
    return b[0]() }`, " n"},
		{"returned field", `fn F() fn() int { let n := 1
    let mut b := Btn { cb: Zero, n: 0 }
    Put(ref mut b, capture(ref n) fn() int { return *n })
    return b.cb }`, " n"},
		{"through local ref", `fn F() int { let mut n := 1
    let mut b := Btn { cb: Zero, n: 0 }
    let r := ref mut b
    Put(r, capture(ref n) fn() int { return *n })
    n = 2
    return b.Fire() }`, " n"},
		{"bound closure", `fn F() int { let mut n := 1
    let mut b := Btn { cb: Zero, n: 0 }
    let c := capture(ref n) fn() int { return *n }
    b.On(c)
    n = 2
    return b.Fire() }`, " n"},
		{"interface", `interface Sink { mut fn Put(f: fn() int) void }
fn F(s: ref mut Sink) void { let n := 1
    s.Put(capture(ref n) fn() int { return *n }) }`, " n"},
		{"function value", `fn F() int { let mut n := 1
    let mut b := Btn { cb: Zero, n: 0 }
    let p := Put
    p(ref mut b, capture(ref n) fn() int { return *n })
    n = 2
    return b.Fire() }`, " n"},
		{"captured destination", `fn F() int { let mut n := 1
    let mut b := Btn { cb: Zero, n: 0 }
    let mut keep := capture(ref mut b) fn(f: fn() int) void { b.cb = f }
    keep(capture(ref n) fn() int { return *n })
    n = 2
    return b.Fire() }`, " n"},
		{"generic", `fn PutG[T](b: ref mut T, v: T) void { *b = <-v }
fn F() int { let mut n := 1
    let mut c: fn() int := Zero
    PutG(ref mut c, capture(ref n) fn() int { return *n })
    n = 2
    return c() }`, " n"},
		{"init method", `type Q struct { cb: fn() int }
impl Q { init(f: fn() int) { self.cb = Zero
     self.Set(f) }
   fn Set(f: fn() int) void { self.cb = f } }
fn F() int { let mut n := 1
    let q := new Q(capture(ref n) fn() int { return *n })
    n = 2
    return q.cb() }`, " n"},
		{"property", `type Q struct { cb: fn() int }
impl Q { property Cb: fn() int { get { return self.cb } set value { self.cb = value } } }
fn F() int { let mut n := 1
    let mut q := Q { cb: Zero }
    q.Cb = capture(ref n) fn() int { return *n }
    n = 2
    return q.cb() }`, " n"},
		{"property escape", `type Q struct { cb: fn() int }
impl Q { property Cb: fn() int { get { return self.cb } set value { self.cb = value } } }
fn F(q: ref mut Q) void { let n := 1
    q.Cb = capture(ref n) fn() int { return *n } }`, " n"},
		{"static", `static let mut s: fn() int := Zero
fn Keep(f: fn() int) void { s = f }
fn F() void { let n := 1
    Keep(capture(ref n) fn() int { return *n }) }`, "mutex guards"},
		{"recursive", `fn R(b: ref mut Btn, f: fn() int, n: int) void { if n > 0 { R(ref mut b, f, n - 1) } else { b.cb = f } }
fn F(b: ref mut Btn) void { let n := 1
    R(ref mut b, capture(ref n) fn() int { return *n }, 3) }`, " n"},
		{"never kept", `fn Look(b: ref mut Btn, f: fn() int) void { b.n = f() }
fn F(b: ref mut Btn) void { let n := 1
    Look(ref mut b, capture(ref n) fn() int { return *n }) }`, ""},
		{"returned after assignment", `fn F(c: bool) fn() int { let n := 1
    let mut b := Btn { cb: Zero, n: 0 }
    if c { b.cb = capture(ref n) fn() int { return *n } }
    return b.cb }`, "local variable n"},
		{"returned aggregate", `fn F() Btn { let n := 1
    let mut b := Btn { cb: Zero, n: 0 }
    Put(ref mut b, capture(ref n) fn() int { return *n })
    return b }`, "local variable n"},
		{"after last use", `fn F() int { let mut n := 1
    let mut b := Btn { cb: Zero, n: 0 }
    b.On(capture(ref n) fn() int { return *n })
    let r := b.Fire()
    n = 2
    return r + n }`, ""},
		{"only used", `fn F() int { let mut n := 1
    let r := Use(capture(ref n) fn() int { return *n })
    n = 2
    return r + n }`, ""},
		{"no capture", `fn F() int { let mut n := 1
    let mut b := Btn { cb: Zero, n: 0 }
    b.On(fn() int { return 3 })
    n = 2
    return b.Fire() + n }`, ""},
		{"caller ref", `fn F(b: ref mut Btn, f: fn() int) void { Put(ref mut b, f) }`, ""},
		{"swap", `fn F() int { let mut n := 1
    let mut o := Btn { cb: capture(ref n) fn() int { return *n }, n: 0 }
    let mut b := Btn { cb: Zero, n: 0 }
    Swap(ref mut b, ref mut o)
    n = 2
    return b.Fire() }`, " n"},
	})
}
