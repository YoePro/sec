package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The editor's scheduling source must also pass the strict compiler parser;
// choosing Task.Yield in ordinary main shares the mandatory Sema diagnostic.
// Rules: rules/concurrency/scheduling.md §§22,55-57;
// rules/concurrency/threads.md §§4-8,10.
func TestSchedulingToolingCLI(t *testing.T) {
	fixture := "../../testdata/lsp/scheduling_tooling.sec"
	if _, output, code := runCLIForDiagnostics(t, "check", fixture); code != 0 {
		t.Fatal(code, output)
	}
	source, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "main.sec")
	if err := os.WriteFile(file, []byte(strings.Replace(string(source), "Thread.Yield()", "Task.Yield()", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	_, output, code := runCLIForDiagnostics(t, "check", file, "--diagnostic-format=json")
	if code != 3 || !strings.Contains(output, "S1213") {
		t.Fatal(code, output)
	}
	if doc := decodeOccurrenceDocument(t, output); doc.Summary.Errors != 1 {
		t.Fatal(output)
	}
}
