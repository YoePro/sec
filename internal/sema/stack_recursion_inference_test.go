package sema

import (
	"math/big"
	"os"
	"reflect"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// boundedStackSource uses real call resolution and dominating range facts;
// tests do not manufacture positive progress facts or verified depth contracts.
// Rules: rules/analysis/stack_analysis.md — §§21–26,83.
func boundedStackSource(t *testing.T) *CallGraph {
	t.Helper()
	source, err := os.ReadFile("../../testdata/sema/stack_bounded_recursion/values.sec")
	if err != nil {
		t.Fatal(err)
	}
	parsed := parser.New(lexer.NewWithFile(string(source), "bounded_stack.sec"))
	program := parsed.ParseProgram()
	if len(parsed.Errors()) != 0 {
		t.Fatal(parsed.Errors())
	}
	a := NewAnalyzer()
	errs := a.Analyze(program)
	assertSemaErrors(t, errs, nil)
	return a.CallGraph()
}

func TestStackSourceRecursionDepthInference(t *testing.T) {
	graph := boundedStackSource(t)
	proofs := InferStackRecursionDepthProofs(graph, StackMeasurementSemantic, "")
	got := map[string]string{}
	for _, proof := range proofs {
		count, _ := proof.depth.Count()
		for member := range proof.members {
			node, _ := graph.Node(member)
			got[node.Name] = count.String()
		}
	}
	wide := new(big.Int).Lsh(big.NewInt(1), 256).String()
	want := map[string]string{"ContractBound": "8", "Constrained": "11", "Signed": "256", "Countdown": "256", "Stride": "86", "Even": "256", "Odd": "256", "TwoCycles": "256", "OtherCycle": "256", "Wide": wide}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("source proof bounds = %v; want %v", got, want)
	}
	// Default composition consumes the producer without manual proof injection.
	frames := &StackSummaryStore{}
	one, _ := NewExactStackBound(big.NewInt(1))
	for _, node := range graph.Nodes() {
		_ = frames.RecordSemantic(SemanticStackSummary{Callable: node.ID, CompilationPlanID: "plan", OwnFrame: one})
	}
	// A finite depth never guesses the stack cost of a panic runtime helper.
	for _, summary := range ComposeSemanticStackSummaries(graph, frames, "plan") {
		if node, _ := graph.Node(summary.Callable); node.Name == "Stride" && summary.TransitiveMaximum.Kind() != StackBoundUnknown {
			t.Fatal("missing runtime facts became finite", summary)
		}
	}
	// Independent test-only runtime contracts isolate recursion composition.
	var runtime StackExternalContractStore
	zero, _ := NewExactStackBound(new(big.Int))
	for id, effects := range graph.effects {
		for _, effect := range effects {
			if isPanicEffectKind(effect.Kind) && effect.Kind != EffectMayPanicUnknownCallee {
				err := runtime.RecordEffect(StackRuntimeEffectContract{Caller: id, Kind: effect.Kind, Source: effect.Source, Guarantee: StackExternalGuarantee{MeasurementLevel: StackMeasurementSemantic, CompilationPlanID: "plan", Maximum: zero, NoReentry: true}})
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for _, summary := range ComposeSemanticStackSummariesWithBoundaryContracts(graph, frames, "plan", StackBoundaryContracts{External: &runtime}) {
		node, _ := graph.Node(summary.Callable)
		if expected, ok := want[node.Name]; ok {
			size, finite := summary.TransitiveMaximum.Bytes()
			if !finite || size.String() != expected || summary.TransitiveMaximum.Kind() != StackBoundUpperBound {
				t.Fatalf("%s: %s causes=%+v", node.Name, summary.TransitiveMaximum, summary.MaximumCause)
			}
		} else if summary.TransitiveMaximum.Kind() != StackBoundUnknown {
			t.Fatalf("%s gained unsupported finite bound: %s", node.Name, summary.TransitiveMaximum)
		}
	}
}

// Every canonical internal edge must retain positive progress, even if another
// cycle decreases. Proofs are snapshot/plan bound and graph views are detached.
// Rules: rules/analysis/stack_analysis.md — §§26,68; Summary invalidation.
func TestStackSourceRecursionCoverageAndSnapshots(t *testing.T) {
	graph := boundedStackSource(t)
	var entry CallableID
	for _, node := range graph.Nodes() {
		if node.Name == "TwoCycles" {
			entry = node.ID
		}
	}
	has := func(g *CallGraph, id CallableID, plan string) bool {
		for _, proof := range InferStackRecursionDepthProofs(g, StackMeasurementSemantic, plan) {
			if proof.members[id] {
				return true
			}
		}
		return false
	}
	if !has(graph, entry, "") {
		t.Fatal("source multi-cycle proof missing")
	}
	changed := graph.clone()
	for i, site := range changed.sites {
		node, _ := changed.Node(site.Caller)
		if node.Name == "OtherCycle" {
			changed.sites[i].StackProgress = nil
		}
	}
	if has(changed, entry, "") {
		t.Fatal("one decreasing cycle authorized an unproved other cycle")
	}
	if !has(graph, entry, "") {
		t.Fatal("clone mutation changed source graph")
	}
	// Returned node and call-site facts cannot alter a retained graph.
	node, _ := graph.Node(entry)
	node.StackParameters[0].Maximum = "0"
	component := graph.SameStackSCC(entry)
	component[0].StackParameters[0].Maximum = "0"
	sites := graph.Outgoing(entry)
	sites[0].StackProgress[0].Decrease = "0"
	if !has(graph, entry, "") {
		t.Fatal("query mutation changed retained proof inputs")
	}
	// Missing/open/mixed coverage is never upgraded by a known decreasing edge.
	for _, mode := range []string{"open", "mixed", "unknown"} {
		changed = graph.clone()
		for i, site := range changed.sites {
			if site.Caller != entry {
				continue
			}
			switch mode {
			case "open":
				changed.sites[i].TargetSet.HasOpenContract = true
			case "mixed":
				changed.sites[i].Targets = append(changed.sites[i].Targets, entry)
			case "unknown":
				changed.sites[i].TargetSet.IsClosed = false
			}
			break
		}
		if has(changed, entry, "") {
			t.Fatal("incomplete target coverage gained finite proof", mode)
		}
	}
	scope := CallGraphScope{Module: "bounded_stack", CompilationPlan: "plan", CompilerModel: "model"}
	bound, err := graph.ForCompilationPlan(scope)
	if err != nil {
		t.Fatal(err)
	}
	scoped, ok := bound.CallableInScope(entry)
	if !ok || !has(bound, scoped, "plan") || has(bound, scoped, "other") {
		t.Fatal("plan binding lost recursion identity or accepted another plan")
	}
	var index WorkspaceCallGraphIndex
	deps := []CallGraphDependency{{Kind: "source", Identity: "bounded_stack.sec", Fingerprint: "bounded-source"}}
	lease, err := index.Begin(scope, deps)
	if err != nil {
		t.Fatal(err)
	}
	published, err := index.Publish(lease, graph)
	if err != nil || !published {
		t.Fatal("publish", published, err)
	}
	data, err := index.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := RestoreWorkspaceCallGraphIndex(data, map[CallGraphScope][]CallGraphDependency{scope: deps})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, ok := restored.Snapshot(scope, deps)
	if !ok || !has(snapshot, scoped, "plan") {
		t.Fatal("checkpoint lost canonical recursion evidence")
	}
}

// Depth, frame authority and explanation retain their measurement and plan
// domains; a canonical input range does not establish physical frame layout.
// Rules: rules/analysis/stack_analysis.md — §§6,21–26,64,68.
func TestStackSourceRecursionReportsAndMachineLevel(t *testing.T) {
	graph := boundedStackSource(t)
	var id CallableID
	for _, node := range graph.Nodes() {
		if node.Name == "Constrained" {
			id = node.ID
		}
	}
	var frames StackSummaryStore
	frame, _ := NewExactStackBound(big.NewInt(2))
	_ = frames.RecordMachine(MachineStackSummary{Callable: id, CompilationPlanID: "plan", OwnFrame: frame})
	// The checked subtraction keeps its panic path; a test-only runtime contract
	// bounds it, so only the recursion depth is under test.
	var runtime StackExternalContractStore
	zero, _ := NewExactStackBound(new(big.Int))
	for _, effect := range graph.effects[id] {
		if err := runtime.RecordEffect(StackRuntimeEffectContract{Caller: id, Kind: effect.Kind, Source: effect.Source, Guarantee: StackExternalGuarantee{MeasurementLevel: StackMeasurementMachine, CompilationPlanID: "plan", Maximum: zero, NoReentry: true}}); err != nil {
			t.Fatal(err)
		}
	}
	machine, err := ComposeMachineStackSummariesWithBoundaryContracts(graph, &frames, "plan", StackBoundaryContracts{External: &runtime})
	if err != nil {
		t.Fatal(err)
	}
	for _, summary := range machine {
		if summary.Callable == id {
			size, finite := summary.TransitiveMaximum.Bytes()
			if !finite || size.String() != "22" {
				t.Fatal("machine composition lost depth", summary)
			}
		}
	}
	semantic, _ := NewExactStackBound(big.NewInt(1))
	_ = frames.RecordSemantic(SemanticStackSummary{Callable: id, OwnFrame: semantic})
	for _, summary := range ComposeSemanticStackSummaries(graph, &frames, "") {
		_ = frames.RecordSemantic(summary)
	}
	found := false
	for _, report := range frames.SemanticExplanations(graph, nil) {
		if report.Callable != id {
			continue
		}
		if len(report.Recursion) != 1 || !report.Recursion[0].HasVerifiedDepth || report.Recursion[0].Depth.String() != "UpperBoundDepth(11)" || report.Recursion[0].DepthSource.File != "bounded_stack.sec" {
			t.Fatal("explanation lost source depth", report)
		}
		found = true
	}
	if !found {
		t.Fatal("missing recursive source report")
	}
	if len(InferStackRecursionDepthProofs(graph, StackMeasurementMachine, "")) != 0 {
		t.Fatal("machine depth lacks plan identity")
	}
	old := InferStackRecursionDepthProofs(graph, StackMeasurementSemantic, "")
	node := graph.nodes[id]
	node.StackParameters[0].Maximum = "9"
	graph.nodes[id] = node
	if matchingStackRecursionProof(graph, stackRecursionGraphStamp(graph), []CallableID{id}, StackMeasurementSemantic, "", old) != nil {
		t.Fatal("stale range proof was reused")
	}
}
