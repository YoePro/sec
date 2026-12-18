package parser

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/ast/walk"
	"sec/internal/lexer"
)

// Recovered productions keep their ordinary tooling shape but carry immutable
// invalidity provenance even when formatter syntax ranges were not requested.
// Only reachable, committed production identities may reach Sema.
// Rules: rules/compiler/parser_recovery.md §§7.3,11,14,76.2–76.4.
func TestRecoveryAdmissionParserProvenance(t *testing.T) {
	p := New(lexer.New("module main\nfn Work() void {\n Call(1\n let later := 2\n}\nfn Later() void {}\n"))
	program := p.ParseProgram()
	if len(p.Errors()) == 0 || len(program.RecoveredSyntax) == 0 {
		t.Fatal("missing recovery provenance", p.Errors())
	}
	reachable := map[ast.Node]bool{}
	var call *ast.CallExpression
	for _, statement := range program.Statements {
		_ = walk.Inspect(statement, func(value any) error {
			if node, ok := value.(ast.Node); ok {
				reachable[node] = true
			}
			if node, ok := value.(*ast.CallExpression); ok {
				call = node
			}
			return nil
		})
	}
	callMarked := false
	for _, node := range program.RecoveredSyntax {
		if !reachable[node] {
			t.Fatalf("uncommitted recovery node %T", node)
		}
		if node == call {
			callMarked = true
		}
	}
	if call == nil || !callMarked {
		t.Fatal("virtual delimiter made an apparently valid call")
	}
	if len(program.Statements) != 3 {
		t.Fatal("later declaration lost")
	}

	p = New(lexer.New("module main\nfn F() void { let value := try entries[index] { Err(_) => 1 } }\n"))
	program = p.ParseProgram()
	if len(p.Errors()) != 0 || len(program.RecoveredSyntax) != 0 {
		t.Fatal("abandoned generic-literal speculation leaked", p.Errors(), program.RecoveredSyntax)
	}
}
