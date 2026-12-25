package main

import (
	"math/big"
	"os"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Recursion participates in the CLI's ordinary stack consumer. A proven depth
// gives no finite maximum while the panic of a checked subtraction has an
// unknown stack cost; the report names that contribution and never guesses it.
// Rules: rules/tooling/cli.md — §§5.1–5.4,6;
// rules/analysis/stack_analysis.md — §§21–26, 48, 64.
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
			if entry.FiniteSemanticProof || entry.SemanticMaximum.Bytes != nil || entry.MachineAvailable || len(entry.Cause) == 0 ||
				!strings.Contains(entry.Cause[0].Detail, "unknown frame or external contribution") {
				t.Fatal("the panic contribution of a recursive component was lost", entry)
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
