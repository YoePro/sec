package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestSelectDefaultReachabilityLSP shares compile-time reachability diagnostics
// and source-role links with CLI, and clears them after an unsaved repair.
// Rules: rules/concurrency/select.md — §34(3–5);
// rules/tooling/lsp.md — Diagnostics, Snapshots; rules/tooling/diagnostics.md — §12.
func TestSelectDefaultReachabilityLSP(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/select_duration/unreachable_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	uri := uriFromPath(filepath.Join(t.TempDir(), "select-reachability.sec"))
	count := 0
	for _, issue := range analyze(uri, source) {
		if issue.Severity != 1 {
			continue
		}
		count++
		if issue.Code != diagnostics.UnreachableArm || len(issue.RelatedInformation) != 1 || issue.RelatedInformation[0].Location.URI != uri || !strings.Contains(issue.Message, "help:") {
			t.Fatalf("incomplete select diagnostic: %+v", issue)
		}
		related := issue.RelatedInformation[0]
		if strings.Contains(issue.Message, "timeout branch") {
			if (issue.Range.Start != offsetPosition(source, strings.Index(source, "after 1")) && issue.Range.Start != offsetPosition(source, strings.Index(source, "after duration(count)"))) || related.Message != "default branch" {
				t.Fatal("wrong timeout source roles", issue)
			}
		} else {
			offset := strings.LastIndex(source, "default =>")
			if issue.Range.Start != offsetPosition(source, offset) || related.Message != "earlier zero-duration after" {
				t.Fatal("wrong default source roles", issue)
			}
		}
	}
	if count != 3 {
		t.Fatalf("want three unreachable branches, got %d", count)
	}
	repaired := strings.ReplaceAll(source, "default => {}", "")
	for _, issue := range analyze(uri, repaired) {
		if issue.Severity == 1 {
			t.Fatalf("unsaved repair did not clear error: %+v", issue)
		}
	}
}
