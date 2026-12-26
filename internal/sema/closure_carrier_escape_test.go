package sema

import "testing"

// A closure keeps the storage it borrows wherever the closure itself is kept:
// in a container, a payload, a generic value, another closure, a static or the
// environment of a callee known only by its contract.
// Rules: rules/memory/references.md — §§ 9, 12; rules/memory/lifetime_analysis.md — §§ 14.7, 28;
// rules/declarations/lambda-functions.md — §§ 18, 23-24; rules/analysis/closure_analysis.md — §§ 13-15.
func TestClosureCarrierEscapeConformance(t *testing.T) {
	const prelude = `enum Bad error { X }
type Cell struct { v: int }
type Keep struct { f: fn() int }
impl Keep { property F: fn() int { get { return self.f } } }
type Own struct { v: int, xs: int[] }
type Gen[T] struct { v: T }
type U union { F(fn() int), N { f: fn() int }, E }
interface Sink { fn Put(f: fn() int) fn() int }
type OneShot struct { n: int }
impl OneShot implements Sink { fn Put(f: fn() int) fn() int { return f } }
fn Run(f: fn() int) int { return f() }
fn Maybe(f: fn() int) Option[fn() int] { return Some(f) }
fn Try(f: fn() int, c: bool) Result[fn() int, Bad] { if c { return Err(Bad.X) }
    return Ok(f) }
fn Apply(g: fn(fn() int) fn() int, f: fn() int) fn() int { return g(f) }
fn Pass(f: fn() int) fn() int { return f }
fn EatO(o: Own) void { discard o }
static let mut Saved: Option[fn() int] := None
fn Zero() int { return 0 }
`
	const make = `let mut n := 1
    let f := capture(ref n) fn() int { return *n }
    `
	const gone = `let n := 1
    let f := capture(ref n) fn() int { return *n }
    `
	checkConformance(t, prelude, []conformanceCase{
		// The caller's storage stays borrowed while the carrier is needed.
		{"array", "fn F() int { " + make + "let a := [f, f]\n    n = 2\n    let h := a[0]\n    return h() }", " n"},
		{"list", "fn F() int { " + make + "let mut l := list[fn() int] {}\n    discard l.Append(f)\n    n = 2\n    let h := l[0]\n    return h() }", " n"},
		{"dynamic array", "fn F() int { " + make + "let mut l: (fn() int)[] := []\n    discard l.Append(f)\n    n = 2\n    let h := l[0]\n    return h() }", " n"},
		{"map value", "fn F() Result[int, CollectionError] { " + make + "let mut m := map[int, fn() int] {}\n    try m[1] = f\n    n = 2\n    discard m\n    return Ok(0) }", " n "},
		{"return map", "fn F() Result[map[int, fn() int], CollectionError] { " + gone + "let mut m := map[int, fn() int] {}\n    try m[1] = f\n    return Ok(m) }", " n"},
		{"option", "fn F() int { " + make + "let o := Some(f)\n    n = 2\n    if o is Some(g) { return g() }\n    return 0 }", " n"},
		{"option from call", "fn F() int { " + make + "let o := Maybe(f)\n    n = 2\n    if o is Some(g) { return g() }\n    return 0 }", " n"},
		{"result from call", "fn F() int { " + make + "let g := try Try(f, false) { Err(_) => { return 0 } }\n    n = 2\n    return g() }", " n"},
		{"union", "fn F() int { " + make + "let u := U.F(f)\n    n = 2\n    match u { F(g) => { return g() }\n        _ => { return 0 } } }", " n"},
		{"union field", "fn F() int { " + make + "let u := U.N { f: f }\n    n = 2\n    match u { N { f: g } => { return g() }\n        _ => { return 0 } } }", " n"},
		{"generic", "fn F() int { " + make + "let g := Gen[fn() int] { v: f }\n    n = 2\n    return g.v() }", " n"},
		{"interface", "fn F(s: ref Sink) int { " + make + "let g := s.Put(f)\n    n = 2\n    return g() }", " n"},
		{"constraint", "fn F[S: Sink](s: ref S) int { " + make + "let g := s.Put(f)\n    n = 2\n    return g() }", " n"},
		{"function parameter", "fn F(p: fn(fn() int) fn() int) int { " + make + "let g := p(f)\n    n = 2\n    return g() }", " n"},
		{"higher order", "fn F() int { " + make + "let g := Apply(Pass, f)\n    n = 2\n    return g() }", " n"},
		{"loop element", "fn F() int { " + make + "let a := [f, f]\n    for g in a { n = 2\n        discard g() }\n    return 0 }", " n"},
		{"lambda returning closure", "fn F() int { " + make + "let h := capture(f) fn() fn() int { return f }\n    let g := h()\n    n = 2\n    return g() }", " n"},
		{"try with handler value", "fn F() int { let m := 2\n    let k := capture(ref m) fn() int { return *m }\n    " + make + "let g := try Try(k, false) { Err(_) => f }\n    n = 2\n    return g() }", " n"},
		{"match value", "fn F() int { " + make + "let g := match Bad.X { X => f }\n    n = 2\n    return g() }", " n"},
		{"getter", "fn F() int { " + make + "let k := Keep { f: f }\n    let g := k.F\n    n = 2\n    return g() }", " n"},
		{"kept loop element", "fn F() int { " + make + "let a := [f, f]\n    let mut last: fn() int := Zero\n    for g in a { last = g }\n    n = 2\n    return last() }", " n"},
		{"returned captured reference", "fn F() int { let mut n := 1\n    let r := ref n\n    let h := capture(r) fn() ref int { return r }\n    let q := h()\n    n = 2\n    return *q }", " n"},
		{"returned captured reference finished", "fn F() int { let n := 1\n    let r := ref n\n    let h := capture(r) fn() ref int { return r }\n    return *h() }", ""},
		{"finished carrier", "fn F() int { " + make + "let a := [f, f]\n    let h := a[0]\n    let r := h()\n    n = 2\n    return r + n }", ""},
		// Invalidation of what the closure captured.
		{"moved owner", "fn F() int { let o := Own { v: 1, xs: [] }\n    let f := capture(ref o) fn() int { return o.v }\n    EatO(<-o)\n    return f() }", " o"},
		{"grown array", "fn F() int { let mut xs: int[] := []\n    discard xs.Append(1)\n    let r := ref xs[0]\n    let f := capture(r) fn() int { return *r }\n    discard xs.Append(2)\n    return f() }", "xs"},
		{"captured slice", "fn F() int { let mut xs := [1, 2]\n    let s := ref xs[..]\n    let f := capture(s) fn() int { return s[0] }\n    xs[0] = 3\n    return f() }", "xs"},
		{"captured view", "fn F() uint { let mut s := \"abc\"\n    let v := s[..]\n    let f := capture(v) fn() uint { discard v\n        return 0u }\n    s = \"d\"\n    return f() }", " s"},
		{"arena epoch", "fn F() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)\n    let r := try a.New[int]()\n    let f := capture(<-r) fn() int { return *r }\n    a.Reset()\n    return Ok(f()) }", "a"},
		{"arena finished", "fn F() Result[int, AllocationError] { let mut a := try Arena.WithCapacity(64)\n    let r := try a.New[int]()\n    let f := capture(<-r) fn() int { return *r }\n    let v := f()\n    a.Reset()\n    return Ok(v) }", ""},
		// The frame ends before the carrier.
		{"return array", "fn F() (fn() int)[2] { " + gone + "return [f, f] }", " n"},
		{"return list", "fn F() list[fn() int] { " + gone + "let mut l := list[fn() int] {}\n    discard l.Append(f)\n    return l }", " n"},
		{"return option", "fn F() Option[fn() int] { " + gone + "return Some(f) }", " n"},
		{"return option call", "fn F() Option[fn() int] { " + gone + "return Maybe(f) }", " n"},
		{"return result", "fn F() Result[fn() int, Bad] { " + gone + "return Ok(f) }", " n"},
		{"return union", "fn F() U { " + gone + "return U.F(f) }", " n"},
		{"return union field", "fn F() U { " + gone + "return U.N { f: f } }", " n"},
		{"return generic", "fn F() Gen[fn() int] { " + gone + "return Gen[fn() int] { v: f } }", " n"},
		{"return interface result", "fn F(s: ref Sink) fn() int { " + gone + "return s.Put(f) }", " n"},
		{"return function parameter result", "fn F(p: fn(fn() int) fn() int) fn() int { " + gone + "return p(f) }", " n"},
		{"return higher order", "fn F() fn() int { " + gone + "return Apply(Pass, f) }", " n"},
		{"return view closure", "fn F() fn() uint { let s := \"abc\"\n    let v := s[..]\n    return capture(v) fn() uint { discard v\n        return 0u } }", " s"},
		{"return arena closure", "fn F() Result[fn() int, AllocationError] { let mut a := try Arena.WithCapacity(64)\n    let r := try a.New[int]()\n    return Ok(capture(<-r) fn() int { return *r }) }", "a"},
		{"return getter", "fn F() fn() int { " + gone + "let k := Keep { f: f }\n    return k.F }", " n"},
		{"return loop element", "fn F() fn() int { " + gone + "let a := [f, f]\n    for g in a { return g }\n    return Zero }", " n"},
		{"return match value", "fn F() fn() int { " + gone + "return match Bad.X { X => f } }", " n"},
		{"return unwrapped", "fn F() fn() int { " + gone + "let g := try Try(f, false) { Err(_) => { return Zero } }\n    return g }", " n"},
		{"return dynamic array", "fn F() (fn() int)[] { " + gone + "let mut l: (fn() int)[] := []\n    discard l.Append(f)\n    return l }", " n"},
		{"return captured value of the environment", "fn F() int { let x := 1\n    let h := capture(x) fn() ref int { return ref x }\n    return *h() }", " x"},
		{"return captured reference closure", "fn F() fn() ref int { let n := 1\n    let r := ref n\n    return capture(r) fn() ref int { return r } }", " n"},
		{"out parameter closure", "fn F(o: ref mut fn() int) void { " + gone + "*o = f }", " n"},
		{"out parameter reference", "fn F(o: ref mut Option[ref int]) void { let n := 1\n    *o = Some(ref n) }", " n"},
		{"out parameter independent reference", "fn F(o: ref mut Option[ref int], n: ref int) void { let x := Some(n)\n    *o = x }", "outlives"},
		{"static option", "fn F() void { " + gone + "Saved = Some(f) }", "static storage"},
		{"static option call", "fn F() void { " + gone + "Saved = Maybe(f) }", "static storage"},
		{"out parameter option", "fn F(o: ref mut Option[fn() int]) void { " + gone + "*o = Some(f) }", " n"},
		{"out parameter list", "fn F(l: ref mut list[fn() int]) void { " + gone + "discard l.Append(f) }", " n"},
		{"out parameter element", "fn F(l: ref mut (fn() int)[]) void { " + gone + "l[0] = f }", " n"},
		{"out parameter union", "fn F(u: ref mut U) void { " + gone + "*u = U.F(f) }", " n"},
		{"inner scope", "fn F() int { let mut g := Some(Zero)\n    if Zero() == 0 { " + gone + "g = Some(f) }\n    if g is Some(h) { return h() }\n    return 0 }", " n"},
		// Nothing local is retained.
		{"direct capture of a value", "fn F(n: int) fn() int { return capture(n) fn() int { return n } }", ""},
		{"direct capture of a caller reference", "fn F(n: ref int) fn() int { return capture(n) fn() int { return *n } }", ""},
		{"value capture", "fn F() Option[fn() int] { let n := 1\n    return Some(capture(n) fn() int { return n }) }", ""},
		{"caller reference", "fn F(n: ref int) Option[fn() int] { return Some(capture(n) fn() int { return *n }) }", ""},
		{"run only", "fn F(p: fn(fn() int) int) int { " + make + "let r := p(f)\n    n = 2\n    return r }", ""},
	})
}
