package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Unsaved source replacement refreshes domain observations and allocation
// origins together. Hovers consume the same compiler-owned descriptions as
// verbose analysis, with no editor epoch or allocation-context inference.
// Rules: rules/compiler/semantic_ir.md — §109; rules/memory/arena.md — §122;
// rules/tooling/lsp.md — "Hover", "Snapshots".
func TestArenaProvenanceHoverSnapshots(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	data, err := os.ReadFile("../../testdata/tooling/arena_provenance.sec")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "main.sec")
	uri := uriFromPath(path)
	var previous *sema.Analyzer
	for _, reset := range []bool{true, false, true} {
		text := string(data)
		if !reset {
			text = "\n" + strings.Replace(text, "    arena.Reset()\n", "", 1)
		}
		p := parser.New(lexer.NewWithFile(text, path))
		program := p.Parse().Program
		result, release := cachedLSPAnalysisResult(uri, text, program, sourceOverlay{})
		a := result.analyzer
		facts, contexts := a.ArenaFacts(), a.AllocationContextFacts()
		release()
		if a == previous || len(facts) == 0 || len(result.semanticErrors) != 0 {
			t.Fatal("missing or stale observations", result.semanticErrors)
		}
		previous = a
		for _, fact := range facts {
			if fact.Name == "moved" && (fact.Epoch == 1) != reset {
				t.Fatal("stale epoch after unsaved edit", fact)
			}
			hover, ok := hoverForSource(uri, text, offsetPosition(text, fact.Source.ByteStart))
			for _, line := range fact.DisplayLines() {
				if !ok || !strings.Contains(hover.Contents.Value, line) {
					t.Fatal("editor differs from shared Arena display", line, hover)
				}
			}
		}
		shownContexts := 0
		for _, fact := range contexts {
			if len(fact.Path) > 1 || fact.Source.File != path {
				continue
			}
			hover, ok := hoverForSource(uri, text, offsetPosition(text, fact.Source.ByteStart))
			shownContexts++
			want := sema.AllocationContextDescription(fact)
			if !ok || !strings.Contains(hover.Contents.Value, want) {
				t.Fatal("editor differs from shared allocation context", want, hover)
			}
		}
		if shownContexts == 0 {
			t.Fatal("no source allocation contexts inspected")
		}
	}
}
