package deadlock

import (
	"reflect"
	"strings"
	"testing"
)

func summaryTestCall(a, b NodeID) SummaryCall {
	return SummaryCall{Scope: "plan/snapshot", Site: "caller/call", Bindings: []CallResourceBinding{{"p0", a}, {"p1", b}}}
}

func summaryTestInstantiate(t *testing.T, input SummaryInput, call SummaryCall) InstantiatedSummary {
	t.Helper()
	out, err := InstantiateFunctionSummary(summaryTestBuild(t, input), call)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func summaryTestSourcePoint(t *testing.T, out InstantiatedSummary, source FlowEventID) ResourcePoint {
	t.Helper()
	for _, b := range out.Analysis.Blocks {
		for _, p := range b.Points {
			if out.EventOrigins[p.Event] == source && !strings.HasPrefix(string(p.Event), "alias-release:") {
				return p
			}
		}
	}
	t.Fatalf("no point for %q", source)
	return ResourcePoint{}
}

func TestSummaryCallAliasesCreateStructuralSelfCandidateAndGraph(t *testing.T) {
	for _, same := range []bool{false, true} {
		for _, exclusive := range []bool{false, true} {
			t.Run(strings.Join([]string{map[bool]string{true: "same", false: "distinct"}[same], map[bool]string{true: "non-reentrant-exclusive", false: "unknown-semantics"}[exclusive]}, "/"), func(t *testing.T) {
				in := summaryTestInput()
				call := summaryTestCall("actual/A", "actual/B")
				if same {
					call.Bindings[1].Actual = "actual/A"
				} else {
					call.Relations = []ResourceAlias{{"actual/A", "actual/B", AliasDisjoint}}
				}
				if exclusive {
					call.NonReentrantExclusive = []NodeID{"actual/A"}
				}
				out := summaryTestInstantiate(t, in, call)
				want := 0
				if same && exclusive {
					want = 2
				}
				if len(out.SelfAliases) != want {
					t.Fatal("wrong alias classification", out.SelfAliases)
				}
				for _, candidate := range out.SelfAliases {
					if candidate.Held != DefinitelyHeld || !reflect.DeepEqual(candidate.SymbolicOrigins, []NodeID{"p0", "p1"}) {
						t.Fatal(candidate)
					}
				}
				graph, err := ProjectLockOrder(LockOrderInput{Flow: out.Flow})
				if err != nil {
					t.Fatal(err)
				}
				result, err := Analyze(graph)
				if err != nil {
					t.Fatal(err)
				}
				cyclic := 0
				for _, c := range result.Components {
					if len(c.Cycle) > 0 {
						cyclic++
					}
				}
				if (cyclic > 0) != same {
					t.Fatal("caller-bound lock order not consumed by existing graph", result)
				}
				for _, e := range graph.Evidence {
					if e.Strength != Unknown {
						t.Fatal("alias invented deadlock proof", e)
					}
				}
			})
		}
	}
}

func TestSummaryCallPreservesAliasPrecisionAcrossRelease(t *testing.T) {
	for _, relation := range []ResourceAliasRelation{AliasUnknown, AliasPossible, AliasDisjoint} {
		t.Run(string(relation), func(t *testing.T) {
			in := summaryTestInput()
			in.Flow.Blocks[0].Events = []ResourceEvent{{"take-first", AcquireSucceeded, "p0"}, {"end-other", HoldEnded, "p1"}, {"wait-first", AcquireWait, "p0"}}
			call := summaryTestCall("A", "B")
			call.Relations = []ResourceAlias{{"B", "A", relation}}
			call.NonReentrantExclusive = []NodeID{"A"}
			out := summaryTestInstantiate(t, in, call)
			point := summaryTestSourcePoint(t, out, "wait-first")
			want := PossiblyHeld
			if relation == AliasDisjoint {
				want = DefinitelyHeld
			}
			if resourceTestHeld(point.Before, "A") != want || len(out.SelfAliases) != 1 || out.SelfAliases[0].Held != want {
				t.Fatal(out)
			}
			if !reflect.DeepEqual(out.Relations, []ResourceAlias{{"A", "B", relation}}) {
				t.Fatal("alias precision collapsed", out.Relations)
			}
		})
	}
	// An omitted relation stays unknown and is just as conservative as explicit Unknown.
	in := summaryTestInput()
	in.Flow.Blocks[0].Events = []ResourceEvent{{"take", AcquireSucceeded, "p0"}, {"end", HoldEnded, "p1"}, {"wait", AcquireWait, "p0"}}
	out := summaryTestInstantiate(t, in, summaryTestCall("A", "B"))
	if resourceTestHeld(summaryTestSourcePoint(t, out, "wait").Before, "A") != PossiblyHeld {
		t.Fatal("different IDs implied disjointness")
	}
	// Exact alias release must remove the hold, not merely weaken it.
	call := summaryTestCall("A", "A")
	call.NonReentrantExclusive = []NodeID{"A"}
	out = summaryTestInstantiate(t, in, call)
	if len(out.SelfAliases) != 0 || resourceTestHeld(summaryTestSourcePoint(t, out, "wait").Before, "A") != NotHeld {
		t.Fatal("stale self-hold after alias release", out)
	}
}

func TestSummaryCallRequirementsEffectsAndDetachedNormalReturns(t *testing.T) {
	in := summaryTestInput()
	in.Flow.InitialHeld = []HeldResource{{"p0", PossiblyHeld}, {"p1", DefinitelyHeld}}
	in.Flow.Blocks[0].Events = nil
	in.Execution = []ExecutionEffect{{ID: "foreign/1", Kind: "foreign-progress", Target: "canonical/completion", Resource: "p1", Uncertainty: []string{"foreign progress unavailable"}}}
	in.Uncertainty = []string{"open call"}
	call := summaryTestCall("A", "A")
	s := summaryTestBuild(t, in)
	out, err := InstantiateFunctionSummary(s, call)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Flow.InitialHeld) != 1 || out.Flow.InitialHeld[0].Certainty != DefinitelyHeld || resourceTestHeld(out.HeldOnReturn, "A") != DefinitelyHeld {
		t.Fatal(out)
	}
	if out.Execution[0].Resource != "A" || out.Execution[0].Target != "canonical/completion" || out.EffectsComplete || out.Uncertainty[0] != "open call" {
		t.Fatal(out.Execution)
	}
	out.Origins[0].Symbolic.ID = "corrupt"
	out.Execution[0].Uncertainty[0] = "corrupt"
	out.Flow.InitialHeld[0].Certainty = PossiblyHeld
	out.Uncertainty[0] = "corrupt"
	again, err := InstantiateFunctionSummary(s, call)
	if err != nil {
		t.Fatal(err)
	}
	if again.Origins[0].Symbolic.ID != "p0" || again.Execution[0].Uncertainty[0] != "foreign progress unavailable" || again.Flow.InitialHeld[0].Certainty != DefinitelyHeld || again.Uncertainty[0] != "open call" {
		t.Fatal("instantiation changed reusable summary", again)
	}
	call.Site = "second-call"
	other, err := InstantiateFunctionSummary(s, call)
	if err != nil {
		t.Fatal(err)
	}
	if again.Flow.Entry == other.Flow.Entry || again.Execution[0].ID == other.Execution[0].ID {
		t.Fatal("call identities collapsed")
	}
}

func TestSummaryCallConditionalReleaseUnreachableAndLoops(t *testing.T) {
	in := summaryTestInput()
	in.Flow.Blocks = []ResourceBlock{
		{ID: "entry", Events: []ResourceEvent{{"first", AcquireSucceeded, "p0"}}, Successors: []FlowBlockID{"left", "right"}},
		{ID: "left", Events: []ResourceEvent{{"release", HoldEnded, "p1"}}, Successors: []FlowBlockID{"join"}},
		{ID: "right", Successors: []FlowBlockID{"join"}},
		{ID: "join", Events: []ResourceEvent{{"loop-wait", AcquireWait, "p1"}}, Successors: []FlowBlockID{"join", "return"}},
		{ID: "return"},
		{ID: "unreachable", Events: []ResourceEvent{{"dead-wait", AcquireWait, "p1"}}},
	}
	in.ReturnBlocks = []FlowBlockID{"return", "unreachable"}
	call := summaryTestCall("A", "A")
	call.NonReentrantExclusive = []NodeID{"A"}
	out := summaryTestInstantiate(t, in, call)
	if len(out.SelfAliases) != 1 || out.SelfAliases[0].Held != PossiblyHeld || resourceTestHeld(out.HeldOnReturn, "A") != PossiblyHeld {
		t.Fatal(out)
	}
	// Canonical results must not depend on producer block/binding order.
	for l, h := 0, len(in.Flow.Blocks)-1; l < h; l, h = l+1, h-1 {
		in.Flow.Blocks[l], in.Flow.Blocks[h] = in.Flow.Blocks[h], in.Flow.Blocks[l]
	}
	call.Bindings[0], call.Bindings[1] = call.Bindings[1], call.Bindings[0]
	again := summaryTestInstantiate(t, in, call)
	if !reflect.DeepEqual(out, again) {
		t.Fatal("producer order changed call summary")
	}
}

func TestSummaryCallRejectsInvalidOrContradictoryBindings(t *testing.T) {
	tests := []struct {
		name string
		edit func(*SummaryCall)
	}{
		{"missing site", func(c *SummaryCall) { c.Site = "" }},
		{"other plan", func(c *SummaryCall) { c.Scope = "other-plan" }},
		{"missing binding", func(c *SummaryCall) { c.Bindings = c.Bindings[:1] }},
		{"extra binding", func(c *SummaryCall) { c.Bindings = append(c.Bindings, CallResourceBinding{"p9", "Q"}) }},
		{"duplicate binding", func(c *SummaryCall) { c.Bindings = append(c.Bindings, c.Bindings[0]) }},
		{"empty actual", func(c *SummaryCall) { c.Bindings[0].Actual = "" }},
		{"same different ids", func(c *SummaryCall) { c.Relations = []ResourceAlias{{"A", "B", AliasSame}} }},
		{"disjoint same id", func(c *SummaryCall) { c.Relations = []ResourceAlias{{"A", "A", AliasDisjoint}} }},
		{"unknown relation", func(c *SummaryCall) { c.Relations = []ResourceAlias{{"A", "B", "guess"}} }},
		{"dangling relation", func(c *SummaryCall) { c.Relations = []ResourceAlias{{"A", "X", AliasDisjoint}} }},
		{"reversed duplicate", func(c *SummaryCall) {
			c.Relations = []ResourceAlias{{"A", "B", AliasPossible}, {"B", "A", AliasDisjoint}}
		}},
		{"unknown semantics", func(c *SummaryCall) { c.NonReentrantExclusive = []NodeID{"missing"} }},
		{"duplicate semantics", func(c *SummaryCall) { c.NonReentrantExclusive = []NodeID{"A", "A"} }},
	}
	s := summaryTestBuild(t, summaryTestInput())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := summaryTestCall("A", "B")
			tt.edit(&c)
			out, err := InstantiateFunctionSummary(s, c)
			if err == nil || out.Callable != "" {
				t.Fatal("invalid call published", out, err)
			}
		})
	}
	if out, err := InstantiateFunctionSummary(FunctionSummary{}, summaryTestCall("A", "B")); err == nil || out.Callable != "" {
		t.Fatal("zero summary instantiated")
	}
}

func TestSummaryCallOpaqueIdentityFraming(t *testing.T) {
	in := summaryTestInput()
	in.Flow.Blocks[0].Events = append(in.Flow.Blocks[0].Events, ResourceEvent{ID: "alias-release:锁:🙂", Kind: HoldEnded, Resource: "p1"})
	call := summaryTestCall("A:🙂", "B:锁")
	call.Site = "caller:🙂/1:"
	out := summaryTestInstantiate(t, in, call)
	ids := map[FlowEventID]bool{}
	for _, block := range out.Flow.Blocks {
		for _, e := range block.Events {
			if ids[e.ID] || out.EventOrigins[e.ID] == "" {
				t.Fatal("identity collision or lost cause", e)
			}
			ids[e.ID] = true
		}
	}
	if len(out.Origins) != 2 || out.Origins[0].Actual != "A:🙂" || out.Origins[1].Actual != "B:锁" {
		t.Fatal(out.Origins)
	}
}
