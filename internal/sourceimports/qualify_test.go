package sourceimports

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestQualifyRemainingLocalReferences pins that sibling declarations of an
// imported module are qualified from positions the frontends' hand-written
// walkers miss: init bodies, `new T()`, collection literal element types,
// calls inside switch cases and enum member objects.
// Rules: rules/projects/modules.md — §§3,8–9.
func TestQualifyRemainingLocalReferences(t *testing.T) {
	source := "module dep\n\nimpl Bag {\n    init() {\n        self._items = list[Item] {}\n        self._color = Color.Red\n    }\n\n" +
		"    fn Classify(value: int) int {\n        switch value {\n            case 1:\n                if isSmall(value) {\n                    return 1\n                }\n            default:\n                return 0\n        }\n        return 2\n    }\n}\n\n" +
		"fn MakeBag() Bag {\n    return new Bag()\n}\n"
	program := parser.New(lexer.NewWithFile(source, "dep/bag.sec")).ParseProgram()
	locals := map[string]bool{"Bag": true, "Item": true, "Color": true}
	QualifyRemainingLocalReferences(program.Statements, "dep", map[string]bool{"isSmall": true}, locals)
	// A second run must not double-qualify.
	QualifyRemainingLocalReferences(program.Statements, "dep", map[string]bool{"isSmall": true}, locals)

	seen := map[string]bool{}
	for _, stmt := range program.Statements {
		ast.Visit(stmt, func(node any) bool {
			switch node := node.(type) {
			case *ast.NewExpression:
				if node.Type != nil {
					seen["new "+node.Type.Name] = true
				}
			case *ast.TypeReference:
				seen["type "+node.Name] = true
			case *ast.CallExpression:
				if node.Function != nil {
					seen["call "+node.Function.Value] = true
				}
			case *ast.MemberExpression:
				if ident, ok := node.Object.(*ast.Identifier); ok {
					seen["member "+ident.Value] = true
				}
			}
			return true
		})
	}
	for _, want := range []string{"new dep.Bag", "type dep.Item", "call dep.isSmall", "member dep.Color"} {
		if !seen[want] {
			t.Errorf("missing %q; saw %v", want, seen)
		}
	}
	for _, bad := range []string{"new Bag", "type Item", "call isSmall", "member Color", "type dep.dep.Item"} {
		if seen[bad] {
			t.Errorf("unexpected %q", bad)
		}
	}
}
