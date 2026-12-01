package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// An unsaved document resolves the compiler-known typed union without a source
// declaration or import, and hover exposes the resolved initializer payload.
// Rules: rules/memory/owner.md — §9(4); rules/tooling/lsp.md — Diagnostics, Hover.
func TestOwnerCreationErrorLSP(t *testing.T) {
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	source := `module main
 fn Wrap(cause: AllocationError) OwnerCreationError[AllocationError] {
  return OwnerCreationError[AllocationError].Initialization(cause)
 }
 `
	for _, d := range analyze(uri, source, sourceOverlay{Sources: map[string]string{pathFromURI(uri): source}}) {
		if d.Severity == 1 {
			t.Fatal(d)
		}
	}
	hover, ok := hoverForSource(uri, source, offsetPosition(source, strings.Index(source, "OwnerCreationError")))
	if !ok || !strings.Contains(hover.Contents.Value, "OwnerCreationError") || !strings.Contains(hover.Contents.Value, "AllocationError") {
		t.Fatal(ok, hover)
	}
}
