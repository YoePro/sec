package sema

import "testing"

// TestBorrowOutlivesInnerBlock checks that a borrow stored in an outer binding
// ends before its referent, and that generic values keep what they carry.
// Rules: rules/memory/references.md — §§ 7, 10; rules/memory/lifetime_analysis.md — §§ 12.1, 28.
func TestBorrowOutlivesInnerBlock(t *testing.T) {
	prelude := `type View struct { r: ref int }
fn Id[T](x: T) T { return x }
fn Id2[T](x: ref T) ref T { return x }
type Box[T] struct { v: T }
impl Box[T] { fn Get() T { return self.v } }
fn Mk[T](x: T) Box[T] { return Box[T] { v: x } }
`
	checkConformance(t, prelude, []conformanceCase{
		{"ref outer scope", `fn F() int { let k := 0
    let mut r := ref k
    if k == 0 { let n := 1
      r = ref n }
    return *r }`, " n"},
		{"view outer scope", `fn F() int { let k := 0
    let mut r := View { r: ref k }
    if k == 0 { let n := 1
      r = View { r: ref n } }
    return *r.r }`, " n"},
		{"closure outer scope", `fn F() int { let k := 0
    let mut f := capture(ref k) fn() int { return *k }
    if k == 0 { let n := 1
      f = capture(ref n) fn() int { return *n } }
    return f() }`, " n"},
		{"generic view", `fn F() int { let mut n := 0
    let r := Id(View { r: ref n })
    n = 1
    return *r.r }`, " n"},
		{"generic view escape", `fn F() View { let n := 0
    return Id(View { r: ref n }) }`, " n"},
		{"generic box view", `fn F() int { let mut n := 0
    let r := Mk(View { r: ref n })
    n = 1
    return *r.v.r }`, " n"},
		{"generic box get", `fn F() int { let mut n := 0
    let r := Box[View] { v: View { r: ref n } }
    let q := r.Get()
    n = 1
    return *q.r }`, " n"},
		{"generic box view other", `fn F() int { let n := 0
    let mut m := 0
    let r := Mk(View { r: ref n })
    m = 1
    return *r.v.r + m }`, ""},
	})
}
