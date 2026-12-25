package sema

import "testing"

// An Arena operates the same way as a binding, a field, a nested field, an
// element, through a reference to its owner and through a stored reference.
//
// Rules:
//   - rules/memory/arena.md — §§ 4.2, 8, 11-13, 36, 38, 43-44, 68
//   - rules/memory/borrowing.md — §§ 4(1), 14.5
func TestArenaPlaceReceiverConformance(t *testing.T) {
	const prelude = `type Holder struct { memory: Arena, n: int }
type Outer struct { inner: Holder, other: Arena }
type Lent struct { arena: ref mut Arena }
fn Use(n: int) void { discard n }
fn Make() Result[Holder, AllocationError] { let mut a := try Arena.WithCapacity(64)
    return Ok(Holder { memory: <-a, n: 0 }) }
`
	open := `    let mut a := try Arena.WithCapacity(64)
    let mut h := Holder { memory: <-a, n: 0 }
`
	f := func(body string) string { return "fn F() Result[int, AllocationError] {\n" + body + "\n}" }
	var cases []conformanceCase
	add := func(name, source, want string) { cases = append(cases, conformanceCase{name, source, want}) }
	add("field new", f(open+`    let r := try h.memory.New[int]()
    *r = 4
    return Ok(*r)`), "")
	add("field alloc", f(open+`    let r := try h.memory.Alloc[int](3)
    r[1] = 4
    return Ok(r[1])`), "")
	add("field reset", f(open+`    let r := try h.memory.New[int]()
    Use(*r)
    h.memory.Reset()
    let q := try h.memory.New[int]()
    return Ok(*q)`), "")
	add("field reset stale", f(open+`    let r := try h.memory.New[int]()
    h.memory.Reset()
    return Ok(*r)`), "arena h.memory")
	add("allocated before the move", f(`    let mut a := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    let mut h := Holder { memory: <-a, n: 0 }
    h.memory.Reset()
    return Ok(*r)`), "reset")
	add("allocated before the move and still valid", f(`    let mut a := try Arena.WithCapacity(64)
    let r := try a.New[int]()
    let mut h := Holder { memory: <-a, n: 0 }
    h.n = 3
    return Ok(*r + h.n)`), "")
	add("sibling arenas are distinct", f(`    let mut a := try Arena.WithCapacity(64)
    let mut b := try Arena.WithCapacity(64)
    let mut o := Outer { inner: Holder { memory: <-a, n: 1 }, other: <-b }
    let r := try o.inner.memory.New[int]()
    o.other.Reset()
    return Ok(*r)`), "")
	add("nested field reset stale", f(`    let mut a := try Arena.WithCapacity(64)
    let mut b := try Arena.WithCapacity(64)
    let mut o := Outer { inner: Holder { memory: <-a, n: 1 }, other: <-b }
    let r := try o.inner.memory.New[int]()
    o.inner.memory.Reset()
    return Ok(*r)`), "reset")
	add("owner moved keeps the domain", f(open+`    let r := try h.memory.New[int]()
    let mut g :<- h
    g.memory.Reset()
    return Ok(*r)`), "reset")
	add("owner moved and still valid", f(open+`    let r := try h.memory.New[int]()
    let mut g :<- h
    g.n = 2
    return Ok(*r + g.n)`), "")
	add("owner discarded", f(open+`    let r := try h.memory.New[int]()
    discard h
    return Ok(*r)`), "discard")
	add("field moved out keeps the domain", f(open+`    let r := try h.memory.New[int]()
    let mut b :<- h.memory
    b.Reset()
    return Ok(*r)`), "reset")
	add("field replaced", f(open+`    let r := try h.memory.New[int]()
    let mut b := try Arena.WithCapacity(64)
    h.memory <- b
    return Ok(*r)`), "replacement")
	add("result of a call", f(`    let mut h := try Make()
    let r := try h.memory.New[int]()
    h.memory.Reset()
    return Ok(*r)`), "reset")
	add("release", f(open+`    h.memory.Release()
    return Ok(h.n)`), "")
	add("release then use", f(open+`    h.memory.Release()
    let r := try h.memory.New[int]()
    return Ok(*r)`), "released")
	add("release twice", f(open+`    h.memory.Release()
    h.memory.Release()
    return Ok(1)`), "released")
	add("release with live reference", f(open+`    let r := try h.memory.New[int]()
    h.memory.Release()
    return Ok(*r)`), "The Release of arena h.memory")
	add("immutable owner", f(`    let mut a := try Arena.WithCapacity(64)
    let h := Holder { memory: <-a, n: 0 }
    let r := try h.memory.New[int]()
    return Ok(*r)`), "requires mutable arena h.memory")
	add("escape", `fn F() Result[ref mut int, AllocationError] {
`+open+`    let r := try h.memory.New[int]()
    return Ok(r) }`, "h")
	add("parameter owner", `fn F(h: ref mut Holder) Result[int, AllocationError] {
    let r := try h.memory.New[int]()
    return Ok(*r) }`, "")
	add("parameter owner shared", `fn F(h: ref Holder) Result[int, AllocationError] {
    let r := try h.memory.New[int]()
    return Ok(*r) }`, "requires mutable arena h.memory")
	add("parameter owner stale", `fn F(h: ref mut Holder) Result[int, AllocationError] {
    let r := try h.memory.New[int]()
    h.memory.Reset()
    return Ok(*r) }`, "reset")
	add("release through reference", `fn F(h: ref mut Holder) void { h.memory.Release() }`, "cannot consume arena h.memory")
	add("callee resets", `fn Clear(h: ref mut Holder) void { h.memory.Reset() }
`+f(open+`    let r := try h.memory.New[int]()
    Clear(ref mut h)
    return Ok(*r)`), "arena")
	add("callee resets a lent field", `fn Clear(m: ref mut Arena) void { m.Reset() }
`+f(open+`    let r := try h.memory.New[int]()
    Clear(ref mut h.memory)
    return Ok(*r)`), "cannot use r after arena h.memory was reset")
	add("callee only allocates", `fn Fill(h: ref mut Holder) void { discard h.memory.New[int]() }
`+f(open+`    let r := try h.memory.New[int]()
    Fill(ref mut h)
    return Ok(*r)`), "")
	add("method resets", `impl Holder { fn Clear() void { self.memory.Reset() } }
`+f(open+`    let r := try h.memory.New[int]()
    h.Clear()
    return Ok(*r)`), "arena")
	add("method returns storage", `impl Holder { fn Get() Result[ref mut int, AllocationError] { return self.memory.New[int]() } }
`+f(open+`    let r := try h.Get()
    *r = 3
    return Ok(*r)`), "")
	add("method returns storage then reset", `impl Holder { fn Get() Result[ref mut int, AllocationError] { return self.memory.New[int]() } }
`+f(open+`    let r := try h.Get()
    h.memory.Reset()
    return Ok(*r)`), "reset")
	add("function returns storage then reset", `fn Get(h: ref mut Holder) Result[ref mut int, AllocationError] { return h.memory.New[int]() }
`+f(open+`    let r := try Get(ref mut h)
    h.memory.Reset()
    return Ok(*r)`), "reset")
	add("lent reference field", f(`    let mut a := try Arena.WithCapacity(64)
    let l := Lent { arena: ref mut a }
    let r := try l.arena.New[int]()
    return Ok(*r)`), "")
	add("lent reference field reset", f(`    let mut a := try Arena.WithCapacity(64)
    let l := Lent { arena: ref mut a }
    let r := try l.arena.New[int]()
    l.arena.Reset()
    return Ok(*r)`), "reset")
	add("element", f(`    let mut a := try Arena.WithCapacity(64)
    let mut b := try Arena.WithCapacity(64)
    let mut xs: Arena[2] := [<-a, <-b]
    let r := try xs[0].New[int]()
    xs[1].Reset()
    return Ok(*r)`), "")
	add("element stale", f(`    let mut a := try Arena.WithCapacity(64)
    let mut b := try Arena.WithCapacity(64)
    let mut xs: Arena[2] := [<-a, <-b]
    let r := try xs[0].New[int]()
    xs[0].Reset()
    return Ok(*r)`), "reset")
	add("element of unknown index stale", `fn G(i: uint) Result[int, AllocationError] {
    let mut a := try Arena.WithCapacity(64)
    let mut b := try Arena.WithCapacity(64)
    let mut xs: Arena[2] := [<-a, <-b]
    let r := try xs[0].New[int]()
    xs[i].Reset()
    return Ok(*r) }`, "reset")
	checkConformance(t, prelude, cases)
}
