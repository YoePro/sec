package sema

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestFrameEnvironments checks which closures cannot be reached after the
// scope that makes them. Every body makes one closure over a and b, or one
// that changes n.
// Rules: rules/declarations/lambda-functions.md — §§ 24-25, 27;
// rules/memory/lifetime_analysis.md — § 28.
func TestFrameEnvironments(t *testing.T) {
	prelude := `module main
type Holder struct { f: fn(int) int }
fn Zero(v: int) int { return v }
fn Use(f: fn(int) int) int { return f(1) }
fn Pass(f: fn(int) int) int { return Use(f) }
fn Keep(h: ref mut Holder, f: fn(int) int) void { h.f = f }
fn Same(f: fn(int) int) fn(int) int { return f }
fn One(f: mut fn(int) int) int { return f(1) }
fn OneOn(-> f: mut fn(int) int) int { return One(<-f) }
fn Copies(f: mut fn(int) int) int {
    let mut g := f
    return g(1) + f(1)
}
fn CopiesLater(-> f: mut fn(int) int) int { return Copies(<-f) }
interface Runner { fn Run(f: fn(int) int) int }
fn Body(a: int, b: int, h: ref mut Holder, r: ref Runner) int {
    let mut n := a + b
    discard h.f(n) + r.Run(Zero)
    n += 1
`
	const line = "capture(a, b) fn(v: int) int { return a * v + b }"
	const state = "capture(n) fn(v: int) int {\n n += v\n return n }"
	for name, test := range map[string]struct {
		body  string
		stays bool
	}{
		"argument":                {"return Use(" + line + ")", true},
		"passed on":               {"return Pass(" + line + ")", true},
		"bound and called":        {"let f := " + line + "\n return f(1) + Use(f)", true},
		"copied to a local":       {"let f := " + line + "\n let g := f\n return g(1)", true},
		"in a loop":               {"let mut s := 0\n for _ in 0..2 { let f := " + line + "\n s += f(1) }\n return s", true},
		"made in a defer":         {"defer { let f := " + line + "\n discard f(1) }\n return 0", true},
		"used by a defer":         {"let f := " + line + "\n defer { discard f(1) }\n return 0", false},
		"kept by a callee":        {"Keep(ref mut h, " + line + ")\n return 0", false},
		"returned by a callee":    {"let g := Same(" + line + ")\n return g(1)", false},
		"put in a struct":         {"let k := Holder { f: " + line + " }\n return k.f(1)", false},
		"captured":                {"let f := " + line + "\n let g := capture(f) fn(v: int) int { return f(v) }\n return g(1)", false},
		"assigned":                {"let mut g: fn(int) int := Zero\n for _ in 0..1 { let f := " + line + "\n g = f }\n return g(1)", false},
		"unknown callee":          {"return r.Run(" + line + ")", false},
		"copied and assigned":     {"let mut g: fn(int) int := Zero\n let f := " + line + "\n let k := f\n g = k\n return g(1)", false},
		"state called":            {"let mut f := " + state + "\n return f(1) + f(1)", true},
		"state handed over":       {"let mut f := " + state + "\n return OneOn(<-f)", true},
		"state as argument":       {"return One(" + state + ")", true},
		"state copied by callee":  {"return Copies(" + state + ")", false},
		"state copied further on": {"return CopiesLater(" + state + ")", false},
	} {
		t.Run(name, func(t *testing.T) {
			parsed := parser.New(lexer.NewWithFile(prelude+"    "+test.body+"\n}\nfn main() int { return 0 }\n", "frames.sec")).Parse()
			if parsed.HasErrors {
				t.Fatal(parsed.Diagnostics)
			}
			analyzer := NewAnalyzer()
			if errors := analyzer.Analyze(parsed.Program); len(errors) != 0 {
				t.Fatal(errors)
			}
			checked := 0
			for _, statement := range parsed.Program.Statements {
				function, ok := statement.(*ast.FunctionDeclaration)
				if !ok || function.Name.Value != "Body" {
					continue
				}
				for lambda, stays := range analyzer.FrameEnvironments(function.Body) {
					if len(lambda.Captures) == 1 && lambda.Captures[0].Name.Value == "f" {
						continue
					}
					checked++
					if stays != test.stays {
						t.Errorf("stays in the frame: %t, want %t", stays, test.stays)
					}
				}
			}
			if checked != 1 {
				t.Fatalf("%d closures checked", checked)
			}
		})
	}
}
