package sema

import "testing"

// Every write, move, replacement, discard and end of a value conflicts with a
// live reference into it, whichever value holds the reference: a binding, a
// copied or nested aggregate, a payload, a generic field, or the result of a
// function or method. A holder that was rebound or is no longer read keeps
// nothing alive.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 4(1), 12, 14.4-14.5, 22
//   - rules/memory/references.md — § 10(1)
//   - rules/memory/lifetime_analysis.md — § 28
func TestReferenceInvalidationConformance(t *testing.T) {
	body := func(source string) string { return "\nfn F() void {\n" + source + "\n}\n" }
	checkConformance(t, `
type Item struct { id: int }
type View struct { r: ref int }
type MView struct { r: ref mut int }
type Deep struct { v: View, w: Option[View] }
type Own struct { id: int, it: Item, arr: int[3], xs: int[] }
type Gen[T] struct { v: T }
type U union { R(ref int), N { r: ref int }, E }
type Res struct { id: int }
impl Res { free { self.id = 0 } }
enum Bad error { X }
fn Mk(v: int) Own { return Own { id: v, it: Item { id: v }, arr: [1, 2, 3], xs: [] } }
fn Use(v: int) void { discard v }
fn EatI(o: Own) void { Use(o.id) }
fn EatR(o: Res) void { Use(o.id) }
fn Pick(a: ref int, b: ref int) ref int { if *a == 1 { return a }
    return b }
fn PickR(b: ref int, c: bool) Result[ref int, Bad] { if c { return Err(Bad.X) }
    return Ok(b) }
fn Wrap(a: ref int) Deep { return Deep { v: View { r: a }, w: None } }
impl Own {
fn Id() ref int { return ref self.id }
fn Vw() View { return View { r: ref self.id } }
fn SetId(v: int) void { self.id = v }
}
`, []conformanceCase{
		{"array elem write", body(`let mut o := Mk(1)
let r := ref o.arr[1]
o.arr[1] = 3
Use(*r)`), "borrowed"},
		{"array other elem", body(`let mut o := Mk(1)
let r := ref o.arr[1]
o.arr[0] = 3
Use(*r)`), ""},
		{"array dyn elem", body(`let mut o := Mk(1)
let i := o.id
let r := ref o.arr[1]
o.arr[i] = 3
Use(*r)`), "borrowed"},
		{"pick either", body(`let mut a := 1
let b := 2
let r := Pick(ref a, ref b)
a = 4
Use(*r)`), "borrowed"},
		{"result ref", body(`let mut b := 2
let r := try PickR(ref b, false) { Err(_) => { return } }
b = 4
Use(*r)`), "borrowed"},
		{"result carrier", body(`let mut b := 2
let r := PickR(ref b, false)
b = 4
match r { Ok(x) => { Use(*x) }
    Err(_) => {} }`), "borrowed"},
		{"wrap deep", body(`let mut a := 1
let d := Wrap(ref a)
a = 4
Use(*d.v.r)`), "borrowed"},
		{"method ref", body(`let mut o := Mk(1)
let r := o.Id()
o.SetId(4)
Use(*r)`), "borrowed"},
		{"method view reset", body(`let mut o := Mk(1)
let v := o.Vw()
o.SetId(4)
Use(*v.r)`), "borrowed"},
		{"generic", body(`let mut a := 1
let g := Gen[ref int] { v: ref a }
a = 4
Use(*g.v)`), "borrowed"},
		{"union payload", body(`let mut a := 1
let g := U.R(ref a)
a = 4
match g { R(x) => { Use(*x) }
    _ => {} }`), "borrowed"},
		{"union field", body(`let mut a := 1
let g := U.N { r: ref a }
a = 4
match g { N { r } => { Use(*r) }
    _ => {} }`), "borrowed"},
		{"free owner", body(`let o := Res { id: 1 }
let r := ref o.id
EatR(<-o)
Use(*r)`), "borrowed"},
		{"discard res", body(`let o := Res { id: 1 }
let r := ref o.id
discard o
Use(*r)`), "borrowed"},
		{"moved into struct", body(`let o := Mk(1)
let r := ref o.id
let g := Gen[Own] { v: <-o }
Use(*r + g.v.id)`), "borrowed"},
		{"moved into list", body(`let o := Mk(1)
let r := ref o.id
let mut l := list[Own] {}
discard l.Append(<-o)
Use(*r)`), "borrowed"},
		{"moved field", body(`let o := Mk(1)
let r := ref o.xs
let q :<- o.xs
discard r
discard q`), "borrowed"},
		{"swapped", body(`let mut a := Mk(1)
let mut b := Mk(2)
let r := ref a.id
a <- b
Use(*r)`), "borrowed"},
		{"copied view", body(`let mut a := 1
let v := View { r: ref a }
let w := v
a = 4
Use(*w.r)`), "borrowed"},
		{"view field moved out", body(`let mut a := 1
let v := View { r: ref a }
let w := v.r
a = 4
Use(*w)`), "borrowed"},
		{"nested option", body(`let mut a := 1
let d := Deep { v: View { r: ref a }, w: Some(View { r: ref a }) }
a = 4
match d.w { Some(x) => { Use(*x.r) }
    None => {} }`), "borrowed"},
		{"mview while read", body(`let mut a := 1
let v := MView { r: ref mut a }
Use(a)
*v.r = 2`), "borrowed"},
		{"loop carried", body(`let mut a := 1
let base := 2
let mut v := View { r: ref base }
for _ in 0..<2 {
    Use(*v.r)
    a = 4
    v = View { r: ref a } }`), "borrowed"},
		{"compound", body(`let mut a := 1
let r := ref a
a += 1
Use(*r)`), "borrowed"},
		{"match binding ref", body(`let mut o := Some(Mk(1))
match o { Some(ref x) => { let r := ref x.id
        o = None
        Use(*r) }
    None => {} }`), "borrowed"},
		{"for over", body(`let mut l := list[int] {}
for ref v in l { discard l.Append(1)
    Use(*v) }`), "iterat"},
		{"sequential", body(`let mut a := 1
let v := View { r: ref a }
Use(*v.r)
a = 4
let w := View { r: ref a }
Use(*w.r)`), ""},
		{"branch local", body(`let mut a := 1
if a == 1 { let r := ref a
    Use(*r) }
a = 5`), ""},
		{"reassigned view", body(`let mut a := 1
let b := 2
let mut v := View { r: ref a }
v = View { r: ref b }
a = 4
Use(*v.r)`), ""},
		{"reassigned view field", body(`let mut a := 1
let b := 2
let mut v := View { r: ref a }
v.r = ref b
a = 4
Use(*v.r)`), ""},
	})
}
