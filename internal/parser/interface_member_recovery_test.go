package parser

import (
	"testing"

	"sec/internal/lexer"
)

// A declaration nested in an interface body is one invalid member: it reports
// one error, and the requirement after it is kept.
// Rules: rules/foundations/grammar.md — § 27 InterfaceMember;
// rules/compiler/parser_recovery.md — §§ 14, 42.
func TestNestedDeclarationInInterfaceReportsOnce(t *testing.T) {
	for _, member := range []string{
		"type Point struct { x: int }", "type Kind union { A, B }", "type Failure enum error { Bad }",
		"enum Kind { A, B }", "interface Inner {\n        fn X() int\n    }", "register R uint8 {\n        a: 0\n    }",
		"let x: int := 1", "static let x: int := 1", "impl Other {\n    }", "init(x: int) { }", "free { }", "x: int",
	} {
		p := New(lexer.New("module main\n\ninterface Shape {\n    " + member + "\n    fn Area() int\n}\n\nfn F() void { }\n"))
		program := p.ParseProgram()
		if len(p.Errors()) != 1 {
			t.Errorf("%s: errors = %v, want one", member, p.Errors())
		}
		if got := len(program.Statements); got != 3 {
			t.Errorf("%s: %d statements, want module, interface and function", member, got)
		}
	}
}
