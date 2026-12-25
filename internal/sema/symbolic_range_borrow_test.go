package sema

import "testing"

// Runtime indexes and ranges written with the same unchanged binding, or with
// bindings a condition on the path compares, are borrowed independently when
// they cannot share an element. Everything else stays an overlap.
//
// Rules:
//   - rules/memory/borrowing.md — §§ 14.2, 14.3(4), 36(8)
//   - rules/memory/memory_model.md — § 8(4)
func TestSymbolicRangeBorrows(t *testing.T) {
	prelude := `
type Cell struct { N: int, M: int }
fn Two(a: ref mut int[], b: ref mut int[]) void {
 a[0] = 1
 b[0] = 2
}
fn Swap(a: ref mut int, b: ref mut int) void {
 let t := *a
 *a = *b
 *b = t
}
fn At() uint { return 1 }
fn Tail(s: ref mut int[], i: uint) ref mut int[] { return ref mut s[i..] }
fn Head(s: ref mut int[], i: uint) ref mut int[] { return ref mut s[..<i] }
fn Part(s: ref mut int[], i: uint, low: bool) ref mut int[] { if low { return ref mut s[..<i] } return ref mut s[i..] }
`
	fn := func(text string) string {
		return "fn F(s: ref mut int[], i: uint, j: uint, k: uint, c: bool) void {\n discard i + j + k\n if c { discard 1 }\n" + text + "\n}"
	}
	two := func(a, b string) string { return fn(" Two(ref mut s[" + a + "], ref mut s[" + b + "])") }
	swap := func(a, b string) string { return fn(" Swap(ref mut s[" + a + "], ref mut s[" + b + "])") }
	const overlap = "borrow"
	checkConformance(t, prelude, []conformanceCase{
		// One binding.
		{"split", two("..<i", "i.."), ""},
		{"split reversed", two("i..", "..<i"), ""},
		{"inclusive split shares the element", two("..i", "i.."), overlap},
		{"inclusive split", two("..i", "i + 1.."), ""},
		{"gap", two("..<i", "i + 2.."), ""},
		{"overlap by one", two("..<i + 1", "i.."), overlap},
		{"smaller start", two("..<i", "i - 1.."), overlap},
		{"middle and tail", two("i..<j", "j.."), ""},
		{"head and middle", two("..<i", "i..<j"), ""},
		{"head and another middle", two("..<i", "j..<k"), overlap},
		{"adjacent middles", two("i..<j", "j..<k"), ""},
		{"range before its own start", two("..<i", "j..<k"), overlap},
		{"same range", two("i..", "i.."), overlap},
		{"unrelated", two("..<i", "j.."), overlap},
		{"constants and a binding", two("0..<2", "i + 2.."), ""},
		{"constants and a smaller binding", two("0..<2", "i + 1.."), overlap},
		{"neighbours", swap("i", "i + 1"), ""},
		{"commuted", swap("1 + i", "i"), ""},
		{"same element", swap("i", "i"), overlap},
		{"same element with offsets", swap("i + 1", "1 + i"), overlap},
		{"first and later", swap("0", "i + 1"), ""},
		{"first and any", swap("0", "i"), overlap},
		{"product", swap("i * 2", "i * 2 + 1"), overlap},
		{"element after its range", fn(" let a := ref mut s[..<i]\n s[i] = 1\n a[0] = 2"), ""},
		{"element in its range", fn(" let a := ref mut s[..i]\n s[i] = 1\n a[0] = 2"), overlap},
		{"element before a range", fn(" let a := ref mut s[i + 1..]\n s[i] = 1\n a[0] = 2"), ""},
		{"all three", fn(" let a := ref mut s[..<i]\n let b := ref mut s[i + 1..]\n s[i] = 1\n a[0] = 2\n b[0] = 3"), ""},
		{"whole", fn(" let a := ref mut s[..<i]\n discard s.Len\n s[0] = 1\n a[0] = 2"), overlap},
		{"part of a part", fn(" let a := ref mut s[..<i]\n let b := ref mut a[..<j]\n s[i] = 1\n b[0] = 2"), ""},
		{"fixed array", "fn F(i: uint) void {\n let mut a: int[4] := [1, 2, 3, 4]\n Two(ref mut a[..<i], ref mut a[i..])\n}", ""},
		{"borrowed fixed array", "fn F(a: ref mut int[4], i: uint) void { Two(ref mut a[..<i], ref mut a[i..]) }", ""},
		{"signed", "fn F(s: ref mut int[], i: int) void { Two(ref mut s[..<i], ref mut s[i..]) }", ""},
		{"signed start", "fn F(s: ref mut int[], i: int) void { Swap(ref mut s[0], ref mut s[i + 1]) }", overlap},
		{"signed start compared", "fn F(s: ref mut int[], i: int) void { if i >= 0 { Swap(ref mut s[0], ref mut s[i + 1]) } }", ""},
		{"local", fn(" let m := s.Len / 2\n Two(ref mut s[..<m], ref mut s[m..])"), ""},
		{"local from a call", fn(" let m := At()\n Two(ref mut s[..<m], ref mut s[m..])"), ""},
		{"repeated call", two("..<At()", "At().."), overlap},
		{"mutable binding", fn(" let mut m := i\n let a := ref mut s[..<m]\n m -= 1\n let b := ref mut s[m..]\n a[0] = 1\n b[0] = 1"), overlap},

		// Bindings compared on the path.
		{"distinct", fn(" if i != j { Swap(ref mut s[i], ref mut s[j]) }"), ""},
		{"distinct reversed", fn(" if j != i { Swap(ref mut s[i], ref mut s[j]) }"), ""},
		{"distinct says nothing of offsets", fn(" if i != j { Swap(ref mut s[i + 1], ref mut s[j]) }"), overlap},
		{"distinct says nothing of ranges", fn(" if i != j { Two(ref mut s[..<i], ref mut s[j..]) }"), overlap},
		{"less", fn(" if i < j { Swap(ref mut s[i], ref mut s[j]) }"), ""},
		{"greater", fn(" if i > j { Swap(ref mut s[i], ref mut s[j]) }"), ""},
		{"not greater", fn(" if i <= j { Swap(ref mut s[i], ref mut s[j]) }"), overlap},
		{"ordered ranges", fn(" if i <= j { Two(ref mut s[..<i], ref mut s[j..]) }"), ""},
		{"wrongly ordered ranges", fn(" if i >= j { Two(ref mut s[..<i], ref mut s[j..]) }"), overlap},
		{"equal", fn(" if i == j { Two(ref mut s[..<i], ref mut s[j..]) }"), ""},
		{"equal elements", fn(" if i == j { Swap(ref mut s[i], ref mut s[j]) }"), overlap},
		{"with a constant", fn(" if i > 2 { Swap(ref mut s[2], ref mut s[i]) }"), ""},
		{"with a constant not excluded", fn(" if i >= 2 { Swap(ref mut s[2], ref mut s[i]) }"), overlap},
		{"with an offset", fn(" if i + 1 < j { Swap(ref mut s[i + 1], ref mut s[j]) }"), ""},
		{"both conditions", fn(" if c && i < j { Swap(ref mut s[i], ref mut s[j]) }"), ""},
		{"either condition", fn(" if c || i < j { Swap(ref mut s[i], ref mut s[j]) }"), overlap},
		{"early exit", fn(" if i == j { return }\n Swap(ref mut s[i], ref mut s[j])"), ""},
		{"else", fn(" if i == j { discard c } else { Swap(ref mut s[i], ref mut s[j]) }"), ""},
		{"after the branch", fn(" if i != j { discard c }\n Swap(ref mut s[i], ref mut s[j])"), overlap},
		{"compared mutable binding", fn(" let mut m := i\n if m < j {\n m = j\n Swap(ref mut s[m], ref mut s[j])\n }"), overlap},
		{"nested place", "fn F(s: ref mut Cell[], i: uint, j: uint) void { if i != j { Swap(ref mut s[i].N, ref mut s[j].N) } }", ""},

		// Joins, loops and calls.
		{"either range", fn(" let mut a := ref mut s[..<i]\n if c { a = ref mut s[..<j] }\n s[i] = 1\n a[0] = 1"), overlap},
		{"loop binding", fn(" for n in 0u..<i { Two(ref mut s[..<n], ref mut s[n..]) }"), ""},
		{"binding of the loop body", fn(" for n in 0u..<i {\n let m := n / 2\n Two(ref mut s[..<m], ref mut s[m..])\n }"), ""},
		{"kept from an earlier iteration", fn(" let mut a := ref s[0..0]\n for n in 0u..<i {\n s[n] = 1\n a = ref s[..<n]\n discard a.Len\n }"), overlap},
		{"body binding from an earlier iteration", fn(" let mut a := ref s[0..0]\n while c {\n let m := At()\n s[m] = 1\n a = ref s[..<m]\n discard a.Len\n }"), overlap},
		{"kept with an outer binding", fn(" let mut a := ref s[..<i]\n for n in 0u..<j {\n discard n\n s[i] = 1\n discard a.Len\n a = ref s[..<i]\n }"), ""},
		{"relation to a loop binding", fn(" let mut a := ref s[..<i]\n for n in 0u..<k {\n if i <= n {\n s[n] = 1\n a = ref s[..<i]\n discard a.Len\n }\n }"), ""},
		{"results of two calls", fn(" let a := Head(ref mut s, i)\n let b := Tail(ref mut s, i)\n a[0] = 1\n b[0] = 1"), overlap},
		{"results of one function", fn(" let a := Part(ref mut s, i, true)\n let b := Part(ref mut s, j, false)\n a[0] = 1\n b[0] = 1"), overlap},
		{"deferred element", fn(" defer { s[i] = 1 }\n let a := ref mut s[..<i]\n a[0] = 1"), ""},
	})
}
