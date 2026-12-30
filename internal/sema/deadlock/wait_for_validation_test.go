package deadlock

import "testing"

func TestWaitForRejectsMalformedCanonicalDependencies(t *testing.T) {
	tests := []struct {
		name string
		edit func(*WaitForInput)
	}{
		{"scope", func(in *WaitForInput) { in.Scope = "" }},
		{"node identity", func(in *WaitForInput) { in.Nodes[0].ID = "" }},
		{"node kind", func(in *WaitForInput) { in.Nodes[0].Kind = "spelling-inferred" }},
		{"duplicate node", func(in *WaitForInput) { in.Nodes = append(in.Nodes, in.Nodes[0]) }},
		{"dependency identity", func(in *WaitForInput) { in.Dependencies[0].ID = "" }},
		{"duplicate dependency", func(in *WaitForInput) { in.Dependencies = append(in.Dependencies, in.Dependencies[0]) }},
		{"dangling source", func(in *WaitForInput) { in.Dependencies[0].From.ID = "missing" }},
		{"dangling target", func(in *WaitForInput) { in.Dependencies[0].To.ID = "missing" }},
		{"source identity", func(in *WaitForInput) { in.Dependencies[0].From.ID = "" }},
		{"target kind", func(in *WaitForInput) { in.Dependencies[0].To.Kind = "missing-kind" }},
		{"wait from resource", func(in *WaitForInput) { in.Dependencies[0].From = in.Nodes[2] }},
		{"implicit synchronous wait", func(in *WaitForInput) { in.Dependencies[0].To = in.Nodes[1] }},
		{"owner from completion", func(in *WaitForInput) { in.Dependencies[3].From = in.Nodes[3] }},
		{"owner to resource", func(in *WaitForInput) { in.Dependencies[3].To = in.Nodes[2] }},
		{"provider from execution", func(in *WaitForInput) { in.Dependencies[1].From = in.Nodes[0] }},
		{"unsupported relation", func(in *WaitForInput) { in.Dependencies[0].Kind = "guessed" }},
		{"proof strength", func(in *WaitForInput) { in.Dependencies[0].Evidence.Strength = "guessed" }},
		{"source location", func(in *WaitForInput) { in.Dependencies[0].Evidence.Line = -1 }},
		{"path contradiction", func(in *WaitForInput) {
			in.Dependencies[0].Evidence.Path = &PathConditionSummary{Terms: []PathTerm{{Predicate: "p"}, {Predicate: "p", Negated: true}}}
		}},
		{"missing cause", func(in *WaitForInput) { in.Dependencies[0].Evidence.Cause = "missing" }},
		{"bad unused cause", func(in *WaitForInput) { in.Causes = []CauseFrame{{ID: "bad"}} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := waitForTestInput()
			tt.edit(&in)
			projection, err := ProjectWaitFor(in)
			if err == nil || projection.Details().Graph.Scope != "" {
				t.Fatal("malformed input published", projection, err)
			}
		})
	}
}

func TestWaitForRejectsMalformedOrStrengthenedUnknownWaits(t *testing.T) {
	tests := []struct {
		name string
		edit func(*WaitForInput)
	}{
		{"id", func(in *WaitForInput) { in.UnknownForeignWaits[0].ID = "" }},
		{"origin", func(in *WaitForInput) { in.UnknownForeignWaits[0].ForeignOrigin = "" }},
		{"reason", func(in *WaitForInput) { in.UnknownForeignWaits[0].Reason = "" }},
		{"context kind", func(in *WaitForInput) { in.UnknownForeignWaits[0].Context.Kind = WaitResource }},
		{"context identity", func(in *WaitForInput) { in.UnknownForeignWaits[0].Context.ID = "" }},
		{"undeclared context", func(in *WaitForInput) { in.UnknownForeignWaits[0].Context.ID = "missing" }},
		{"context mismatch", func(in *WaitForInput) { in.UnknownForeignWaits[0].Evidence.Context = "worker" }},
		{"duplicate", func(in *WaitForInput) {
			in.UnknownForeignWaits = append(in.UnknownForeignWaits, in.UnknownForeignWaits[0])
		}},
		{"known dependency collision", func(in *WaitForInput) { in.UnknownForeignWaits[0].ID = in.Dependencies[0].ID }},
		{"precise target", func(in *WaitForInput) { in.UnknownForeignWaits[0].Evidence.PreciseIdentity = true }},
		{"proven dependency", func(in *WaitForInput) { in.UnknownForeignWaits[0].Evidence.Strength = ProvenPossible }},
		{"potential dependency", func(in *WaitForInput) { in.UnknownForeignWaits[0].Evidence.Strength = ConservativePossible }},
		{"bad location", func(in *WaitForInput) { in.UnknownForeignWaits[0].Evidence.Column = -1 }},
		{"bad path", func(in *WaitForInput) {
			in.UnknownForeignWaits[0].Evidence.Path = &PathConditionSummary{Terms: []PathTerm{{Predicate: ""}}}
		}},
		{"unknown cause", func(in *WaitForInput) { in.UnknownForeignWaits[0].Evidence.Cause = "absent" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := waitForTestInput()
			in.UnknownForeignWaits = []UnknownForeignWait{waitForTestUnknown()}
			tt.edit(&in)
			projection, err := ProjectWaitFor(in)
			if err == nil || projection.Details().Graph.Scope != "" {
				t.Fatal("invalid unknown wait published", projection, err)
			}
		})
	}
	for _, precise := range []bool{false, true} {
		in := waitForTestInput()
		unknown := WaitNode{WaitUnknownProgress, "unknown"}
		in.Nodes = append(in.Nodes, unknown)
		in.Dependencies[0].To = unknown
		if precise {
			in.Dependencies[0].Evidence.PreciseIdentity = true
		} else {
			in.Dependencies[0].Evidence.Strength = ProvenPossible
		}
		if _, err := ProjectWaitFor(in); err == nil {
			t.Fatal("unknown progress became a precise/proven dependency")
		}
	}
}
