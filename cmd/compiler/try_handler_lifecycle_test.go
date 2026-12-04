package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Creation-failure exits must not close a task on the success continuation.
// Rules: rules/concurrency/tasks.md §§17,22; rules/errors/errorhandling.md §21.
func TestJoinReturningCreationHandlerCLI(t *testing.T) {
	out, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/join_returning_try_handler.sec")
	if code != 0 {
		t.Fatal(code, out, stderr)
	}
}

// Unresolved child ownership fails before IR emission, with registered mentor
// diagnostics in the JSON stream rather than a later backend failure.
// Rules: rules/concurrency/tasks.md §§7,30; rules/tooling/diagnostics.md §§8,14.
func TestUnresolvedChildReturnLifecycleCLI(t *testing.T) {
	artifact := filepath.Join(t.TempDir(), "invalid.ir")
	_, output, code := runCLIForDiagnostics(t, "emit-ir", "../../testdata/sema/join_unresolved_returning_handler_invalid.sec", "--diagnostic-format=json", "-o", artifact)
	if code != 3 {
		t.Fatal(code, output)
	}
	doc := decodeOccurrenceDocument(t, output)
	if doc.Summary.Errors != 1 || len(doc.Occurrences) != 1 || doc.Occurrences[0].ID == nil || *doc.Occurrences[0].ID != "S1280" || !strings.Contains(output, "every exit path") {
		t.Fatal(output)
	}
	if _, err := os.Stat(artifact); !os.IsNotExist(err) {
		t.Fatal("invalid lifecycle emitted output", err)
	}
}
