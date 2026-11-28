package main

import (
	"math/big"
	"os"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Source-proven recursion participates in the CLI's ordinary stack consumer;
// the reporter neither manufactures depth nor estimates missing machine frames.
// Rules: rules/tooling/cli.md — §§5.1–5.4,6;
// rules/analysis/stack_analysis.md — §§21–26,64.
func TestAnalyseStackSourceRecursion(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/stack_bounded_recursion/values.sec")
	if err != nil {
		t.Fatal(err)
	}
	parsed := parser.New(lexer.NewWithFile(string(source), "bounded_stack.sec"))
	program := parsed.ParseProgram()
	if len(parsed.Errors()) != 0 {
		t.Fatal(parsed.Errors())
	}
	analyzer := sema.NewAnalyzer()
	if errs := analyzer.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	graph := analyzer.CallGraph()
	var frames sema.StackSummaryStore
	one, _ := sema.NewExactStackBound(big.NewInt(1))
	for _, node := range graph.Nodes() {
		_ = frames.RecordSemantic(sema.SemanticStackSummary{Callable: node.ID, OwnFrame: one})
	}
	report := analyseReport{names: map[sema.CallableID]string{}}
	report.addStack(graph, graph.Nodes(), &frames, "")
	seen := map[string]bool{}
	for _, entry := range report.stack {
		switch entry.Name {
		case "Constrained", "ContractBound":
			want := "11"
			if entry.Name == "ContractBound" {
				want = "8"
			}
			if !entry.FiniteSemanticProof || entry.SemanticMaximum.Kind != "UpperBound" || entry.SemanticMaximum.Bytes == nil || *entry.SemanticMaximum.Bytes != want || entry.MachineAvailable {
				t.Fatal("source proof lost at CLI consumer", entry)
			}
			seen[entry.Name] = true
		case "Nondecreasing", "PartialA", "MayReenter", "Plain":
			if entry.FiniteSemanticProof || entry.SemanticMaximum.Bytes != nil {
				t.Fatal("unsupported recursion became finite", entry)
			}
			seen[entry.Name] = true
		}
	}
	if len(seen) != 6 {
		t.Fatal("missing source callables", seen)
	}
}
