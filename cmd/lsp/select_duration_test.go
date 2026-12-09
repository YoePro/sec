package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestSelectDurationLSP projects the compiler-owned timeout diagnostic with a
// stable ID, operand position and help; unsaved canonical repairs clear it.
// Rules: rules/concurrency/select.md — §§30–32;
// rules/types/temporal.md — §5; rules/tooling/lsp.md — Diagnostics, Snapshots.
func TestSelectDurationLSP(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/select_duration/invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	units, err := os.ReadFile("../../testdata/sema/select_duration/units.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	uri := uriFromPath(filepath.Join(t.TempDir(), "select-duration.sec"))
	issues := analyze(uri, source)
	count := 0
	for _, issue := range issues {
		if issue.Severity != 1 {
			continue
		}
		count++
		want := offsetPosition(source, strings.Index(source, "after 0")+len("after "))
		if issue.Code != diagnostics.DurationConversionInvalid || issue.Range.Start != want || !strings.Contains(issue.Message, "duration") || !strings.Contains(issue.Message, "100<ms>") {
			t.Fatalf("wrong duration diagnostic: %+v", issue)
		}
	}
	if count != 1 {
		t.Fatalf("want one primary error, got %+v", issues)
	}
	for _, operand := range []string{"0<selecttick>", "duration(0<selectstep>)", "timeout"} {
		fixed := strings.Replace(source, "fn Probe()", "fn Probe(timeout: duration)", 1)
		fixed = strings.Replace(fixed, "after 0 =>", "after "+operand+" =>", 1) + "\n" + string(units)
		if operand != "timeout" {
			fixed = strings.Replace(fixed, "fn Probe(timeout: duration)", "fn Probe()", 1)
		}
		for _, issue := range analyze(uri, fixed) {
			if issue.Severity == 1 {
				t.Fatalf("unsaved repair %s: %+v", operand, issue)
			}
		}
	}
}
