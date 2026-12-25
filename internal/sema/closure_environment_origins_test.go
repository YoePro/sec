package sema

import "testing"

// TestClosureAndReturnedReferenceOrigins checks which caller storage a closure
// and a returned reference keep borrowed, through calls of every shape.
// Rules: rules/memory/borrowing.md — §§ 8.1, 28; rules/memory/lifetime_analysis.md — §§ 14.7, 28;
// rules/declarations/lambda-functions.md — §§ 18, 23-24, 43.
func TestClosureAndReturnedReferenceOrigins(t *testing.T) {
	prelude := `type Cell struct { v: int, w: int }
type Keep struct { f: fn() int }
fn Run(f: fn() int) int { return f() }
fn Pass(f: fn() int) fn() int { return f }
fn Pick(a: ref int, b: ref int) ref int { discard b
    return a }
fn Rec(a: ref int, b: ref int, n: int) ref int { if n == 0 { return a }
    return Rec(b, a, n - 1) }
fn Even(a: ref int, b: ref int, n: int) ref int { if n == 0 { return a }
    return Odd(a, b, n - 1) }
fn Odd(a: ref int, b: ref int, n: int) ref int { if n == 0 { return a }
    return Even(a, b, n - 1) }
type Pair struct { f: fn() int, g: fn() int }
type Btn struct { cb: fn() int }
impl Btn { init(f: fn() int) { self.cb = f }
    fn Cb() fn() int { return self.cb } }
fn Id[T](x: T) T { return x }
fn Wrap(f: fn() int) fn() int { let w := capture(f) fn() int { return f() + 1 }
    return w }
fn Of(r: ref int) fn() int { let w := capture(r) fn() int { return *r }
    return w }
fn Copy(r: ref int) fn() int { let x := *r
    let f := capture(x) fn() int { return x }
    return f }
fn Second(f: fn() int, g: fn() int) fn() int { discard f
    let h := g
    return h }
fn Fixed(f: fn() int) fn() int { discard f
    return fn() int { return 4 } }
fn MakeK(f: fn() int) Keep { return Keep { f: f } }
fn Take(k: Keep) fn() int { return k.f }
fn Choose(c: bool, f: fn() int, g: fn() int) fn() int { if c { return f }
    return g }
fn Loop(f: fn() int, n: int) fn() int { if n == 0 { return f }
    return Loop(f, n - 1) }
fn Via(f: fn() int) fn() int { return Pass(Pass(f)) }
fn GPick[T](a: ref T, b: ref T) ref T { discard b
    return a }
`
	checkConformance(t, prelude, []conformanceCase{
		{"shared capture blocks write", `fn F() int { let mut n := 1
    let f := capture(ref n) fn() int { return *n }
    n = 2
    return f() }`, " n"},
		{"write after last call", `fn F() int { let mut n := 1
    let f := capture(ref n) fn() int { return *n }
    let r := f()
    n = 2
    return r + n }`, ""},
		{"mut capture blocks read", `fn F() int { let mut n := 1
    let mut f := capture(ref mut n) fn() void { *n += 1 }
    let r := n
    f()
    return r }`, " n"},
		{"mut capture then read", `fn F() int { let mut n := 1
    let mut f := capture(ref mut n) fn() void { *n += 1 }
    f()
    return n }`, ""},
		{"two shared", `fn F() int { let n := 1
    let f := capture(ref n) fn() int { return *n }
    let g := capture(ref n) fn() int { return *n }
    return f() + g() + n }`, ""},
		{"two mut", `fn F() int { let mut n := 1
    let mut f := capture(ref mut n) fn() void { *n += 1 }
    let mut g := capture(ref mut n) fn() void { *n += 1 }
    f()
    g()
    return n }`, " n"},
		{"return escapes", `fn F() fn() int { let n := 1
    return capture(ref n) fn() int { return *n } }`, " n"},
		{"return local closure", `fn F() fn() int { let n := 1
    let f := capture(ref n) fn() int { return *n }
    return f }`, " n"},
		{"return through passer", `fn F() fn() int { let n := 1
    let f := capture(ref n) fn() int { return *n }
    return Pass(f) }`, " n"},
		{"passer keeps borrow", `fn F() int { let mut n := 1
    let f := Pass(capture(ref n) fn() int { return *n })
    n = 3
    return f() }`, " n"},
		{"param ref capture returns", `fn F(n: ref int) fn() int { return capture(ref n) fn() int { return *n } }`, " n"},
		{"stored in struct", `fn F() int { let mut n := 1
    let k := Keep { f: capture(ref n) fn() int { return *n } }
    n = 3
    return k.f() }`, " n"},
		{"struct escapes", `fn F() Keep { let n := 1
    let k := Keep { f: capture(ref n) fn() int { return *n } }
    return k }`, " n"},
		{"alias copy", `fn F() int { let mut n := 1
    let f := capture(ref n) fn() int { return *n }
    let g := f
    n = 3
    return g() }`, " n"},
		{"assigned outer scope", `fn F() int { let k := 0
    let mut f := capture(ref k) fn() int { return *k }
    if k == 0 { let n := 1
      f = capture(ref n) fn() int { return *n } }
    return f() }`, " n"},
		{"branch join", `fn F(c: bool) int { let mut n := 1
    let mut m := 1
    let mut f := capture(ref n) fn() int { return *n }
    if c { f = capture(ref m) fn() int { return *m } }
    m = 3
    return f() }`, " m"},
		{"field capture disjoint", `fn F() int { let mut c := Cell { v: 1, w: 2 }
    let v := ref c.v
    let f := capture(v) fn() int { return *v }
    c.w = 3
    return f() }`, ""},
		{"captured ref holder", `fn F() int { let mut c := Cell { v: 1, w: 2 }
    let v := ref c.v
    let f := capture(v) fn() int { return *v }
    c.v = 3
    return f() }`, "c"},
		{"captured ref escape", `fn F() fn() int { let c := 4
    let v := ref c
    return capture(v) fn() int { return *v } }`, "c"},
		{"nested closure", `fn F() int { let mut n := 1
    let f := capture(ref n) fn() int { let g := capture(ref n) fn() int { return *n }
        return g() }
    n = 3
    return f() }`, " n"},
		{"closure captures closure", `fn F() int { let mut n := 1
    let f := capture(ref n) fn() int { return *n }
    let g := capture(f) fn() int { return f() }
    n = 3
    return g() }`, " n"},
		{"closure captured escape", `fn F() fn() int { let n := 1
    let f := capture(ref n) fn() int { return *n }
    return capture(f) fn() int { return f() } }`, " n"},
		{"move while captured", `fn F() int { let mut x: int[] := []
    let f := capture(ref x) fn() int { return 1 }
    let y :<- x
    discard y
    return f() }`, "x"},
		{"argument closure and write", `fn F() int { let mut n := 1
    return Run(capture(ref n) fn() int { return *n }) + n }`, ""},
		{"fn value returns ref", `fn F() int { let mut a := 1
    let mut b := 1
    let p: fn(ref int, ref int) ref int := Pick
    let r := p(ref a, ref b)
    b = 2
    return *r + b }`, "b"},
		{"known fn returns ref", `fn F() int { let mut a := 1
    let mut b := 1
    let r := Pick(ref a, ref b)
    b = 2
    return *r + b }`, ""},
		{"generic returns ref", `fn F() int { let mut a := 1
    let mut b := 1
    let r := GPick(ref a, ref b)
    b = 2
    return *r + b }`, ""},
		{"generic returns ref a", `fn F() int { let mut a := 1
    let b := 1
    let r := GPick(ref a, ref b)
    a = 2
    return *r + b }`, "a"},
		{"recursive swap", `fn F() int { let a := 1
    let mut b := 1
    let r := Rec(ref a, ref b, 3)
    b = 2
    return *r + b }`, "b"},
		{"mutual precise", `fn F() int { let a := 1
    let mut b := 1
    let r := Even(ref a, ref b, 3)
    b = 2
    return *r + b }`, ""},
		{"mutual a", `fn F() int { let mut a := 1
    let b := 1
    let r := Even(ref a, ref b, 3)
    a = 2
    return *r + b }`, "a"},
		{"fn value escape", `fn F(a: ref int) ref int { let b := 1
    let p: fn(ref int, ref int) ref int := Pick
    return p(a, ref b) }`, "b"},
		{"closure returns captured ref", `fn F() int { let mut n := 1
    let f := capture(ref n) fn() ref int { return n }
    let r := f()
    n = 4
    return *r }`, " n"},
		{"wrap then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Wrap(capture(ref n) fn() int { return *n })
    n = 3
    return f() + n + m }`, " n"},
		{"wrap then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Wrap(capture(ref n) fn() int { return *n })
    m = 3
    return f() + n + m }`, ""},
		{"of then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Of(ref n)
    n = 3
    return f() + n + m }`, " n"},
		{"of then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Of(ref n)
    m = 3
    return f() + n + m }`, ""},
		{"of implicit then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Of(n)
    n = 3
    return f() + n + m }`, " n"},
		{"of implicit then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Of(n)
    m = 3
    return f() + n + m }`, ""},
		{"copy then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Copy(ref n)
    n = 3
    return f() + n + m }`, ""},
		{"copy then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Copy(ref n)
    m = 3
    return f() + n + m }`, ""},
		{"second then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Second(capture(ref n) fn() int { return *n }, capture(ref m) fn() int { return *m })
    n = 3
    return f() + n + m }`, ""},
		{"second then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Second(capture(ref n) fn() int { return *n }, capture(ref m) fn() int { return *m })
    m = 3
    return f() + n + m }`, " m"},
		{"fixed then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Fixed(capture(ref n) fn() int { return *n })
    n = 3
    return f() + n + m }`, ""},
		{"fixed then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Fixed(capture(ref n) fn() int { return *n })
    m = 3
    return f() + n + m }`, ""},
		{"take then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Take(MakeK(capture(ref n) fn() int { return *n }))
    n = 3
    return f() + n + m }`, " n"},
		{"take then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Take(MakeK(capture(ref n) fn() int { return *n }))
    m = 3
    return f() + n + m }`, ""},
		{"choose then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Choose(true, capture(ref n) fn() int { return *n }, capture(ref m) fn() int { return *m })
    n = 3
    return f() + n + m }`, " n"},
		{"choose then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Choose(true, capture(ref n) fn() int { return *n }, capture(ref m) fn() int { return *m })
    m = 3
    return f() + n + m }`, " m"},
		{"loop then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Loop(capture(ref n) fn() int { return *n }, 3)
    n = 3
    return f() + n + m }`, " n"},
		{"loop then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Loop(capture(ref n) fn() int { return *n }, 3)
    m = 3
    return f() + n + m }`, ""},
		{"via then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Via(capture(ref n) fn() int { return *n })
    n = 3
    return f() + n + m }`, " n"},
		{"via then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Via(capture(ref n) fn() int { return *n })
    m = 3
    return f() + n + m }`, ""},
		{"generic id then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Id(capture(ref n) fn() int { return *n })
    n = 3
    return f() + n + m }`, " n"},
		{"generic id then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let f := Id(capture(ref n) fn() int { return *n })
    m = 3
    return f() + n + m }`, ""},
		{"pair member then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let p := Pair { f: capture(ref n) fn() int { return *n }, g: capture(ref m) fn() int { return *m } }
    let f := p.f
    n = 3
    return f() + n + m }`, " n"},
		{"init then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let b := new Btn(capture(ref n) fn() int { return *n })
    let f := b.Cb()
    n = 3
    return f() + n + m }`, " n"},
		{"init then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let b := new Btn(capture(ref n) fn() int { return *n })
    let f := b.Cb()
    m = 3
    return f() + n + m }`, ""},
		{"init direct then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let b := new Btn(capture(ref n) fn() int { return *n })
    let f := capture(b) fn() int { return b.cb() }
    n = 3
    return f() + n + m }`, " n"},
		{"fn value then write n", `fn F() int { let mut n := 1
    let mut m := 1
    let p: fn(fn() int) fn() int := Pass
    let f := p(capture(ref n) fn() int { return *n })
    n = 3
    return f() + n + m }`, " n"},
		{"fn value then write m", `fn F() int { let mut n := 1
    let mut m := 1
    let p: fn(fn() int) fn() int := Pass
    let f := p(capture(ref n) fn() int { return *n })
    m = 3
    return f() + n + m }`, ""},
		{"escape wrap", `fn F() fn() int { let n := 1
    return Wrap(capture(ref n) fn() int { return *n }) }`, " n"},
		{"escape of", `fn F() fn() int { let n := 1
    return Of(ref n) }`, " n"},
		{"escape id", `fn F() fn() int { let n := 1
    return Id(capture(ref n) fn() int { return *n }) }`, " n"},
		{"escape init", `fn F() fn() int { let n := 1
    return new Btn(capture(ref n) fn() int { return *n }).Cb() }`, " n"},
		{"escape local via", `fn F() fn() int { let n := 1
    let f := capture(ref n) fn() int { return *n }
    return Via(f) }`, " n"},
		{"copy escapes fine", `fn F() fn() int { let n := 1
    return Copy(ref n) }`, ""},
		{"fixed escapes fine", `fn F() fn() int { let n := 1
    return Fixed(capture(ref n) fn() int { return *n }) }`, ""},
		{"caller ref escapes fine", `fn F(n: ref int) fn() int { return Of(n) }`, ""},
		{"param passes", `fn F(f: fn() int) fn() int { return Wrap(Wrap(f)) }`, ""},
		{"option payload", `fn F(f: fn() int) Option[fn() int] { return Some(f) }
fn G() int { let mut n := 1
    let o := F(capture(ref n) fn() int { return *n })
    n = 2
    return match o { Some(f) => f()
        None => 0 } }`, " n"},
	})
}
