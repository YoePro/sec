package sema

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// Every depth retains mandatory lifetime proof and the same detached tooling
// facts. Budget reductions never imply that missing safety proof succeeded.
// Rules: rules/memory/lifetime_analysis.md — §§1(2),32.3,33;
// rules/compiler/compiler_analysis.md — §§55,60,62.
func TestLifetimeFactsAtEveryDepth(t *testing.T) {
	for _, name := range []string{"lifetime_depth.sec", "lifetime_depth_invalid.sec"} {
		data, err := os.ReadFile("../../testdata/tooling/" + name)
		if err != nil {
			t.Fatal(err)
		}
		var baseline []ResolvedLifetimeFact
		var errorsBefore []Error
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			p := parser.New(lexer.NewWithFile(string(data), name))
			program := p.Parse().Program
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzerWithDepth(depth)
			errors := a.Analyze(program)
			invalid := strings.Contains(name, "invalid")
			if !invalid && len(errors) != 0 || invalid && len(errors) != 2 {
				t.Fatal(name, depth, errors)
			}
			facts := a.LifetimeFacts()
			if len(facts) == 0 {
				t.Fatal("missing accepted holder facts", depth)
			}
			if baseline == nil {
				baseline = a.LifetimeFacts()
				errorsBefore = errors
			} else if !reflect.DeepEqual(facts, baseline) || !reflect.DeepEqual(errors, errorsBefore) {
				t.Fatalf("depth changed lifetime facts/safety: %s %s", name, depth)
			}
			for _, fact := range facts {
				at, ok := a.ResolvedLifetimeAt(fact.HolderToken.File, fact.HolderToken.Line, fact.HolderToken.Column)
				if !ok || !reflect.DeepEqual(at, fact) {
					t.Fatal("enumeration disagrees with hover query")
				}
			}
			// Serialized baseline cannot alias the live type graphs being mutated.
			before, err := json.Marshal(a.LifetimeFacts())
			if err != nil {
				t.Fatal(err)
			}
			// Mutating every exported nested fact must not change later query results.
			mutateLifetimeFacts(facts)
			after, err := json.Marshal(a.LifetimeFacts())
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatal("tooling mutation changed canonical lifetime snapshot", name, depth)
			}
			if !reflect.DeepEqual(a.LifetimeFacts(), baseline) {
				t.Fatal("mutable snapshot escaped", name, depth)
			}
			p = parser.New(lexer.NewWithFile("module main\nfn F() void {}\n", name))
			if errs := a.Analyze(p.Parse().Program); len(errs) != 0 {
				t.Fatal(errs)
			}
			if len(a.LifetimeFacts()) != 0 {
				t.Fatal("stale lifetime facts after reanalysis")
			}
		}
	}
}

// mutateLifetimeFacts exercises nested source, origin, type and end-site data.
// Rules: rules/compiler/compiler_analysis.md — §55 snapshot consistency.
func mutateLifetimeFacts(facts []ResolvedLifetimeFact) {
	for i := range facts {
		fact := &facts[i]
		fact.Holder = "changed"
		if len(fact.ReturnedFrom) > 0 {
			fact.ReturnedFrom[0] = "changed"
		}
		if len(fact.Invalidations) > 0 {
			fact.Invalidations[0].Source.Line = -1
		}
		if len(fact.Facts.StorageIdentities) > 0 {
			fact.Facts.StorageIdentities[0] = 99999
		}
		if len(fact.Facts.Referent.Fields) > 0 {
			fact.Facts.Referent.Fields[0].Name = "changed"
		}
		for j := range fact.Facts.OriginPlaces {
			place := &fact.Facts.OriginPlaces[j]
			place.Root = "changed"
			if len(place.Type.Fields) > 0 {
				place.Type.Fields[0].Name = "changed"
			}
		}
		for j := range fact.Ends {
			fact.Ends[j].Place.Root = "changed"
			if len(fact.Ends[j].Place.Type.Fields) > 0 {
				fact.Ends[j].Place.Type.Fields[0].Name = "changed"
			}
		}
	}
}
