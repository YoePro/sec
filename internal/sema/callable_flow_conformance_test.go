package sema

import (
	"fmt"
	"strings"
	"testing"
)

// A call through a function value reaches exactly the bodies the value can
// hold: with only Safe among them the caller keeps @noPanic, with Risky among
// them it does not. A callee the caller supplies stays open.
// Rules: rules/analysis/closure_analysis.md — §§ 18-19, 23-34, 38-43, 82-83, 85;
// rules/errors/panic.md — § 21.
func TestCallableFlowConformance(t *testing.T) {
	prelude := `module main
type Ops struct { A: fn(int) int, B: fn(int) int }
type U union { F(fn(int) int), E }
fn Pass2(f: fn(int) int) fn(int) int { return Pass(f) }
fn Safe(v: int) int { return v }
fn Also(v: int) int { let c := v
 return c }
fn Risky(v: int) int { assert v > 3
 return v }
fn Pass(f: fn(int) int) fn(int) int { return f }
fn Choose(c: bool, f: fn(int) int, g: fn(int) int) fn(int) int { if c { return f }
 return g }
fn Loop(f: fn(int) int, n: int) fn(int) int { if n < 1 { return f }
 return Loop(f, 3) }
fn Call(f: fn(int) int, v: int) int { return f(v) }
fn GPass[T](f: T) T { return f }
fn MakeOps(f: fn(int) int) Ops { return Ops { A: f, B: Also } }
fn Some2(f: fn(int) int, c: bool) Option[fn(int) int] { if c { return None }
 return Some(f) }
impl Ops {
    fn Set(f: fn(int) int) void { self.A = f }
    property First: fn(int) int { get { return self.A } set value { self.A = value } }
}
fn Replace(o: ref mut Ops) void { o.A = Risky }
fn Hold(o: Ops) fn(int) int { return o.A }
fn Wrap(f: fn(int) int) fn(int) int { return capture(f) fn(x: int) int { return f(x) } }
enum Bad error { X }
fn Try(f: fn(int) int, c: bool) Result[fn(int) int, Bad] { if c { return Err(Bad.X) }
 return Ok(f) }
fn Ping(f: fn(int) int, g: fn(int) int, n: int) fn(int) int { if n < 1 { return f }
 return Pong(g, f, 3) }
fn Pong(f: fn(int) int, g: fn(int) int, n: int) fn(int) int { discard n
 return Ping(f, g, 0) }
`
	bodies := [][2]string{
		{"exact", "let f := @\n return f(v)"},
		{"lambda", "let f := fn(x: int) int { return @(x) }\n return f(v)"},
		{"captured", "let g := @\n let f := capture(g) fn(x: int) int { return g(x) }\n return f(v)"},
		{"field", "let o := Ops { A: @, B: Safe }\n return o.A(v)"},
		{"other field", "let o := Ops { A: Risky, B: @ }\n return o.B(v)"},
		{"element", "let a := [Risky, @]\n let h := a[1]\n return h(v)"},
		{"dynamic element", "let a := [Safe, @]\n if v < 0 || v > 1 { return 0 }\n let h := a[v]\n return h(v)"},
		{"option", "let o := Some(@)\n if o is Some(f) { return f(v) }\n return 0"},
		{"union", "let o := U.F(@)\n match o { F(f) => { return f(v) }\n _ => { return 0 } }"},
		{"pass", "let f := Pass(@)\n return f(v)"},
		{"pass2", "let f := Pass2(@)\n return f(v)"},
		{"choose", "let f := Choose(v > 1, Safe, @)\n return f(v)"},
		{"loopret", "let f := Loop(@, 3)\n return f(v)"},
		{"generic", "let f := GPass(@)\n return f(v)"},
		{"direct pass", "return Pass(@)(v)"},
		{"aggregate return", "let o := MakeOps(@)\n return o.A(v)"},
		{"aggregate direct", "return MakeOps(@).A(v)"},
		{"aggregate argument", "return Hold(Ops { A: @, B: Risky })(v)"},
		{"option return", "if Some2(@, v > 1) is Some(f) { return f(v) }\n return 0"},
		{"option return let", "let o := Some2(@, v > 1)\n if o is Some(f) { return f(v) }\n return 0"},
		{"option return match", "match Some2(@, v > 1) { Some(f) => { return f(v) }\n None => { return 0 } }"},
		{"try handler", "let f := try Try(@, v > 1) { Err(_) => Safe }\n return f(v)"},
		{"try handler value", "let f := try Try(Safe, v > 1) { Err(_) => @ }\n return f(v)"},
		{"mutual", "let f := Ping(Safe, @, v)\n return f(v)"},
		{"loop fixed point", "let mut f: fn(int) int := Safe\n let mut i := 0\n let mut s := 0\n while i < 3 { s = f(v)\n f = @\n i = 3 }\n return s"},
		{"loop after", "let mut f: fn(int) int := Safe\n let mut i := 0\n while i < 3 { f = @\n i = 3 }\n return f(v)"},
		{"loop through call", "let mut f: fn(int) int := Safe\n let mut g: fn(int) int := @\n let mut i := 0\n let mut s := 0\n while i < 3 { s = f(v)\n f = g\n g = Pass(f)\n i = 3 }\n return s"},
		{"for fns", "for f in [Safe, @] { discard f(v) }\n return 0"},
		{"match value", "let w := Some2(Safe, v > 1)\n let f := match w { Some(h) => h\n None => @ }\n return f(v)"},
		{"field assign", "let mut o := Ops { A: Safe, B: Safe }\n o.A = @\n return o.A(v)"},
		{"other field assign", "let mut o := Ops { A: Safe, B: Safe }\n o.A = Risky\n o.B = @\n return o.B(v)"},
		{"field assign in branch", "let mut o := Ops { A: Safe, B: Safe }\n if v > 1 { o.A = @ }\n return o.A(v)"},
		{"whole assign", "let mut o := Ops { A: Risky, B: Risky }\n o = Ops { A: @, B: Safe }\n return o.A(v)"},
		{"aggregate copy", "let o := Ops { A: @, B: Safe }\n let p := o\n return p.A(v)"},
		{"captured aggregate", "let o := Ops { A: @, B: Safe }\n let f := capture(o) fn(x: int) int { return o.A(x) }\n return f(v)"},
		{"captured flow", "let g := Pass(@)\n let f := capture(g) fn(x: int) int { return g(x) }\n return f(v)"},
		{"defer", "let mut f: fn(int) int := Safe\n defer { discard f(v) }\n f = @\n return 0"},
		{"both branches", "let mut f: fn(int) int := Risky\n if v > 1 { f = @ } else { f = Also }\n return f(v)"},
		{"both branches flow", "let mut f: fn(int) int := Risky\n if v > 1 { f = Pass(@) } else { f = Also }\n return f(v)"},
		{"exiting branch", "let mut f: fn(int) int := @\n if v > 1 { f = Risky\n return 0 }\n return f(v)"},
		{"nested branches", "let mut f: fn(int) int := Risky\n if v > 1 { if v > 2 { f = @ } else { f = Safe } } else { f = Also }\n return f(v)"},
		{"branch in match", "let mut f: fn(int) int := Safe\n match Some2(Safe, v > 1) { Some(h) => { discard h\n if v > 2 { f = @ } else { f = Also } }\n None => { } }\n return f(v)"},
		{"replaced after branch", "let mut f: fn(int) int := Safe\n if v > 1 { f = Risky }\n f = @\n return f(v)"},
		{"assigned after defer", "let mut f: fn(int) int := Safe\n defer { discard f(v) }\n if v > 1 { f = @ } else { f = Safe }\n return 0"},
		{"loop branch", "let mut f: fn(int) int := Safe\n let mut s := 0\n let mut i := 0\n while i < 3 { s = f(v)\n if v > 1 { f = @ } else { f = Also }\n i = 3 }\n return s"},
	}
	probe := func(body string) []string {
		var messages []string
		for _, err := range analyzeSourceRaw(t, prelude+"@noPanic\nfn Probe(v: int) int {\n"+body+"\n}\n") {
			messages = append(messages, err.Message)
		}
		return messages
	}
	for _, body := range bodies {
		t.Run(body[0], func(t *testing.T) {
			t.Parallel()
			if messages := probe(strings.ReplaceAll(body[1], "@", "Safe")); len(messages) != 0 {
				t.Errorf("only safe bodies: %v", messages)
			}
			if messages := probe(strings.ReplaceAll(body[1], "@", "Risky")); len(messages) != 1 || !strings.Contains(messages[0], "-> Risky") {
				t.Errorf("want the assertion in Risky, got %v", messages)
			}
		})
	}
	for name, body := range map[string]string{
		"argument":           "return Call(Safe, v)",
		"captured parameter": "let f := Wrap(Safe)\n return f(v)",
		"dynamic array":      "let mut l: (fn(int) int)[]\n discard l.Append(Safe)\n for f in l { discard f(v) }\n return 0",
		"method may store":   "let mut o := Ops { A: Safe, B: Safe }\n o.Set(Risky)\n return o.A(v)",
		"setter stores":      "let mut o := Ops { A: Safe, B: Safe }\n o.First = Risky\n return o.A(v)",
		"mutable borrow":     "let mut o := Ops { A: Safe, B: Safe }\n Replace(ref mut o)\n return o.A(v)",
		"implicit borrow":    "let mut o := Ops { A: Safe, B: Safe }\n Replace(o)\n return o.A(v)",
		"closure stores":     "let mut o := Ops { A: Safe, B: Safe }\n let mut c := capture(ref mut o) fn() void { o.A = Risky }\n c()\n return o.A(v)",
	} {
		t.Run("open "+name, func(t *testing.T) {
			t.Parallel()
			if messages := probe(body); len(messages) == 0 || !strings.Contains(strings.Join(messages, "\n"), "unknown-callee") {
				t.Errorf("want an unknown callee, got %v", messages)
			}
		})
	}
	// More alternatives than one position keeps widen to the open contract.
	var many strings.Builder
	many.WriteString("let mut f: fn(int) int := Safe\n")
	for index := range callableFlowLimit + 1 {
		fmt.Fprintf(&many, "if v == %d { f = Pass(fn(x: int) int { return x }) }\n", index)
	}
	t.Run("widened", func(t *testing.T) {
		if messages := probe(many.String() + "return f(v)"); len(messages) != 1 || !strings.Contains(messages[0], "unknown-callee") {
			t.Errorf("want an unknown callee, got %v", messages)
		}
	})
}

// The functions of a program may be declared in any order.
// Rules: rules/analysis/closure_analysis.md — §§ 38(4), 40, 83, 85.
func TestCallableFlowIgnoresDeclarationOrder(t *testing.T) {
	functions := []string{
		"fn Safe(v: int) int { return v }",
		"fn Pass(f: fn(int) int) fn(int) int { return f }",
		"fn First(f: fn(int) int, n: int) fn(int) int { if n < 1 { return Pass(f) }\n return Second(f, 0) }",
		"fn Second(f: fn(int) int, n: int) fn(int) int { return First(f, n) }",
		"fn Make() fn(int) int { return fn(x: int) int { return x } }",
		"@noPanic\nfn Probe(v: int) int { let f := Second(Make(), 1)\n return f(v) }",
	}
	for shift := range functions {
		source := "module main\n"
		for index := range functions {
			source += functions[(index+shift)%len(functions)] + "\n"
		}
		if errors := analyzeSourceRaw(t, source); len(errors) != 0 {
			t.Errorf("order %d: %v", shift, errors)
		}
		reversed := "module main\n"
		for index := range functions {
			reversed += functions[(len(functions)-1-index+shift)%len(functions)] + "\n"
		}
		if errors := analyzeSourceRaw(t, reversed); len(errors) != 0 {
			t.Errorf("reversed order %d: %v", shift, errors)
		}
	}
}
