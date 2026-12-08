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

// Unsaved project depth changes replace analysis snapshots while preserving
// lifetime causes in hover and mandatory diagnostics on every budget.
// Rules: rules/memory/lifetime_analysis.md — §§1(2),32.3,33;
// rules/tooling/lsp.md — "Snapshots"; rules/compiler/compiler_analysis.md — §§60,62.
func TestLifetimePresentationAtEveryDepth(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	data, err := os.ReadFile("../../testdata/tooling/lifetime_depth.sec")
	if err != nil {
		t.Fatal(err)
	}
	bad, err := os.ReadFile("../../testdata/tooling/lifetime_depth_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	base, err := os.ReadFile("../../testdata/projects/model/sec.toml")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	path := filepath.Join(root, "cmd", "sec", "main.sec")
	uri := uriFromPath(path)
	manifest := filepath.Join(root, ".sec", "sec.toml")
	var previous *sema.Analyzer
	for _, depth := range []sema.AnalysisDepth{sema.AnalysisInteractive, sema.AnalysisStandard, sema.AnalysisDeep, sema.AnalysisInteractive} {
		overlay := sourceOverlay{Sources: map[string]string{manifest: "analysis.lsp_depth = '" + string(depth) + "'\n" + string(base)}}
		p := parser.New(lexer.NewWithFile(string(data), path))
		program := p.Parse().Program
		_, a, release := cachedLSPAnalysis(uri, string(data), program, overlay)
		facts := a.LifetimeFacts()
		actual := a.AnalysisDepth()
		release()
		if actual != depth || len(facts) != 3 || a == previous {
			t.Fatalf("stale depth/holders: %s %s %d", depth, actual, len(facts))
		}
		previous = a
		for _, fact := range facts {
			pos := offsetPosition(string(data), strings.Index(string(data), fact.Holder+" :="))
			hover, ok := hoverForSource(uri, string(data), pos, overlay)
			if !ok {
				t.Fatal("missing lifetime hover", fact.Holder)
			}
			for _, line := range fact.DisplayLines() {
				if !strings.Contains(hover.Contents.Value, line) {
					t.Fatalf("%s %s missing %q:\n%s", depth, fact.Holder, line, hover.Contents.Value)
				}
			}
		}
		ids := map[string]bool{}
		for _, diagnostic := range analyze(uri, string(bad), overlay) {
			if diagnostic.Code == "S1128" || diagnostic.Code == "S1222" {
				if diagnostic.Severity != 1 {
					t.Fatal("lifetime safety demoted", diagnostic)
				}
				ids[diagnostic.Code] = true
			}
		}
		if len(ids) != 2 {
			t.Fatal("mandatory lifetime proof missing", depth, ids)
		}
	}
}
