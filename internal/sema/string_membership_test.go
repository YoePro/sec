package sema

import "testing"

// A runtime string converts to a string-backed enum without a check exactly
// when the path proves that it equals a declared value.
// Rules: rules/declarations/enums.md — §12.6; rules/errors/panic.md — §15.8(1).
func TestRuntimeStringMembershipProofs(t *testing.T) {
	const prelude = `
enum Program string {
    One = "one",
    Two = "two",
    Second = "two",
}
enum Wide string {
    One = "one",
    Two = "two",
    Three = "three",
}
let First: string := "one"
fn Use(p: Program) int {
    return match p {
        One => 1
        Two => 2
    }
}
fn Log() int { return 1 }
fn Set(s: ref mut string) void { *s = "x" }
`
	const proof, checked = "", "must be Program, got Result[Program, EnumValueError]"
	checkConformance(t, prelude, []conformanceCase{
		{"no proof", fnBody("s: string", "return Use(Program(s))"), checked},
		{"equality", fnBody("s: string", "if s == \"one\" { return Use(Program(s)) }"), proof},
		{"constant on the left", fnBody("s: string", "if First == s { return Use(Program(s)) }"), proof},
		{"either value", fnBody("s: string", "if s == \"one\" || s == \"two\" { return Use(Program(s)) }"), proof},
		{"one alternative undeclared", fnBody("s: string", "if s == \"one\" || s == \"x\" { return Use(Program(s)) }"), checked},
		{"one alternative open", fnBody("s: string, b: bool", "if s == \"one\" || b { return Use(Program(s)) }"), checked},
		{"conjunction", fnBody("s: string, b: bool", "if s == \"one\" && b { return Use(Program(s)) }"), proof},
		{"undeclared value", fnBody("s: string", "if s == \"x\" { return Use(Program(s)) }"), checked},
		{"inequality", fnBody("s: string", "if s != \"one\" { return Use(Program(s)) }"), checked},
		{"else of an inequality", fnBody("s: string", "if s != \"one\" { return 1 } else { return Use(Program(s)) }"), "unreachable"},
		{"after an early exit", fnBody("s: string", "if s != \"one\" && s != \"two\" { return 9 }\nif Use(Program(s)) == 1 { return 2 }"), proof},
		{"another string", fnBody("s: string, u: string", "if s == \"one\" { return Use(Program(u)) }"), checked},
		{"across a call", fnBody("s: string", "if s == \"one\" {\nLog()\nreturn Use(Program(s))\n}"), proof},
		{"after a write", fnBody("t: string", "let mut s := t\nif s == \"one\" {\ns = t\nreturn Use(Program(s))\n}"), checked},
		{"after a mutable borrow", fnBody("t: string", "let mut s := t\nif s == \"one\" {\nSet(ref mut s)\nreturn Use(Program(s))\n}"), checked},
		{"mutable binding", fnBody("t: string", "let mut s := t\ns = t\nif s == \"one\" { return Use(Program(s)) }"), proof},
		{"switch case", fnBody("s: string", "switch s {\ncase \"one\", \"two\":\nreturn Use(Program(s))\ndefault:\nreturn 3\n}"), "unreachable"},
		{"switch case value", fnBody("s: string", "let mut n := 0\nswitch s {\ncase \"one\", \"two\":\nn = Use(Program(s))\ndefault:\nn = 3\n}\nif n == 1 { return 1 }"), proof},
		{"switch default", fnBody("s: string", "let mut n := 0\nswitch s {\ncase \"one\":\nn = 1\ndefault:\nn = Use(Program(s))\n}\nif n == 1 { return 1 }"), checked},
		{"switch entered by fallthrough", fnBody("s: string", "let mut n := 0\nswitch s {\ncase \"x\":\nn = 1\nfallthrough\ncase \"one\":\nn = Use(Program(s))\ndefault:\nn = 3\n}\nif n == 1 { return 1 }"), checked},
		{"own text", fnBody("p: Program", "if Use(Program(string(p))) == 1 { return 1 }"), proof},
		{"text of a smaller enum", fnBody("p: Program", "let w := Wide(string(p))\nif w == Wide.One { return 1 }"), proof},
		{"text of a larger enum", fnBody("w: Wide", "if Use(Program(string(w))) == 1 { return 1 }"), checked},
		{"larger enum narrowed", fnBody("w: Wide", "let s := string(w)\nif s != \"three\" && s == \"two\" { return Use(Program(s)) }"), proof},
		{"immutable copy", fnBody("p: Program", "let s := string(p)\nlet u := s\nif Use(Program(u)) == 1 { return 1 }"), proof},
	})
}
