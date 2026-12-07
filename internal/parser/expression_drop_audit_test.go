package parser

import (
	"reflect"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// TestExpressionDropAudit preserves malformed expression owners, block-local
// siblings and later declarations, with deterministic diagnostics and repairs.
// Rules: rules/compiler/parser_recovery.md §§7,11,14,31–32,37,63–66.
func TestExpressionDropAudit(t *testing.T) {
	for _, broken := range []string{
		"capture", "capture(", "capture(ref)", "capture(<-)", "capture(ref mut)",
		"capture(1)", "capture(x + 1)", "capture(x)", "fn", "fn(", "fn()", "fn() int",
		"fn() int =>", "@", "@runtime.", "@runtime", "@runtime(",
		"[", "[1,", "[1 ?]", "values[]", "values[", "values[1", "values[..", "values[1..",
		"(", "(1", "ref", "ref mut", "<s>", "<s", "Type{", "Type{Field:", "Type{Field: 1, ?}",
	} {
		t.Run(broken, func(t *testing.T) {
			source := "fn Broken() void {\n let item := " + broken + "\n let survivor := 7\n}\nfn Next() int { return 7 }\n"
			first := New(lexer.NewWithFile(source, "audit.sec")).Parse()
			second := New(lexer.NewWithFile(source, "audit.sec")).Parse()
			if !first.HasErrors {
				t.Fatal("malformed expression accepted")
			}
			fn := functionNamed(first.Program, "Broken")
			found := false
			if fn != nil && fn.Body != nil {
				for _, stmt := range fn.Body.Statements {
					if binding, ok := stmt.(*ast.LetStatement); ok && binding.Name != nil && binding.Name.Value == "survivor" {
						found = true
					}
				}
			}
			if !found || functionNamed(first.Program, "Next") == nil {
				t.Fatalf("lost following source: %+v", first.Diagnostics)
			}
			if !reflect.DeepEqual(first.Diagnostics, second.Diagnostics) || !reflect.DeepEqual(first.Recovery, second.Recovery) {
				t.Fatal("recovery is nondeterministic")
			}
			if problem := findInvalidASTShape(first.Program); problem != "" {
				t.Fatal(problem)
			}
		})
	}
}

// TestExpressionDropAuditChildren verifies retained invalid children and valid
// siblings inside composites, rather than only top-level recovery.
// Rules: rules/compiler/parser_recovery.md §§14.4,31–32,37.1–37.2,63.5.
func TestExpressionDropAuditChildren(t *testing.T) {
	for _, source := range []string{
		"Type{First: 1, ?, Last: 3}", "Type{First: 1, Bad 2, Last: 3}",
		"Type{First: 1 Last: 3}", "Type{First: 1; Last: 3}",
	} {
		t.Run(source, func(t *testing.T) {
			result := New(lexer.NewWithFile("let item := "+source, "audit.sec")).Parse()
			if !result.HasErrors {
				t.Fatal("malformed literal accepted")
			}
			binding, ok := result.Program.Statements[0].(*ast.LetStatement)
			if !ok {
				t.Fatalf("binding lost: %T", result.Program.Statements[0])
			}
			literal, ok := binding.Value.(*ast.StructLiteral)
			if !ok {
				t.Fatalf("literal lost: %T", binding.Value)
			}
			foundFirst, foundLast := false, false
			for _, field := range literal.Fields {
				if field.Name != nil {
					foundFirst = foundFirst || field.Name.Value == "First"
					foundLast = foundLast || field.Name.Value == "Last"
				}
			}
			if !foundFirst || !foundLast {
				t.Fatalf("lost fields: %+v", literal.Fields)
			}
			if (source == "Type{First: 1, ?, Last: 3}" || source == "Type{First: 1; Last: 3}") && len(literal.InvalidItems) != 1 {
				t.Fatalf("invalid item not retained: %+v", literal.InvalidItems)
			}
		})
	}
	for _, source := range []string{"capture(ref)", "@runtime.", "ref", "values[]"} {
		result := New(lexer.NewWithFile("let item := "+source, "audit.sec")).Parse()
		binding, ok := result.Program.Statements[0].(*ast.LetStatement)
		if !ok {
			t.Fatalf("%s: binding lost: %T", source, result.Program.Statements[0])
		}
		invalid, ok := binding.Value.(*ast.InvalidExpression)
		if !ok || invalid.Recovery == nil || !invalid.Recovery.Reported || len(result.Recovery) == 0 {
			t.Fatalf("%s: missing invalid expression/recovery: %#v", source, binding.Value)
		}
		if source == "values[]" && (invalid.Left == nil || invalid.Left.String() != "values" || invalid.Operator.Type != lexer.LBRACKET) {
			t.Fatalf("lost postfix prefix: %+v", invalid)
		}
	}
}
