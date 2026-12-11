package sema

import (
	"os"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestRecursiveCreationLifecycle keeps every Result wrapper and the child T
// intact while carrying the lifecycle obligation through outer wrappers.
// Rules: rules/control-flow/discard.md — §§15–17,24;
// rules/concurrency/tasks.md — §§4,30; rules/concurrency/threads.md — §§2,34.
func TestRecursiveCreationLifecycle(t *testing.T) {
	for _, mode := range []string{"valid", "invalid"} {
		data, err := os.ReadFile("../../testdata/control_flow/recursive_creation/" + mode + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		_, errors := analyzeSourceWithAnalyzerRaw(t, string(data))
		if mode == "valid" {
			if len(errors) != 0 {
				t.Fatal(errors)
			}
			continue
		}
		lifecycle, discard := 0, 0
		for _, e := range errors {
			switch e.ID {
			case diagnostics.UnresolvedCreationLifecycle:
				lifecycle++
			case diagnostics.NonDiscardableValue:
				discard++
			default:
				t.Fatal(e)
			}
		}
		if lifecycle != 5 || discard != 2 {
			t.Fatal(lifecycle, discard, errors)
		}
	}
}

// TestRecursiveCreationSpawnTypes preserves the child Result inside the handle,
// separate from creation failure and any enclosing application Result.
// Rules: rules/concurrency/spawn.md — §§3A,25(5); rules/control-flow/discard.md — §24.
func TestRecursiveCreationSpawnTypes(t *testing.T) {
	data, err := os.ReadFile("../../testdata/control_flow/recursive_creation/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.New(string(data)))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	count := 0
	ast.Visit(program, func(node any) bool {
		spawn, ok := node.(*ast.SpawnExpression)
		if !ok {
			return true
		}
		count++
		fact, found := a.SpawnResultAt(spawn.Token.File, spawn.Token.Line, spawn.Token.Column)
		if !found {
			t.Fatal("missing spawn fact")
		}
		handle, failure := "Task", "TaskSpawnError"
		if fact.Kind == "thread" {
			handle, failure = "Thread", "ThreadSpawnError"
		}
		child := "Result[int, OuterError]"
		if typeDisplayName(fact.Result) != child || typeDisplayName(fact.Handle) != handle+"["+child+"]" || typeDisplayName(fact.Raw) != "Result["+handle+"["+child+"], "+failure+"]" {
			t.Fatal("flattened creation or child result", fact)
		}
		return true
	})
	if count != 6 {
		t.Fatal("spawn forms", count)
	}
}
