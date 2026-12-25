package sema

import (
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// cteFormsPrelude declares what the cases of TestCompileTimeExecutionForms use.
const cteFormsPrelude = `module main
type P struct { X: int, Y: int }
impl P implements Sh { fn Sum() int { return self.X + self.Y }
 fn Inc() void { self.X += 1 } }
type C enum { A, B }
type U union { E, V(int), W(string) }
type Id int
type Fault enum error { Overflow }
interface Sh { fn Sum() int }

fn add(a: int, b: int) int { return a + b }
fn total(xs: ...int) int { let mut t := 0
 for x in xs { t += x }
 return t }
fn fib(n: int) int { if n < 2 { return n }
 return fib(n - 1) + fib(n - 2) }
fn idg[T](x: T) T { return x }
fn sumg[T: Sh](x: T) int { return x.Sum() }
fn pick(c: C) int { switch c { case C.A: return 1
 default: return 2 } }
fn um(u: U) int { return match u { U.E => 0
 U.V(n) => n
 U.W(_) => 9 } }
fn mayfail(n: int) Result[int, Fault] { if n > 3 { return Err(Fault.Overflow) }
 return Ok(n) }
fn useres(n: int) int { return match mayfail(n) { Ok(v) => v
 Err(_) => -1 } }
fn arr() int[3] { let mut a: int[3] := [1,2,3]
 a[1] = 7
 for i in 0..2 { a[i] += 1 }
 return a }
fn rr(p: ref P) ref int { return ref p.X }
`

// Each case establishes the static X during compilation, by running ordinary
// Sec code of one form.
// Rules: rules/declarations/static.md — § 15;
// rules/compiler/compile_time_evaluation.md — §§ 16, 20, 28, 32, 47.
func TestCompileTimeExecutionForms(t *testing.T) {
	for _, test := range []struct{ name, source, want string }{
		{"named arg", `let X := add(1, 2)`, "3"},
		{"variadic", `let X := total(1,2,3)`, "6"},
		{"variadic0", `let X := total()`, "0"},
		{"spread", `let X := total([1,2,3]...)`, "6"},
		{"recursion", `let X := fib(10)`, "55"},
		{"generic", `let X := idg(4)`, "4"},
		{"constraint", `let X := sumg(P{X:1,Y:2})`, "3"},
		{"switch", `let X := pick(C.B)`, "2"},
		{"union match", `let X := um(U.V(4))`, "4"},
		{"result", `let X := useres(2)`, "2"},
		{"array", `let X := arr()[1]`, "8"},
		{"arrlen", `let X := arr().Len`, "3"},
		{"method", `let X := P{X:3,Y:4}.Sum()`, "7"},
		{"lambda", `fn ap(f: fn(int) int) int { return f(2) }
let X := ap(fn(x: int) int { return x * 2 })`, "4"},
		{"fnvalue", `fn dbl(x: int) int { return x*2 }
fn ap(f: fn(int) int) int { return f(2) }
let X := ap(dbl)`, "4"},
		{"strlen", `let X := "abc".Len`, "3"},
		{"strcat", `fn s() string { return "ab" + "c" }
let X := s().Len`, "3"},
		{"strindex", `fn s(x: string) int { let mut n := 0
 for _ in x { n += 1 }
 return n }
let X := s("abc")`, "3"},
		{"while", `fn w() int { let mut i := 0
 while i < 5 { i += 1 }
 return i }
let X := w()`, "5"},
		{"do", `fn w() int { let mut i := 0
 for { i += 1
 if i == 3 { break } }
 return i }
let X := w()`, "3"},
		{"refmut", `fn bm(p: ref mut P) void { p.X = 9 }
fn w() int { let mut p := P{X:3,Y:1}
 bm(ref mut p)
 return p.X }
let X := w()`, "9"},
		{"local ref", `fn w() int { let mut p := P{X:3,Y:1}
 let r := ref mut p
 r.X = 8
 return r.X }
let X := w()`, "8"},
		{"slice", `fn w() int { let a: int[3] := [1,2,3]
 let s := ref a[1..2]
 return s[0] + s[1] }
let X := w()`, "5"},
		{"floatconv", `let F: float := 1.5g + 2.0g
let X := F * 2.0g == 7.0g`, "true"},
		{"option", `fn o(b: bool) Option[int] { if b { return Some(2) }
 return None }
fn w() int { return match o(true) { Some(v) => v
 None => 0 } }
let X := w()`, "2"},
		{"try", `fn tt() Result[int, Fault] { let v := try mayfail(2)
 return Ok(v + 1) }
fn w() int { return match tt() { Ok(v) => v
 Err(_) => 0 } }
let X := w()`, "3"},
		{"bits", `let X := (1 << 4 | 3) & 0x1F ^ 1`, "18"},
		{"named", `let N: Id := Id(4)
let X := int(N)`, "4"},
		{"chars", `let CC := 'q'
let D: char[2] := ['x', 'y']
fn w(c: rune) bool { return c == 'q' }
let X := D[1] == 'y' && w(CC)`, "true"},
		{"runes", `fn w(t: string) int { let mut n := 0
 for r in t { if r == 0x42r { n += 10 } else { n += 1 } }
 return n }
let X := w("aBc")`, "12"},
		{"memo fn", `fn ap(f: fn(int) int) int { return f(2) }
fn fa(x: int) int { return x + 1 }
fn fc(x: int) int { return x * 9 }
let X := ap(fa) * 100 + ap(fc)`, "318"},
		{"ctor fields", `type Q struct { V: int, W: int }
impl Q { init(v: int) { self.V = v
 self.W = self.V + 1 } }
fn w() int { let q := new Q(3)
 return q.V * 10 + q.W }
let X := w()`, "34"},
		{"tern", `fn w(b: bool) int { if b { return 1 }
 return 2 }
let X := w(true)`, "1"},
		{"defer", `fn w() int { let mut n := 1
 defer { n += 1 }
 return n }
let X := w()`, "1"},
		{"nested", `let A: P[2] := [P{X:1,Y:2}, P{X:3,Y:4}]
let X := A[1].X`, "3"},
		{"tuple field", `let A := P{X:1,Y:2}
let X := A.Y`, "2"},
		{"assert", `fn w() int { assert 1 < 2, "x"
 return 1 }
let X := w()`, "1"},
		{"enumcmp", `let X := C.A == C.B`, "false"},
		{"iface view", `fn vv(s: ref Sh) int { return s.Sum() }
fn w() int { let p := P{X:1,Y:1}
 return vv(ref p) }
let X := w()`, "2"},
		{"infinite", `fn w() int { let mut i := 0
 for { i += 1
 if i == 3 { break } }
 return i }
let X := w()`, "3"},
		{"desc", `fn w() int { let mut t := 0
 for i in 5..1 step -2 { t = t * 10 + i }
 return t }
let X := w()`, "531"},
		{"index write", `fn w() int { let mut a: P[2] := [P{X:1,Y:2}, P{X:3,Y:4}]
 let mut i := 1
 let r := ref mut a[i]
 i = 0
 r.X = 9
 a[i].Y += 5
 return a[1].X * 10 + a[0].Y }
let X := w()`, "97"},
		{"for refmut", `fn w() int { let mut a: int[3] := [1,2,3]
 for ref mut v in a { *v += 1 }
 let mut t := 0
 for i, v in a { t += i * v }
 return t }
let X := w()`, "11"},
		{"refmut elem", `fn bump(p: ref mut int) void { *p += 7 }
fn w() int { let mut a: int[3] := [1,2,3]
 bump(ref mut a[2])
 return a[2] }
let X := w()`, "10"},
		{"len", `fn w(xs: ...int) uint { return xs.Len }
let X := w(1,2)`, "2"},
		{"minmax", `let X := int8.Max`, "127"},
		{"charcmp", `let X := 'a' < 'b'`, "true"},
		{"init", `type Q struct { V: int }
impl Q { init(v: int) { self.V = v * 2 } }
let A := new Q(3)
let X := A.V`, "6"},
		{"spreadstruct", `let B := P{X:1,Y:2}
let A := P{B...
 X: 5}
let X := A.X + A.Y`, "7"},
		{"arrayspread", `let A: int[4] := [0, [1,2]..., 3]
let X := A[2]`, "2"},
		{"capture", `fn ap(f: fn(int) int) int { return f(2) }
fn w(k: int) int { return ap(capture(k) fn(x: int) int { return x * k }) }
let X := w(5)`, "10"},
		{"memo of arrays", `type H struct { A: int[2] }
fn h(a: H) H { return a }
let One := h(H{A: [1, 2]})
let X := h(H{A: [3, 4]}).A[0]`, "3"},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := parser.New(lexer.New(cteFormsPrelude + test.source + "\n"))
			result := p.Parse()
			if result.HasErrors {
				t.Fatal(p.Errors())
			}
			analyzer := NewAnalyzer()
			if errs := analyzer.Analyze(result.Program); len(errs) != 0 {
				t.Fatal(errs)
			}
			for _, static := range analyzer.ResolvedStaticDeclarations() {
				if static.Name != "X" {
					continue
				}
				got := "no value"
				if static.Initializer.Integer != nil {
					got = static.Initializer.Integer.String()
				} else if static.Initializer.Bool != nil {
					got = map[bool]string{true: "true", false: "false"}[*static.Initializer.Bool]
				}
				if got != test.want {
					t.Errorf("X = %s, want %s", got, test.want)
				}
			}
		})
	}
}

// An operation that fails while a static is established is reported with its
// reason, and never becomes a value.
// Rules: rules/compiler/compile_time_evaluation.md — § 47.
func TestCompileTimeExecutionFailures(t *testing.T) {
	for _, test := range []conformanceCase{
		{"index", "fn w(i: int) int { let a: int[2] := [1, 2]\n return a[i] }\nlet X := w(5)", "index 5 is outside the 2 elements of a"},
		{"negative index", "fn w(i: int) int { let a: int[2] := [1, 2]\n return a[i] }\nlet X := w(-1)", "index -1 is outside the 2 elements of a"},
		{"index write", "fn w(i: int) int { let mut a: int[2] := [1, 2]\n a[i] = 3\n return a[0] }\nlet X := w(2)", "index 2 is outside the 2 elements"},
		{"slice", "fn w(i: int) uint { let a: int[2] := [1, 2]\n let s := ref a[0..i]\n return s.Len }\nlet X := w(4)", "is outside the 2 elements of a"},
		{"zero step", "fn w(i: int) int { let mut n := 0\n for k in 1..3 step i { n += k }\n return n }\nlet X := w(0)", "step must be a non-zero integer"},
		{"endless loop", "fn w() int { let mut n := 0\n for { n = 1 - n } }\nlet X := w()", "budget"},
	} {
		t.Run(test.name, func(t *testing.T) { checkConformance(t, "", []conformanceCase{test}) })
	}
}
