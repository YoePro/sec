package semantic

import (
	"math/big"
	"strings"
	"testing"
)

// TestArenaDemandWitnessVerifier keeps negative payload evidence separate from
// reservation bounds and rejects contradictory or incomplete carried facts.
// Rules: rules/memory/arena.md — §114A(3),(8),(11); dialect v15 §10.
func TestArenaDemandWitnessVerifier(t *testing.T) {
	valid := func() ArenaDemandFacts {
		return ArenaDemandFacts{Domain: 1, Kind: "constant", Expression: "constant(30)", Bytes: big.NewInt(30), CapacityBytes: big.NewInt(16), ProvenPayloadBytes: big.NewInt(24), AllocationSites: []Location{{File: "source.sec", Line: 4, Column: 9}}}
	}
	for _, test := range []struct {
		name   string
		mutate func(*ArenaDemandFacts)
		want   string
	}{
		{"valid", func(*ArenaDemandFacts) {}, ""},
		{"unknown-tail", func(f *ArenaDemandFacts) { f.Kind = "unknown"; f.Bytes = nil }, ""},
		{"no-proof", func(f *ArenaDemandFacts) { f.ProvenPayloadBytes = nil; f.AllocationSites = nil }, ""},
		{"negative-capacity", func(f *ArenaDemandFacts) { f.CapacityBytes = big.NewInt(-1) }, "negative Arena capacity"},
		{"missing-capacity", func(f *ArenaDemandFacts) { f.CapacityBytes = nil }, "must exceed known capacity"},
		{"equal-capacity", func(f *ArenaDemandFacts) { f.ProvenPayloadBytes = big.NewInt(16) }, "must exceed known capacity"},
		{"upper-bound-only", func(f *ArenaDemandFacts) { f.ProvenPayloadBytes = big.NewInt(15) }, "must exceed known capacity"},
		{"above-upper-bound", func(f *ArenaDemandFacts) { f.ProvenPayloadBytes = big.NewInt(31) }, "fit any demand upper bound"},
		{"negative-payload", func(f *ArenaDemandFacts) { f.ProvenPayloadBytes = big.NewInt(-1) }, "must exceed known capacity"},
		{"no-sites", func(f *ArenaDemandFacts) { f.AllocationSites = nil }, "carry allocation sites"},
		{"sites-without-proof", func(f *ArenaDemandFacts) { f.ProvenPayloadBytes = nil }, "need proven payload"},
		{"invalid-line", func(f *ArenaDemandFacts) { f.AllocationSites[0].Line = 0 }, "positive source positions"},
		{"invalid-column", func(f *ArenaDemandFacts) { f.AllocationSites[0].Column = -1 }, "positive source positions"},
		{"duplicate-site", func(f *ArenaDemandFacts) { f.AllocationSites = append(f.AllocationSites, f.AllocationSites[0]) }, "distinct positive"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fact := valid()
			test.mutate(&fact)
			err := verifyArenaDemand(&Function{ID: "fn", ArenaDemand: []ArenaDemandFacts{fact}})
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got %v, want %s", err, test.want)
			}
		})
	}
}
