package sema

import (
	"slices"

	"sec/internal/ast"
	"sec/internal/lexer"
)

// ResolvedSwitchTest preserves one validated atomic case predicate. Range
// bounds belong to this predicate; this dispatch graph does not choose their
// physical lowering (MD-103). Operands retain source order and resolved types.
// Rules: rules/control-flow/flowcontrol_switch.md — §§4–12,39.
type ResolvedSwitchTest struct {
	Source                       lexer.Token
	Predicate                    string
	Operands                     []lexer.Token
	OperandTypes                 []string
	HasLowerBound, HasUpperBound bool
	MatchPossible, MissPossible  bool
}

// SwitchCFGNode is a construct-local boundary: entry evaluates the subject
// once, test evaluates one alternative, body delegates its internal statement
// flow, continuation leaves the switch, and excluded is a proven impossible
// unmatched path. Node IDs are deterministic slice indices, not global IDs.
// Rules: rules/control-flow/flowcontrol_switch.md — §§4–6,15–19,32,39.
type SwitchCFGNode struct {
	Kind        string
	Clause      int
	Alternative int
	Source      lexer.Token
	Reachable   bool
}

// SwitchCFGEdge preserves the reason for a dispatch transfer. Feasible is a
// semantic path fact, distinct from whether its source can be reached. A
// fallthrough edge targets a body directly, never that clause's tests.
// Rules: rules/control-flow/flowcontrol_switch.md — §§5,16,32,39.
type SwitchCFGEdge struct {
	From, To  int
	Kind      string
	Feasible  bool
	Reachable bool
}

// ResolvedSwitchCFG is the canonical switch dispatch graph owned by the
// existing ResolvedSwitchFlow. Body-internal returns/breaks/continues belong to
// their existing statement-flow owners; only body paths that reach another
// switch boundary have outgoing edges here. Invalid analysis publishes no CFG.
// Rules: rules/control-flow/flowcontrol_switch.md — §§32–39.
type ResolvedSwitchCFG struct {
	Validated bool
	Nodes     []SwitchCFGNode
	Edges     []SwitchCFGEdge
}

// resolvedSwitchTest captures facts while the alternative is being validated,
// before subsequent case expressions can mutate its input state. It performs
// no inference and uses the existing compile-time boolean proof owner.
// Rules: rules/control-flow/flowcontrol_switch.md — §§5–12,36–39.
func (a *Analyzer) resolvedSwitchTest(item ast.SwitchCaseItem, hasSubject bool) ResolvedSwitchTest {
	test := ResolvedSwitchTest{MatchPossible: true, MissPossible: true}
	var operands []ast.Expression
	switch item := item.(type) {
	case *ast.SwitchValueCase:
		test.Source, test.Predicate = item.Token, "equal"
		operands = []ast.Expression{item.Value}
		if !hasSubject {
			test.Predicate = "condition"
			if holds, known := a.constantBooleanValue(item.Value); known {
				test.MatchPossible, test.MissPossible = holds, !holds
			}
		}
	case *ast.SwitchRangeCase:
		test.Source, test.Predicate = item.Token, "closed-range"
		if item.Range != nil {
			test.HasLowerBound, test.HasUpperBound = item.Range.Start != nil, item.Range.End != nil
			if item.Range.Exclusive {
				test.Predicate = "half-open-range"
			}
			operands = []ast.Expression{item.Range.Start, item.Range.End}
		}
	case *ast.SwitchRelationalCase:
		test.Source, test.Predicate = item.Token, item.Operator
		operands = []ast.Expression{item.Value}
	}
	for _, operand := range operands {
		if operand != nil {
			test.Operands = append(test.Operands, expressionToken(operand))
			test.OperandTypes = append(test.OperandTypes, graphTypeIdentity(a.expressionTypes[operand]))
		}
	}
	return test
}

// buildResolvedSwitchCFG connects the already resolved source-ordered clause
// facts. Coverage is supplied by Sema, never reconstructed from source patterns.
// Range predicates remain atomic; no Semantic IR opcode/serialization is added.
// Rules: rules/control-flow/flowcontrol_switch.md — §§4–6,14–19,32,39.
func buildResolvedSwitchCFG(source lexer.Token, clauses []ResolvedSwitchClauseFlow, exhaustive bool) ResolvedSwitchCFG {
	graph := ResolvedSwitchCFG{Validated: true, Nodes: []SwitchCFGNode{
		{Kind: "entry", Clause: -1, Alternative: -1, Source: source},
		{Kind: "continuation", Clause: -1, Alternative: -1},
		{Kind: "unmatched", Clause: -1, Alternative: -1},
	}}
	if exhaustive {
		graph.Nodes[2].Kind = "excluded"
	}
	heads, bodies := make([]int, len(clauses)), make([]int, len(clauses))
	tests := make([][]int, len(clauses))
	for index, clause := range clauses {
		heads[index] = len(graph.Nodes)
		for alternative, test := range clause.Tests {
			tests[index] = append(tests[index], len(graph.Nodes))
			graph.Nodes = append(graph.Nodes, SwitchCFGNode{Kind: "test", Clause: clause.SourceIndex, Alternative: alternative, Source: test.Source})
		}
		bodies[index] = len(graph.Nodes)
		graph.Nodes = append(graph.Nodes, SwitchCFGNode{Kind: "body", Clause: clause.SourceIndex, Alternative: -1, Source: clause.Source})
	}
	add := func(from, to int, kind string, feasible bool) {
		graph.Edges = append(graph.Edges, SwitchCFGEdge{From: from, To: to, Kind: kind, Feasible: feasible})
	}
	first := 2
	if len(heads) > 0 {
		first = heads[0]
	}
	add(0, first, "enter", first != 2 || !exhaustive)
	for index, clause := range clauses {
		next := 2
		if index+1 < len(heads) {
			next = heads[index+1]
		}
		for alternative, test := range clause.Tests {
			miss := next
			if alternative+1 < len(clause.Tests) {
				miss = tests[index][alternative+1]
			}
			add(tests[index][alternative], bodies[index], "match", test.MatchPossible)
			add(tests[index][alternative], miss, "miss", test.MissPossible && (miss != 2 || !exhaustive))
		}
		if clause.FallsThrough && index+1 < len(bodies) {
			add(bodies[index], bodies[index+1], "fallthrough", true)
		} else if clause.Continues {
			add(bodies[index], 1, "continue", true)
		}
	}
	if !exhaustive {
		add(2, 1, "unmatched", true)
	}
	graph.Nodes[0].Reachable = true
	outgoing := make([][]int, len(graph.Nodes))
	for index, edge := range graph.Edges {
		outgoing[edge.From] = append(outgoing[edge.From], index)
	}
	queue := []int{0}
	for len(queue) != 0 {
		from := queue[0]
		queue = queue[1:]
		for _, index := range outgoing[from] {
			edge := &graph.Edges[index]
			if edge.From != from || !edge.Feasible {
				continue
			}
			edge.Reachable = true
			if !graph.Nodes[edge.To].Reachable {
				graph.Nodes[edge.To].Reachable = true
				queue = append(queue, edge.To)
			}
		}
	}
	return graph
}

// cloneResolvedSwitchClauses detaches canonical type IDs and operand slices so a
// presentation/query consumer cannot change the canonical analysis result.
// Rules: rules/compiler/semantic_ir.md — immutable resolved semantic facts;
// rules/control-flow/flowcontrol_switch.md — §§36–39.
func cloneResolvedSwitchClauses(clauses []ResolvedSwitchClauseFlow) []ResolvedSwitchClauseFlow {
	result := slices.Clone(clauses)
	for index := range result {
		result[index].Tests = slices.Clone(clauses[index].Tests)
		for alternative := range result[index].Tests {
			test := &result[index].Tests[alternative]
			test.Operands = slices.Clone(test.Operands)
			test.OperandTypes = slices.Clone(test.OperandTypes)
		}
	}
	return result
}
