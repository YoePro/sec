package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDiscardActivePayloadLSP checks both proof acceptance and conservative
// rejections, then repairs the same unsaved document without stale diagnostics.
// Rules: rules/control-flow/discard.md — §§16(9),17–18;
// rules/tooling/lsp.md — Diagnostics.
func TestDiscardActivePayloadLSP(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for _, kind := range []string{"invalid", "valid", "invalid", "valid"} {
		source, err := os.ReadFile("../../testdata/sema/discard_active_payload_" + kind + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		items := analyze(uri, string(source))
		count := 0
		if kind == "invalid" {
			count = 9
		}
		if len(items) != count {
			t.Fatal(kind, items)
		}
		for _, item := range items {
			if item.Code != "S1006" || item.Severity != 1 || item.Range.End.Character <= item.Range.Start.Character {
				t.Fatal(item)
			}
		}
	}
}
