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

// Editor provenance is exactly the compiler snapshot's description; unsaved
// replacements change source modes rather than reusing an old ownership plan.
// Rules: rules/compiler/semantic_ir.md — §109(1–4); rules/tooling/lsp.md — "Hover", "Snapshots".
func TestSpawnTransferHover(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	data, err := os.ReadFile("../../testdata/tooling/spawn_transfer_provenance.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	p := parser.New(lexer.NewWithFile(source, pathFromURI(uri)))
	program := p.Parse().Program
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := sema.NewAnalyzer()
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	for _, fact := range a.SpawnTransfers() {
		hover, ok := hoverForSource(uri, source, position{Line: fact.Source.Line - 1, Character: fact.Source.Column})
		if !ok || !strings.Contains(hover.Contents.Value, fact.Display()) {
			t.Fatalf("missing canonical spawn description: %+v\n%+v", fact, hover)
		}
	}
	at := offsetPosition(source, strings.Index(source, "spawn Child")+1)
	before, _ := hoverForSource(uri, source, at)
	edited := strings.Replace(source, "Child(<-owned, copied", "Child(<-owned, <-copied", 1)
	after, ok := hoverForSource(uri, edited, at)
	if !ok || !strings.Contains(before.Contents.Value, "argument 2: copy-trivial of copied") || !strings.Contains(after.Contents.Value, "argument 2: move of copied") {
		t.Fatalf("edit kept stale mode:\n%+v\n%+v", before, after)
	}
	invalid := strings.Replace(source, "Child(<-owned, copied", "Child(owned, copied", 1)
	rejected, _ := hoverForSource(uri, invalid, at)
	if strings.Contains(rejected.Contents.Value, "**Transfer provenance**") {
		t.Fatalf("invalid spawn retained successful provenance: %+v", rejected)
	}
}
