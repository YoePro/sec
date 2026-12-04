package main

import (
	"os"
	"strings"
	"testing"
)

// Editor diagnostics preserve both ownership layers and use compiler IDs/help.
// Rules: rules/control-flow/discard.md §§23–24; rules/tooling/lsp.md — Diagnostics.
func TestSpawnDiscardBoundaryLSP(t *testing.T) {
	for _, mode := range []string{"valid", "invalid"} {
		source, err := os.ReadFile("../../testdata/sema/spawn_discard_boundary_" + mode + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		counts := map[any]int{}
		total := 0
		for _, d := range analyze("file:///spawn-discard/main.sec", string(source)) {
			if d.Severity != 1 {
				continue
			}
			total++
			counts[d.Code]++
			if d.Message == "" || d.Range.End.Character <= d.Range.Start.Character {
				t.Fatal(d)
			}
			if d.Code == "S1281" && !strings.Contains(d.Message, "Handle creation failure with try or match first") {
				t.Fatal("missing creation guidance", d)
			}
		}
		if mode == "valid" && total != 0 || mode == "invalid" && (total != 8 || counts["S1281"] != 3 || counts["S1005"] != 3 || counts["S1006"] != 2) {
			t.Fatal(mode, counts)
		}
	}
}
