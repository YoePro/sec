package sema

import (
	"slices"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

const callableCopyabilityPrelude = `module main

@noCopy
type Action mut fn() int

@noCopy
type Shared fn() int

@noCopy
type Once -> fn() int

@noCopy
@noPanic
type Calm fn() int

type Plain mut fn() int

type Hold[T] struct { V: T }

type Field struct { F: mut fn() int }

type Box struct { A: Action }

type Visit[T] fn(ref T) void

enum Kind { A, B }

fn One() int { return 1 }
fn Show(x: ref int) void { discard x }
fn Run(f: mut fn() int) int { let mut own := f
    return own() }
fn Take(-> f: Action) int { let mut own :<- f
    return own() }
fn Spend(-> f: -> fn() int) int { return f() }
fn Execute(f: ref mut Action) int { return f() }
fn Look[T](x: ref T, f: Visit[T]) void { f(x) }
fn Id[T](-> v: T) T { return <-v }

`

const (
	borrowingClosure = "capture(ref mut n) fn() int { *n += 1\n return *n }"
	copyErased       = "the value may not be copied"
)

// callableCopyabilityErrors analyzes body twice with one analyzer, so that no
// answer depends on what an earlier analysis left behind.
func callableCopyabilityErrors(t *testing.T, body string) []Error {
	t.Helper()
	source := callableCopyabilityPrelude + body
	analyzer, first := analyzeSourceWithAnalyzerRaw(t, source)
	first = slices.Clone(first)
	second := analyzer.Analyze(parser.New(lexer.New(source)).ParseProgram())
	if len(first) != len(second) {
		t.Fatalf("analyses differ: %v and %v", first, second)
	}
	return second
}

// TestCallableCopyabilityAccepted covers T01-T03, T05, T07 and T09 of MD-127.
// Rules: rules/declarations/lambda-functions.md — §§ 8, 10-11, 26-28, 48;
// rules/memory/copy_move.md — §§ 4.7, 10.5, 12.1; rules/types/types.md — § 22.5.
func TestCallableCopyabilityAccepted(t *testing.T) {
	for name, body := range map[string]string{
		"T01 named function in a plain type": "fn main() int { let f: mut fn() int := One\n let mut g := f\n let mut h := f\n return g() + h() }",
		"T01 lambda without captures":        "fn main() int { let f: fn() int := fn() int { return 2 }\n let g := f\n return f() + g() }",
		"T02 copied capture":                 "fn main() int { let n := 1\n let f: fn() int := capture(n) fn() int { return n }\n let g := f\n return f() + g() }",
		"T02 own state":                      "fn main() int { let mut n := 1\n let f: mut fn() int := capture(n) fn() int { n += 1\n return n }\n let mut g := f\n return g() }",
		"T03 moved and called again":         "fn main() int { let mut n := 0\n let mut f := " + borrowingClosure + "\n discard f()\n let mut g :<- f\n return g() + g() }",
		"T05 converted and called":           "fn main() int { let mut n := 0\n let f := " + borrowingClosure + "\n let mut a := Action(<-f)\n discard a()\n return a() + Execute(ref mut a) }",
		"T05 called through a reference":     "fn Two(f: ref mut Action) int { return Execute(f) + f() }\nfn main() int { let mut a := Action(One)\n return Two(ref mut a) }",
		"T05 shared callable through ref":    "fn Peek(f: ref Shared) int { return f() }\nfn main() int { let a := Shared(One)\n return Peek(ref a) + a() }",
		"T07 return, field and move":         "fn Make() Action { return Action(One) }\nfn main() int { let a := Make()\n let b := Box { A: <-a }\n let mut c :<- b\n return c.A() + Take(<-c.A) }",
		"T07 Option payload":                 "fn Make() Option[Action] { return Some(Action(One)) }\nfn main() int { match Make() { Some(f) => { return Take(<-f) }\n None => { return 0 } } }",
		"T09 consuming parameter":            "fn main() int { let mut n := 0\n return Spend(" + borrowingClosure + ") }",
		"T09 named consuming type":           "fn main() int { let mut n := 0\n let f := Once(" + borrowingClosure + ")\n return f() }",
		"T09 stronger named type":            "fn main() int { let a := Action(One)\n let o := Once(<-a)\n return o() }",
		"generic argument keeps the closure": "fn main() int { let mut n := 0\n let f := " + borrowingClosure + "\n let mut g := Id(<-f)\n return g() }",
		"generic container":                  "fn main() int { let mut h := Hold[Action]{ V: Action(One) }\n let mut k :<- h\n return k.V() }",
		"generic named function type":        "fn main() int { let n := 1\n Look(ref n, Visit[int](Show))\n Look[int](ref n, Visit[int](Show))\n return 0 }",
		"match of two named values":          "fn Go(k: Kind) int { let mut n := 0\n let mut f := match k {\n Kind.A => Action(" + borrowingClosure + ")\n Kind.B => Action(One)\n }\n return f() }\nfn main() int { return Go(Kind.A) }",
	} {
		t.Run(name, func(t *testing.T) {
			if errors := callableCopyabilityErrors(t, body); len(errors) != 0 {
				t.Fatalf("rejected: %v", errors)
			}
		})
	}
}

// TestCallableCopyabilityRejected covers T03-T08 and T10 of MD-127: no way
// into a copyable type drops a copy restriction, and a named conversion hides
// neither a borrow nor a missing guarantee.
// Rules: rules/declarations/lambda-functions.md — §§ 23-24, 26-27, 48;
// rules/memory/copy_move.md — §§ 3, 4.7, 10.5, 12.1;
// rules/memory/lifetime_analysis.md — §§ 14, 28; rules/foundations/attributes.md — §§ 50-53, 68(8).
func TestCallableCopyabilityRejected(t *testing.T) {
	local := "let mut n := 0\n let f := " + borrowingClosure + "\n "
	for name, test := range map[string]struct{ body, want string }{
		"T03 ordinary copy":             {"fn main() int { " + local + "let g := f\n return 0 }", "cannot copy move-only value f"},
		"T04 binding":                   {"fn main() int { let mut n := 0\n let f: mut fn() int := " + borrowingClosure + "\n return 0 }", copyErased},
		"T04 argument":                  {"fn main() int { let mut n := 0\n return Run(" + borrowingClosure + ") }", copyErased},
		"T04 moved argument":            {"fn Eat(-> f: mut fn() int) void { discard f }\nfn main() int { " + local + "Eat(<-f)\n return 0 }", copyErased},
		"T04 field":                     {"fn main() int { let mut n := 0\n let b := Field { F: " + borrowingClosure + " }\n return 0 }", copyErased},
		"T04 return":                    {"fn Make(-> a: Shared) fn() int { return capture(<-a) fn() int { return a() } }\nfn main() int { return 0 }", copyErased},
		"T04 assignment":                {"fn main() int { let mut n := 0\n let mut f: mut fn() int := One\n f = " + borrowingClosure + "\n return f() }", copyErased},
		"T04 conversion":                {"fn main() int { let mut n := 0\n let p := Plain(" + borrowingClosure + ")\n return 0 }", copyErased},
		"T04 Option payload":            {"fn main() int { let mut n := 0\n let o: Option[mut fn() int] := Some(" + borrowingClosure + ")\n return 0 }", copyErased},
		"T04 generic argument":          {"fn main() int { let mut n := 0\n let h := Hold[mut fn() int]{ V: " + borrowingClosure + " }\n return 0 }", copyErased},
		"T04 array element":             {"fn main() int { let mut n := 0\n let xs: Plain[1] := [" + borrowingClosure + "]\n return 0 }", copyErased},
		"T04 match, closure first":      {"fn Go(k: Kind) void { let mut n := 0\n let f := match k {\n Kind.A => " + borrowingClosure + "\n Kind.B => One\n }\n let g := f }\nfn main() int { return 0 }", "cannot copy move-only value f"},
		"T04 match, closure last":       {"fn Go(k: Kind) void { let mut n := 0\n let f := match k {\n Kind.B => One\n Kind.A => " + borrowingClosure + "\n }\n let g := f }\nfn main() int { return 0 }", "cannot copy move-only value f"},
		"T05 source is gone":            {"fn main() int { let mut n := 0\n let mut f := " + borrowingClosure + "\n let a := Action(<-f)\n discard a\n return f() }", "use of moved value f"},
		"T05 move must be marked":       {"fn main() int { " + local + "let a := Action(f)\n return 0 }", "cannot copy move-only value f; use explicit move syntax <-"},
		"T05 shared reference":          {"fn Peek(f: ref Action) int { return f() }\nfn main() int { return 0 }", "requires mutable access"},
		"T05 reference to consuming":    {"fn Peek(f: ref mut Once) int { return f() }\nfn main() int { return 0 }", "a reference cannot be consumed"},
		"T06 copy":                      {"fn main() int { let a := Action(One)\n let b := a\n return 0 }", "explicitly forbids implicit copy through @noCopy"},
		"T06 to a plain named type":     {"fn main() int { let a := Action(One)\n let p := Plain(<-a)\n return 0 }", copyErased},
		"T06 to a plain type":           {"fn main() int { let a := Shared(One)\n let p: fn() int := a\n return 0 }", copyErased},
		"T06 borrowed referent":         {"fn Steal(a: ref Shared) Shared { return *a }\nfn main() int { return 0 }", "cannot copy referent"},
		"T06 copy capture":              {"fn main() int { let a := Shared(One)\n let f := capture(a) fn() int { return a() }\n return f() }", "cannot copy-capture a"},
		"T07 aggregate copy":            {"fn main() int { let b := Box { A: Action(One) }\n let c := b\n return 0 }", "explicitly forbids implicit copy through @noCopy"},
		"T07 generic aggregate copy":    {"fn main() int { let b := Hold[Action]{ V: Action(One) }\n let c := b\n return 0 }", "explicitly forbids implicit copy through @noCopy"},
		"T07 array copy":                {"fn main() int { let b := [Action(One), Action(One)]\n let c := b\n return 0 }", "cannot be copied"},
		"T08 returned conversion":       {"fn Make() Action { let mut n := 0\n return Action(" + borrowingClosure + ") }\nfn main() int { return 0 }", "borrowing local variable n"},
		"T08 returned binding":          {"fn Make() Action { let mut n := 0\n let a := Action(" + borrowingClosure + ")\n return a }\nfn main() int { return 0 }", "reference to local variable n"},
		"T08 returned aggregate":        {"fn Make() Box { let mut n := 0\n return Box { A: Action(" + borrowingClosure + ") } }\nfn main() int { return 0 }", "reference to local variable n"},
		"T08 copyable named type":       {"type Read fn() int\nfn Make() Read { let n := 0\n return Read(capture(ref n) fn() int { return *n }) }\nfn main() int { return 0 }", "borrowing local variable n"},
		"T08 borrow stays live":         {"fn main() int { let mut n := 0\n let mut a := Action(" + borrowingClosure + ")\n n = 5\n return a() }", "cannot assign to n while it is mutably borrowed"},
		"T10 declared guarantee":        {"fn main() int { let n := 0\n let c := Calm(capture(n) fn() int { panic \"no\" })\n return c() + n }", "@noPanic"},
		"T10 generic signature differs": {"fn main() int { let s := 1.5\n Look(ref s, Visit[int](Show))\n return 0 }", "cannot infer generic parameter T for Look: argument 2 gives int"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := callableCopyabilityErrors(t, test.body)
			found := false
			for _, reported := range errors {
				found = found || strings.Contains(reported.Message, test.want)
				if strings.Contains(reported.Message, copyErased) && (reported.ID != diagnostics.CallableCopyErasure || !strings.Contains(reported.Help, "@noCopy")) {
					t.Errorf("erasure without its diagnostic or help: %+v", reported)
				}
			}
			if !found {
				t.Fatalf("want %q, got %v", test.want, errors)
			}
		})
	}
}

// TestRejectedCallableConversionKeepsItsSource checks that a conversion that
// is not accepted moves nothing.
// Rules: rules/declarations/lambda-functions.md — § 48.2; rules/memory/copy_move.md — § 10.5.
func TestRejectedCallableConversionKeepsItsSource(t *testing.T) {
	errors := callableCopyabilityErrors(t, "fn main() int { let mut a := Action(One)\n let p := Plain(<-a)\n return a() }")
	if len(errors) != 1 || errors[0].ID != diagnostics.CallableCopyErasure {
		t.Fatalf("got %v", errors)
	}
}
