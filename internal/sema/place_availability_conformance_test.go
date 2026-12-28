package sema

import "testing"

// Every Place form keeps its own availability: a root, a field, an element, a
// payload and a part reached through an alias, across branches, loops, calls
// and reinitialization.
//
// Rules:
//   - rules/memory/ownership.md — §§ 5, 14, 18-21, 23.5, 24
//   - rules/memory/copy_move.md — §§ 8-10
func TestPlaceAvailabilityConformance(t *testing.T) {
	const prelude = `@noCopy
type Buf struct { id: int }
type P struct { a: Buf, b: Buf }
type Q struct { p: P, last: Buf }
type H struct { o: Option[Buf], b: Buf }
type G struct { a: Buf }
impl G { free { Use(self.a.id) } }
type W struct { g: G, b: Buf }
enum Bad error { X }
impl P { fn Look() void { Use(self.b.id) } }
static let mut Glob: Buf := Buf { id: 0 }
fn Mk() Buf { return Buf { id: 1 } }
fn MkP() P { return P { a: Mk(), b: Mk() } }
fn MkQ() Q { return Q { p: MkP(), last: Mk() } }
fn Use(v: int) void { discard v }
fn Eat(-> b: Buf) void { discard b }
fn EatB(-> b: Buf) bool { discard b
    return true }
fn Eat2(-> a: Buf, -> b: Buf) void { discard a
    discard b }
fn EatSee(-> a: Buf, b: ref Buf) void { discard a
    Use(b.id) }
fn EatP(-> p: P) void { discard p }
fn EatA(-> p: Buf[2]) void { discard p }
fn SeeP(p: ref P) void { Use(p.b.id) }
fn SeeG(p: ref G) void { Use(p.a.id) }
fn SeeO(p: ref Option[Buf]) void { discard p }
fn SeeS(p: ref Buf[]) void { Use(p[0].id) }
fn Fal(-> b: Buf) Result[int, Bad] { discard b
    return Err(Bad.X) }
`
	checkConformance(t, prelude, []conformanceCase{
		{"use after move", "fn F() void {\n    let a := Mk()\n    Eat(<-a)\n    Use(a.id)\n}", "a"},
		{"field then sibling", "fn F() void {\n    let p := MkP()\n    Eat(<-p.a)\n    Use(p.b.id)\n}", ""},
		{"field then field", "fn F() void {\n    let p := MkP()\n    Eat(<-p.a)\n    Use(p.a.id)\n}", "p.a"},
		{"field then whole", "fn F() void {\n    let p := MkP()\n    Eat(<-p.a)\n    EatP(<-p)\n}", "p"},
		{"field then whole borrow", "fn F() void {\n    let p := MkP()\n    Eat(<-p.a)\n    SeeP(ref p)\n}", "p"},
		{"field then method", "fn F() void {\n    let p := MkP()\n    Eat(<-p.a)\n    p.Look()\n}", "p"},
		{"field reinit whole", "fn F() void {\n    let mut p := MkP()\n    Eat(<-p.a)\n    p.a = Mk()\n    EatP(<-p)\n}", ""},
		{"field reinit immutable", "fn F() void {\n    let p := MkP()\n    Eat(<-p.a)\n    p.a = Mk()\n}", "p"},
		{"nested sibling", "fn F() void {\n    let q := MkQ()\n    Eat(<-q.p.a)\n    Use(q.p.b.id)\n    Eat(<-q.last)\n}", ""},
		{"nested parent", "fn F() void {\n    let q := MkQ()\n    Eat(<-q.p.a)\n    EatP(<-q.p)\n}", "q.p"},
		{"nested child after parent", "fn F() void {\n    let q := MkQ()\n    EatP(<-q.p)\n    Use(q.p.b.id)\n}", "q.p"},
		{"parent reinit child", "fn F() void {\n    let mut q := MkQ()\n    EatP(<-q.p)\n    q.p.a = Mk()\n}", "q.p"},
		{"parent reinit", "fn F() void {\n    let mut q := MkQ()\n    EatP(<-q.p)\n    q.p = MkP()\n    Use(q.p.a.id)\n}", ""},
		{"branch move", "fn F(c: bool) void {\n    let a := Mk()\n    if c { Eat(<-a) }\n    Use(a.id)\n}", "a"},
		{"branch both reinit", "fn F(c: bool) void {\n    let mut a := Mk()\n    if c { Eat(<-a)\n    a = Mk() }\n    Use(a.id)\n}", ""},
		{"branch return", "fn F(c: bool) void {\n    let a := Mk()\n    if c { Eat(<-a)\n    return }\n    Use(a.id)\n}", ""},
		{"loop move", "fn F() void {\n    let a := Mk()\n    for _ in 0..<3 { Eat(<-a) }\n}", "a"},
		{"loop reinit", "fn F() void {\n    let mut a := Mk()\n    for _ in 0..<3 { Eat(<-a)\n    a = Mk() }\n    Use(a.id)\n}", ""},
		{"loop break", "fn F() void {\n    let a := Mk()\n    for _ in 0..<3 { Eat(<-a)\n    break }\n}", ""},
		{"loop break after", "fn F() void {\n    let a := Mk()\n    for _ in 0..<3 { Eat(<-a)\n    break }\n    Use(a.id)\n}", "a"},
		{"loop field", "fn F() void {\n    let p := MkP()\n    for _ in 0..<3 { Eat(<-p.a) }\n}", "p.a"},
		{"fixed element", "fn F() void {\n    let xs := [Mk(), Mk()]\n    Eat(<-xs[0])\n    Use(xs[1].id)\n}", "out of a fixed array"},
		{"fixed element again", "fn F() void {\n    let xs := [Mk(), Mk()]\n    Eat(<-xs[0])\n    Use(xs[0].id)\n}", "out of a fixed array"},
		{"fixed element whole", "fn F() void {\n    let xs := [Mk(), Mk()]\n    Eat(<-xs[0])\n    EatA(<-xs)\n}", "out of a fixed array"},
		{"fixed element slice", "fn F() void {\n    let xs := [Mk(), Mk()]\n    Eat(<-xs[0])\n    SeeS(ref xs[..])\n}", "out of a fixed array"},
		{"fixed element other slice", "fn F() void {\n    let xs := [Mk(), Mk()]\n    Eat(<-xs[0])\n    SeeS(ref xs[1..])\n}", "out of a fixed array"},
		{"fixed element dyn read", "fn F(i: int) void {\n    let xs := [Mk(), Mk()]\n    Eat(<-xs[0])\n    Use(xs[i].id)\n}", "out of a fixed array"},
		{"fixed element dyn move", "fn F(i: int) void {\n    let xs := [Mk(), Mk()]\n    Eat(<-xs[i])\n}", "out of a fixed array"},
		{"fixed element dyn write", "fn F(i: int) void {\n    let mut xs := [Mk(), Mk()]\n    Eat(<-xs[0])\n    xs[i] = Mk()\n    Use(xs[0].id)\n}", "out of a fixed array"},
		{"fixed element reinit", "fn F() void {\n    let mut xs := [Mk(), Mk()]\n    Eat(<-xs[0])\n    xs[0] = Mk()\n    EatA(<-xs)\n}", "out of a fixed array"},
		{"fixed element loop", "fn F() void {\n    let xs := [Mk(), Mk()]\n    Eat(<-xs[0])\n    for ref x in xs { Use(x.id) }\n}", "out of a fixed array"},
		{"fixed element field", "fn F() void {\n    let ps := [MkP(), MkP()]\n    Eat(<-ps[0].a)\n    Use(ps[0].b.id)\n    Use(ps[1].a.id)\n}", "independently tracked"},
		{"fixed element field whole", "fn F() void {\n    let ps := [MkP(), MkP()]\n    Eat(<-ps[0].a)\n    EatP(<-ps[0])\n}", "independently tracked"},
		{"dynamic element", "fn F() void {\n    let mut xs: Buf[] := []\n    discard xs.Append(Mk())\n    Eat(<-xs[0])\n}", "by indexing"},
		{"list element", "fn F() void {\n    let mut xs := list[Buf] {}\n    discard xs.Append(Mk())\n    Eat(<-xs[0])\n}", "by indexing"},
		{"slice element", "fn F() void {\n    let xs := [Mk(), Mk()]\n    let s := ref xs[..]\n    Eat(<-s[0])\n}", "by indexing"},
		{"mut slice element", "fn F() void {\n    let mut xs := [Mk(), Mk()]\n    let s := ref mut xs[..]\n    Eat(<-s[0])\n}", "by indexing"},
		{"through ref", "fn F() void {\n    let p := MkP()\n    let r := ref p\n    Eat(<-r.a)\n}", "r"},
		{"through mut ref", "fn F() void {\n    let mut p := MkP()\n    let r := ref mut p\n    Eat(<-r.a)\n}", "independently tracked"},
		{"through mut ref then alias", "fn F() void {\n    let mut p := MkP()\n    let r := ref mut p\n    Eat(<-r.a)\n    Use(r.b.id)\n    SeeP(ref p)\n}", "p"},
		{"through deref", "fn F() void {\n    let mut p := Mk()\n    let r := ref mut p\n    Eat(<-*r)\n}", "r"},
		{"moved while borrowed elem", "fn F() void {\n    let xs := [Mk(), Mk()]\n    let r := ref xs[0]\n    Eat(<-xs[0])\n    Use(r.id)\n}", "out of a fixed array"},
		{"other elem borrowed", "fn F() void {\n    let xs := [Mk(), Mk()]\n    let r := ref xs[1]\n    Eat(<-xs[0])\n    Use(r.id)\n}", "out of a fixed array"},
		{"payload move", "fn F() void {\n    let o := Some(Mk())\n    if o is Some(x) { Eat(<-x) }\n    SeeO(ref o)\n}", "o"},
		{"payload copy", "fn F() void {\n    let o := Some(1)\n    if o is Some(x) { Use(x) }\n    if o is Some(y) { Use(y) }\n}", ""},
		{"match move", "fn F() void {\n    let o := Some(Mk())\n    match o { Some(x) => { Eat(<-x) }\n    None => {} }\n    SeeO(ref o)\n}", "o"},
		{"match ref keeps", "fn F() void {\n    let o := Some(Mk())\n    match o { Some(ref x) => { Use(x.id) }\n    None => {} }\n    SeeO(ref o)\n}", ""},
		{"field payload", "fn F() void {\n    let h := H { o: Some(Mk()), b: Mk() }\n    match h.o { Some(x) => { Eat(<-x) }\n    None => {} }\n    Use(h.b.id)\n}", ""},
		{"field payload again", "fn F() void {\n    let h := H { o: Some(Mk()), b: Mk() }\n    match h.o { Some(x) => { Eat(<-x) }\n    None => {} }\n    SeeO(ref h.o)\n}", "h.o"},
		{"discard field", "fn F() void {\n    let p := MkP()\n    discard p.a\n    Use(p.a.id)\n}", "p.a"},
		{"discard field sibling", "fn F() void {\n    let p := MkP()\n    discard p.a\n    Use(p.b.id)\n}", ""},
		{"discard twice", "fn F() void {\n    let a := Mk()\n    discard a\n    discard a\n}", ""},
		{"capture move", "fn F() void {\n    let a := Mk()\n    let f := capture(<-a) fn() int { return a.id }\n    Use(f())\n    Use(a.id)\n}", "a"},
		{"capture field after", "fn F() void {\n    let p := MkP()\n    Eat(<-p.a)\n    let f := capture(ref p) fn() int { return p.b.id }\n    Use(f())\n}", "p"},
		{"defer moved", "fn F() void {\n    let a := Mk()\n    defer { Use(a.id) }\n    Eat(<-a)\n}", "a"},
		{"two in call", "fn F() void {\n    let a := Mk()\n    Eat2(<-a, <-a)\n}", "a"},
		{"move and borrow in call", "fn F() void {\n    let a := Mk()\n    EatSee(<-a, ref a)\n}", "a"},
		{"two fields in call", "fn F() void {\n    let p := MkP()\n    Eat2(<-p.a, <-p.b)\n}", ""},
		{"into struct", "fn F() void {\n    let a := Mk()\n    let p := P { a: <-a, b: Mk() }\n    Use(a.id)\n    EatP(<-p)\n}", "a"},
		{"into array", "fn F() void {\n    let a := Mk()\n    let p := [<-a, Mk()]\n    Use(a.id)\n    EatA(<-p)\n}", "a"},
		{"self assign", "fn F() void {\n    let mut a := Mk()\n    a <- a\n}", "a"},
		{"swap by moves", "fn F() void {\n    let mut a := Mk()\n    let mut b := Mk()\n    let t :<- a\n    a <- b\n    b <- t\n    Eat(<-a)\n    Eat(<-b)\n}", ""},
		{"available test", "fn F(c: bool) void {\n    let a := Mk()\n    if c { Eat(<-a) }\n    if a is available { Use(a.id) }\n}", ""},
		{"available field", "fn F(c: bool) void {\n    let p := MkP()\n    if c { Eat(<-p.a) }\n    if p.a is available { Eat(<-p.a) }\n    Use(p.b.id)\n}", ""},
		{"available whole reinit", "fn F(c: bool) void {\n    let mut p := MkP()\n    Eat(<-p.a)\n    if c { p.a = Mk() }\n    if p is available { EatP(<-p) }\n}", ""},
		{"available element", "fn F(c: bool) void {\n    let xs := [Mk(), Mk()]\n    if c { Eat(<-xs[0]) }\n    if xs[0] is available { Eat(<-xs[0]) }\n    Use(xs[1].id)\n}", "out of a fixed array"},
		{"custom free field", "fn F() void {\n    let g := G { a: Mk() }\n    Eat(<-g.a)\n}", "g"},
		{"custom free nested", "fn F() void {\n    let w := W { g: G { a: Mk() }, b: Mk() }\n    Eat(<-w.g.a)\n}", "g"},
		{"custom free sibling", "fn F() void {\n    let w := W { g: G { a: Mk() }, b: Mk() }\n    Eat(<-w.b)\n    SeeG(ref w.g)\n}", ""},
		{"tuple try", "fn F() void {\n    let a := Mk()\n    let r := Fal(<-a)\n    Use(a.id)\n    discard r\n}", "a"},
		{"short circuit", "fn F(c: bool) void {\n    let a := Mk()\n    if c && EatB(<-a) { return }\n    Use(a.id)\n}", "a"},
		{"switch", "fn F(i: int) void {\n    let a := Mk()\n    switch i {\n    case 1:\n    Eat(<-a)\n    default:\n    Use(i)\n    }\n    Use(a.id)\n}", "a"},
		{"switch all reinit", "fn F(i: int) void {\n    let mut a := Mk()\n    switch i {\n    case 1:\n    Eat(<-a)\n    a = Mk()\n    default:\n    Use(i)\n    }\n    Use(a.id)\n}", ""},
		{"elem append", "fn F() void {\n    let xs := [Mk(), Mk()]\n    let mut l := list[Buf] {}\n    discard l.Append(<-xs[0])\n    Use(xs[0].id)\n}", "out of a fixed array"},
		{"static", "fn F() void {\n    Eat(<-Glob)\n}", "Glob"},
		{"param", "fn F(-> par: Buf) void {\n    Eat(<-par)\n}", ""},
		{"param ref", "fn F(pr: ref P) void {\n    Eat(<-pr.a)\n}", "independently tracked"},
		{"param mut ref", "fn F(pm: ref mut P) void {\n    Eat(<-pm.a)\n}", "independently tracked"},
		{"param mut ref reinit", "fn F(pm: ref mut P) void {\n    Eat(<-pm.a)\n    pm.a = Mk()\n}", "independently tracked"},
	})
}

// A field without a default value is uninitialized until init sets it on every
// path; no local without a default value exists uninitialized.
//
// Rules:
//   - rules/memory/ownership.md — §§ 5, 24
//   - rules/declarations/impl.md — §§ 8, 15
//   - rules/types/default_values.md
func TestInitializationMaskConformance(t *testing.T) {
	const prelude = `type N struct { v: fn() int }
impl N { init(v: int) { if v == 0 { self.v = Zero } else { self.v = One } } }
fn Zero() int { return 0 }
fn One() int { return 1 }
fn Use(v: int) void { discard v }
fn EatN(-> b: N) void { discard b }
type T struct { a: fn() int, b: fn() int, n: int }
fn SeeT(t: ref T) void { Use(t.n) }
fn SeeF(t: ref fn() int) void { discard t }
`
	in := func(b string) string {
		return "impl T { fn Peek() void { Use(self.a()) }\n init(c: bool) { if c { Use(1) }\n " + b + " } }"
	}
	checkConformance(t, prelude, []conformanceCase{
		{"init all", in("self.a = Zero\n self.b = One"), ""},
		{"init miss", in("self.a = Zero"), "b"},
		{"init branch miss", in("self.a = Zero\n if c { self.b = Zero }"), "b"},
		{"init branch both", in("self.a = Zero\n if c { self.b = Zero } else { self.b = One }"), ""},
		{"init branch return", in("self.a = Zero\n if c { self.b = Zero\n return }\n self.b = One"), ""},
		{"init early return", in("self.a = Zero\n if c { return }\n self.b = Zero"), "b"},
		{"init loop", in("self.a = Zero\n for _ in 0..<3 { self.b = Zero }"), "b"},
		{"init loop inf", in("self.a = Zero\n while true { self.b = Zero\n break }"), ""},
		{"init read early", in("Use(self.a())\n self.a = Zero\n self.b = Zero"), "a"},
		{"init read copy early", in("let q := self.a\n Use(q())\n self.a = Zero\n self.b = Zero"), "a"},
		{"init read cross", in("self.a = Zero\n self.b = self.a"), ""},
		{"init read cross bad", in("self.a = self.b\n self.b = Zero"), "b"},
		{"init method early", in("self.Peek()\n self.a = Zero\n self.b = Zero"), "self"},
		{"init bare method early", in("Peek()\n self.a = Zero\n self.b = Zero"), "self"},
		{"init method half", in("self.a = Zero\n self.Peek()\n self.b = Zero"), "self"},
		{"init method late", in("self.a = Zero\n self.b = Zero\n self.Peek()"), ""},
		{"init borrow early", in("SeeT(ref self)\n self.a = Zero\n self.b = Zero"), "self"},
		{"init field borrow early", in("SeeF(ref self.a)\n self.a = Zero\n self.b = Zero"), "a"},
		{"init copy self early", in("let q := self\n self.a = Zero\n self.b = Zero\n Use(q.n)"), "self"},
		{"init defer early", in("defer { self.Peek() }\n self.a = Zero\n self.b = Zero"), "self"},
		{"let read", "fn F() void { let mut n: N\n Use(n.v()) }", "requires an initializer"},
		{"let never", "fn F() void { let mut n: N\n EatN(<-n) }", "requires an initializer"},
		{"let field write", "fn F() void { let mut n: N\n n.v = Zero\n EatN(<-n) }", "requires an initializer"},
		{"let array", "fn F() void { let mut n: N[2]\n Use(n[0].v()) }", "requires an initializer"},
		{"let nested", "type O struct { n: N }\nfn F() void { let mut n: O\n Use(n.n.v()) }", "requires an initializer"},
		{"let direct", "fn F() void { let mut n: fn() int\n Use(n()) }", "requires an initializer"},
		{"literal miss", "fn F() N { return N {} }", "v"},
	})
}
