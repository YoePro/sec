package sema

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// Snapshot publication preserves all accepted argument/capture/receiver modes,
// source order and canonical origins without changing their flow or proof state.
// Rules: rules/compiler/semantic_ir.md — §109(1–4);
// rules/concurrency/spawn.md — §§10–13,16.
func TestSpawnTransferFacts(t *testing.T) {
	data, err := os.ReadFile("../../testdata/tooling/spawn_transfer_provenance.sec")
	if err != nil {
		t.Fatal(err)
	}
	parse := func(source string) *Analyzer {
		t.Helper()
		p := parser.New(lexer.NewWithFile(source, "transfers.sec"))
		program := p.Parse().Program
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := NewAnalyzer()
		if errors := a.Analyze(program); len(errors) != 0 {
			t.Fatal(errors)
		}
		return a
	}
	a := parse(string(data))
	facts := a.SpawnTransfers()
	if len(facts) != 7 {
		t.Fatalf("facts: %d %+v", len(facts), facts)
	}
	for _, fact := range facts {
		t.Log(fact.Display())
	}
	text := []string{}
	for _, fact := range facts {
		text = append(text, fact.Display())
	}
	joined := strings.Join(text, "\n")
	for _, want := range []string{"spawn task:", "spawn thread:", "argument 1: move of owned", "argument 2: copy-trivial of copied", "origins shared", "origins exclusive", "capture owned: move-capture", "capture copied: copy-capture", "capture shared: shared-borrow", "capture exclusive: mutable-borrow", "receiver: move of next", "creation success not assumed"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q:\n%s", want, joined)
		}
	}
	for i := 1; i < len(facts); i++ {
		if facts[i-1].Source.Line >= facts[i].Source.Line {
			t.Fatal("source order lost")
		}
	}
	facts[0].Inputs[0].Place = "corrupt"
	for i := range facts[0].Inputs {
		if len(facts[0].Inputs[i].Origins) > 0 {
			facts[0].Inputs[i].Origins[0] = "corrupt"
		}
	}
	if !reflect.DeepEqual(a.SpawnTransfers(), parse(string(data)).SpawnTransfers()) {
		t.Fatal("snapshot mutation or nondeterministic publication")
	}
	// Reuse of the same Analyzer clears old snapshot facts.
	p := parser.New(lexer.NewWithFile("module main\nfn F() void {}\n", "transfers.sec"))
	if errors := a.Analyze(p.Parse().Program); len(errors) != 0 {
		t.Fatal(errors)
	}
	if len(a.SpawnTransfers()) != 0 {
		t.Fatal("stale transfer facts survived analysis replacement")
	}
}

// Configuration sources use the ordinary validated transfer plan; synthetic
// block callables preserve their result. Nested preparation calls are not
// mistaken for arguments transferred directly into the child.
// Rules: rules/concurrency/spawn.md — §§10–13; rules/concurrency/threads.md — §20;
// rules/compiler/semantic_ir.md — §109(1–4).
func TestSpawnTransferPreparationScope(t *testing.T) {
	for _, file := range []string{"../../testdata/sema/thread_named_config_valid.sec", "../../testdata/tooling/spawn_transfer_provenance.sec"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		p := parser.New(lexer.NewWithFile(string(data), file))
		program := p.Parse().Program
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		a := NewAnalyzer()
		if errors := a.Analyze(program); len(errors) != 0 {
			t.Fatal(errors)
		}
		configs, nested, block := 0, false, false
		for _, fact := range a.SpawnTransfers() {
			for _, input := range fact.Inputs {
				if input.Role == "configuration" {
					configs++
					if input.Action != "move" || input.Place == "" {
						t.Fatal(input)
					}
				}
				if input.Action == "facts unavailable" {
					nested = true
					if input.Place != "" || len(input.Origins) != 0 {
						t.Fatal("nested preparation invented child transfer", input)
					}
				}
			}
			if len(fact.Inputs) == 0 && fact.Kind == "task" && fact.ChildResult == "int32" {
				block = true
			}
		}
		if strings.Contains(file, "thread_named") && configs != 3 {
			t.Fatalf("configurations %d", configs)
		}
		if strings.Contains(file, "spawn_transfer") && (!nested || !block) {
			t.Fatalf("nested=%v block=%v", nested, block)
		}
	}
}

// Invalid replacement input cannot retain the previous snapshot's accepted
// transfer or suppress independent, still-valid spawn facts.
// Rules: rules/compiler/semantic_ir.md — §109(4); rules/tooling/lsp.md — "Snapshots".
func TestSpawnTransferInvalidReplacement(t *testing.T) {
	data, err := os.ReadFile("../../testdata/tooling/spawn_transfer_provenance.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	a := NewAnalyzer()
	analyze := func(text string) int {
		p := parser.New(lexer.NewWithFile(text, "replace.sec"))
		program := p.Parse().Program
		if len(p.Errors()) != 0 {
			t.Fatal(p.Errors())
		}
		return len(a.Analyze(program))
	}
	if analyze(source) != 0 {
		t.Fatal("valid source rejected")
	}
	first := a.SpawnTransfers()[0].Source
	rejected := strings.Replace(source, "Child(<-owned, copied", "Child(owned, copied", 1)
	if analyze(rejected) == 0 {
		t.Fatal("invalid consuming input accepted")
	}
	facts := a.SpawnTransfers()
	if len(facts) == 0 {
		t.Fatal("independent spawn facts disappeared")
	}
	for _, fact := range facts {
		if fact.Source == first {
			t.Fatal("stale successful transfer retained", fact)
		}
	}
	if facts := (*Analyzer)(nil).SpawnTransfers(); facts != nil {
		t.Fatal(facts)
	}
}
