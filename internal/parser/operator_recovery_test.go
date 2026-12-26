package parser

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// Every malformed operator form gives one diagnostic, keeps the operands that
// were written, and leaves the following statement and function intact.
// Rules: rules/foundations/operators.md — §§ 92, 93, 107;
// rules/compiler/parser_recovery.md — §§ 7.2, 13, 14.4, 17, 63.
func TestMalformedOperatorsGiveOneDiagnostic(t *testing.T) {
	for _, test := range []struct{ source, want string }{
		{"Use(a + )", `missing operand after "+"`},
		{"let q := a +", `missing operand after "+"`},
		{"let q := flag &&", `missing operand after "&&"`},
		{"let q := !", `missing operand after "!"`},
		{"let q := a in", `missing operand after "in"`},
		{"let q := a not in", `missing operand after "not"`},
		{"let q := a is", `missing operand after "is"`},
		{"let q := a x", `missing operand after "x"`},
		{"return a +", `missing operand after "+"`},
		{"if a == { Use(a) }", `missing operand after "=="`},
		{"while flag && { Use(a) }", `missing operand after "&&"`},
		{"let q := [a + , b]", `missing operand after "+"`},
		{"let q := / b", `operator "/" has no left operand`},
		{"Use(== b)", `operator "==" has no left operand`},
		{"Use(a * / b)", `operator "*" has no operand before "/"`},
		{"let q := flag && || flag", `operator "&&" has no operand before "||"`},
		{"Use(a = b)", `assignment "=" cannot be used as an expression`},
		{"Use(a <- b)", `assignment "<-" cannot be used as an expression`},
		{"let q := (a += b)", `assignment "+=" cannot be used as an expression`},
		{"let q := a = b", `assignment "=" cannot be used as an expression`},
		{"let q := [a = b]", `assignment "=" cannot be used as an expression`},
		{"Use(a++)", "++ is a statement-only alias and has no value"},
		{"let q := a--", "-- is a statement-only alias and has no value"},
		{"Use(a?)", "`?` is reserved"},
		{"Use(a ? b : a)", "`?` is reserved"},
		{"let q := flag ? a : b", "`?` is reserved"},
		{"let q := a ?? b", "`?` is reserved"},
		{"let q := a?.b", "`?` is reserved"},
		{"let q := a === b", `Sec has no operator "==="`},
		{"let q := a !== b", `Sec has no operator "!=="`},
		{"let q := a <> b", `Sec has no operator "<>"`},
		{"let q := a <=> b", `Sec has no operator "<=>"`},
		{"let q := a |> b", `Sec has no operator "|>"`},
		{"let q := a >>> b", `Sec has no operator ">>>"`},
		{"let q := a &^ b", `Sec has no operator "&^"`},
		{"let q := flag and flag", `"and" is not an operator in Sec`},
		{"let q := flag or flag", `"or" is not an operator in Sec`},
		{"let q := a mod b", `"mod" is not an operator in Sec`},
		{"let q := not flag", `"not" is not an operator in Sec`},
		{"let q := (a, b)", "parentheses hold one expression in Sec"},
		{"let q := (a + b", "missing ')' to close the group opened"},
		{"let q := items[a", "missing ']' to close the index opened"},
		{"let q := items[", "missing ']' to close the index opened"},
		{"Use(a + b", "missing ')' to close the call opened"},
	} {
		t.Run(test.source, func(t *testing.T) {
			source := "module main\nfn Work(a: int, b: int, flag: bool, items: int[2]) int {\n    " + test.source + "\n    let later := 1\n    return later\n}\nfn Next() int {\n    return 1\n}\n"
			result := New(lexer.NewWithFile(source, "operator.sec")).Parse()
			if len(result.Diagnostics) != 1 || !strings.Contains(result.Diagnostics[0].Message, test.want) {
				t.Fatalf("diagnostics = %+v, want one with %q", result.Diagnostics, test.want)
			}
			work := functionNamed(result.Program, "Work")
			if work == nil || work.Body == nil || len(work.Body.Statements) != 3 {
				t.Fatalf("lost statements of Work: %+v", work)
			}
			if later, ok := work.Body.Statements[1].(*ast.LetStatement); !ok || later.Name.Value != "later" {
				t.Fatalf("following statement = %+v", work.Body.Statements[1])
			}
			if functionNamed(result.Program, "Next") == nil {
				t.Fatal("following function was lost")
			}
		})
	}
}

// The invalid node behind a misplaced operator holds both operands and the
// operator, so tools can offer a correction.
// Rules: rules/foundations/operators.md — § 107(3)–(4).
func TestMisplacedOperatorRetainsBothOperands(t *testing.T) {
	result := New(lexer.NewWithFile("module main\nfn Work(a: int, b: int) void {\n    Use(a = b, a)\n}\n", "operator.sec")).Parse()
	call := functionNamed(result.Program, "Work").Body.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.CallExpression)
	invalid, ok := call.Arguments[0].(*ast.InvalidExpression)
	if len(call.Arguments) != 2 || !ok || invalid.Left.String() != "a" || invalid.Operator.Type != lexer.ASSIGN || invalid.Right.String() != "b" {
		t.Fatalf("arguments = %+v", call.Arguments)
	}
}

// Words that other languages use as operators stay ordinary names in Sec.
// Rules: rules/foundations/lexical_structure.md — § 10; operators.md — § 32.1.
func TestOperatorWordsStayIdentifiers(t *testing.T) {
	const source = "module main\nfn Work(not: bool, mod: int, x: int) bool {\n    let and := mod + x\n    let or := and\n    if not && or == x {\n        return !not\n    }\n    let r: ref int := ref mod\n    let product := x **r\n    return product == mod\n}\n"
	if result := New(lexer.NewWithFile(source, "words.sec")).Parse(); len(result.Diagnostics) != 0 {
		t.Fatalf("diagnostics = %+v", result.Diagnostics)
	}
}
