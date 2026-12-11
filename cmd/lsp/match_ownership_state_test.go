package main

import (
	"os"
	"path/filepath"
	"testing"

	"sec/internal/diagnostics"
)

// TestMatchContinuingOwnershipLSP replaces unsaved ownership states and their
// source witnesses without deriving an editor-side merge or ownership model.
// Rules: rules/control-flow/flowcontrol_match.md — §18;
// rules/tooling/lsp.md — "Shared diagnostic model", "Snapshots".
func TestMatchContinuingOwnershipLSP(t *testing.T) {
	enableAnalysisCache()
	defer disableAnalysisCache()
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	for _, mode := range []string{"invalid", "valid", "invalid"} {
		data, err := os.ReadFile("../../testdata/control_flow/match_ownership/" + mode + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		diagnosticsAtSource := analyze(uri, string(data))
		if mode == "valid" {
			if len(diagnosticsAtSource) != 0 {
				t.Fatal(diagnosticsAtSource)
			}
			continue
		}
		if len(diagnosticsAtSource) != 3 {
			t.Fatal(diagnosticsAtSource)
		}
		for i, id := range []string{diagnostics.UseAfterMove, diagnostics.ConditionallyUnavailableUse, diagnostics.PartiallyUnavailableUse} {
			d := diagnosticsAtSource[i]
			want := 3
			if i == 1 {
				want = 2
			}
			if d.Code != id || d.Severity != 1 || len(d.RelatedInformation) != want {
				t.Fatal(d)
			}
			for _, related := range d.RelatedInformation {
				if related.Location.URI != uri {
					t.Fatal("wrong source snapshot", related)
				}
			}
		}
	}
}
