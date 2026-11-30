package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestThreadLocalSlotStateCLI rejects legacy slot extraction/reinitialization
// before IR emission while canonical repeated borrowing/replacement type-checks.
// Rules: rules/concurrency/thread_local.md — §§5,6,59(2).
func TestThreadLocalSlotStateCLI(t *testing.T) {
	_, output, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/thread_local_slot_state_valid.sec")
	if code != 0 {
		t.Fatal(code, output)
	}
	for _, command := range []string{"check", "emit-ir"} {
		artifact := filepath.Join(t.TempDir(), "invalid.ir")
		args := []string{command, "../../testdata/sema/thread_local_slot_state_invalid.sec", "--diagnostic-format=json"}
		if command == "emit-ir" {
			args = append(args, "-o", artifact)
		}
		_, output, code := runCLIForDiagnostics(t, args...)
		if code != 3 {
			t.Fatal(code, output)
		}
		if doc := decodeOccurrenceDocument(t, output); doc.Summary.Errors != 5 {
			t.Fatal(output)
		}
		if _, err := os.Stat(artifact); !os.IsNotExist(err) {
			t.Fatal("invalid legacy TLS access emitted an artifact", err)
		}
	}
}
