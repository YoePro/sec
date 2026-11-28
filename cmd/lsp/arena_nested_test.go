package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// Unsaved buffers use compiler-owned child/parent domain dependencies.
// Rules: rules/memory/arena.md §§36,43–44,51,119;
// rules/tooling/lsp.md §10.1 shared diagnostic model.
func TestNestedArenaLSP(t *testing.T) {
	for _, tc := range []struct {
		file  string
		count int
	}{{"arena_nested_invalid.sec", 8}, {"arena_nested_valid.sec", 0}} {
		data, err := os.ReadFile("../../testdata/sema/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
		count := 0
		for _, d := range analyze(uri, string(data)) {
			if d.Severity != 1 {
				continue
			}
			count++
			wantRelated := 2
			if d.Code == diagnostics.BorrowOwnershipEndConflict {
				wantRelated = 1
			}
			if (d.Code != diagnostics.ArenaResetLiveDependency && d.Code != diagnostics.ArenaReleaseLiveDependency && d.Code != diagnostics.BorrowOwnershipEndConflict) || len(d.RelatedInformation) != wantRelated || d.RelatedInformation[0].Location.URI != uri {
				t.Fatalf("incomplete child dependency: %+v", d)
			}
		}
		if count != tc.count {
			t.Fatalf("%s: want %d errors, got %d", tc.file, tc.count, count)
		}
	}
}

// Unsaved correction releases all retained parent alternatives without stale
// diagnostics; each invalid call preserves Sema's navigable source witnesses.
// Rules: rules/memory/arena.md §§43–44,51,119–122;
// rules/tooling/lsp.md §10.1 shared diagnostic model.
func TestNestedArenaJoinedSourcesLSP(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/arena_nested_sources/dependencies_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "main.sec")
	if err := os.WriteFile(path, source, 0600); err != nil {
		t.Fatal(err)
	}
	uri := uriFromPath(path)
	count := 0
	for _, d := range analyze(uri, string(source)) {
		if d.Severity != 1 {
			continue
		}
		count++
		if (d.Code != diagnostics.ArenaResetLiveDependency && d.Code != diagnostics.ArenaReleaseLiveDependency) || len(d.RelatedInformation) != 2 || d.RelatedInformation[0].Location.URI != uri {
			t.Fatal("incomplete nested-source diagnostic", d)
		}
	}
	if count != 3 {
		t.Fatal("missing joined-parent errors", count)
	}
	corrected := strings.Replace(string(source), "    parent.Reset()\n", "", 1)
	corrected = strings.Replace(corrected, "    left.Reset()\n", "", 1)
	corrected = strings.Replace(corrected, "    right.Release()\n", "", 1)
	for _, d := range analyze(uri, corrected) {
		if d.Severity == 1 {
			t.Fatal("stale nested dependency after unsaved correction", d)
		}
	}
}

// The editor uses the same terminal ownership decision as the compiler and
// does not treat an ordinary Release method as an Arena operation.
// Rules: rules/memory/arena.md §§43(2–8),44; rules/tooling/lsp.md §10.1.
func TestArenaTerminalReleaseLSP(t *testing.T) {
	for _, tc := range []struct {
		file  string
		count int
	}{{"valid.sec", 0}, {"terminal_invalid.sec", 4}} {
		source, err := os.ReadFile("../../testdata/sema/arena_terminal/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
		count := 0
		for _, d := range analyze(uri, string(source)) {
			if d.Severity == 1 {
				count++
			}
		}
		if count != tc.count {
			t.Fatal(tc.file, count, "errors, want", tc.count)
		}
	}
}
