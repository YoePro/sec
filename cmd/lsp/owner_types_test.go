package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// LSP unsaved-source type resolution shares the compiler's opaque Owner types
// and rejects illegal immediate reference arguments with the same stable ID.
// Rules: rules/memory/owner.md — §§2-3,9; rules/tooling/lsp.md — Diagnostics, Hover.
func TestOwnerTypesLSP(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	valid := "module main\nfn Pass(-> value: Owner[int]) Owner[int] { return <-value }\n"
	for _, d := range analyze(uri, valid) {
		if d.Severity == 1 {
			t.Fatal(d)
		}
	}
	hover, ok := hoverForSource(uri, valid, offsetPosition(valid, strings.Index(valid, "Owner[int]")))
	if !ok || !strings.Contains(hover.Contents.Value, "Owner") {
		t.Fatal(ok, hover)
	}
	invalid := "module main\ntype Bad PreparedOwner[ref mut int]\n"
	found := false
	for _, d := range analyze(uri, invalid) {
		if d.Code == "S1275" && strings.Contains(d.Message, "immediate safe-reference") {
			found = true
		}
	}
	if !found {
		t.Fatal("missing owner diagnostic")
	}
}
