package semantic

import (
	"os"
	"testing"
)

// TestEmptyMatchSourceOrderCFG lowers guarded empty and catch-all arms without
// loading empty storage, duplicating guards or skipping a source continuation.
// Rules: rules/control-flow/flowcontrol_match.md §§3–5,11,17,34;
// rules/compiler/semantic_ir.md §§23,69–70.
func TestEmptyMatchSourceOrderCFG(t *testing.T) {
	for _, file := range []string{"../../../testdata/control_flow/match_empty/valid.sec", "../../../testdata/tooling/union_empty_catch_all.sec"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		module, err := analyzedModule(t, string(data), 17)
		if err != nil {
			t.Fatal(err)
		}
		if err := Verify(module); err != nil {
			t.Fatal(err)
		}
		found := false
		for _, fn := range module.Functions {
			for _, match := range fn.Matches {
				if match.SubjectStorage == 0 {
					continue
				}
				found = true
				if match.Subject != 0 {
					t.Fatal("empty was manufactured as a union value", match)
				}
				for _, arm := range match.Arms {
					if arm.PatternKind == "catch-all" {
						if arm.Subject != 0 || arm.Initialization != nil {
							t.Fatal("catch-all unnecessarily reads empty subject", arm)
						}
					} else if arm.Initialization == nil {
						t.Fatal("missing initialization CFG", arm)
					}
				}
			}
		}
		if !found {
			t.Fatal("fixture lost empty-aware match")
		}
	}
}

// TestEmptyMatchCFGRejectsForgery checks that source-order/initialization proof
// metadata cannot hide wrong-domain reads or a guard that skips a later arm.
// Rules: rules/control-flow/flowcontrol_match.md §§3–5,11,17,34;
// rules/compiler/semantic_ir.md §§23,69–70.
func TestEmptyMatchCFGRejectsForgery(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/control_flow/match_empty/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*MatchRecord, map[BlockID]*Block)
	}{
		{"lost canonical Place", func(m *MatchRecord, _ map[BlockID]*Block) { m.SubjectStorage = 0 }},
		{"manufactured empty value", func(m *MatchRecord, _ map[BlockID]*Block) { m.Subject = m.Arms[1].Subject }},
		{"empty arm reads union", func(m *MatchRecord, _ map[BlockID]*Block) { m.Arms[0].Subject = m.Arms[1].Subject }},
		{"missing initialization", func(m *MatchRecord, _ map[BlockID]*Block) { m.Arms[1].Initialization = nil }},
		{"wrong state test block", func(m *MatchRecord, _ map[BlockID]*Block) {
			m.Arms[1].Initialization.TestBlock = m.Arms[0].PatternBlock
		}},
		{"wrong value block", func(m *MatchRecord, _ map[BlockID]*Block) { m.Arms[1].Initialization.ValueBlock = m.Arms[1].BodyBlock }},
		{"catch-all invents value", func(m *MatchRecord, _ map[BlockID]*Block) { m.Arms[2].Subject = m.Arms[1].Subject }},
		{"empty split reversed", func(m *MatchRecord, b map[BlockID]*Block) {
			ops := b[m.Arms[0].PatternBlock].Operations
			op := &ops[len(ops)-1]
			op.Successors[0], op.Successors[1] = op.Successors[1], op.Successors[0]
		}},
		{"value split skips arm", func(m *MatchRecord, b map[BlockID]*Block) {
			ops := b[m.Arms[1].PatternBlock].Operations
			ops[len(ops)-1].Successors[0].Block = m.Arms[3].PatternBlock
		}},
		{"guard false selects body", func(m *MatchRecord, b map[BlockID]*Block) {
			for _, block := range b {
				for i := range block.Operations {
					op := &block.Operations[i]
					if op.MatchID == m.ID && op.MatchArmIndex == 0 && op.MatchStage == "guard" {
						op.Successors[1].Block = m.Arms[0].BodyBlock
					}
				}
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			module, err := analyzedModule(t, string(data), 17)
			if err != nil {
				t.Fatal(err)
			}
			fn := functionNamed(t, module, "Ordered")
			blocks := map[BlockID]*Block{}
			for _, block := range fn.Blocks {
				blocks[block.ID] = block
			}
			tc.mutate(&fn.Matches[0], blocks)
			if err := Verify(module); err == nil {
				t.Fatal("forged empty CFG verified")
			}
		})
	}
}
