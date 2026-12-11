package main

import (
	"os"
	"path/filepath"
	"sec/internal/diagnostics"
	"testing"
)

// TestRecursiveCreationLSP replaces nested lifecycle diagnostics after unsaved edits.
// Rules: rules/control-flow/discard.md — §§16,24; rules/tooling/lsp.md — "Shared diagnostic model", "Snapshots".
func TestRecursiveCreationLSP(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for _, mode := range []string{"invalid", "valid", "invalid"} {
		data, err := os.ReadFile("../../testdata/control_flow/recursive_creation/" + mode + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		found := analyze(uri, string(data))
		if mode == "valid" {
			if len(found) != 0 {
				t.Fatal(found)
			}
			continue
		}
		lifecycle, discard := 0, 0
		for _, d := range found {
			if d.Severity != 1 || d.Range.End.Line < d.Range.Start.Line {
				t.Fatal(d)
			}
			switch d.Code {
			case diagnostics.UnresolvedCreationLifecycle:
				lifecycle++
			case diagnostics.NonDiscardableValue:
				discard++
			default:
				t.Fatal(d)
			}
		}
		if lifecycle != 5 || discard != 2 {
			t.Fatal(lifecycle, discard, found)
		}
	}
}
