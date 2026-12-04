package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Both creation and outcome observation are checked before IR emission, with
// registered diagnostics and no suggestion to discard a successful owner.
// Rules: rules/control-flow/discard.md §§23–24; rules/tooling/diagnostics.md §14.
func TestSpawnDiscardBoundaryCLI(t *testing.T) {
	_, output, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/spawn_discard_boundary_valid.sec")
	if code != 0 {
		t.Fatal(code, output)
	}
	artifact := filepath.Join(t.TempDir(), "invalid.ir")
	_, output, code = runCLIForDiagnostics(t, "emit-ir", "../../testdata/sema/spawn_discard_boundary_invalid.sec", "--diagnostic-format=json", "-o", artifact)
	if code != 3 {
		t.Fatal(code, output)
	}
	doc := decodeOccurrenceDocument(t, output)
	if doc.Summary.Errors != 8 || len(doc.Occurrences) != 8 {
		t.Fatal(output)
	}
	counts := map[string]int{}
	for _, d := range doc.Occurrences {
		if d.ID == nil || len(d.Help) == 0 {
			t.Fatal(output)
		}
		counts[*d.ID]++
	}
	if counts["S1281"] != 3 || counts["S1005"] != 3 || counts["S1006"] != 2 || !strings.Contains(output, "TaskOutcome[Result[int, Problem]]") {
		t.Fatal(output)
	}
	if _, err := os.Stat(artifact); !os.IsNotExist(err) {
		t.Fatal("invalid lifecycle emitted output", err)
	}
}
