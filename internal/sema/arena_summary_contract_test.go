package sema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"testing"

	"sec/internal/ast"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestArenaSummaryContract checks the shared P19 effect/call-graph views rather
// than deriving allocation, domains or provider guarantees from source spelling.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md §§52-64,136-137;
// rules/memory/allocation.md §§6,24; rules/memory/arena.md §§76-77.
func TestArenaSummaryContract(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/arena_summary_contract.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		definition, ok := target.Find(target.Target{OS: "linux", Arch: arch})
		if !ok {
			t.Fatal(arch)
		}
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		plan.Allocation = layout.AssumedAllocation("hosted") // armv7 has no qualified heap
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			t.Run(fmt.Sprintf("%s/%s", arch, depth), func(t *testing.T) {
				p := parser.New(lexer.NewWithFile(string(data), "arena_summary_contract.sec")).Parse()
				if p.HasErrors {
					t.Fatal(p.Diagnostics)
				}
				a := NewAnalyzerWithScalarPlanAndDepth(plan, depth)
				if errors := a.Analyze(p.Program); len(errors) != 0 {
					t.Fatal(errors)
				}
				graph := a.CallGraph()
				id := func(name string) CallableID { return callGraphNodeIDByName(t, graph, name) }
				contexts := a.AllocationContextRequirements()
				for name, required := range map[string]bool{"Borrowed": false, "Owned": true, "Growing": true, "UnknownBacking": false, "Forward": true, "Recursive": true, "SpawnOnly": false} {
					if (contexts[id(name)] == AllocationContextRequired) != required {
						t.Fatal(name, contexts)
					}
				}
				for _, name := range []string{"Borrowed", "Owned", "Growing", "UnknownBacking", "Forward", "Recursive"} {
					if !graph.ArenaSummary(id(name)).MayAllocate {
						t.Fatal("lost allocation", name)
					}
				}
				if !graph.ArenaSummary(id("Open")).AllocationUnknown || !a.AllocationFact(id("Open")).HasUnknown {
					t.Fatal("open callable became allocation-free")
				}
				if graph.ArenaSummary(id("SpawnOnly")).MayAllocate {
					t.Fatal("child allocation leaked into creator")
				}
				// A call site resolves its target's canonical summary, including
				// recursive fixed points; it must not need a parallel solver.
				found := false
				for _, call := range graph.Outgoing(id("Forward")) {
					for _, callee := range call.Targets {
						if callee == id("Owned") {
							found = true
							if !sameStackExecution(call.Execution) || contexts[callee] != AllocationContextRequired || !graph.ArenaSummary(callee).MayAllocate {
								t.Fatal(call)
							}
						}
					}
				}
				if !found {
					t.Fatal("missing synchronous call-site summary")
				}
				kinds := map[ArenaOperationKind]bool{}
				providers := map[ArenaProviderEffect]bool{}
				for expression := range a.arenaOperationPlans {
					operation, known := a.ResolvedArenaOperationPlanOf(expression)
					if !known || operation.Effects == nil {
						t.Fatal(operation)
					}
					effect := operation.Effects
					kinds[operation.Operation] = true
					providers[effect.Provider] = true
					events := graph.ArenaSummary(effect.Callable).DirectEffects
					if effect.DirectEffectIndex >= len(events) || !reflect.DeepEqual(effect.Event, events[effect.DirectEffectIndex]) || effect.Event.Domain != operation.Domain || effect.Resource != operation.InvalidationDomain {
						t.Fatal("lost source/domain identity", operation)
					}
					if effect.Provider != ArenaProviderNone && !effect.ProviderEffectsUnknown {
						t.Fatal("fabricated provider guarantee", effect)
					}
					expected := BackingTransitionNone
					switch operation.Operation {
					case ArenaOperationCreate:
						expected = BackingTransitionEstablishDomain
					case ArenaOperationReset:
						expected = BackingTransitionAdvanceEpoch
					case ArenaOperationRelease:
						expected = BackingTransitionEndDomain
					}
					if effect.Transition != expected || !effect.MustPreserveOrder || effect.CSESafe {
						t.Fatal("lost storage transition", effect)
					}
				}
				if len(kinds) != 5 || !providers[ArenaProviderAcquire] || !providers[ArenaProviderGrow] || !providers[ArenaProviderReclaim] || !providers[ArenaProviderFromBacking] {
					t.Fatal(kinds, providers)
				}
				// The public views must detach maps, nested slices and exact
				// big integers; readers must never rewrite lowering evidence.
				before := a.ArenaDemandReports()
				for _, report := range before {
					if report.Name == "Growing" && report.Summaries[0].CapacityBytes != nil {
						t.Fatal("initial growable request became a fixed capacity bound", report)
					}
				}
				if len(before) < 3 {
					t.Fatal("missing demand", before)
				}
				for _, report := range before {
					for _, summary := range report.Summaries {
						if summary.Domain == 0 {
							t.Fatal("missing demand domain", report)
						}
					}
				}
				expected, err := json.Marshal(before)
				if err != nil {
					t.Fatal(err)
				}
				mutated := a.ArenaDemandReports()
				for i := range mutated {
					for j := range mutated[i].Summaries {
						s := &mutated[i].Summaries[j]
						if s.Bytes != nil {
							s.Bytes.SetInt64(999)
						}
						if s.CapacityBytes != nil {
							s.CapacityBytes.SetInt64(999)
						}
						s.Kind, s.Expression = "corrupt", "corrupt"
					}
				}
				actual, err := json.Marshal(a.ArenaDemandReports())
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(expected, actual) {
					t.Error("demand report aliases canonical facts")
				}
				contexts[id("Owned")] = AllocationContextNone
				delete(contexts, id("Forward"))
				if a.AllocationContextRequirements()[id("Owned")] != AllocationContextRequired || !a.RequiresAllocationContextAt(graph.nodes[id("Forward")].Declaration) {
					t.Fatal("context map aliases canonical requirement")
				}
				// Queries stay read-only across consumer order and body lookup.
				for _, statement := range p.Program.Statements {
					if fn, ok := statement.(*ast.FunctionDeclaration); ok && fn.Name.Value == "Borrowed" {
						demand := a.ArenaDemandSummariesOf(fn.Body)
						if len(demand) != 1 || demand[0].Bytes == nil || demand[0].CapacityBytes.Int64() != 32 {
							t.Fatal(demand)
						}
					}
				}
				empty, err := os.ReadFile("../../testdata/sema/arena_summary_empty.sec")
				if err != nil {
					t.Fatal(err)
				}
				parsed := parser.New(lexer.NewWithFile(string(empty), "arena_summary_empty.sec")).Parse()
				if parsed.HasErrors {
					t.Fatal(parsed.Diagnostics)
				}
				if errors := a.Analyze(parsed.Program); len(errors) != 0 {
					t.Fatal(errors)
				}
				if len(a.ArenaDemandReports()) != 0 {
					t.Fatal("stale demand after Analyzer reuse")
				}
				requirements := a.AllocationContextRequirements()
				if len(requirements) != 1 {
					t.Fatal("stale context identities", requirements)
				}
				for _, requirement := range requirements {
					if requirement != AllocationContextNone {
						t.Fatal("stale ambient requirement")
					}
				}

			})
		}
	}
}
