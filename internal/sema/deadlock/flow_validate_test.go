package deadlock

import "testing"

func TestResourceFlowRejectsInvalidSnapshots(t *testing.T) {
	for _, mode := range []string{"scope", "entry", "missing entry", "resource duplicate", "resource empty", "bad initial", "initial duplicate", "initial absent", "block duplicate", "block empty", "event duplicate", "event empty", "kind", "resource absent", "dangling", "successor duplicate", "unreachable malformed"} {
		t.Run(mode, func(t *testing.T) {
			flow := ResourceFlow{Scope: "valid", Resources: []NodeID{"A"}, Entry: "start", Blocks: []ResourceBlock{{ID: "start", Events: []ResourceEvent{{ID: "own", Kind: AcquireSucceeded, Resource: "A"}}}}}
			switch mode {
			case "scope":
				flow.Scope = ""
			case "entry":
				flow.Entry = ""
			case "missing entry":
				flow.Entry = "missing"
			case "resource duplicate":
				flow.Resources = append(flow.Resources, "A")
			case "resource empty":
				flow.Resources = append(flow.Resources, "")
			case "bad initial":
				flow.InitialHeld = []HeldResource{{"A", NotHeld}}
			case "initial duplicate":
				flow.InitialHeld = []HeldResource{{"A", DefinitelyHeld}, {"A", PossiblyHeld}}
			case "initial absent":
				flow.InitialHeld = []HeldResource{{"B", DefinitelyHeld}}
			case "block duplicate":
				flow.Blocks = append(flow.Blocks, ResourceBlock{ID: "start"})
			case "block empty":
				flow.Blocks = append(flow.Blocks, ResourceBlock{})
			case "event duplicate":
				flow.Blocks[0].Events = append(flow.Blocks[0].Events, flow.Blocks[0].Events[0])
			case "event empty":
				flow.Blocks[0].Events[0].ID = ""
			case "kind":
				flow.Blocks[0].Events[0].Kind = 0
			case "resource absent":
				flow.Blocks[0].Events[0].Resource = "B"
			case "dangling":
				flow.Blocks[0].Successors = []FlowBlockID{"missing"}
			case "successor duplicate":
				flow.Blocks[0].Successors = []FlowBlockID{"start", "start"}
			case "unreachable malformed":
				flow.Blocks = append(flow.Blocks, ResourceBlock{ID: "dead", Events: []ResourceEvent{{ID: "bad", Kind: AcquireSucceeded, Resource: "B"}}})
			}
			result, err := AnalyzeResourceFlow(flow)
			if err == nil || result.Scope != "" || len(result.Blocks) != 0 {
				t.Fatal("invalid snapshot published facts", result, err)
			}
		})
	}
}
