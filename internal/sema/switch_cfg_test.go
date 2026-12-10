package sema

import (
	"fmt"
	"os"
	"reflect"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestResolvedSwitchCFG checks source-backed dispatch traces, exact predicate
// facts, proof-excluded paths, empty switches and immutable query boundaries.
// Rules: rules/control-flow/flowcontrol_switch.md — §§4–6,14–19,24,32,39.
func TestResolvedSwitchCFG(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/switch_cfg_valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), "switch.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	plans := map[string]ResolvedSwitchFlow{}
	statements := map[string]*ast.SwitchStatement{}
	for _, statement := range program.Statements {
		fn, ok := statement.(*ast.FunctionDeclaration)
		if !ok || fn.Body == nil {
			continue
		}
		for _, statement := range fn.Body.Statements {
			if stmt, ok := statement.(*ast.SwitchStatement); ok {
				plan, found := a.ResolvedSwitchFlowOf(stmt)
				if !found || !plan.CFG.Validated {
					t.Fatalf("missing CFG for %s", fn.Name.Value)
				}
				plans[fn.Name.Value], statements[fn.Name.Value] = plan, stmt
			}
		}
	}
	if len(plans) != 7 {
		t.Fatal(plans)
	}
	for _, row := range []struct {
		name    string
		matches map[string]bool
		want    []string
	}{
		{"Ordered", map[string]bool{"0.0": true}, []string{"entry", "test:0.0", "body:0", "body:1"}},
		{"Ordered", map[string]bool{"1.1": true}, []string{"entry", "test:0.0", "test:1.0", "test:1.1", "body:1"}},
		{"Conditions", map[string]bool{"0.0": true}, []string{"entry", "test:0.0", "body:0"}},
		{"Conditions", map[string]bool{}, []string{"entry", "test:0.0", "test:0.1", "body:1"}},
		{"Always", map[string]bool{"0.0": true}, []string{"entry", "test:0.0", "body:0"}},
		{"Folded", map[string]bool{"0.1": true}, []string{"entry", "test:0.0", "test:0.1", "body:0"}},
		{"Predicates", map[string]bool{}, []string{"entry", "test:0.0", "test:1.0", "unmatched", "continuation"}},
		{"Empty", map[string]bool{}, []string{"entry", "unmatched", "continuation"}},
	} {
		if trace := switchCFGTrace(t, plans[row.name].CFG, row.matches); !reflect.DeepEqual(trace, row.want) {
			t.Fatalf("%s: %v, want %v", row.name, trace, row.want)
		}
	}
	if plans["Folded"].Clauses[0].Tests[0].MatchPossible || !plans["Folded"].Clauses[0].Tests[0].MissPossible {
		t.Fatal("false alternative lost its resolved predicate fact")
	}
	for _, name := range []string{"Always", "Covered"} {
		flow := plans[name]
		if !flow.Exhaustive || flow.HasUnmatchedPath || flow.CFG.Nodes[1].Reachable || flow.CFG.Nodes[2].Reachable {
			t.Fatalf("%s: %+v", name, flow)
		}
	}
	predicates := plans["Predicates"].Clauses
	if predicates[0].Tests[0].Predicate != "half-open-range" || len(predicates[0].Tests[0].Operands) != 2 || predicates[1].Tests[0].Predicate != ">" {
		t.Fatal(predicates)
	}
	for _, typ := range predicates[0].Tests[0].OperandTypes {
		if typ != graphTypeIdentity(builtinType("int")) {
			t.Fatal(typ)
		}
	}
	flow := plans["Ordered"]
	flow.CFG.Nodes[0].Kind = "corrupt"
	flow.CFG.Edges[0].To = 999
	flow.Clauses[1].Tests[0].Operands[0].File = "corrupt"
	flow.Clauses[1].Tests[0].OperandTypes[0] = "corrupt"
	again, _ := a.ResolvedSwitchFlowOf(statements["Ordered"])
	if again.CFG.Nodes[0].Kind != "entry" || again.CFG.Edges[0].To == 999 || again.Clauses[1].Tests[0].Operands[0].File != "switch.sec" || again.Clauses[1].Tests[0].OperandTypes[0] == "corrupt" {
		t.Fatal("query mutated canonical graph")
	}
	// A fresh analysis must reproduce every construct-local node ID.
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	repeated, _ := a.ResolvedSwitchFlowOf(statements["Ordered"])
	if !reflect.DeepEqual(again, repeated) {
		t.Fatal("unstable CFG on reanalysis")
	}
	a.Analyze(&ast.Program{}) // Even rejected input clears the old graph.
	if _, found := a.ResolvedSwitchFlowOf(statements["Ordered"]); found {
		t.Fatal("stale CFG survived analyzer reset")
	}
}

// switchCFGTrace follows a supplied runtime decision sequence through the
// resolved graph, exposing any accidental evaluation of a skipped alternative.
// Rules: rules/control-flow/flowcontrol_switch.md — §§5–6,16,39.
func switchCFGTrace(t *testing.T, graph ResolvedSwitchCFG, matches map[string]bool) []string {
	t.Helper()
	var trace []string
	current := 0
	for steps := 0; steps <= len(graph.Nodes); steps++ {
		node := graph.Nodes[current]
		label, choice := node.Kind, ""
		if node.Kind == "test" {
			key := fmt.Sprintf("%d.%d", node.Clause, node.Alternative)
			label += ":" + key
			choice = "miss"
			if matches[key] {
				choice = "match"
			}
		}
		if node.Kind == "body" {
			label += fmt.Sprintf(":%d", node.Clause)
		}
		trace = append(trace, label)
		next := -1
		for _, edge := range graph.Edges {
			if edge.From == current && edge.Feasible && (choice == "" || choice == edge.Kind) {
				if next != -1 {
					t.Fatal("ambiguous edge")
				}
				next = edge.To
			}
		}
		if next < 0 {
			return trace
		}
		current = next
	}
	t.Fatal("cycle in source-ordered switch dispatch")
	return nil
}

// TestInvalidSwitchHasNoCFG ensures recovery summaries cannot masquerade as a
// validated graph after case validation has failed.
// Rules: rules/control-flow/flowcontrol_switch.md — §§36–40.
func TestInvalidSwitchHasNoCFG(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/switch_cfg_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.New(string(data)))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	if len(a.Analyze(program)) == 0 {
		t.Fatal("duplicate accepted")
	}
	fn := program.Statements[1].(*ast.FunctionDeclaration)
	stmt := fn.Body.Statements[0].(*ast.SwitchStatement)
	flow, found := a.ResolvedSwitchFlowOf(stmt)
	if !found || flow.CFG.Validated || len(flow.CFG.Nodes) != 0 {
		t.Fatal(flow)
	}
}
