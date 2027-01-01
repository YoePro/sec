package sema

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// waitExecutionAnalyzer runs real source through canonical effect and root
// producers under a synthetic selected plan, not a runtime qualification.
// Rules: rules/concurrency/scheduling.md §§27–28,47–48.
func waitExecutionAnalyzer(t *testing.T, plan layout.ResolvedScalarPlan) *Analyzer {
	t.Helper()
	data, err := os.ReadFile("../../testdata/sema/wait_execution.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), "wait_execution.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := NewAnalyzerWithScalarPlan(plan)
	if errs := a.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	return a
}

// A shared helper is classified separately for actual task, native thread and
// ordinary entry callers. Foreign/indirect calls and unreached bodies retain
// Unknown; source nonwaiting controls create no primitive wait facts.
// Rules: rules/concurrency/scheduling.md §§2,18,27–28,47–48;
// rules/concurrency/blocking.md §§3–5,16.
func TestWaitExecutionContextsAndCauses(t *testing.T) {
	base := layout.ResolvedScalarPlan{TargetOS: "test", TargetArch: "test", Profile: "test", Allocation: layout.AssumedAllocation("test"), PointerWidthBits: 64, Endianness: layout.LittleEndian}
	for _, taskMode := range []layout.WaitRealization{layout.WaitTaskSuspension, layout.WaitPhysicalBlocking, layout.WaitUnsupported} {
		plan, err := base.WithSchedulingCapabilities([]layout.SchedulingCapability{{Feature: layout.SchedulingTaskSuspension, Availability: layout.CapabilitySupported, Provenance: "synthetic"}, {Feature: layout.SchedulingWorkerBlocking, Availability: layout.CapabilitySupported, Provenance: "synthetic"}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		var contracts []layout.SchedulingWaitContract
		for _, context := range []layout.ContextID{layout.ContextOrdinary, layout.ContextThread, layout.ContextTask} {
			mode := layout.WaitPhysicalBlocking
			if context == layout.ContextTask {
				mode = taskMode
			}
			for _, op := range []string{"Receiver.Receive", "await", "Task.join", "Thread.join", "select without default"} {
				contracts = append(contracts, layout.SchedulingWaitContract{Operation: op, Context: context, Realization: mode, Provenance: "synthetic complete operation contract", Reason: "not implemented in test profile"})
			}
		}
		plan, err = plan.WithSchedulingWaitContracts(contracts)
		if err != nil {
			t.Fatal(err)
		}
		a := waitExecutionAnalyzer(t, plan)
		facts, err := a.WaitExecutions()
		if err != nil {
			t.Fatal(err)
		}
		contexts := map[layout.ContextID]bool{}
		var wrapper, main CallableID
		for _, node := range a.callGraph.Nodes() {
			if node.Name == "Wrapper" {
				wrapper = node.ID
			}
			if node.Name == "main" {
				main = node.ID
			}
		}
		unknown := 0
		unreached := false
		for _, fact := range facts {
			if fact.Site.Operation == "Receiver.Receive" {
				contexts[fact.Context] = true
				want := layout.WaitPhysicalBlocking
				if fact.Context == layout.ContextTask {
					want = taskMode
				}
				if fact.Contract.Realization != want || fact.Missing != "" || fact.PlanFingerprint != plan.Fingerprints().Plan {
					t.Fatal("wrong physical realization", fact)
				}
			}
			if fact.Site.Kind != BlockEffectOperation {
				unknown++
				if fact.Contract.Realization != layout.WaitUnknown || fact.Missing == "" {
					t.Fatal("foreign/indirect upgraded", fact)
				}
			}
			if fact.Context == "" {
				unreached = true
			}
			if strings.Contains(string(fact.EffectCallable), "Poll") || fact.Site.Operation == "Thread.Yield" {
				t.Fatal("nonwaiting operation became wait", fact)
			}
		}
		if !contexts[layout.ContextOrdinary] || !contexts[layout.ContextTask] || !contexts[layout.ContextThread] || unknown < 2 || !unreached {
			t.Fatal("missing execution evidence", contexts, unknown, unreached, facts)
		}
		for _, context := range []layout.ContextID{layout.ContextTask, layout.ContextThread} {
			summary, err := a.WaitExecutionSummary(wrapper, context)
			if err != nil || len(summary) != 1 || len(summary[0].Path) != 2 || summary[0].Path[0] != wrapper {
				t.Fatal("lost transitive cause", summary, err)
			}
		}
		summary, err := a.WaitExecutionSummary(main, layout.ContextOrdinary)
		if err != nil {
			t.Fatal(err)
		}
		for _, fact := range summary {
			if fact.Context != layout.ContextOrdinary || strings.Contains(string(fact.EffectCallable), "lambda") {
				t.Fatal("spawn effect imported into caller", fact)
			}
		}
		for _, node := range a.callGraph.Nodes() {
			switch node.Name {
			case "SpawnOnly", "PollJoin":
				isolated, err := a.WaitExecutionSummary(node.ID, layout.ContextOrdinary)
				if err != nil || len(isolated) != 0 {
					t.Fatal("spawn child or nonselected join became caller wait", node.Name, isolated, err)
				}
			case "Recursive", "SelectWait":
				derived, err := a.WaitExecutionSummary(node.ID, layout.ContextTask)
				if err != nil || len(derived) != 1 || derived[0].Contract.Realization != taskMode {
					t.Fatal("lost recursive/select wait cause", node.Name, derived, err)
				}
				if node.Name == "SelectWait" && derived[0].Site.Operation != "select without default" {
					t.Fatal("select preparation acquired a primitive wait", derived)
				}
			}
		}
		copyFacts := append([]ResolvedWaitExecution(nil), facts...)
		facts[0].Path[0] = "wrong"
		facts[0].Missing = "wrong"
		again, err := a.WaitExecutions()
		if err != nil || reflect.DeepEqual(again, facts) || again[0].Path[0] == "wrong" || len(again) != len(copyFacts) {
			t.Fatal("mutable query", again, err)
		}
		stale := plan
		stale.Profile = "other"
		a.targetCapabilityPlan = stale
		if facts, err := a.WaitExecutions(); err == nil || len(facts) != 0 {
			t.Fatal("stale plan produced partial facts", facts, err)
		}
	}
}

// Generic suspension capability is insufficient for a concrete wait. Joins
// remain semantic may-wait operations for @noBlock even when a runtime can
// suspend a logical task without physically blocking its worker.
// Rules: rules/concurrency/blocking.md §§4–5,16; rules/foundations/attributes.md — "@noBlock".
func TestWaitExecutionUnknownAndJoinNoBlock(t *testing.T) {
	base := layout.ResolvedScalarPlan{TargetOS: "test", TargetArch: "test", Profile: "test", Allocation: layout.AssumedAllocation("test"), PointerWidthBits: 32, Endianness: layout.LittleEndian}
	plan, err := base.WithSchedulingCapabilities([]layout.SchedulingCapability{{Feature: layout.SchedulingTaskSuspension, Availability: layout.CapabilitySupported, Provenance: "synthetic"}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := waitExecutionAnalyzer(t, plan)
	facts, err := a.WaitExecutions()
	if err != nil || len(facts) == 0 {
		t.Fatal(facts, err)
	}
	for _, fact := range facts {
		if fact.Contract.Realization != layout.WaitUnknown || fact.Missing == "" {
			t.Fatal("generic capability invented operation proof", fact)
		}
	}
	data, err := os.ReadFile("../../testdata/sema/join_no_block_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), "join-invalid.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	bad := NewAnalyzer()
	errs := bad.Analyze(program)
	if len(errs) != 2 {
		t.Fatal("join escaped no-block verification", errs)
	}
	for _, err := range errs {
		if !strings.Contains(err.Message, "noBlock") || err.ID != diagnostics.NoBlockViolation || err.Help == "" || err.PreviousLine == 0 {
			t.Fatal(err)
		}
	}
	if facts, err := bad.WaitExecutions(); err == nil || len(facts) != 0 {
		t.Fatal("source-invalid snapshot obtained proof", facts, err)
	}
}

// Old checkpoints omitted joins and must not certify no-block summaries.
// Current snapshots retain the same source operation and join cause after restore.
// Rules: rules/compiler/incremental_compilation.md §§31–34;
// rules/concurrency/blocking.md §5; rules/analysis/call_graph.md — "Incremental compilation".
func TestWaitExecutionCheckpointJoinEffects(t *testing.T) {
	plan := layout.ResolvedScalarPlan{TargetOS: "test", TargetArch: "test", Profile: "test", Allocation: layout.AssumedAllocation("test"), PointerWidthBits: 64, Endianness: layout.LittleEndian}
	a := waitExecutionAnalyzer(t, plan)
	scope := CallGraphScope{Module: "main", CompilationPlan: plan.Fingerprints().Plan, CompilerModel: "wait-effects-v12"}
	deps := []CallGraphDependency{{Kind: "source", Identity: "wait_execution.sec", Fingerprint: "fixture-v1"}}
	var index WorkspaceCallGraphIndex
	lease, err := index.Begin(scope, deps)
	if err != nil {
		t.Fatal(err)
	}
	if committed, err := index.Publish(lease, a.CallGraph()); err != nil || !committed {
		t.Fatal(committed, err)
	}
	data, err := index.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	current := map[CallGraphScope][]CallGraphDependency{scope: deps}
	restored, err := RestoreWorkspaceCallGraphIndex(data, current)
	if err != nil {
		t.Fatal(err)
	}
	graph, ok := restored.Snapshot(scope, deps)
	if !ok {
		t.Fatal("missing current graph")
	}
	for _, entry := range []struct{ name, operation string }{{"RunTask", "Task.join"}, {"RunThread", "Thread.join"}} {
		id := callGraphNodeIDByName(t, graph, entry.name)
		summary := graph.BlockSummary(id)
		if !summary.MayBlock || len(summary.DirectEffects) != 1 || summary.DirectEffects[0].Operation != entry.operation {
			t.Fatal("join cause lost on restore", entry, summary)
		}
	}
	var checkpoint graphCheckpoint
	if err := json.Unmarshal(data, &checkpoint); err != nil {
		t.Fatal(err)
	}
	checkpoint.Version = 11
	old, err := json.Marshal(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreWorkspaceCallGraphIndex(old, current); err == nil {
		t.Fatal("pre-join producer graph accepted")
	}
}
