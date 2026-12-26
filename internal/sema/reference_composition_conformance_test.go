package sema

import "testing"

// A returned reference depends on the storage its arguments lend, however many
// calls, callables, interfaces, instantiations and containers lie between.
// Rules: rules/memory/lifetime_analysis.md §§ 11, 14, 28.2-28.3;
// rules/memory/references.md §§ 6, 9(9)-(11); rules/memory/borrowing.md §§ 12-15.
func TestReferenceCompositionConformance(t *testing.T) {
	prelude := `type Box struct {
    R: ref int,
}
type Outer struct {
    B: Box,
    N: int,
}
type Node struct {
    V: int,
    W: int,
}
type Gen[T] struct {
    Item: T,
}
interface Source {
    fn Pick(r: ref int) ref int
}
type Plain struct {
    N: int,
}
impl Plain implements Source {
    fn Pick(r: ref int) ref int { return r }
}
fn Id(r: ref int) ref int { return r }
fn Down(r: ref int, n: int) ref int {
    if n < 1 { return r }
    return Down(r, n - 1)
}
fn Even(a: ref int, b: ref int, n: int) ref int {
    if n < 1 { return a }
    return Odd(a, b, n - 1)
}
fn Odd(a: ref int, b: ref int, n: int) ref int {
    if n < 1 { return b }
    return Even(a, b, n - 1)
}
fn Only(a: ref int, b: ref int, n: int) ref int {
    if n < *b { return a }
    return Only(a, b, n - 1)
}
fn Any[T](r: ref T) ref T { return r }
fn Wrap[T](v: T) Gen[T] { return Gen[T] { Item: v } }
fn Apply(f: fn(ref int) ref int, r: ref int) ref int { return f(r) }
fn Boxed(r: ref int) Outer { return Outer { B: Box { R: r }, N: 1 } }
fn Through(s: ref Source, r: ref int) ref int { return s.Pick(r) }
fn Field(n: ref Node) ref int { return ref n.V }
fn Maybe(r: ref int, n: int) Option[ref int] {
    if n > 0 { return Some(r) }
    return None
}
fn Use(r: ref int) int { return *r }
`
	write := func(setup, use string) string {
		return "fn F(n: int) int {\n    let mut x := 1\n    let mut y := 2\n    let mut p := Node { V: 1, W: 2 }\n    y += n\n    p.W += y\n    " + setup + "\n    x = 5\n    y = 6\n    p.W = 7\n    " + use + "\n    return x + y + p.V\n}"
	}
	escape := func(value string) string {
		return "fn F(n: int) ref int {\n    let x := n\n    " + value + "\n}"
	}
	checkConformance(t, prelude, []conformanceCase{
		{"recursion", write("let r := Down(ref x, n)", "discard Use(r)"), "borrow"},
		{"recursion finished", write("let r := Down(ref x, n)\n    discard Use(r)", "discard n"), ""},
		{"mutual recursion first", write("let r := Even(ref x, ref p.V, n)", "discard Use(r)"), "x"},
		{"mutual recursion second", write("let r := Even(ref p.V, ref x, n)", "discard Use(r)"), "x"},
		{"recursion keeps only the returned argument", write("let r := Only(ref p.V, ref x, n)", "discard Use(r)"), ""},
		{"generic", write("let r := Any(ref x)", "discard Use(r)"), "borrow"},
		{"generic aggregate", write("let g := Wrap(ref x)", "discard Use(g.Item)"), "borrow"},
		{"function value", write("let f := Id\n    let r := f(ref x)", "discard Use(r)"), "borrow"},
		{"function argument", write("let r := Apply(Id, ref x)", "discard Use(r)"), "borrow"},
		{"function value of either branch", write("let mut f := Id\n    if n > 1 { f = Any[int] }\n    let r := f(ref x)", "discard Use(r)"), "borrow"},
		{"interface", write("let s := Plain { N: 1 }\n    let r := Through(ref s, ref x)", "discard Use(r)"), "borrow"},
		{"nested aggregate", write("let o := Boxed(ref x)", "discard Use(o.B.R)"), "borrow"},
		{"nested aggregate part", write("let b := Boxed(ref x).B", "discard Use(b.R)"), "borrow"},
		{"field of a referent", write("let r := Field(ref p)", "discard Use(r)"), ""},
		{"option", write("let o := Maybe(ref x, n)", "if o is Some(r) { discard Use(r) }"), "borrow"},
		{"dynamic array", write("let mut xs: (ref int)[]\n    discard xs.Append(ref x)", "discard xs.Len"), "borrow"},
		{"dynamic array of boxes", write("let mut xs: Box[]\n    discard xs.Append(Box { R: ref x })", "discard xs.Len"), "borrow"},
		{"escape through recursion", escape("return Down(ref x, 3)"), "x"},
		{"escape through mutual recursion", escape("return Even(ref x, ref x, 3)"), "x"},
		{"escape through a function value", escape("let f := Id\n    return f(ref x)"), "x"},
		{"escape through a function argument", escape("return Apply(Id, ref x)"), "x"},
		{"escape through an interface", escape("let s := Plain { N: 1 }\n    return Through(ref s, ref x)"), "cannot return reference"},
		{"escape through a generic aggregate", escape("return Wrap(ref x).Item"), "x"},
		{"escape through a nested aggregate", escape("return Boxed(ref x).B.R"), "x"},
		{"nested aggregate part finished", write("let b := Boxed(ref x).B\n    discard Use(b.R)", "discard n"), ""},
		{"value part of a borrowing aggregate", write("let m := Boxed(ref x).N", "discard m"), ""},
		{"reference part of a call", write("let r := Boxed(ref x).B.R", "discard Use(r)"), "borrow"},
		{"reference part of a local", write("let o := Boxed(ref x)\n    let r := o.B.R", "discard Use(r)"), "borrow"},
		{"reference part finished", write("let o := Boxed(ref x)\n    let r := o.B.R\n    discard Use(r)", "discard n"), ""},
		{"reference element of a local", write("let rs := [ref x, ref p.V]\n    let r := rs[0]", "discard Use(r)"), "borrow"},
		{"other reference element of a local", write("let rs := [ref x, ref p.V]\n    let r := rs[1]", "discard Use(r)"), ""},
		{"exclusive part of a local", "type M struct { R: ref mut int, }\nfn F() int {\n    let mut v := 1\n    let mut m := M { R: ref mut v }\n    let r :<- m.R\n    *r = 2\n    return v\n}", ""},
		{"exclusive part of a local in use", "type M struct { R: ref mut int, }\nfn F() int {\n    let mut v := 1\n    let mut m := M { R: ref mut v }\n    let r :<- m.R\n    v = 3\n    *r = 2\n    return v\n}", "borrow"},
		{"part of a literal", write("let r := Box { R: ref x }.R", "discard Use(r)"), "borrow"},
		{"element of a literal", write("let r := [ref x, ref p.V][0]", "discard Use(r)"), "borrow"},
		{"other element of a literal", write("let r := [ref x, ref p.V][1]", "discard Use(r)"), ""},
		{"part of a temporary's borrow", "fn Make() int { return 1 }\nfn F() int {\n    let r := Wrap(ref Make()).Item\n    return Use(r)\n}", "temporary"},
		{"parameter through a part", "fn F(r: ref int) ref int { return Boxed(r).B.R }", ""},
		{"escape through a closure", escape("let f := fn(r: ref int) ref int { return r }\n    return f(ref x)"), "x"},
		{"parameter through everything", "fn F(r: ref int) ref int {\n    let f := Id\n    return f(Down(Any(r), 3))\n}", ""},
	})
}

// A range borrows only its elements where the bounds prove it.
// Rules: rules/collections/collections.md §§ 7, 19; rules/memory/borrowing.md §§ 7, 14.4.
func TestSymbolicRangeProvenanceConformance(t *testing.T) {
	prelude := "fn Head(s: ref int[], n: int) ref int[] { return ref s[..<n] }\nfn Sum(s: ref int[]) uint { return s.Len }\n"
	body := func(text string) string {
		return "fn F(i: int) int {\n    let mut a: int[4] := [1, 2, 3, 4]\n    if i < 0 || i > 2 { return 0 }\n    " + text + "\n    return a[0]\n}"
	}
	checkConformance(t, prelude, []conformanceCase{
		{"constant inside", body("let s := ref a[1..3]\n    a[2] = 9\n    discard Sum(s)"), "borrow"},
		{"constant outside", body("let s := ref a[1..3]\n    a[0] = 9\n    discard Sum(s)"), ""},
		{"symbolic below", body("let s := ref a[i + 1..]\n    a[i] = 9\n    discard Sum(s)"), ""},
		{"symbolic start", body("let s := ref a[i..]\n    a[i] = 9\n    discard Sum(s)"), "borrow"},
		{"unknown element", body("let s := ref a[1..3]\n    a[i] = 9\n    discard Sum(s)"), "borrow"},
		// The range reborrows through s, so what s borrows stays borrowed.
		{"range of a range", body("let s := ref a[1..]\n    let q := ref s[1..]\n    a[1] = 9\n    discard Sum(q)"), "borrow"},
	})
}

// A recursion that narrows a range on every level ends in a finite summary:
// the result depends on the whole place, and no element of the result is
// taken for a particular element of the place.
// Rules: rules/memory/lifetime_analysis.md §§ 28.2-28.3; rules/collections/collections.md § 7;
// rules/analysis/escape_analysis.md — "Recursive summaries".
func TestNarrowingRecursionConformance(t *testing.T) {
	prelude := `fn Tail(s: ref int[], n: int) ref int[] {
    if n < 1 || s.Len < 2u { return s }
    return Tail(ref s[1..], n - 1)
}
fn Ping(s: ref int[], n: int) ref int[] {
    if n < 1 || s.Len < 2u { return ref s[..] }
    return Pong(ref s[1..], n - 1)
}
fn Pong(s: ref int[], n: int) ref int[] {
    if n < 1 || s.Len < 2u { return s }
    return Ping(ref s[0..<1], n - 1)
}
type Row struct {
    Xs: int[4],
    N: int,
}
fn Narrow(r: ref Row, s: ref int[], n: int) ref int[] {
    if n < 1 || s.Len < 2u { return ref r.Xs[..] }
    return Narrow(r, ref s[1..], n - 1)
}
fn Two(a: ref int[], b: ref int[], n: int) ref int[] {
    if n < 1 || a.Len < 2u || b.Len < 2u { return a }
    return Two(ref b[1..], ref a[1..], n - 1)
}
`
	body := func(text string) string {
		return "fn F() int {\n    let mut a: int[4] := [1, 2, 3, 4]\n    let mut b: int[4] := [1, 2, 3, 4]\n    let mut r := Row { Xs: [1, 2, 3, 4], N: 1 }\n    " + text + "\n    a[1] = 9\n    b[1] = 9\n    r.N = 9\n    r.Xs[0] = 1\n    return a[0] + b[0] + r.N\n}"
	}
	checkConformance(t, prelude, []conformanceCase{
		{"first element", body("let s := Tail(ref a[..], 2)\n    a[0] = 9\n    discard s[0]"), "assign to a"},
		{"last element", body("let s := Tail(ref a[..], 2)\n    a[3] = 9\n    discard s[0]"), "assign to a"},
		{"outside the range", body("let s := Tail(ref a[..1], 2)\n    a[3] = 9\n    discard s[0]"), ""},
		{"finished", body("let s := Tail(ref a[..], 2)\n    discard s[0]"), ""},
		{"other array", body("let s := Tail(ref a[..], 2)\n    b[0] = 9\n    discard s[0]"), ""},
		{"mutual", body("let s := Ping(ref a[..], 2)\n    a[3] = 9\n    discard s[0]"), "assign to a"},
		{"mutual second", body("let s := Pong(ref a[..], 2)\n    a[3] = 9\n    discard s[0]"), "assign to a"},
		{"unchanged result", body("let s := Narrow(ref r, ref a[..], 2)\n    a[3] = 9\n    r.N = 2\n    discard s[0]"), ""},
		{"unchanged result in use", body("let s := Narrow(ref r, ref a[..], 2)\n    r.Xs[3] = 9\n    discard s[0]"), "assign to r"},
		{"alternating first", body("let s := Two(ref a[..], ref b[..], 2)\n    a[3] = 9\n    discard s[0]"), "assign to a"},
		{"alternating second", body("let s := Two(ref a[..], ref b[..], 2)\n    b[3] = 9\n    discard s[0]"), "assign to b"},
		{"local storage", "fn F() ref int[] {\n    let a: int[4] := [1, 2, 3, 4]\n    return Tail(ref a[..], 2)\n}", "cannot return reference to local"},
	})
}
