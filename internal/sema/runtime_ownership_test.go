package sema

import (
	"fmt"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// The operations that need ownership state at run time are exactly those whose
// Place some, but not all, of the paths reaching them still hold, whether or
// not the program tests availability.
//
// Rules:
//   - rules/memory/ownership.md — §§ 21.3, 22, 35(37), 35(67)–(70)
//   - rules/memory/destruction.md — §§ 6.2, 13.3
func TestRuntimeOwnershipRequirements(t *testing.T) {
	const prelude = `module main
type Buf struct { id: int }
fn See(v: int) void { discard v }
impl Buf { free { See(self.id) } }
@noCopy
type Plain struct { id: int }
type P struct { a: Buf, b: Buf }
type U union { None, Some(Buf) }
enum Bad error { X }
type V union { None, A(Buf), B(Buf), N(int) }
fn Mk() Buf { return Buf { id: 1 } }
fn MkO(c: bool) Option[Buf] {
    if c { return None }
    return Some(Mk())
}
fn MkR(c: bool) Result[Buf, Bad] {
    if c { return Err(Bad.X) }
    return Ok(Mk())
}
fn MkP() P { return P { a: Mk(), b: Mk() } }
fn Eat(-> b: Buf) void { discard b }
fn EatU(-> b: U) void { discard b }
fn EatPlain(-> b: Plain) void { discard b }
fn Try() Result[int, Bad] { return Ok(1) }
`
	for _, test := range []struct{ name, source, want string }{
		{"unconditional move", "fn F() void {\n    let a := Mk()\n    Eat(<-a)\n}", ""},
		{"never moved", "fn F() void {\n    let a := Mk()\n}", ""},
		{"static test", "fn F() void {\n    let a := Mk()\n    if a is available { Eat(<-a) }\n}", ""},
		{"moving path returns", "fn F(c: bool) void {\n    let a := Mk()\n    if c {\n        Eat(<-a)\n        return\n    }\n}", ""},
		{"both paths move", "fn F(c: bool) void {\n    let a := Mk()\n    if c { Eat(<-a) } else { discard a }\n}", ""},
		{"no destructor", "fn F(c: bool) void {\n    let a := Plain { id: 1 }\n    if c { EatPlain(<-a) }\n    discard a\n}", ""},
		{"test", "fn F(c: bool) void {\n    let a := Mk()\n    if c { Eat(<-a) }\n    if a is available { Eat(<-a) }\n}", "4 availability-test a"},
		{"negated test", "fn F(c: bool) void {\n    let a := Mk()\n    if c { Eat(<-a) }\n    if a is not available { return }\n    Eat(<-a)\n}", "4 availability-test a"},
		{"discard", "fn F(c: bool) void {\n    let a := Mk()\n    if c { Eat(<-a) }\n    discard a\n}", "4 discard a"},
		{"discard of a remainder", "fn F(c: bool) void {\n    let p := MkP()\n    if c { Eat(<-p.a) }\n    discard p\n}", "4 discard p"},
		{"discard of a known remainder", "fn F() void {\n    let p := MkP()\n    Eat(<-p.a)\n    discard p\n}", ""},
		{"replacement", "fn F(c: bool) void {\n    let mut a := Mk()\n    if c { Eat(<-a) }\n    a = Mk()\n}", "4 replacement a"},
		{"reinitialization", "fn F() void {\n    let mut a := Mk()\n    Eat(<-a)\n    a = Mk()\n}", ""},
		{"field replacement", "fn F(c: bool) void {\n    let mut p := MkP()\n    if c { Eat(<-p.a) }\n    p.a = Mk()\n}", "4 replacement p.a"},
		{"replacement of a remainder", "fn F(c: bool) void {\n    let mut p := MkP()\n    if c { Eat(<-p.a) }\n    p = MkP()\n}", "4 replacement p"},
		{"fall through", "fn F(c: bool) void {\n    let a := Mk()\n    if c { Eat(<-a) }\n}", "1 scope-exit(fallthrough) a"},
		{"field at fall through", "fn F(c: bool) void {\n    let p := MkP()\n    if c { Eat(<-p.a) }\n}", "1 scope-exit(fallthrough) p.a"},
		{"return", "fn F(c: bool) int {\n    let a := Mk()\n    if c { Eat(<-a) }\n    return 1\n}", "4 scope-exit(return) a"},
		{"try", "fn F(c: bool) Result[int, Bad] {\n    let a := Mk()\n    if c { Eat(<-a) }\n    let n := try Try()\n    discard a\n    return Ok(n)\n}", "4 scope-exit(error-propagation) a; 5 discard a"},
		{"inner scope", "fn F(c: bool) void {\n    if c {\n        let a := Mk()\n        if a.id > 0 { Eat(<-a) }\n    }\n    discard c\n}", "2 scope-exit(fallthrough) a"},
		{"outer owner at inner exit", "fn F(c: bool) void {\n    let a := Mk()\n    if c {\n        if a.id > 0 { Eat(<-a) }\n    }\n    discard a\n}", "6 discard a"},
		{"loop", "fn F(n: int) void {\n    let mut a := Mk()\n    for i in 0..n {\n        See(i)\n        a = Mk()\n        Eat(<-a)\n    }\n}", "1 scope-exit(fallthrough) a; 5 replacement a"},
		{"parameter", "fn F(c: bool, -> a: Buf) void {\n    if c { Eat(<-a) }\n}", "1 scope-exit(fallthrough) a"},
		{"reinitialized on the moving path", "fn F(c: bool) void {\n    let mut a := Mk()\n    if c {\n        Eat(<-a)\n        a = Mk()\n    }\n}", ""},
		{"union declared empty", "fn F(c: bool) void {\n    let mut u: U\n    if c { u = U.Some(Mk()) }\n}", "1 scope-exit(fallthrough) u; 3 replacement u"},
		{"break", "fn F(c: bool) void {\n    while true {\n        let a := Mk()\n        if c { Eat(<-a) }\n        break\n    }\n}", "5 scope-exit(break) a"},
		{"defer body", "fn F(c: bool) void {\n    let a := Mk()\n    defer {\n        let b := Mk()\n        if c { Eat(<-b) }\n    }\n    See(a.id)\n}", "3 scope-exit(fallthrough) b"},
		{"one possible cause", "fn F(c: bool) void {\n    let mut p := MkP()\n    if c { Eat(<-p.a) }\n    if p is not available { p.a = Mk() }\n}", "4 availability-test p"},
		{"two possible causes", "fn F(c: bool, d: bool) void {\n    let mut p := MkP()\n    if c { Eat(<-p.a) }\n    if d { Eat(<-p.b) }\n    if p is not available {\n        p.a = Mk()\n        p.b = Mk()\n    }\n}", "5 availability-test p; 6 replacement p.a; 7 replacement p.b"},
		{"append whose result is discarded", "fn F() void {\n    let mut all: Buf[] := []\n    let a := Mk()\n    discard all.Append(<-a)\n}", "1 scope-exit(fallthrough) a"},
		{"append whose result is stored", "fn F() Result[void, CollectionError] {\n    let mut all: Buf[] := []\n    let a := Mk()\n    let done := all.Append(<-a)\n    return done\n}", "5 scope-exit(return) a"},
		{"append under try", "fn F() Result[void, CollectionError] {\n    let mut all: Buf[] := []\n    let a := Mk()\n    try all.Append(<-a)\n    return Ok()\n}", ""},
		{"append under match", "fn F() void {\n    let mut all: Buf[] := []\n    let a := Mk()\n    match all.Append(<-a) {\n        Ok => {}\n        Err(_) => { discard a }\n    }\n}", ""},
		{"append kept after failure", "fn F() void {\n    let mut all: Buf[] := []\n    let a := Mk()\n    match all.Append(<-a) {\n        Ok => {}\n        Err(_) => {}\n    }\n}", "1 scope-exit(fallthrough) a"},
		{"match that empties a union", "fn F(-> u: U) void {\n    match u {\n        Some(b) => { Eat(<-b) }\n        None => {}\n    }\n    See(1)\n}", ""},
		{"match that empties an Option", "fn F(c: bool) void {\n    let u := MkO(c)\n    match u {\n        Some(b) => { Eat(<-b) }\n        None => {}\n    }\n    See(1)\n}", ""},
		{"match that empties a Result", "fn F(c: bool) void {\n    let u := MkR(c)\n    match u {\n        Ok(b) => { Eat(<-b) }\n        Err(_) => {}\n    }\n    See(1)\n}", ""},
		{"match that empties a catch-all", "fn F(-> v: V) void {\n    match v {\n        A(b) => { Eat(<-b) }\n        B(b) => { Eat(<-b) }\n        _ => {}\n    }\n    See(1)\n}", ""},
		{"match that keeps a payload", "fn F(-> v: V) void {\n    match v {\n        A(b) => { Eat(<-b) }\n        _ => {}\n    }\n    See(1)\n}", "1 scope-exit(fallthrough) v.<A>"},
		{"discard after an emptying match", "fn F(-> u: U) void {\n    match u {\n        Some(b) => { Eat(<-b) }\n        None => {}\n    }\n    discard u\n}", ""},
		{"discard in a loop after an emptying match", "fn F(-> u: U) void {\n    match u {\n        Some(b) => { Eat(<-b) }\n        None => {}\n    }\n    for i in 0..<2 {\n        if i == 1 { discard u }\n    }\n}", ""},
		{"moved whole or emptied by match", "fn F(c: bool, -> u: U) void {\n    if c { EatU(<-u) } else {\n    match u {\n        Some(b) => { Eat(<-b) }\n        None => {}\n    }\n    }\n    See(1)\n}", ""},
		{"match on one path only", "fn F(c: bool, -> u: U) void {\n    if c {\n    match u {\n        Some(b) => { Eat(<-b) }\n        None => {}\n    }\n    }\n    See(1)\n}", "1 scope-exit(fallthrough) u.<Some>"},
		{"match on a changed parameter", "fn F(-> u: U) void {\n    match u {\n        Some(b) => { Eat(<-b) }\n        None => {}\n    }\n    u = U.None\n    See(1)\n}", "6 replacement u"},
		{"match on a changed local", "fn F(c: bool) void {\n    let mut u := MkO(c)\n    match u {\n        Some(b) => { Eat(<-b) }\n        None => {}\n    }\n    See(1)\n}", "1 scope-exit(fallthrough) u.<Some>"},
		{"converged by discard", "fn F(c: bool) void {\n    let a := Mk()\n    if c { Eat(<-a) } else { discard a }\n    discard a\n}", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			analyzer, errors := analyzeSourceWithAnalyzerRaw(t, prelude+test.source+"\n")
			if len(errors) != 0 {
				t.Fatalf("errors: %v", errors)
			}
			var got []string
			first := strings.Count(prelude, "\n")
			for _, requirement := range analyzer.RuntimeOwnershipRequirements() {
				operation := string(requirement.Operation)
				if requirement.Exit != "" {
					operation += fmt.Sprintf("(%s)", requirement.Exit)
				}
				got = append(got, fmt.Sprintf("%d %s %s", requirement.Source.Line-first, operation, requirement.Place.String()))
			}
			if text := strings.Join(got, "; "); text != test.want {
				t.Fatalf("got %q, want %q", text, test.want)
			}
			// Under a forbidding plan exactly these operations are errors
			// (destruction.md § 11.2(4)–(6); target_profiles.md § 41C).
			definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			plan.Ownership = layout.OwnershipBookkeepingFacts{Policy: layout.OwnershipBookkeepingForbidden, Provenance: "[build]"}
			strict := NewAnalyzerWithScalarPlan(plan)
			errors = strict.Analyze(parser.New(lexer.New(prelude + test.source + "\n")).Parse().Program)
			requirements := strict.RuntimeOwnershipRequirements()
			if len(errors) != len(requirements) || len(got) != len(requirements) {
				t.Fatalf("%d requirements, forbidden: %v", len(requirements), errors)
			}
			for index, problem := range errors {
				if problem.ID != diagnostics.ForbiddenOwnershipBookkeeping || problem.Line != requirements[index].Source.Line || len(problem.Related) == 0 || problem.Help == "" ||
					!strings.Contains(problem.Message, requirements[index].Place.String()) || !strings.Contains(problem.Message, "from [build]") {
					t.Errorf("incomplete diagnostic: %+v", problem)
				}
			}
		})
	}
}

// In a template an operation needs state only where a demanded specialization
// destroys something; the error then names that specialization. The remedy of
// the diagnostic is accepted.
//
// Rules:
//   - rules/memory/destruction.md — § 11.2(4)–(6)
//   - rules/compiler/monomorphization.md — §§ 11.2, 12.2–12.3
func TestForbiddenOwnershipBookkeepingInTemplates(t *testing.T) {
	const prelude = `module main
type Buf struct { id: int }
fn See(v: int) void { discard v }
impl Buf { free { See(self.id) } }
fn Eat[T](-> b: T) void { discard b }
fn Late[T](c: bool, -> v: T) void {
    if c { Eat(<-v) }
    See(1)
}
fn Agreed[T](c: bool, -> v: T) void {
    if c { Eat(<-v) } else { discard v }
    See(1)
}
fn Outer[T](c: bool, -> v: T) void { Late(c, <-v) }
fn Take[...T](values: ...T) uint { return values.Len }
fn Join[...T](c: bool, values: ...T) uint {
    let mut n: uint := 0
    if c { n = Take(<-values...) }
    return n
}
fn Early[...T](c: bool, values: ...T) uint {
    if c { return Take(<-values...) }
    return 0
}
`
	for _, test := range []struct {
		name, source string
		want         int
	}{
		{"not demanded", "", 0},
		{"nothing to destroy", "fn F(c: bool) void { Late(c, 7) }", 0},
		{"destroys", "fn F(c: bool) void { Late(c, Buf { id: 1 }) }", 1},
		{"through a template", "fn F(c: bool) void { Outer(c, Buf { id: 1 }) }", 1},
		{"twice", "fn F(c: bool) void {\n    Late(c, Buf { id: 1 })\n    Late(c, Buf { id: 2 })\n}", 1},
		{"paths agree", "fn F(c: bool) void { Agreed(c, Buf { id: 1 }) }", 0},
		{"pack", "fn F(c: bool) uint { return Join(c, 5, Buf { id: 1 }) }", 1},
		{"pack without owners", "fn F(c: bool) uint { return Join(c, 5, true) }", 0},
		{"pack that leaves early", "fn F(c: bool) uint { return Early(c, Buf { id: 1 }) }", 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			plan.Ownership = layout.OwnershipBookkeepingFacts{Policy: layout.OwnershipBookkeepingForbidden, Provenance: "[build]"}
			errors := NewAnalyzerWithScalarPlan(plan).Analyze(parser.New(lexer.New(prelude + test.source + "\n")).Parse().Program)
			if len(errors) != test.want {
				t.Fatalf("errors: %v", errors)
			}
			for _, problem := range errors {
				if problem.ID != diagnostics.ForbiddenOwnershipBookkeeping || len(problem.Instantiations) == 0 {
					t.Errorf("diagnostic without its specialization: %+v", problem)
				}
			}
		})
	}
}
