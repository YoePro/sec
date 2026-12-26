package sema

import "testing"

// TestArenaEpochJoinConformance relates references to the epoch of their own path
// at joins, in every loop iteration and inside payloads.
// Rules: rules/memory/arena.md — §§ 38, 44; rules/memory/lifetime_analysis.md — §§ 11.2-11.3, 14;
// rules/control-flow/flowcontrol_while.md — §§ 28-29; rules/control-flow/flowcontrol_for.md — §§ 30-31, 42.
func TestArenaEpochJoinConformance(t *testing.T) {
	prelude := `
type Node struct { Value: int }
type HO struct { O: Option[ref mut Node] }
type Pick union {
	One(ref mut Node)
	Two
}
fn TakeO(o: Option[ref mut Node]) int { discard o return 0 }
type Holder struct { R: ref mut Node }
fn Use(n: ref Node) int { return n.Value }
fn UseH(h: ref Holder) int { return h.R.Value }
`
	checkConformance(t, prelude, []conformanceCase{
		{"continue reset", `fn F(n: int) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	for i in 0..n { if i > 2 { a.Reset() continue } }
	return Ok(r.Value)
}`, "after arena a was reset"},
		{"continue reset while", `fn F(n: int) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let mut i := 0
	while i < n { i += 1 if i > 2 { a.Reset() continue } }
	return Ok(r.Value)
}`, "after arena a was reset"},
		{"last use before reset", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let v := r.Value
	a.Reset()
	return Ok(v)
}`, ""},
		{"use after reset", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	a.Reset()
	return Ok(r.Value)
}`, "after arena a was reset"},
		{"last use in earlier branch", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let mut v := 0
	if b { v = r.Value } else { a.Reset() }
	a.Reset()
	return Ok(v)
}`, ""},
		{"rebound on both paths", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut r := try a.New[Node]()
	if b { a.Reset() r = try a.New[Node]() }
	return Ok(r.Value)
}`, ""},
		{"rebound in loop", `fn F(n: int) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut r := try a.New[Node]()
	for i in 0..n { if i > 2 { a.Reset() r = try a.New[Node]() } }
	return Ok(r.Value)
}`, ""},
		{"per iteration", `fn F(n: int) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut v := 0
	for i in 0..n { let r := try a.New[Node]() v += r.Value + i a.Reset() }
	return Ok(v)
}`, ""},
		{"loop carried", `fn F(n: int) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let mut v := 0
	for i in 0..n { v += r.Value + i a.Reset() }
	return Ok(v)
}`, "after arena a was reset"},
		{"aggregate last use", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let h := Holder{R: try a.New[Node]()}
	let v := h.R.Value
	a.Reset()
	return Ok(v)
}`, ""},
		{"aggregate later use", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let h := Holder{R: try a.New[Node]()}
	a.Reset()
	return Ok(h.R.Value)
}`, "after arena a was reset"},
		{"closure last use", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let f := capture(<-r) fn() int { return r.Value }
	let v := f()
	a.Reset()
	return Ok(v)
}`, ""},
		{"closure later use", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let f := capture(<-r) fn() int { return r.Value }
	a.Reset()
	return Ok(f())
}`, "after arena a was reset"},
		{"option", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let o: Option[ref mut Node] := Some(<-q)
	discard 0
	a.Reset()
	if o is Some(x) { return Ok(x.Value) }
	return Ok(0)
}`, "after arena a was reset"},
		{"sibling arena", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut b: Arena := Arena {}
	let r := try a.New[Node]()
	b.Reset()
	return Ok(r.Value)
}`, ""},
		{"stale in a later iteration", `fn F(n: int, z: ref mut Node) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut h := try a.New[Node]()
	let mut g := try a.New[Node]()
	for i in 0..n { if i > 2 { a.Reset() break } g <- h h = try a.New[Node]() }
	return Ok(g.Value)
}`, "after arena a was reset"},
		{"chain while", `fn F(n: int) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut b: Arena := Arena {}
	let mut g := try b.New[Node]()
	let mut h := try b.New[Node]()
	let mut i := 0
	while i < n { i += 1 if i > 5 { a.Reset() break } g <- h h = try a.New[Node]() }
	return Ok(g.Value)
}`, "after arena a was reset"},
		{"else rebinds", `fn F(n: int) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut b: Arena := Arena {}
	let mut h := try b.New[Node]()
	for i in 0..n { if i > 5 { a.Reset() } else { h = try a.New[Node]() } }
	return Ok(h.Value)
}`, "after arena a was reset"},
		{"return after reset", `fn F(n: int) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	while n > 3 { a.Reset() return Ok(1) }
	return Ok(r.Value)
}`, ""},
		{"continue rebound", `fn F(n: int) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut r := try a.New[Node]()
	for i in 0..n { if i > 2 { a.Reset() r = try a.New[Node]() continue } r.Value = i }
	return Ok(r.Value)
}`, ""},
		{"opt is", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let o: Option[ref mut Node] := Some(<-q)
	a.Reset()
	if o is Some(x) { return Ok(x.Value) }
	return Ok(0)
}`, "after arena a was reset"},
		{"opt is valid", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let o: Option[ref mut Node] := Some(<-q)
	if o is Some(x) { return Ok(x.Value) }
	a.Reset()
	return Ok(0)
}`, ""},
		{"opt match", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let o: Option[ref mut Node] := Some(<-q)
	a.Reset()
	let v := match o {
		Some(x) => x.Value
		None => 0 }
	return Ok(v)
}`, "after arena a was reset"},
		{"opt match <-", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let o: Option[ref mut Node] := Some(<-q)
	a.Reset()
	let v := match o {
		Some(x) => x.Value
		None => 0 }
	return Ok(v)
}`, "after arena a was reset"},
		{"opt pass", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let o: Option[ref mut Node] := Some(<-q)
	a.Reset()
	return Ok(TakeO(<-o))
}`, "after arena a was reset"},
		{"opt move", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let o: Option[ref mut Node] := Some(<-q)
	a.Reset()
	let p :<- o
	if p is Some(x) { return Ok(x.Value) }
	return Ok(0)
}`, "after arena a was reset"},
		{"opt try", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let o: Option[ref mut Node] := Some(<-q)
	a.Reset()
	let r := try o { None => { return Ok(0) } }
	return Ok(r.Value)
}`, "after arena a was reset"},
		{"reset inside", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let o: Option[ref mut Node] := Some(<-q)
	if o is Some(x) { a.Reset() return Ok(x.Value) }
	return Ok(0)
}`, "after arena a was reset"},
		{"union", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let u := Pick.One(<-q)
	a.Reset()
	let v := match u {
		One(x) => x.Value
		Two => 0 }
	return Ok(v)
}`, "after arena a was reset"},
		{"result payload", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let o: Result[ref mut Node, AllocationError] := Ok(<-q)
	a.Reset()
	let v := match o {
		Ok(x) => x.Value
		Err(_) => 0 }
	return Ok(v)
}`, "after arena a was reset"},
		{"option field", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let h := HO{O: Some(<-q)}
	a.Reset()
	if h.O is Some(x) { return Ok(x.Value) }
	return Ok(0)
}`, "after arena a was reset"},
		{"array element", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let h := [<-q]
	a.Reset()
	return Ok(h[0].Value)
}`, "after arena a was reset"},
		{"rebinding opt", `fn F(n: int) Result[int, AllocationError] {
	discard n
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let mut o: Option[ref mut Node] := Some(<-q)
	a.Reset()
	o = None
	if o is Some(x) { return Ok(x.Value) }
	return Ok(0)
}`, ""},
		{"loop opt", `fn F(n: int) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let q := try a.New[Node]()
	let mut o: Option[ref mut Node] := Some(<-q)
	for i in 0..n { if i > 1 { a.Reset() o = None } }
	if o is Some(x) { return Ok(x.Value) }
	return Ok(0)
}`, ""},
	})
}

// TestTryOfStoredValueConformance keeps what a stored Option or Result borrows
// when try unwraps it.
// Rules: rules/memory/lifetime_analysis.md — §§ 11.2, 14.7; rules/errors/errorhandling.md — §§ 9, 21-22.
func TestTryOfStoredValueConformance(t *testing.T) {
	checkConformance(t, "type E enum error { Bad }\n", []conformanceCase{
		{"handler value", `fn F(p: ref int) ref int {
	let x := 1
	let o: Option[ref int] := Some(ref x)
	let r := try o { None => p }
	return r
}`, "local"},
		{"option", `fn F(p: ref int) ref int {
	let x := 1
	let o: Option[ref int] := Some(ref x)
	let r := try o { None => { return p } }
	return r
}`, "local"},
		{"result", `fn F(p: ref int) ref int {
	let x := 1
	let o: Result[ref int, E] := Ok(ref x)
	let r := try o { Err(_) => { return p } }
	return r
}`, "local"},
		{"ok", `fn F(p: ref int) ref int {
	let o: Option[ref int] := Some(ref p)
	let r := try o { None => { return p } }
	return r
}`, ""},
		{"slice", `fn F(p: ref int[]) ref int[] {
	let x := [1, 2]
	let o: Option[ref int[]] := Some(ref x[..])
	let r := try o { None => { return p } }
	return r
}`, "local"},
		{"slice call", `fn G(p: ref int[]) Option[ref int[]] { return Some(p) }
fn F(p: ref int[]) ref int[] {
	let x := [1, 2]
	let r := try G(ref x[..]) { None => { return p } }
	return r
}`, "local"},
		{"direct", `fn F(p: ref int) ref int {
	let x := 1
	let o: Option[ref int] := Some(ref x)
	return try o { None => { return p } }
}`, "local"},
		{"mutate", `fn F() int {
	let mut x := 1
	let o: Option[ref int] := Some(ref x)
	let r := try o { None => { return 0 } }
	x = 2
	return *r
}`, "borrow"},
		{"propagate", `fn F() Option[ref int] {
	let x := 1
	let o: Option[ref int] := Some(ref x)
	let r := try o
	return Some(r)
}`, "local"},
		{"field", `type B struct { O: Option[ref int] }
fn F(p: ref int) ref int {
	let x := 1
	let b := B{O: Some(ref x)}
	let r := try b.O { None => { return p } }
	return r
}`, "local"},
		{"param", `fn F(o: Option[ref int], p: ref int) ref int {
	let r := try o { None => { return p } }
	return r
}`, ""},
	})
}
