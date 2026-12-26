package sema

import "testing"

// A reference that is stored, returned or produced must be created with an
// explicit ref: the implicit borrow exists only for a call argument. A bare
// range or an owned payload would otherwise hold a reference whose source may
// change, reallocate or end.
//
// Rules:
//   - rules/memory/borrowing.md — § 15.2(1)-(5)
//   - rules/memory/references.md — § 5(10)
//   - rules/collections/collections.md — § 7.3
func TestStoredReferencesNeedExplicitRef(t *testing.T) {
	prelude := `
type View struct { r: ref int }
type Win struct { s: ref int[] }
type U union { R(ref int), N { r: ref int }, S(ref int[]) }
enum Bad error { X }
fn Use(v: int) void { discard v }
fn First(s: ref int[]) int { return s[0] }
fn Same(r: ref int) ref int { return r }
fn Carry(r: ref int) Result[ref int, Bad] { return Ok(r) }
`
	body := func(source string) string { return "fn F() void {\n    " + source + "\n}\n" }
	const missing, slice = "ref int is required here", "ref int[] is required here"
	owned := "let mut y := 3\n    "
	array := "let mut ys: int[3] := [1, 2, 3]\n    "
	dynamic := "let mut xs: int[] := []\n    discard xs.Append(1)\n    "
	checkConformance(t, prelude, []conformanceCase{
		{"binding of a range", body(array + "let w: ref int[] := ys[..]\n    discard w"), slice},
		{"mutable binding of a range", body(array + "let w: ref mut int[] := ys[..]\n    w[0] = 1"), "write `ref mut ys[..]`"},
		{"range of a slice", body(array + "let s := ref ys[..]\n    let w: ref int[] := s[1..]\n    discard w"), slice},
		{"field of a range", body(array + "let w := Win { s: ys[..] }\n    discard w"), slice},
		{"payload of a range", body(array + "let w := U.S(ys[..])\n    discard w"), slice},
		{"returned range", "fn Tail(s: ref int[]) ref int[] { return s[1..] }\n", slice},
		{"Some payload", body(owned + "let w: Option[ref int] := Some(y)\n    discard w"), missing},
		{"Some of a local returned", "fn G() Option[ref int] { let z := 2\n    return Some(z) }\n", missing},
		{"Ok of a local returned", "fn G() Result[ref int, Bad] { let z := 2\n    return Ok(z) }\n", missing},
		{"union payload", body(owned + "let w := U.R(y)\n    discard w"), missing},
		{"union payload field", body(owned + "let w := U.N { r: y }\n    discard w"), missing},
		{"list element", body(owned + "let mut w := list[ref int] {}\n    discard w.Append(y)"), missing},
		{"try handler value", body(owned + "let w: ref int := try Carry(ref y) { Err(_) => y }\n    discard w"), missing},
		{"match value", body(owned + "let w: ref int := match Some(y) { Some(_) => y\n        None => ref y }\n    discard w"), "borrow the value where it is named with `ref`"},
		{"Some of a local, explicit", "fn G() Option[ref int] { let z := 2\n    return Some(ref z) }\n", "local"},
		{"payload keeps the borrow", body(owned + "let w: Option[ref int] := Some(ref y)\n    y = 4\n    match w { Some(r) => { Use(*r) }\n        None => {} }"), "borrowed"},
		{"slice field keeps the borrow", body(dynamic + "let w := Win { s: ref xs[..] }\n    discard xs.Append(3)\n    Use(w.s[0])"), "borrowed"},
		{"slice field outlives", body(array + "let mut w := Win { s: ref ys[..] }\n    if ys[0] == 1 {\n        let zs: int[1] := [2]\n        w = Win { s: ref zs[..] } }\n    Use(w.s[0])"), "outlives"},
		{"call argument borrows", body(owned + "Use(*Same(y))"), ""},
		{"call argument range", body(array + "Use(First(ys[..]))"), ""},
		{"inferred payload is a value", body(owned + "let w := Some(y)\n    y = 4\n    discard w"), ""},
		{"reference copied into a field", body(owned + "let r := ref y\n    let v := View { r: r }\n    Use(*v.r)"), ""},
		{"handler with a reference", body(owned + "let w: ref int := try Carry(ref y) { Err(_) => ref y }\n    Use(*w)"), ""},
	})
}
