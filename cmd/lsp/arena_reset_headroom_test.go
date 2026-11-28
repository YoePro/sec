package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// The LSP presents the MD-153 query from the shared compiler-known registry:
// hover shows its get-only bool signature and contract, member completion on
// an Arena offers it as a property, and an unguarded Reset carries the same
// A2013 advice as the CLI.
// Rules: rules/memory/arena.md — § 132(1), § 132(9); rules/tooling/diagnostics.md — § 31B.
func TestArenaResetHeadroomTooling(t *testing.T) {
	text := "module main\n\nfn Cycle() void {\n    let mut buffer: byte[64]\n    let mut arena := Arena.FromBuffer(ref mut buffer[..])\n    if arena.HasResetHeadroom {\n        arena.Reset()\n    }\n    arena.Reset()\n}\n"
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	idx := strings.Index(text, "HasResetHeadroom")
	hover, ok := hoverForSource(uri, text, offsetPosition(text, idx+2))
	if !ok || !strings.Contains(hover.Contents.Value, "property HasResetHeadroom: bool") || !strings.Contains(hover.Contents.Value, "does not authorize Reset") {
		t.Fatalf("hover: %v %+v", ok, hover)
	}
	marker := "arena.HasResetHeadroom"
	offset := strings.Index(text, marker) + len("arena.")
	completion := strings.Replace(text, marker, "arena.", 1)
	found := false
	for _, item := range completeSource("", completion, offset) {
		if item.Label == "HasResetHeadroom" {
			found = item.Kind == 10 && item.Detail == "bool"
		}
	}
	if !found {
		t.Fatal("member completion lacks the HasResetHeadroom property")
	}
	advice := 0
	for _, diagnostic := range analyze(uri, text) {
		if diagnostic.Code == "A2013" {
			advice++
			if diagnostic.Range.Start.Line != 8 {
				t.Fatalf("advice on the guarded Reset: %+v", diagnostic)
			}
		}
	}
	if advice != 1 {
		t.Fatalf("want one A2013 advice, got %d", advice)
	}
}

// withoutArenaHeadroomAdvice drops the configurable MD-153 A2013 advice so
// tests about other Arena diagnostics keep counting only their own.
func withoutArenaHeadroomAdvice(values []diagnostic) []diagnostic {
	kept := values[:0:0]
	for _, value := range values {
		if value.Code != "A2013" {
			kept = append(kept, value)
		}
	}
	return kept
}
