package semantic

import (
	"os"
	"strings"
	"testing"
)

// TestMatchConsumerFlowIR validates the same terminal/continuing/loop-local
// flows through constructed IR, without a second exhaustiveness computation.
// Rules: rules/control-flow/flowcontrol_match.md — §§18–24,34;
// rules/compiler/semantic_ir.md — §§69–70.
func TestMatchConsumerFlowIR(t *testing.T) {
	for _, fixture := range []string{"native", "cleanup"} {
		source, err := os.ReadFile("../../../testdata/control_flow/match_consumers/" + fixture + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		module, err := analyzedModule(t, string(source), 17)
		if err != nil {
			t.Fatal(err)
		}
		if err := Verify(module); err != nil {
			t.Fatal(fixture, err)
		}
		matched := 0
		for _, function := range module.Functions {
			for _, match := range function.Matches {
				matched++
				continues := strings.Contains(string(function.ID), "Mixed(") || strings.Contains(string(function.ID), "Continues(")
				if (match.MergeBlock != 0) != continues {
					t.Fatalf("%s: merge=%d want continuation=%v", function.ID, match.MergeBlock, continues)
				}
			}
		}
		if matched == 0 {
			t.Fatal("fixture did not exercise match flow")
		}
	}
}

// TestMatchFlowVerifierRejectsContradictions guards the immutable Sema/IR
// contract against omitted/future arm facts, invented merges and CFG drift.
// Rules: rules/compiler/semantic_ir.md — §§69–70;
// rules/control-flow/flowcontrol_match.md — §23.
func TestMatchFlowVerifierRejectsContradictions(t *testing.T) {
	tests := []struct {
		name     string
		function string
		mutate   func(*Function)
		want     string
	}{
		{"unknown flow", "Mixed", func(f *Function) { f.Matches[0].Arms[1].Flow = "future" }, "invalid flow"},
		{"missing flow", "Mixed", func(f *Function) { f.Matches[0].Arms[1].Flow = "" }, "invalid flow"},
		{"continuation declared terminal", "Mixed", func(f *Function) { f.Matches[0].Arms[1].Flow = "returns" }, "noncontinuing flow"},
		{"terminal declared continuing", "ReturnMatch", func(f *Function) { f.Matches[0].Arms[0].Flow = "continues" }, "lacks a continuation edge"},
		{"missing merge", "Mixed", func(f *Function) { f.Matches[0].MergeBlock = 0 }, "disagrees with resolved merge"},
		{"invented merge", "ReturnMatch", func(f *Function) { f.Matches[0].MergeBlock = f.Matches[0].Arms[0].BodyBlock }, "disagrees with resolved arm flow"},
		{"wrong value mode", "Mixed", func(f *Function) { f.Matches[0].Arms[1].Flow = "produces-value" }, "disagrees with value context"},
		{"wrong destination", "Mixed", func(f *Function) {
			for _, block := range f.Blocks {
				for i := range block.Operations {
					op := &block.Operations[i]
					if op.MatchStage == "body-exit" && op.Kind == OpBranch {
						op.Successors[0].Block = f.Matches[0].Arms[0].BodyBlock
						return
					}
				}
			}
		}, "disagrees with resolved merge"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			module := buildForFixture(t, "../../../testdata/control_flow/match_consumers/native.sec")
			function := loopFunction(t, module, test.function)
			test.mutate(function)
			if err := verifyFunctionMatchFlow(function); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error=%v, want %s", err, test.want)
			}
			if err := Verify(module); err == nil {
				t.Fatal("full verifier accepted contradiction")
			}
		})
	}
}
