package sema

import "testing"

// TestArenaDestructionDependencyConformance keeps Arena storage in use through
// custom free, registered defers, closures and containers, and ends it at the
// last use otherwise.
// Rules: rules/memory/arena.md — §§ 36, 44; rules/memory/destruction.md — §§ 5-6, 15;
// rules/control-flow/defer.md — §§ 9-11; rules/memory/lifetime_analysis.md — §§ 17-18.
func TestArenaDestructionDependencyConformance(t *testing.T) {
	const reset = "after arena a was reset"
	const live = "remains live across the operation"
	prelude := `
type Node struct { Value: int }
type Holder struct { R: ref mut Node }
type Guard struct { R: ref mut Node }
impl Guard { free { self.R.Value = 0 } }
fn Touch(g: ref Guard) int { return g.R.Value }
type Slot struct { S: ref mut int[] }
`
	checkConformance(t, prelude, []conformanceCase{
		{"list later use", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let mut l: Holder[] := []
	let e := Holder{R: <-r}
	try l.Append(<-e) { Err(_) => { return Ok(0) } }
	a.Reset()
	return Ok(l[0].R.Value)
}`, reset},
		{"list last use", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let mut l: Holder[] := []
	let e := Holder{R: <-r}
	try l.Append(<-e) { Err(_) => { return Ok(0) } }
	let v := l[0].R.Value
	a.Reset()
	return Ok(v)
}`, ""},
		{"free after reset", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let g := Guard{R: try a.New[Node]()}
	discard Touch(ref g)
	a.Reset()
	return Ok(1)
}`, live},
		{"free before reset", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let g := Guard{R: try a.New[Node]()}
	discard g
	a.Reset()
	return Ok(1)
}`, ""},
		{"free inner scope", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	if b { let g := Guard{R: try a.New[Node]()} discard Touch(ref g) }
	a.Reset()
	return Ok(1)
}`, ""},
		{"free after release", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let g := Guard{R: try a.New[Node]()}
	discard Touch(ref g)
	a.Release()
	return Ok(1)
}`, live},
		{"free at scope end, arena first", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let g := Guard{R: try a.New[Node]()}
	discard Touch(ref g)
	return Ok(1)
}`, ""},
		{"free in option", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let g: Option[Guard] := Some(Guard{R: try a.New[Node]()})
	a.Reset()
	return Ok(1)
}`, live},
		{"free in list", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut l: Guard[] := []
	let e := Guard{R: try a.New[Node]()}
	try l.Append(<-e) { Err(_) => { return Ok(0) } }
	a.Reset()
	return Ok(1)
}`, live},
		{"closure free", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let g := Guard{R: try a.New[Node]()}
	let f := capture(<-g) fn() int { return g.R.Value }
	let v := f()
	a.Reset()
	return Ok(v)
}`, live},
		{"slice of slice", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let s := try a.Alloc[int](8u)
	let t := ref s[1..]
	a.Reset()
	return Ok(t[0])
}`, live},
		{"struct slice", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let s := Slot{S: try a.Alloc[int](8u)}
	a.Reset()
	return Ok(s.S[0])
}`, reset},
		{"returned aggregate", `fn Make(a: ref mut Arena) Result[Holder, AllocationError] { return Ok(Holder{R: try a.New[Node]()}) }
fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let h := try Make(ref mut a)
	a.Reset()
	return Ok(h.R.Value)
}`, reset},
		{"returned aggregate last use", `fn Make(a: ref mut Arena) Result[Holder, AllocationError] { return Ok(Holder{R: try a.New[Node]()}) }
fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let h := try Make(ref mut a)
	let v := h.R.Value
	a.Reset()
	return Ok(v)
}`, ""},
		{"returned plain aggregate", `fn Make(a: ref mut Arena, b: ref mut Node) Holder { discard a return Holder{R: ref mut *b} }
fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut n := Node{Value: 1}
	let h := Make(ref mut a, ref mut n)
	a.Reset()
	return Ok(h.R.Value)
}`, ""},
		{"slice of slice last use", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let s := try a.Alloc[int](8u)
	let t := ref s[1..]
	let v := t[0]
	a.Reset()
	return Ok(v)
}`, ""},
		{"callee reset", `fn Clear(a: ref mut Arena) void { a.Reset() }
fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let g := Guard{R: try a.New[Node]()}
	discard Touch(ref g)
	Clear(ref mut a)
	return Ok(1)
}`, live},
		{"defer closure", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let f := capture(<-r) fn() int { return r.Value }
	defer { discard f() }
	a.Reset()
	return Ok(1)
}`, live},
		{"foreign retained option", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut o: Option[ref mut Node] := None
	if b { o = Some(try a.New[Node]()) }
	a.Reset()
	if o is Some(x) { return Ok(x.Value) }
	return Ok(1)
}`, reset},
		{"declared before the arena", `fn F() Result[int, AllocationError] {
	let mut o: Option[Guard] := None
	let mut a: Arena := Arena {}
	o = Some(Guard{R: try a.New[Node]()})
	return Ok(1)
}`, "arena a"},
		{"outlives the arena's block", `fn F(b: bool) Result[int, AllocationError] {
	let mut o: Option[Guard] := None
	if b {
		let mut a: Arena := Arena {}
		o = Some(Guard{R: try a.New[Node]()})
	}
	return Ok(1)
}`, "arena a"},
		{"plain reference declared before the arena", `fn F() Result[int, AllocationError] {
	let mut o: Option[Holder] := None
	let mut a: Arena := Arena {}
	o = Some(Holder{R: try a.New[Node]()})
	if o is Some(x) { return Ok(x.R.Value) }
	return Ok(1)
}`, ""},
		{"free of another arena", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut b: Arena := Arena {}
	let g := Guard{R: try b.New[Node]()}
	discard Touch(ref g)
	a.Reset()
	return Ok(1)
}`, ""},
		{"discard before the defer calls it", `fn F(p: ref int) int {
	let f := capture(<-p) fn() int { return *p }
	defer { discard f() }
	discard f
	return 1
}`, "required by defer"},
		{"move before the defer calls it", `fn F(p: ref int) int {
	let f := capture(<-p) fn() int { return *p }
	defer { discard f() }
	let g :<- f
	return g()
}`, "required by defer"},
		{"call before the defer calls it", `fn F(p: ref int) int {
	let f := capture(<-p) fn() int { return *p }
	defer { discard f() }
	return f()
}`, ""},
	})
}

// TestReturnedArenaAggregateConformance keeps the Arena a returned aggregate
// refers to, however the aggregate was built and unwrapped.
// Rules: rules/memory/lifetime_analysis.md — § 28; rules/memory/arena.md — §§ 38, 44.
func TestReturnedArenaAggregateConformance(t *testing.T) {
	const reset = "after arena a was reset"
	prelude := `
type Node struct { Value: int }
type Holder struct { R: ref mut Node }
`
	tail := `
	a.Reset()
	return Ok(h.R.Value)
}`
	head := `
fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	`
	checkConformance(t, prelude, []conformanceCase{
		{"direct ref", `fn Make(a: ref mut Arena) Result[ref mut Node, AllocationError] { return Ok(try a.New[Node]()) }` + head + `let r := try Make(ref mut a)
	let h := Holder{R: <-r}` + tail, reset},
		{"plain ref", `fn Make(a: ref mut Arena) Result[ref mut Node, AllocationError] { return a.New[Node]() }` + head + `let r := try Make(ref mut a)
	let h := Holder{R: <-r}` + tail, reset},
		{"via local", `fn Make(a: ref mut Arena) Result[Holder, AllocationError] { let r := try a.New[Node]() return Ok(Holder{R: <-r}) }` + head + `let h := try Make(ref mut a)` + tail, reset},
		{"via struct local", `fn Make(a: ref mut Arena) Result[Holder, AllocationError] { let h := Holder{R: try a.New[Node]()} return Ok(<-h) }` + head + `let h := try Make(ref mut a)` + tail, reset},
		{"handler", `fn Make(a: ref mut Arena) Result[Holder, AllocationError] { return Ok(Holder{R: try a.New[Node]()}) }` + head + `let h := try Make(ref mut a) { Err(_) => { return Ok(0) } }` + tail, reset},
		{"match", `fn Make(a: ref mut Arena) Result[Holder, AllocationError] { return Ok(Holder{R: try a.New[Node]()}) }` + head + `let h := match Make(ref mut a) {
		Ok(x) => <-x
		Err(_) => { return Ok(0) }
	}` + tail, reset},
		{"option", `fn Make(a: ref mut Arena) Option[Holder] {
	let r := try a.New[Node]() { Err(_) => { return None } }
	return Some(Holder{R: <-r})
}` + head + `let h := try Make(ref mut a) { None => { return Ok(0) } }` + tail, reset},
		{"no result", `fn Make(r: ref mut Node) Holder { return Holder{R: ref mut *r} }` + head + `let r := try a.New[Node]()
	let h := Make(ref mut *r)` + tail, "remains live"},
		{"copy ref", head + `let r := try a.New[Node]()
	let h := Holder{R: ref mut *r}` + tail, "remains live"},
		{"reborrow", head + `let r := try a.New[Node]()
	let h := ref r.Value
	a.Reset()
	return Ok(*h)
}`, "remains live"},
	})
}
