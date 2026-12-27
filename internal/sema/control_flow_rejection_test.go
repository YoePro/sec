package sema

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// controlFlowPrelude declares the types every program of the matrix uses.
const controlFlowPrelude = `module main

type Handle struct { id: int, }
impl Handle { free { Note(self.id) } }
type Color enum { Red, Green, Blue, }
type Alias enum { A = 1, B = 1, C = 2, }
type Bits enum bit[2] { X, Y, }
type Shp union { One(Handle), Num(int), Two { a: Handle, n: int }, Nil, }
fn Note(n: int) void { discard n }
fn Make(id: int) Handle { return Handle{ id: id } }
fn Take(->h: Handle) int { return h.id }
fn Cond(n: int) bool { return n > 1 }

type Fail union error { Bad, }
`

// TestControlFlowRejections keeps every form the control-flow rulebooks forbid
// at its own diagnostic: each program is valid but for the one form it names.
// Rules: rules/control-flow/flowcontrol_switch.md — §§ 6-34;
// rules/control-flow/flowcontrol_match.md — §§ 3-24;
// rules/control-flow/flowcontrol_for.md — §§ 5-42.
func TestControlFlowRejections(t *testing.T) {
	for _, test := range []struct{ name, source, want string }{
		{"switch nonbool", `fn main() int { let n := 1
 switch { case n: return 1 }
 return 0 }`, `must be bool`},
		{"switch dup", `fn F(n: int) int { switch n { case 1: return 1
 case 1: return 2 }
 return 0 }
fn main() int { return F(1) }`, `duplicate switch case value 1`},
		{"switch overlap", `fn F(n: int) int { switch n { case 1..5: return 1
 case 3..9: return 2 }
 return 0 }
fn main() int { return F(1) }`, `overlaps previous case`},
		{"switch valcovered", `fn F(n: int) int { switch n { case 1..5: return 1
 case 3: return 2 }
 return 0 }
fn main() int { return F(1) }`, `already covered by previous case`},
		{"switch relcovered", `fn F(n: int) int { switch n { case < 9: return 1
 case < 3: return 2 }
 return 0 }
fn main() int { return F(1) }`, `previous case already covers`},
		{"switch default2", `fn F(n: int) int { switch n { default: return 1
 case 3: return 2 }
 return 0 }
fn main() int { return F(1) }`, `default must be the final`},
		{"switch ft_notlast", `fn F(n: int) int { let mut x := 0
 switch n { case 1: fallthrough
 x = 2
 case 3: x = 3 }
 return x }
fn main() int { return F(1) }`, `fallthrough must be the final statement`},
		{"switch ft_final", `fn F(n: int) int { let mut x := 0
 switch n { case 1: x = 1
 case 3: x = 3
 fallthrough }
 return x }
fn main() int { return F(1) }`, `not allowed in the final switch case`},
		{"switch ft_default", `fn F(n: int) int { let mut x := 0
 switch n { case 1: x = 1
 default: x = 3
 fallthrough }
 return x }
fn main() int { return F(1) }`, `not allowed in the final switch case`},
		{"switch ft_nested", `fn F(n: int) int { let mut x := 0
 switch n { case 1: if x == 0 { fallthrough }
 case 3: x = 3 }
 return x }
fn main() int { return F(1) }`, `only valid directly inside a switch case`},
		{"switch pattern", `fn F(n: Option[int]) int { switch n { case Some(v): return v }
 return 0 }
fn main() int { return F(Some(1)) }`, `does not support pattern binding`},
		{"switch guard", `fn F(n: int) int { switch n { case 1 where n > 0: return 1 }
 return 0 }
fn main() int { return F(1) }`, `switch case guards are not part`},
		{"switch value", `fn main() int { let n := 1
 let x := switch n { case 1: 2
 default: 3 }
 return x }`, `does not produce a value`},
		{"switch break", `fn main() int { let n := 1
 switch n { case 1: break }
 return 0 }`, `break is only valid inside a loop`},
		{"switch continue", `fn main() int { let n := 1
 switch n { case 1: continue }
 return 0 }`, `continue is only valid inside a loop`},
		{"switch scope", `fn F(n: int) int { switch n { case 1: let y := 1
 Note(y)
 fallthrough
 case 2: return y }
 return 0 }
fn main() int { return F(1) }`, `undefined variable y`},
		{"switch alias", `fn F(n: Alias) int { switch n { case Alias.A: return 1
 case Alias.B: return 2
 default: return 3 } }
fn main() int { return F(Alias.A) }`, `duplicate switch case enum underlying value`},
		{"switch open", `fn F(n: Bits) int { switch n { case Bits.X: return 1
 case Bits.Y: return 2 } }
fn main() int { return F(Bits.X) }`, `must return int`},
		{"switch ft_moved", `fn F(n: int) int { let h := Make(1)
 switch n { case 1: discard Take(<-h)
 fallthrough
 case 2: return h.id }
 return 0 }
fn main() int { return F(1) }`, `may no longer be available`},
		{"match empty", `fn F(n: Shp) int { match n { }
 return 0 }
fn main() int { return F(Shp.Nil) }`, `requires at least one branch`},
		{"match bool", `fn F(n: bool) int { match n { true => { return 1 } false => { return 0 } } }
fn main() int { return F(true) }`, `boolean match patterns are not part`},
		{"match literal", `fn F(n: int) int { match n { 1 => { return 1 } _ => { return 0 } } }
fn main() int { return F(1) }`, `literal and range match patterns are not part`},
		{"match range", `fn F(n: int) int { match n { 1..3 => { return 1 } _ => { return 0 } } }
fn main() int { return F(1) }`, `literal and range match patterns are not part`},
		{"match guard_only", `fn F(s: Shp) int { match s { Num(v) where v > 1 => { return v } One(h) => { return h.id } Two { n } => { return n } Nil => { return 0 } } }
fn main() int { return F(Shp.Nil) }`, `non-exhaustive match`},
		{"match alias", `fn F(n: Alias) int { match n { A => { return 1 } B => { return 2 } C => { return 3 } } }
fn main() int { return F(Alias.A) }`, `already covered by A`},
		{"match open", `fn F(n: Bits) int { match n { X => { return 1 } Y => { return 2 } } }
fn main() int { return F(Bits.X) }`, `non-exhaustive match for open bit-backed enum`},
		{"match noerr", `fn G() Result[int, Fail] { return Ok(1) }
fn main() int { match G() { Ok(v) => { return v } } }`, `missing Err`},
		{"match parens", `fn F(n: Shp) int { match n { Nil() => { return 1 } _ => { return 0 } } }
fn main() int { return F(Shp.Nil) }`, `cannot use empty payload parentheses`},
		{"match shared_move", `fn F(n: ref Shp) int { match n { One(h) => { return Take(<-h) } _ => { return 0 } } }
fn main() int { let s := Shp.Nil
 return F(ref s) }`, `out of a borrowed match subject`},
		{"match mut_move", `fn F(n: ref mut Shp) int { match n { One(h) => { return Take(<-h) } _ => { return 0 } } }
fn main() int { let mut s := Shp.Nil
 return F(ref mut s) }`, `out of a borrowed match subject`},
		{"match refmut_auth", `fn F(n: ref Shp) int { match n { One(ref mut h) => { h.id = 1
 return 1 } _ => { return 0 } } }
fn main() int { let s := Shp.Nil
 return F(ref s) }`, `cannot create mutable reference`},
		{"match field_value", `fn F(n: Shp) int { match n { Two { a: h } => { return h.id } _ => { return 0 } } }
fn main() int { return F(Shp.Nil) }`, `is move-only`},
		{"match guard_consume", `fn F(n: Shp) int { match n { One(h) where Take(<-h) > 1 => { return 1 } _ => { return 0 } } }
fn main() int { return F(Shp.Nil) }`, `guard must not consume h`},
		{"match after_move", `fn F(n: int) int { let s := Shp.One(Make(n))
 match s { One(h) => { Note(h.id) } _ => { } }
 match s { One(h) => { return h.id } _ => { return 0 } } }
fn main() int { return F(1) }`, `may no longer be available`},
		{"match dup", `fn F(n: Shp) int { match n { Nil => { return 1 } Nil => { return 2 } _ => { return 0 } } }
fn main() int { return F(Shp.Nil) }`, `duplicate match arm`},
		{"match after_all", `fn F(n: Shp) int { match n { _ => { return 1 } Nil => { return 2 } } }
fn main() int { return F(Shp.Nil) }`, `unreachable match arm`},
		{"match guard_after", `fn F(n: Shp) int { match n { Num(_) => { return 1 } Num(v) where v > 1 => { return 2 } _ => { return 0 } } }
fn main() int { return F(Shp.Nil) }`, `unreachable match arm`},
		{"match alternatives", `fn F(n: Shp) int { match n { Nil | Num(_) => { return 1 } _ => { return 0 } } }
fn main() int { return F(Shp.Nil) }`, `expected '=>' after match pattern`},
		{"match nested", `fn F(n: Option[Option[int]]) int { match n { Some(Some(v)) => { return v } _ => { return 0 } } }
fn main() int { return F(None) }`, `nested match patterns are not part`},
		{"match struct", `fn main() int { let h := Make(1)
 match h { Handle { id } => { return id } } }`, `requires a union subject`},
		{"match void_block", `fn F(n: Shp) int { let x := match n { Nil => { Note(1) } _ => 0 }
 return x }
fn main() int { return F(Shp.Nil) }`, `final expression is void`},
		{"match mustuse", `fn G() Result[int, Fail] { return Ok(1) }
fn F(n: Shp) void { match n { Nil => G()
 _ => { } } }
fn main() int { F(Shp.Nil)
 return 0 }`, `must be handled explicitly`},
		{"match scope", `fn F(n: Shp) int { let mut k: int := 0
 match n { Num(ref v) => { k = 1 } _ => { } }
 return *v + k }
fn main() int { return F(Shp.Nil) }`, `undefined variable v`},
		{"for moveonly", `fn main() int { let a: Handle[2] := [Make(1), Make(2)]
 for h in a { Note(h.id) }
 return 0 }`, `not implicitly copyable`},
		{"for refmut_auth", `fn main() int { let a: int[2] := [1, 2]
 for ref mut h in a { *h = 1 }
 return 0 }`, `requires a mutable iterable source`},
		{"for struct_mut", `fn main() int { let mut a: int[] := []
 discard a.Append(1)
 for ref h in a { discard a.Append(*h) }
 return 0 }`, `while the enclosing for loop iterates`},
		{"for ref_index", `fn main() int { let a: int[2] := [1, 2]
 for ref i, h in a { Note(h) }
 return 0 }`, `not an element reference`},
		{"for arrow", `fn main() int { let a: int[2] := [1, 2]
 for ->h in a { Note(h) }
 return 0 }`, `consuming for iteration is not part`},
		{"for move", `fn main() int { let a: int[2] := [1, 2]
 for h in move a { Note(h) }
 return 0 }`, `consuming for iteration is not part`},
		{"for wrongstep", `fn main() int { for i in 1..5 step -1 { Note(i) }
 return 0 }`, `step must be positive`},
		{"for zerostep", `fn main() int { for i in 1..5 step 0 { Note(i) }
 return 0 }`, `must not be zero`},
		{"for float", `fn main() int { for i in 1.0..5.0 { Note(1)
 discard i }
 return 0 }`, `requires an explicit step`},
		{"for decimal", `fn main() int { let a: decimal := 1.0
 let b: decimal := 2.0
 for i in a..b { Note(1)
 discard i }
 return 0 }`, `requires an explicit step`},
		{"for open", `fn main() int { for i in 1.. { Note(i) }
 return 0 }`, `must be finite`},
		{"for strref", `fn main() int { let s := "ab"
 for ref c in s { Note(1)
 discard c }
 return 0 }`, `ref rune bindings are not provided`},
		{"for strmut", `fn main() int { let mut s := "ab"
 for ref mut c in s { Note(1)
 discard c }
 return 0 }`, `ref mut rune bindings are not provided`},
		{"for nonext", `type C struct { n: int, }
impl C { fn Next() Option[int] { return None } }
fn main() int { let mut c := C{ n: 1 }
 for x in c { Note(x) }
 return 0 }`, `iterable`},
	} {
		t.Run(test.name, func(t *testing.T) {
			var reported []string
			p := parser.New(lexer.NewWithFile(controlFlowPrelude+test.source, "main.sec"))
			program := p.ParseProgram()
			for _, err := range p.Errors() {
				reported = append(reported, err)
			}
			if len(reported) == 0 {
				analyzer := NewAnalyzer()
				for _, err := range analyzer.Analyze(program) {
					reported = append(reported, err.Error())
				}
			}
			if !strings.Contains(strings.Join(reported, "\n"), test.want) {
				t.Fatalf("want %q, got %v", test.want, reported)
			}
		})
	}
}
