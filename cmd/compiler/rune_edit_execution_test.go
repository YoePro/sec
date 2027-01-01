package main

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"sec/internal/testsupport"
)

// TestSecTestRuneEditConformance executes the complete original MD-090 suite
// against the real str module, not a copied implementation or reduced fixture.
// Its exact acceptance count prevents empty, filtered, skipped or unavailable
// execution from masquerading as conformance.
// Rules: rules/corrections/applied/MD-090-stdlib-str-rune-edit-positions-20261116-20261117.md — §§ 1–5;
// rules/tooling/testing.md — §§ 28.6–28.7, 30–34.
func TestSecTestRuneEditConformance(t *testing.T) {
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("the configured hosted provider executes linux/amd64 artifacts")
	}
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	stdout, stderr, status := runCLIForDiagnostics(t, "test", "--json", "../../sec/stdlib/str/edit_test.sec")
	if status != testExitSuccess {
		t.Fatalf("original rune-edit suite: status %d\n%s\n%s", status, stdout, stderr)
	}
	var report testRunReport
	if err := json.Unmarshal([]byte(stdout), &report); err != nil {
		t.Fatalf("invalid structured test results: %v\n%s", err, stdout)
	}
	if want := (testRunSummary{Selected: 56, Passed: 56}); report.Summary != want {
		t.Fatalf("incomplete native rune-edit execution: %+v, want %+v\n%s", report.Summary, want, stdout)
	}
	if report.Filter != "" || report.FilteredOut != 0 || len(report.Modules) != 1 {
		t.Fatalf("original suite was filtered or substituted: %s", stdout)
	}
	module := report.Modules[0]
	if module.Module != "str" || !module.Compiled || module.Diagnostics != 0 || len(module.Tests) != 56 {
		t.Fatalf("complete str module did not compile/run: %s", stdout)
	}
	names := map[string]bool{}
	for _, result := range module.Tests {
		if result.Status != testPassed || len(result.Failures) != 0 || names[result.Name] || filepath.Base(result.File) != "edit_test.sec" || result.Module != "str" {
			t.Fatalf("invalid or duplicate native result: %+v", result)
		}
		names[result.Name] = true
	}
	for _, name := range []string{
		"Insert after multibyte rune using rune index",
		"Insert between base and combining rune without normalization",
		"Insert string rejects invalid index even if insertion empty",
		"RemoveRange removes complete multibyte content by rune Len",
		"Insert three-byte rune in middle",
		"Insert four-byte rune in middle",
		"ReplaceRange prioritizes reversed range over out of bounds",
		"ReplaceRange validates empty edit beyond rune Len",
		"Edits leave the source unchanged",
	} {
		if !names[name] {
			t.Errorf("missing required original test %q", name)
		}
	}
}
