package sema

import (
	"fmt"
	"strings"
	"testing"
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
fn Mk() Buf { return Buf { id: 1 } }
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
		})
	}
}
