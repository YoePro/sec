package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

// TestTestPlanBoundaryCLI verifies production rejection through the command
// path and explicit admission through sec test, without executing test bodies.
// Rules: rules/tooling/testing.md §§25–26,40.1–40.2.
func TestTestPlanBoundaryCLI(t *testing.T) {
	directory := writeTestModule(t, map[string]string{"calc_test.sec": "module calc\ntest \"case\" {}\n"})
	file := filepath.Join(directory, "calc_test.sec")
	_, stderr, status := runCLIForDiagnostics(t, "sema", file)
	if status == 0 || !strings.Contains(stderr, "S1282") || !strings.Contains(stderr, "sec test") {
		t.Fatalf("production status=%d diagnostics=%s", status, stderr)
	}
	stdout, stderr, status := runCLIForDiagnostics(t, "test", "--list", "--json", file)
	if status != 0 || strings.Contains(stderr, "S1282") {
		t.Fatalf("test-plan status=%d diagnostics=%s", status, stderr)
	}
	var report testRunReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatal(err, stdout)
	}
	if len(report.Modules) != 1 || len(report.Modules[0].Tests) != 1 || report.Modules[0].Tests[0].Name != "case" {
		t.Fatal(report)
	}
}
