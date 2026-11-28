package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Editor diagnostics consume mandatory raw access and generic-specialization
// ownership errors from Sema, not a separate pointer ownership model.
// Rules: rules/memory/raw_pointers.md — §§11–12,34–35; rules/tooling/lsp.md — §10.1.
func TestRawAccessOwnershipLSP(t *testing.T) {
	for _, tc := range []struct {
		file   string
		errors int
	}{{"valid.sec", 0}, {"access_invalid.sec", 4}, {"generic_invalid.sec", 3}} {
		source, err := os.ReadFile("../../testdata/sema/raw_access_ownership/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
		errors := 0
		for _, d := range analyze(uri, string(source)) {
			if d.Severity == 1 {
				errors++
			}
		}
		if errors != tc.errors {
			t.Fatal(tc.file, errors, "errors, want", tc.errors)
		}
	}
}

// Source-local non-null proofs appear in hover and disappear after an unsaved
// condition edit; other raw-pointer safety obligations remain explicitly unknown.
// Rules: rules/platform/ffi.md — §11; rules/memory/raw_pointers.md — §§32,35;
// rules/tooling/lsp.md — Hover and snapshot coherence.
func TestRawNonNullFactHover(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/raw_nonnull/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	source := string(data)
	uri := uriFromPath(filepath.Join(t.TempDir(), "main.sec"))
	at := strings.Index(source, "let present :=") + len("let ")
	hover, ok := hoverForSource(uri, source, offsetPosition(source, at))
	if !ok || !strings.Contains(hover.Contents.Value, "Nullability: proven non-null") || !strings.Contains(hover.Contents.Value, "Address space, range, alignment and lifetime: not established") {
		t.Fatal(hover)
	}
	edited := strings.Replace(source, "if pointer is not null {", "if true {", 1)
	at = strings.Index(edited, "let present :=") + len("let ")
	hover, ok = hoverForSource(uri, edited, offsetPosition(edited, at))
	if !ok || !strings.Contains(hover.Contents.Value, "Nullability: not established") || strings.Contains(hover.Contents.Value, "proven non-null") {
		t.Fatal("stale branch proof", hover)
	}
}
