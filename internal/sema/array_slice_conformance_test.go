package sema

import "testing"

// fnBody wraps statements in a function that sees every fixture parameter.
func fnBody(parameters, body string) string {
	return "fn F(" + parameters + ") int {\n" + body + "\nreturn 0\n}\n"
}

const arrayPrelude = "@noCopy\ntype Token struct { n: int }\nimpl Token { free { } }\ntype Percent int\n"

// Fixed-array and slice types, literals and construction.
// Rules: rules/collections/collections.md — §§ 5.1-5.6a, 6.1-6.2.
func TestArrayTypeAndLiteralContracts(t *testing.T) {
	checkConformance(t, arrayPrelude, []conformanceCase{
		{"negative length", fnBody("", "let a: int[-1] := []\ndiscard a"), "array length must be non-negative"},
		{"non-integer length", fnBody("", "let a: int[1.5] := []\ndiscard a"), "array length must be a compile-time integer"},
		{"runtime length", fnBody("n: int", "let mut a: int[n]\ndiscard a"), "array length must be a compile-time integer"},
		{"length overflow", fnBody("", "let mut a: int[18446744073709551616]\ndiscard a"), "overflows target uint64"},
		{"constant length", "let Count := 2 + 1\n" + fnBody("", "let a: int[Count] := [1, 2, 3]\ndiscard a"), ""},
		{"constant expression length", "let Count := 2\n" + fnBody("", "let Extra := 1\nlet a: int[Count * 2 + Extra][Count] := [[1, 2], [1, 2], [1, 2], [1, 2], [1, 2]]\nlet b: int[5][2] := a\ndiscard b"), ""},
		{"mutable length", fnBody("", "let mut n := 3\nn = 4\nlet mut a: int[n]\ndiscard a"), "array length must be a compile-time integer"},
		{"zero length", fnBody("", "let a: Token[0] := []\nlet mut b: Token[0]\ndiscard a.Len\ndiscard b.Len"), ""},
		{"length is identity", fnBody("a: int[4]", "let b: int[5] := a\ndiscard b"), "cannot initialize int[5] with int[4]"},
		{"element is identity", fnBody("a: int[4]", "let b: uint[4] := a\ndiscard b"), "cannot initialize uint[4] with int[4]"},
		{"nested", fnBody("", "let a: int[2][3] := [[1, 2, 3], [4, 5, 6]]\nlet row: int[3] := a[1]\ndiscard row"), ""},
		{"nested order", fnBody("", "let a: int[2][3] := [[1, 2], [3, 4], [5, 6]]\ndiscard a"), "array literal has 2 elements, expected 3"},
		{"default elements", fnBody("", "let mut a: int[4]\ndiscard a"), ""},
		{"default needs element default", "type State union { On(int), Off(int) }\n" + fnBody("", "let mut a: State[2]\ndiscard a"), "has no default value"},
		{"immutable needs initializer", fnBody("", "let a: int[4]\ndiscard a"), "requires an initializer"},
		{"too few", fnBody("", "let a: byte[3] := [1, 2]\ndiscard a"), "has 2 elements, expected 3"},
		{"too many", fnBody("", "let a: byte[1] := [1, 2]\ndiscard a"), "has 2 elements, expected 1"},
		{"element out of range", fnBody("", "let a: byte[1] := [256]\ndiscard a"), "value 256 overflows byte"},
		{"inferred", fnBody("", "let a := [10, 20, 30]\nlet b: int[3] := a\ndiscard b"), ""},
		{"mixed", fnBody("", "let a := [1, \"x\"]\ndiscard a"), "must have one identical type"},
		{"empty without target", fnBody("", "let a := []\ndiscard a"), "cannot infer element type of empty array literal"},
		{"spread", fnBody("m: int[2]", "let a: int[4] := [1, m..., 6]\ndiscard a"), ""},
		{"spread length", fnBody("m: int[2]", "let a: int[3] := [1, m..., 6]\ndiscard a"), "has 4 elements, expected 3"},
		{"runtime spread", fnBody("m: ref int[]", "let a: int[4] := [1, m..., 6]\ndiscard a"), "not known at compile time"},
		{"range segment", fnBody("", "let d: uint8[13] := [0..<10, 42, 7..8]\ndiscard d"), ""},
		{"range segment descends", fnBody("", "let d: int[2] := [2..1]\ndiscard d"), "lower bound 2 exceeds upper bound 1"},
		{"range segment runtime", fnBody("n: int", "let d := [0..n]\ndiscard d"), "must be compile-time constants"},
		{"range segment surrogate", fnBody("", "let d := [0xD7FFr..0xE000r]\ndiscard d"), "covers surrogate"},
		{"dynamic default", fnBody("", "let mut a: Token[]\ndiscard a.Len"), ""},
		{"dynamic immutable", fnBody("", "let a: int[]\ndiscard a.Len"), "requires an initializer"},
		{"dynamic is move only", fnBody("a: int[]", "let b := a\ndiscard b.Len"), "cannot copy move-only value a"},
	})
}

// Element access, replacement, equality and iteration.
// Rules: rules/collections/collections.md — §§ 8-10.
func TestArrayIndexAndEqualityContracts(t *testing.T) {
	checkConformance(t, arrayPrelude, []conformanceCase{
		{"index kinds", fnBody("a: int[4], i: uint8, p: Percent", "discard a[i]\ndiscard a[p]\ndiscard a[3]"), ""},
		{"float index", fnBody("a: int[4]", "discard a[1.0]"), "array index must be integer, got decimal"},
		{"bool index", fnBody("a: int[4]", "discard a[true]"), "array index must be integer, got bool"},
		{"string index", fnBody("a: int[4]", "discard a[\"0\"]"), "array index must be integer, got string"},
		{"negative index", fnBody("a: int[4]", "discard a[-1]"), "index -1 is out of bounds"},
		{"index at length", fnBody("a: int[4]", "discard a[4]"), "index 4 is out of bounds"},
		{"index zero length", fnBody("a: int[0]", "discard a[0]"), "index 0 is out of bounds for int[0]"},
		{"nested out of bounds", fnBody("a: int[2][3]", "discard a[1][3]"), "index 3 is out of bounds for int[3]"},
		{"replace immutable", fnBody("", "let a := [1, 2]\na[0] = 3\ndiscard a"), "cannot assign through immutable"},
		{"replace wrong type", fnBody("", "let mut a := [1, 2]\na[0] = \"x\"\ndiscard a"), "cannot initialize int with string"},
		{"try replace", "fn F(a: ref mut int[], i: int) Result[void, IndexError] {\ntry a[i] = 3\nreturn Ok()\n}\n", ""},
		{"try replace shared", "fn F(a: ref int[], i: int) Result[void, IndexError] {\ntry a[i] = 3\nreturn Ok()\n}\n", "cannot assign through immutable"},
		{"move out", fnBody("i: int", "let mut a := [Token { n: 1 }]\nlet t :<- a[i]\ndiscard t"), "cannot be moved out of a fixed array"},
		{"copy move-only", fnBody("i: int", "let a := [Token { n: 1 }]\nlet t := a[i]\ndiscard t.n"), "cannot copy non-copyable element"},
		{"equal", fnBody("a: int[4], b: int[4]", "if a == b { return 1 }"), ""},
		{"equal lengths differ", fnBody("a: int[4], b: int[5]", "if a == b { return 1 }"), "cannot compare int[4] and int[5]"},
		{"slice equality", fnBody("a: ref int[], b: ref int[]", "if a == b { return 1 }"), "cannot compare ref int[]"},
		{"dynamic equality", fnBody("a: int[], b: int[]", "if a == b { return 1 }"), "cannot compare int[] and int[]"},
		{"iterate copy move-only", fnBody("a: ref Token[]", "for t in a { discard t.n }"), "would copy each Token element"},
		{"iterate ref", fnBody("a: ref Token[]", "for i, ref t in a { discard t.n + i }"), ""},
		{"iterate ref mut shared", fnBody("a: ref Token[]", "for ref mut t in a { t.n = 1 }"), "requires mutable element authority"},
		{"grow while iterating", fnBody("", "let mut a: int[]\nfor ref x in a { discard x\na.Clear() }"), "cannot Clear a while the enclosing for loop"},
	})
}

// Slice creation, ranges, authority, public surface and returned slices.
// Rules: rules/collections/collections.md — §§ 6.6, 7, 11.
func TestSliceContracts(t *testing.T) {
	checkConformance(t, arrayPrelude, []conformanceCase{
		{"forms", "fn F(a: int[4]) int {\nlet b := ref a[..]\nlet c := ref a[1..]\nlet d := ref a[..2]\nlet e := ref a[..<4]\nlet f := ref b[1..<3]\nreturn b[0] + c[0] + d[0] + e[0] + f[0]\n}\n", ""},
		{"without ref", fnBody("a: int[4]", "let b := a[1..<3]\ndiscard b"), "must be used behind ref"},
		{"descending", fnBody("a: int[4]", "let b := ref a[3..<1]\ndiscard b"), "descending slice range 3..<1"},
		{"negative", fnBody("a: int[4]", "let b := ref a[-1..<1]\ndiscard b"), "slice lower bound must be non-negative"},
		{"beyond length", fnBody("a: int[4]", "let b := ref a[1..4]\ndiscard b"), "slice upper bound 4 exceeds final index 3"},
		{"descending beats bounds", fnBody("a: int[4]", "let b := ref a[9..<7]\ndiscard b"), "descending slice range 9..<7"},
		{"descending, unknown length", fnBody("a: ref int[]", "let b := ref a[5..<2]\ndiscard b"), "descending slice range 5..<2"},
		{"composed bounds", fnBody("a: int[4]", "let b := ref a[1..<3]\nlet c := ref b[0..<3]\ndiscard c"), "slice upper bound 3 exceeds length 2"},
		{"empty", fnBody("a: int[4]", "let b := ref a[4..<4]\ndiscard b.IsEmpty"), ""},
		{"mutable of immutable", fnBody("", "let a := [1, 2]\nlet b := ref mut a[..]\nb[0] = 2"), "cannot create mutable reference to immutable place"},
		{"mutable of shared", fnBody("a: ref int[]", "let b := ref mut a[..]\nb[0] = 2"), "cannot reborrow shared reference a as ref mut"},
		{"try form", "fn F(a: ref int[], n: int) Result[int, RangeError] {\nlet b := try ref a[0..<n]\nreturn Ok(b[0])\n}\n", ""},
		{"try without ref", "fn F(a: ref int[], n: int) Result[int, RangeError] {\nlet b := try a[0..<n]\nreturn Ok(b[0])\n}\n", "must be used behind ref"},
		{"of map", fnBody("m: map[int, int]", "let b := ref m[0..<1]\ndiscard b"), "cannot be sliced"},
		{"no implicit conversion", "fn G(v: ref int[]) int { return v[0] }\n" + fnBody("a: int[4]", "return G(a)"), "no implicit array-to-slice conversion"},
		{"reverse", fnBody("a: ref mut Token[]", "a.Reverse()"), ""},
		{"reverse shared", fnBody("a: ref int[]", "a.Reverse()"), "a.Reverse"},
		{"fill", fnBody("a: ref mut int[]", "a.Fill(3)"), ""},
		{"fill move-only", fnBody("a: ref mut Token[]", "a.Fill(Token { n: 1 })"), "Fill requires a copyable element type"},
		{"append on slice", fnBody("a: ref mut int[]", "a.Append(1)"), "a.Append"},
		{"clear on slice", fnBody("a: ref mut int[]", "a.Clear()"), "a.Clear"},
		{"push", fnBody("", "let mut a: int[]\na.Push(1)"), "a.Push"},
		{"capacity", fnBody("a: int[]", "discard a.Capacity"), "unknown member Capacity"},
		{"AsSlice", fnBody("a: int[2]", "discard a.AsSlice()"), "a.AsSlice"},
		{"overlapping mutable", fnBody("", "let mut a := [1, 2, 3]\nlet b := ref mut a[0..<2]\nlet c := ref mut a[1..<3]\nb[0] = c[0]"), "while it is already borrowed"},
		{"disjoint mutable", fnBody("", "let mut a := [1, 2, 3, 4]\nlet b := ref mut a[0..<2]\nlet c := ref mut a[2..<4]\nb[0] = c[0]"), ""},
		{"owner written while borrowed", fnBody("", "let mut a := [1, 2]\nlet b := ref a[..]\na[0] = 3\nreturn b[0]"), "while it is shared borrowed"},
		{"clear while borrowed", fnBody("", "let mut a: int[]\nlet b := ref a[..]\na.Clear()\nreturn b[0]"), "cannot Clear a while it is shared borrowed"},
		{"returned local", "fn F() ref int[] {\nlet a := [1, 2]\nreturn ref a[..]\n}\n", "cannot return reference to local variable a"},
		{"returned sub-slice of local", "fn F() ref int[] {\nlet a := [1, 2]\nlet b := ref a[..]\nreturn ref b[0..<1]\n}\n", "cannot return reference to local variable a"},
		{"returned sub-slice of parameter", "fn F(a: ref int[]) ref int[] {\nreturn ref a[0..<1]\n}\n", ""},
		{"returned reborrow keeps loan", "fn G(a: ref mut int[]) ref mut int[] { return ref mut a[0..<1] }\n" + fnBody("", "let mut a := [1, 2]\nlet b := G(ref mut a[..])\na[0] = 4\nb[0] = 1"), "while it is mutably borrowed"},
	})
}
