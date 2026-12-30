package deadlock

import (
	"reflect"
	"strings"
	"sync"
	"testing"
)

func summaryTestInput() SummaryInput {
	return SummaryInput{Callable: "module/function", Flow: ResourceFlow{
		Scope: "plan/snapshot", Resources: []NodeID{"p0", "p1"}, Entry: "entry",
		Blocks: []ResourceBlock{{ID: "entry", Events: []ResourceEvent{
			{ID: "take-first", Kind: AcquireSucceeded, Resource: "p0"},
			{ID: "wait-second", Kind: AcquireWait, Resource: "p1"},
			{ID: "take-second", Kind: AcquireSucceeded, Resource: "p1"},
		}}}}, ReturnBlocks: []FlowBlockID{"entry"}, Resources: []SymbolicResource{
		{ID: "p0", Root: ParameterRoot}, {ID: "p1", Root: ParameterRoot, Parameter: 1},
	}}
}

func summaryTestBuild(t *testing.T, input SummaryInput) FunctionSummary {
	t.Helper()
	s, err := SummarizeFunction(input)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFunctionSummaryCarriesTransfersEffectsAndNormalReturns(t *testing.T) {
	in := summaryTestInput()
	in.Flow.InitialHeld = []HeldResource{{"p1", DefinitelyHeld}}
	in.Flow.Blocks = []ResourceBlock{
		{ID: "entry", Events: []ResourceEvent{{"acquire", AcquireSucceeded, "p0"}}, Successors: []FlowBlockID{"return-held", "return-released", "panic"}},
		{ID: "return-held", Events: []ResourceEvent{{"wait", AcquireWait, "p1"}, {"fail", AcquireFailed, "p1"}}},
		{ID: "return-released", Events: []ResourceEvent{{"release", HoldEnded, "p0"}}},
		{ID: "panic", Events: []ResourceEvent{{"release-required", HoldEnded, "p1"}}},
		{ID: "unreachable", Events: []ResourceEvent{{"dead-release", HoldEnded, "p1"}}},
	}
	in.ReturnBlocks = []FlowBlockID{"return-released", "unreachable", "return-held"}
	in.Uncertainty = []string{"opaque callback", "unknown foreign wait", "opaque callback"}
	in.Execution = []ExecutionEffect{{ID: "callback", Kind: "canonical-callback", Target: "callable-contract/9", Resource: "p0", Uncertainty: []string{"target set open"}}}
	summary := summaryTestBuild(t, in)
	d, err := summary.Details()
	if err != nil {
		t.Fatal(err)
	}
	if resourceTestHeld(d.HeldOnReturn, "p0") != PossiblyHeld || resourceTestHeld(d.HeldOnReturn, "p1") != DefinitelyHeld || !d.HeldOnReturn.Reachable {
		t.Fatal(d.HeldOnReturn)
	}
	if len(d.Flow.Orders) != 1 || d.Flow.Orders[0].From != "p1" || len(d.Flow.Waits) != 1 || len(d.Input.Flow.InitialHeld) != 1 {
		t.Fatal(d)
	}
	if d.Input.EffectsComplete || len(d.Input.Uncertainty) != 2 || !reflect.DeepEqual(d.Input.Execution, in.Execution) {
		t.Fatal("lost localized uncertainty or invented complete execution coverage", d.Input)
	}
	// Neither source AST nor analyzer state survives in this reusable object.
	in.Flow.Blocks[0].Events[0].Resource = "broken"
	in.Execution[0].Uncertainty[0] = "mutated"
	d.Input.Execution[0].Uncertainty[0] = "also mutated"
	d.Input.Resources[0].ID = "changed"
	d.Flow.Blocks[0].Exit.Held = nil
	again, _ := summary.Details()
	if again.Input.Execution[0].Uncertainty[0] != "target set open" || again.Input.Resources[0].ID != "p0" {
		t.Fatal("summary exposed shared mutable storage", again)
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				copy, err := summary.Details()
				if err != nil {
					t.Error(err)
					return
				}
				copy.Input.Execution[0].Uncertainty[0] = "reader change"
			}
		}()
	}
	wg.Wait()
}

func TestFunctionSummaryReturnReachabilityAndEmptyEffects(t *testing.T) {
	in := summaryTestInput()
	in.ReturnBlocks = nil
	in.EffectsComplete = true
	d, err := summaryTestBuild(t, in).Details()
	if err != nil || d.HeldOnReturn.Reachable || !d.Input.EffectsComplete {
		t.Fatal(d, err)
	}
	in.Flow.Blocks[0].Events = nil
	in.ReturnBlocks = []FlowBlockID{"entry"}
	d, err = summaryTestBuild(t, in).Details()
	if err != nil || !d.HeldOnReturn.Reachable || len(d.HeldOnReturn.Held) != 0 {
		t.Fatal(d, err)
	}
	if _, err := (FunctionSummary{}).Details(); err == nil {
		t.Fatal("zero summary became valid")
	}
}

func TestFunctionSummaryValidation(t *testing.T) {
	tests := []struct {
		name string
		edit func(*SummaryInput)
		want string
	}{
		{"callable", func(in *SummaryInput) { in.Callable = "" }, "callable"},
		{"missing origin", func(in *SummaryInput) { in.Resources = in.Resources[:1] }, "every resource"},
		{"extra origin", func(in *SummaryInput) {
			in.Resources = append(in.Resources, SymbolicResource{ID: "foreign", Root: StaticRoot, Key: "id"})
		}, "symbolic resource"},
		{"duplicate origin id", func(in *SummaryInput) { in.Resources[1] = in.Resources[0] }, "symbolic resource"},
		{"same structural origin", func(in *SummaryInput) { in.Resources[1].Parameter = 0 }, "structural"},
		{"unsupported root", func(in *SummaryInput) { in.Resources[0].Root = "spelling" }, "root"},
		{"negative ordinal", func(in *SummaryInput) { in.Resources[0].Parameter = -1 }, "symbolic resource"},
		{"parameter key", func(in *SummaryInput) { in.Resources[0].Key = "source-name" }, "extraneous"},
		{"receiver key", func(in *SummaryInput) { in.Resources[0].Root = ReceiverRoot; in.Resources[0].Key = "x" }, "receiver"},
		{"missing canonical root", func(in *SummaryInput) { in.Resources[0].Root = CapturedRoot }, "canonical"},
		{"invalid field", func(in *SummaryInput) { in.Resources[0].Projection = []ResourceProjection{{Kind: ResourceField}} }, "projection"},
		{"invalid anyindex", func(in *SummaryInput) {
			in.Resources[0].Projection = []ResourceProjection{{Kind: ResourceAnyIndex, Key: "guess"}}
		}, "projection"},
		{"unknown projection", func(in *SummaryInput) { in.Resources[0].Projection = []ResourceProjection{{Kind: "unknown"}} }, "projection"},
		{"missing return", func(in *SummaryInput) { in.ReturnBlocks = []FlowBlockID{"missing"} }, "return"},
		{"duplicate return", func(in *SummaryInput) { in.ReturnBlocks = append(in.ReturnBlocks, "entry") }, "return"},
		{"nonterminal return", func(in *SummaryInput) { in.Flow.Blocks[0].Successors = []FlowBlockID{"entry"} }, "return"},
		{"empty uncertainty", func(in *SummaryInput) { in.Uncertainty = []string{""} }, "uncertainty"},
		{"missing effect id", func(in *SummaryInput) { in.Execution = []ExecutionEffect{{Kind: "wait"}} }, "execution effect"},
		{"missing effect kind", func(in *SummaryInput) { in.Execution = []ExecutionEffect{{ID: "id"}} }, "execution effect"},
		{"duplicate effect", func(in *SummaryInput) {
			in.Execution = []ExecutionEffect{{ID: "id", Kind: "wait"}, {ID: "id", Kind: "wait"}}
		}, "execution effect"},
		{"unknown effect resource", func(in *SummaryInput) {
			in.Execution = []ExecutionEffect{{ID: "id", Kind: "wait", Resource: "missing"}}
		}, "execution effect"},
		{"empty effect uncertainty", func(in *SummaryInput) {
			in.Execution = []ExecutionEffect{{ID: "id", Kind: "wait", Uncertainty: []string{""}}}
		}, "uncertainty"},
		{"malformed dead block", func(in *SummaryInput) {
			in.Flow.Blocks = append(in.Flow.Blocks, ResourceBlock{ID: "dead", Events: []ResourceEvent{{ID: "dead", Kind: AcquireSucceeded, Resource: "missing"}}})
		}, "resource event"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := summaryTestInput()
			tt.edit(&in)
			s, err := SummarizeFunction(in)
			if err == nil || !strings.Contains(err.Error(), tt.want) || s.input.Callable != "" {
				t.Fatalf("summary=%+v err=%v", s, err)
			}
		})
	}
}
