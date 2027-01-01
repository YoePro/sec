package sema

import "testing"

// TestArenaOwnerFlowConformance merges Arena owners and epochs over every path,
// and ends epochs through function values, interfaces, places and closures.
// Rules: rules/memory/arena.md — §§ 4.2, 36, 38, 44, 68; rules/analysis/closure_analysis.md — §§ 18-19, 35;
// rules/control-flow/flowcontrol_if.md — §§ 19, 27.
func TestArenaOwnerFlowConformance(t *testing.T) {
	const reset = "after arena a was reset"
	prelude := `
type Node struct { Value: int }
type Pool struct { Mem: Arena, N: int }
interface Cleaner { mut fn Clean(a: ref mut Arena) void }
type Sweeper struct { N: int }
impl Sweeper implements Cleaner { fn Clean(a: ref mut Arena) void { self.N = 1 a.Reset() } }
type Job struct { Do: mut fn() void }
@noCopy type Act mut fn() void
fn Run(-> f: Act) void { let mut g :<- f g() }
fn Fill(a: ref mut Arena) void { let mut f := capture(<-a) fn() void { discard a.New[Node]() } f() }
fn Wash(a: ref mut Arena) void { let mut f := capture(<-a) fn() void { a.Reset() } f() }
fn Clear(a: ref mut Arena) void { a.Reset() }
fn Grow(a: ref mut Arena) int { let r := a.New[Node]() discard r return 1 }
`
	checkConformance(t, prelude, []conformanceCase{
		{"maybe released", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	if b { a.Release() }
	let r := try a.New[Node]()
	return Ok(r.Value)
}`, "a"},
		{"released on both", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	if b { a.Release() } else { a.Release() }
	return Ok(r.Value)
}`, "after arena a"},
		{"released on one, reference used", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	if b { a.Release() }
	return Ok(r.Value)
}`, "after arena a"},
		{"released on returning path", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	if b { a.Release() return Ok(1) }
	return Ok(r.Value)
}`, ""},
		{"replaced on one path", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	if b { a = Arena {} }
	return Ok(r.Value)
}`, "replacement of arena a"},
		{"match reset", `fn F(b: Option[int]) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	match b {
		Some(x) => { discard x a.Reset() }
		None => {}
	}
	return Ok(r.Value)
}`, reset},
		{"switch rebinds", `fn F(n: int) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut r := try a.New[Node]()
	switch n {
	case 1:
		a.Reset()
		r = try a.New[Node]()
	case 2:
		r.Value = 3
	default:
		a.Reset()
		r = try a.New[Node]()
	}
	return Ok(r.Value)
}`, ""},
		{"and condition", `fn Wipe(a: ref mut Arena) bool { a.Reset() return true }
fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	if b && Wipe(ref mut a) { return Ok(1) }
	return Ok(r.Value)
}`, reset},
		{"function value", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let f := Clear
	f(ref mut a)
	return Ok(r.Value)
}`, "after arena a"},
		{"function value that only allocates", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let f := Grow
	discard f(ref mut a)
	return Ok(r.Value)
}`, ""},
		{"function parameter", `fn F(f: fn(ref mut Arena) void) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	f(ref mut a)
	return Ok(r.Value)
}`, "after arena a"},
		{"joined function value", `fn Keep(a: ref mut Arena) void { discard a }
fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let mut f: fn(ref mut Arena) void := Keep
	if b { f = Clear }
	f(ref mut a)
	return Ok(r.Value)
}`, "after arena a"},
		{"interface", `fn F(c: ref mut Cleaner) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	c.Clean(ref mut a)
	return Ok(r.Value)
}`, "after arena a"},
		{"method", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let mut s := Sweeper{N: 0}
	let r := try a.New[Node]()
	s.Clean(ref mut a)
	return Ok(r.Value + s.N)
}`, "after arena a"},
		{"closure captures arena", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let mut f := capture(ref mut a) fn() void { a.Reset() }
	f()
	return Ok(r.Value)
}`, "arena a"},
		{"field argument", `fn F() Result[int, AllocationError] {
	let mut p := Pool{Mem: Arena {}, N: 1}
	let r := try p.Mem.New[Node]()
	Clear(ref mut p.Mem)
	return Ok(r.Value + p.N)
}`, "after arena"},
		{"field via function value", `fn F() Result[int, AllocationError] {
	let mut p := Pool{Mem: Arena {}, N: 1}
	let r := try p.Mem.New[Node]()
	let f := Clear
	f(ref mut p.Mem)
	return Ok(r.Value + p.N)
}`, "after arena"},
		{"alias argument", `fn F() Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let m := ref mut a
	Clear(m)
	return Ok(r.Value)
}`, "after arena a"},
		{"closure allocates", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	discard b
	let mut f := capture(ref mut a) fn() bool { let q := a.New[Node]() discard q return true }
	discard f()
	return Ok(r.Value)
}`, ""},
		{"joined closures", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	let mut f := Act(capture(ref mut a) fn() void { discard a.New[Node]() })
	if b { f = Act(capture(ref mut a) fn() void { a.Reset() }) }
	f()
	return Ok(r.Value)
}`, "after arena a"},
		{"closure passed on", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	discard b
	let mut f := capture(ref mut a) fn() void { a.Reset() }
	Run(Act(<-f))
	return Ok(r.Value)
}`, "after arena a"},
		{"closure in a field", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	discard b
	let mut j := Job{Do: capture(ref mut a) fn() void { a.Reset() }}
	j.Do()
	return Ok(r.Value)
}`, "after arena a"},
		{"closure with a defer", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	discard b
	let mut f := capture(ref mut a) fn() void { defer { a.Reset() } }
	f()
	return Ok(r.Value)
}`, "after arena a"},
		{"closure made, not called", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	discard b
	let v := r.Value
	let mut f := capture(ref mut a) fn() void { a.Reset() }
	f()
	return Ok(v)
}`, ""},
		{"closure in a callee", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	discard b
	Fill(ref mut a)
	return Ok(r.Value)
}`, ""},
		{"resetting closure in a callee", `fn F(b: bool) Result[int, AllocationError] {
	let mut a: Arena := Arena {}
	let r := try a.New[Node]()
	discard b
	Wash(ref mut a)
	return Ok(r.Value)
}`, "after arena a"},
	})
}
