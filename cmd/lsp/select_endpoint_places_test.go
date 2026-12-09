package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSelectEndpointPlacesLSP uses canonical projected endpoint types for
// source acceptance, ordinary result hover and select-specific completion.
// Rules: rules/concurrency/select.md — §§18,41,51,54,58–59;
// rules/tooling/lsp.md — Hover, Completion, Diagnostics.
func TestSelectEndpointPlacesLSP(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/select_endpoints/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	uri := uriFromPath(filepath.Join(t.TempDir(), "select-endpoints.sec"))
	for _, issue := range analyze(uri, source) {
		if issue.Severity == 1 {
			t.Fatal(issue)
		}
	}
	offset := strings.Index(source, "left.Receive") + len("left.")
	hover, ok := hoverForSource(uri, source, offsetPosition(source, offset))
	if !ok || !strings.Contains(hover.Contents.Value, "Option[int]") {
		t.Fatalf("missing projected operation contract: %+v %v", hover, ok)
	}
	labels := map[string]bool{}
	for _, item := range completeSource(uri, source, offset) {
		labels[item.Label] = true
	}
	if !labels["Receive"] || labels["TryReceive"] {
		t.Fatalf("incorrect projected select completion: %+v", labels)
	}
}
