package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

func parseSetLiteralSource(t *testing.T, body string) (*Parser, *ast.Program) {
	t.Helper()
	p := New(lexer.New("module main\n\nfn F() void {\n" + body + "\n}\n\nfn After() void {\n}\n"))
	return p, p.ParseProgram()
}

func firstSetLiteral(program *ast.Program) *ast.SetLiteral {
	var found *ast.SetLiteral
	ast.Visit(program, func(node any) bool {
		if literal, ok := node.(*ast.SetLiteral); ok && found == nil {
			found = literal
		}
		return found == nil
	})
	return found
}

// MD-137: contextual, explicit and bounded set literals parse as SetLiteral
// with source element order, delimiters, commas and the trailing comma; `{}`
// is an empty set in a value position; `set[T] {}` is not struct
// construction; and `try` wraps the literal through the ordinary TryExpression
// (MD137 T01-T06, T09, T10, T34).
//
// Rules:
//   - rules/foundations/grammar.md — §§ 67A(3), 72A
func TestSetLiteralParsing(t *testing.T) {
	for _, check := range []struct {
		source   string
		typed    string
		elements int
		trailing bool
	}{
		{"    let s := { 1, 2, 3 }", "", 3, false},
		{"    let s: set[int] := { 1, 2, 3 }", "", 3, false},
		{"    let s := set[int] { 1, 2, 3 }", "set", 3, false},
		{"    let s := set[int, 4] {\n        1,\n        2,\n    }", "set", 2, true},
		{"    let s: set[int] := {}", "", 0, false},
		{"    let s := set[int] {}", "set", 0, false},
		{"    let s := { 1, 2, }", "", 2, true},
		{"    let s := { Make(1), fn(x: int) int { return x }(2) }", "", 2, false},
	} {
		p, program := parseSetLiteralSource(t, check.source)
		checkParserErrors(t, p)
		literal := firstSetLiteral(program)
		if literal == nil {
			t.Fatalf("%q: no SetLiteral", check.source)
		}
		if typed := ""; literal.Type != nil {
			typed = literal.Type.Name
			if typed != check.typed {
				t.Errorf("%q: type %q, want %q", check.source, typed, check.typed)
			}
		} else if check.typed != "" {
			t.Errorf("%q: explicit type lost", check.source)
		}
		if len(literal.Elements) != check.elements || literal.TrailingComma != check.trailing || literal.Invalid {
			t.Errorf("%q: elements=%d trailing=%v invalid=%v", check.source, len(literal.Elements), literal.TrailingComma, literal.Invalid)
		}
		if literal.Open.Type != lexer.LBRACE || literal.Close.Type != lexer.RBRACE {
			t.Errorf("%q: delimiters not retained", check.source)
		}
	}

	p, program := parseSetLiteralSource(t, "    let s := try set[int] { 1 }")
	checkParserErrors(t, p)
	var try *ast.TryExpression
	ast.Visit(program, func(node any) bool {
		if expression, ok := node.(*ast.TryExpression); ok {
			try = expression
		}
		return true
	})
	if try == nil {
		t.Fatal("try set literal lost its TryExpression")
	}
	if _, ok := try.Expression.(*ast.SetLiteral); !ok {
		t.Fatalf("try operand = %T, want *ast.SetLiteral", try.Expression)
	}

	// `set` stays an ordinary identifier outside the literal form.
	p, _ = parseSetLiteralSource(t, "    let set := values\n    let first := set[0]")
	checkParserErrors(t, p)
}

// Malformed separators get one focused diagnostic and recovery keeps the
// following declaration; statement braces are a block expression rather
// than a set; established block positions are unchanged (MD137 T35-T37).
//
// Rules:
//   - rules/foundations/grammar.md — §§ 67A(3), 72A(2), (4)
//   - rules/compiler/parser_recovery.md — "Bounded damage"
func TestSetLiteralMalformedAndBlocks(t *testing.T) {
	for _, check := range []struct{ source, want string }{
		{"    let s := { 1 2 }", "expected ',' between set literal elements"},
		{"    let s := {,}", "expected a set literal element before ','"},
		{"    let s := { 1,, 2 }", "expected a set literal element before ','"},
		{"    let s := {\n        1\n        2\n    }", "expected ',' between set literal elements"},
	} {
		p, program := parseSetLiteralSource(t, check.source)
		errors := strings.Join(p.Errors(), "\n")
		if !strings.Contains(errors, check.want) {
			t.Fatalf("%q: missing %q in:\n%s", check.source, check.want, errors)
		}
		if strings.Count(errors, "\n")+1 > 2 {
			t.Errorf("%q: cascading diagnostics:\n%s", check.source, errors)
		}
		after := false
		for _, statement := range program.Statements {
			if fn, ok := statement.(*ast.FunctionDeclaration); ok && fn.Name.Value == "After" {
				after = true
			}
		}
		if !after {
			t.Errorf("%q: recovery consumed the following declaration", check.source)
		}
	}

	// Statement braces in an expression position are a block expression,
	// never a set literal (grammar.md § 67A(3)).
	p, program := parseSetLiteralSource(t, "    let s := { return 1 }\n    discard s")
	checkParserErrors(t, p)
	if firstSetLiteral(program) != nil {
		t.Fatal("statement braces were parsed as a set literal")
	}

	// A nested lambda's return does not make the outer braces a block.
	p, program = parseSetLiteralSource(t, "    let s := { fn() int { return 1 }, Other() }")
	checkParserErrors(t, p)
	if literal := firstSetLiteral(program); literal == nil || len(literal.Elements) != 2 {
		t.Fatalf("lambda element misclassified: %v", p.Errors())
	}

	// Block positions stay blocks.
	p, _ = parseSetLiteralSource(t, "    if true {\n        Work()\n    }\n    let task := spawn {\n        Work()\n    }\n    discard task")
	checkParserErrors(t, p)
}
