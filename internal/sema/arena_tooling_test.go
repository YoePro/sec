package sema

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// Arena inspection preserves source order, ownership-domain identity across
// moves, epochs, and absent caller backing at every depth. It exports detached
// facts and reuses the already-selected allocation context without reselection.
// Rules: rules/compiler/semantic_ir.md — §109; rules/memory/arena.md — §122.
func TestArenaProvenanceFacts(t *testing.T) {
	data, err := os.ReadFile("../../testdata/tooling/arena_provenance.sec")
	if err != nil {
		t.Fatal(err)
	}
	var baseline []ResolvedArenaFact
	for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
		a := NewAnalyzerWithDepth(depth)
		parse := func(text string) {
			p := parser.New(lexer.NewWithFile(text, "arena.sec"))
			program := p.Parse().Program
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			if errs := a.Analyze(program); len(errs) != 0 {
				t.Fatal(errs)
			}
		}
		parse(string(data))
		facts := a.ArenaFacts()
		if len(facts) < 6 {
			t.Fatal("missing domain observations", facts)
		}
		if baseline == nil {
			baseline = a.ArenaFacts()
		} else if !reflect.DeepEqual(facts, baseline) {
			t.Fatal("depth changed Arena observations", depth)
		}
		var domain string
		var moved, borrowed, caller bool
		for i, fact := range facts {
			if !strings.Contains(strings.Join(fact.DisplayLines(), "\n"), "`"+fact.Domain+"`") {
				t.Fatal("display truncated canonical domain identity", fact.Domain)
			}
			at, ok := a.ResolvedArenaAt(fact.Source.File, fact.Source.Line, fact.Source.Column)
			if !ok || !reflect.DeepEqual(at, fact) {
				t.Fatal("hover and enumeration differ", fact)
			}
			if i > 0 && fact.Source.Line <= facts[i-1].Source.Line {
				t.Fatal("observations out of source order", facts)
			}
			switch fact.Name {
			case "arena":
				if domain != "" && domain != fact.Domain {
					t.Fatal("owner changed domain")
				}
				domain = fact.Domain
			case "moved":
				moved = true
				if fact.Domain != domain || fact.Epoch != 1 || fact.Creation == nil || fact.Creation.Constructor != "WithCapacity" {
					t.Fatal("move lost domain/epoch/creation", fact)
				}
			case "scratch":
				borrowed = true
				if fact.Domain == domain || fact.Creation == nil || fact.Creation.Backing != "buffer" {
					t.Fatal("borrowed backing conflated", fact)
				}
			case "pool":
				caller = true
				if fact.Creation != nil || !strings.Contains(strings.Join(fact.DisplayLines(), "\n"), "created by: the caller") {
					t.Fatal("invented caller backing", fact)
				}
			}
		}
		if !moved || !borrowed || !caller {
			t.Fatal("missing cases", facts)
		}
		contexts := a.AllocationContextFacts()
		var selected bool
		for _, fact := range contexts {
			if fact.Arena == "moved" {
				selected = true
				if fact.SelectedDomain != domain || !fact.ContextKnown || fact.SelectedDomainOrigin.Line == 0 {
					t.Fatal("allocation context differs from owner domain", fact)
				}
			}
		}
		if !selected {
			t.Fatal("missing moved allocation context")
		}
		for i := range facts {
			facts[i].Name = "changed"
			facts[i].Source.Line = -1
			if facts[i].Creation != nil {
				facts[i].Creation.Backing = "changed"
				facts[i].Creation.Source.Line = -1
			}
		}
		if !reflect.DeepEqual(a.ArenaFacts(), baseline) {
			t.Fatal("query mutation escaped")
		}
		parse("module main\nfn F() void {}\n")
		if len(a.ArenaFacts()) != 0 {
			t.Fatal("stale Arena observations")
		}
	}
	if (*Analyzer)(nil).ArenaFacts() != nil {
		t.Fatal("nil analyzer fabricated facts")
	}
}
