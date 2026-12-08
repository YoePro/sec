package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Verbose reports and hover share exact Arena descriptions and allocation
// context evidence; source filtering and repeated rendering are deterministic.
// Rules: rules/compiler/semantic_ir.md — §109; rules/memory/arena.md — §122.
func TestAnalyseArenaProvenance(t *testing.T) {
	data, err := os.ReadFile("../../testdata/tooling/arena_provenance.sec")
	if err != nil {
		t.Fatal(err)
	}
	p := parser.New(lexer.NewWithFile(string(data), "arena.sec"))
	program := p.Parse().Program
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := sema.NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	render := func(file string) string {
		var output bytes.Buffer
		buildAnalyseReport(a, map[string]bool{file: true}, CompilerTarget{}, "", nil).write(&output)
		return output.String()
	}
	output := render("arena.sec")
	if strings.Count(output, "\narenas:\n") != 1 {
		t.Fatal("expected one Arena section", output)
	}
	for _, fact := range a.ArenaFacts() {
		for _, line := range fact.DisplayLines() {
			if !strings.Contains(output, line) {
				t.Fatal("missing shared domain/epoch detail", line)
			}
		}
	}
	for _, context := range a.AllocationContextFacts() {
		if !strings.Contains(output, sema.AllocationContextDescription(context)) {
			t.Fatal("missing shared allocation context", context)
		}
	}
	if render("arena.sec") != output || strings.Contains(render("other.sec"), "\narenas:\n") {
		t.Fatal("unstable or unselected observations")
	}
	stdout, stderr, code := runCLIForDiagnostics(t, "analyse", "--verbose", "../../testdata/tooling/arena_provenance.sec")
	for _, want := range []string{"arenas:", "epoch: 1", "borrowed `buffer`", "created by: the caller", "allocation context origin:", "created domain origin:"} {
		if code != 0 || !strings.Contains(stdout+stderr, want) {
			t.Fatal("CLI missing provenance", want, code, stdout, stderr)
		}
	}
}
