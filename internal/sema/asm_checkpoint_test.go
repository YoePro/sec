package sema

import (
	"reflect"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// The declared stack of an asm is the same fact after a
// checkpoint, so an unchanged file does not lose it.
// Rules: rules/platform/inline_assembly.md — §§ 158.3, 158.8;
// rules/compiler/incremental_compilation.md — §§ 31–34.
func TestAsmStackCheckpoint(t *testing.T) {
	const path = "asm.sec"
	p := parser.New(lexer.NewWithFile("module main\nfn Callee() void {}\nfn Bounded() void {\n unsafe { asm { \"pushq $1\\ncall {callee}\\npopq %rax\" symbols: callee(Callee) clobbers: rax stack: 16 } }\n}\n", path))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	analyzer := NewAnalyzer()
	scope := CallGraphScope{"main", "linux-amd64", "asm-stack"}
	deps := []CallGraphDependency{{"source", path, "source-v1"}, {"source-set", "main", "membership-v1"}}
	var index WorkspaceCallGraphIndex
	if errors, published, err := analyzer.AnalyzeIndexed(program, &index, scope, deps); len(errors) != 0 || !published || err != nil {
		t.Fatal(errors, published, err)
	}
	if len(analyzer.CallGraph().asmStack) != 1 {
		t.Fatalf("stack facts %v", analyzer.CallGraph().asmStack)
	}
	bound, err := analyzer.CallGraph().ForCompilationPlan(scope)
	if err != nil {
		t.Fatal(err)
	}
	data, err := index.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := RestoreWorkspaceCallGraphIndex(data, map[CallGraphScope][]CallGraphDependency{scope: deps})
	if err != nil {
		t.Fatal(err)
	}
	graph, ok := restored.Snapshot(scope, deps)
	if !ok || !reflect.DeepEqual(graph.asmStack, bound.asmStack) {
		t.Fatalf("restored %v, want %v", graph.asmStack, bound.asmStack)
	}
}
