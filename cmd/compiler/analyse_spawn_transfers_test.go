package main

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Reports use the same detached compiler fact/display as editor hover, in stable
// source order and limited to the requested sources.
// Rules: rules/compiler/semantic_ir.md — §109(1–4);
// rules/compiler/compiler_analysis.md — §18(6),§61(2).
func TestAnalyseSpawnTransfers(t *testing.T) {
	data, err := os.ReadFile("../../testdata/tooling/spawn_transfer_provenance.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), "transfers.sec"))
	program := p.Parse().Program
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := sema.NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	render := func(file string) string {
		var out bytes.Buffer
		buildAnalyseReport(a, map[string]bool{file: true}, CompilerTarget{}, "", nil).write(&out)
		return out.String()
	}
	output := render("transfers.sec")
	if len(a.SpawnTransfers()) != 7 {
		t.Fatal("fixture did not publish all spawns")
	}
	previous := -1
	for _, fact := range a.SpawnTransfers() {
		index := strings.Index(output, fact.Display()+" at "+analysePosition(fact.Source))
		if index <= previous {
			t.Fatalf("missing/out-of-order description %q\n%s", fact.Display(), output)
		}
		previous = index
	}
	for i := 0; i < 5; i++ {
		if render("transfers.sec") != output {
			t.Fatal("unstable report")
		}
	}
	if strings.Contains(render("other.sec"), "planned input transfers") {
		t.Fatal("unselected source exposed")
	}
}

// The actual analysis command publishes task/thread input provenance without
// requiring a native runtime or treating child execution as a synchronous call.
// Rules: rules/compiler/semantic_ir.md — §109(1–4).
func TestAnalyseSpawnTransfersCLI(t *testing.T) {
	command := exec.Command(os.Args[0], "-test.run=^TestAnalyseCLIProcess$", "--", "analyse", "--verbose", "../../testdata/tooling/spawn_transfer_provenance.sec")
	command.Env = append(os.Environ(), "SEC_ANALYSE_TEST_PROCESS=1")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("analyse: %v\n%s", err, output)
	}
	for _, want := range []string{"spawn transfers:", "spawn task:", "spawn thread:", "argument 1: move of owned", "capture shared: shared-borrow", "receiver: move of next", "creation success not assumed"} {
		if !strings.Contains(string(output), want) {
			t.Fatalf("missing %q:\n%s", want, output)
		}
	}
}
