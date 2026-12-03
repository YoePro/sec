package formatter

import "testing"

// Block expressions keep their brace form and explicit returns: formatting
// never inserts a return, never turns a set literal into a block or a block
// into a set literal, keeps the unsafe marker, lays a one-line block out as
// an executable block (formatter.md § 8(4)) and is idempotent (MD-157 B55).
//
// Rules:
//   - rules/tooling/formatter.md — § 8(4), "Amendment block expressions"
//   - rules/foundations/grammar.md — § 67A(3)
func TestFormatBlockExpression(t *testing.T) {
	assertFormat(t,
		"fn F(input: int) int {\nlet a := {\nif input==0 {\nreturn 1\n}\nreturn input*2\n}\nlet b := { return a }\nlet c := unsafe {\nreturn b\n}\nlet s := { 1,2 }\ndiscard s\nreturn a+b+c\n}\n",
		"fn F(input: int) int {\n    let a := {\n        if input == 0 {\n            return 1\n        }\n        return input * 2\n    }\n    let b := {\n        return a\n    }\n    let c := unsafe {\n        return b\n    }\n    let s := { 1, 2 }\n    discard s\n    return a + b + c\n}\n")
}
