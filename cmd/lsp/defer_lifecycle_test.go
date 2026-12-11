package main

import (
	"os"
	"path/filepath"
	"testing"

	"sec/internal/diagnostics"
)

// TestDeferResourceLifecycleLSP replaces unsafe registration paths with safe
// cleanup in one unsaved document; diagnostics use the compiler's exit proof.
// Rules: rules/control-flow/defer.md — §§5–6,9,24–26,29;
// rules/tooling/lsp.md — "Shared diagnostic model", "Snapshots".
func TestDeferResourceLifecycleLSP(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for _, name := range []string{"invalid", "valid", "invalid"} {
		data, err := os.ReadFile("../../testdata/control_flow/defer_lifecycle/" + name + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		var count int
		for _, d := range analyze(uri, string(data)) {
			if d.Severity != 1 {
				continue
			}
			if d.Code != diagnostics.ResourceOpenAtScopeExit {
				t.Fatal(d)
			}
			count++
		}
		want := 0
		if name == "invalid" {
			want = 5
		}
		if count != want {
			t.Fatal(name, count, want, analyze(uri, string(data)))
		}
	}
}
