package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Spawn queries expose detached, source-owned child/raw/handle types, including
// nested result arguments. Editing and reusing an analyzer removes older facts.
// Rules: rules/concurrency/spawn.md §§3A,25(5); rules/tooling/lsp.md — Hover.
func TestSpawnResultQueries(t *testing.T) {
	data, err := os.ReadFile("../../testdata/lsp/spawn_result_edits.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := strings.Replace(string(data), "spawn { Value() }", "spawn { return Value() }", 1)
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	var spawn *ast.SpawnExpression
	ast.Visit(program, func(node any) bool {
		if expr, ok := node.(*ast.SpawnExpression); ok {
			spawn = expr
		}
		return true
	})
	if spawn == nil {
		t.Fatal("missing fixture spawn")
	}
	token := spawn.Token
	get := func() ResolvedSpawnResult {
		result, ok := a.SpawnResultAt(token.File, token.Line, token.Column)
		if !ok || !result.Block || !result.Inferred || result.Kind != "task" || typeDisplayName(result.Result) != "int" || typeDisplayName(result.Raw) != "Result[Task[int], TaskSpawnError]" || typeDisplayName(result.Handle) != "Task[int]" {
			t.Fatalf("bad semantic spawn result: found=%v kind=%s block=%v inferred=%v child=%s raw=%s handle=%s", ok, result.Kind, result.Block, result.Inferred, typeDisplayName(result.Result), typeDisplayName(result.Raw), typeDisplayName(result.Handle))
		}
		return result
	}
	first := get()
	first.Raw.TypeArgs[0].TypeArgs[0] = Type{Kind: VoidType}
	first.Handle.TypeArgs[0] = Type{Kind: VoidType}
	get()
	if _, ok := a.SpawnResultAt(token.File, token.Line, token.Column+1); ok {
		t.Fatal("query matched a different token position")
	}
	// An invalid/removed child must never leave the old query fact available.
	for _, replacement := range []string{"spawn { return None }", "Value()"} {
		p = parser.New(lexer.New(strings.Replace(source, "spawn { return Value() }", replacement, 1)))
		program = p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a.Analyze(program)
		if _, ok := a.SpawnResultAt(token.File, token.Line, token.Column); ok {
			t.Fatal("stale spawn fact after edit", replacement)
		}
	}
}
