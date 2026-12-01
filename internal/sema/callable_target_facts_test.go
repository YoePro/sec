package sema

import (
	"os"
	"reflect"
	"sort"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Whole target-set forms survive local joins, copies and captured carriers
// without turning an open contract into an effect or environment proof.
// Rules: rules/analysis/closure_analysis.md §§18-20,24; rules/analysis/call_graph.md — Open callable contract.
func TestCallableTargetFacts(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/callable_target_facts.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), "target-facts.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzer()
	for pass := 0; pass < 2; pass++ {
		if errors := a.Analyze(program); len(errors) != 0 {
			t.Fatal(errors)
		}
		graph := a.CallGraph()
		names := func(targets CallableTargetSet) []string {
			result := []string{}
			for _, body := range targets.KnownTargets {
				node, ok := graph.Node(graph.bodyNodes[body])
				if !ok {
					t.Fatal("dangling target", body)
				}
				result = append(result, node.Name)
			}
			sort.Strings(result)
			return result
		}
		for _, tc := range []struct {
			name   string
			closed bool
			names  []string
		}{
			{"Closed", true, []string{"Risky", "Safe"}},
			{"Open", false, []string{}},
			{"Mixed", false, []string{"Risky", "Safe"}},
			{"Rebound", true, []string{"Safe"}},
			{"Contract", false, []string{}},
		} {
			sites := graph.Outgoing(callGraphNodeIDByName(t, graph, tc.name))
			if len(sites) != 1 {
				t.Fatal(tc.name, sites)
			}
			site := sites[0]
			if site.TargetSet.IsClosed != tc.closed || !reflect.DeepEqual(names(site.TargetSet), tc.names) {
				t.Fatal(tc.name, "invocation lost canonical targets", site.TargetSet)
			}
			if !tc.closed && (!site.TargetSet.HasOpenContract || site.TargetSet.Contract == nil || !graph.EffectSummary(site.Caller).MayPanic || !graph.ArenaSummary(site.Caller).AllocationUnknown) {
				t.Fatal(tc.name, "unknown contract became positive proof", site)
			}
			if tc.name == "Contract" && (!site.TargetSet.Contract.Parameters[0].Consuming || !reflect.DeepEqual(site.TargetSet.Contract.ExecutionRequirements, []string{"task"})) {
				t.Fatal("copy erased ownership or execution contract", site.TargetSet)
			}
		}
		count := 0
		ast.Visit(program, func(node any) bool {
			call, ok := node.(*ast.CallExpression)
			if !ok {
				return true
			}
			fact, found := a.ResolvedCallableTargetsOf(call.Callee)
			if !found {
				t.Fatal("missing source target fact", call.String())
			}
			if !fact.IsClosed && (!fact.HasOpenContract || fact.Contract == nil) {
				t.Fatal("uncovered open target", fact)
			}
			if fact.Contract != nil {
				fact.Contract.ReturnType = "corrupted"
			}
			if len(fact.KnownTargets) > 0 {
				fact.KnownTargets[0] = "corrupted"
			}
			again, _ := a.ResolvedCallableTargetsOf(call.Callee)
			for _, body := range again.KnownTargets {
				if body == "corrupted" {
					t.Fatal("query aliases target storage")
				}
			}
			if again.Contract != nil && again.Contract.ReturnType == "corrupted" {
				t.Fatal("query aliases contract")
			}
			count++
			return true
		})
		if count != 7 {
			t.Fatal("unexpected invocation count", count)
		}
		creations := a.ClosureCreations()
		if len(creations) != 1 || len(creations[0].Captures) != 1 {
			t.Fatal(creations)
		}
		dependency := creations[0].Captures[0].Dependencies
		if dependency.CallableTargets.IsClosed || dependency.CallableTargets.Contract == nil || !reflect.DeepEqual(names(dependency.CallableTargets), []string{"Safe"}) || dependency.CallableDependenciesKnown {
			t.Fatal("capture lost open targets or invented environment proof", dependency)
		}
		inner := graph.Outgoing(graph.bodyNodes[creations[0].Body])
		if len(inner) != 1 || inner[0].TargetSet.IsClosed || !reflect.DeepEqual(names(inner[0].TargetSet), []string{"Safe"}) {
			t.Fatal("captured invocation lost known-plus-open targets", inner)
		}
	}
	// Reusing the analyzer with a new program invalidates every old occurrence.
	var previous ast.Expression
	ast.Visit(program, func(node any) bool {
		if call, ok := node.(*ast.CallExpression); ok {
			previous = call.Callee
		}
		return true
	})
	p = parser.New(lexer.New("module main\nfn Empty() void {}"))
	if errors := a.Analyze(p.ParseProgram()); len(errors) != 0 {
		t.Fatal(errors)
	}
	if _, found := a.ResolvedCallableTargetsOf(previous); found {
		t.Fatal("stale source target fact")
	}
}
