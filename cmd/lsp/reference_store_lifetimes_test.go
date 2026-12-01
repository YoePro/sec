package main

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestReferenceStoreLifetimesLSP shares the mandatory compiler decision and
// preserves origin navigation and actionable help for incomplete outlives proof.
// Rules: rules/memory/references.md §§7,10; rules/tooling/lsp.md — Shared diagnostic model.
func TestReferenceStoreLifetimesLSP(t *testing.T) {
	for _, file := range []string{"valid.sec", "invalid.sec"} {
		data, err := os.ReadFile("../../testdata/sema/reference_stores/" + file)
		if err != nil {
			t.Fatal(err)
		}
		errors := analyze("file:///reference-store-fixture/"+file, string(data))
		count := 0
		for _, d := range errors {
			if d.Severity != 1 {
				continue
			}
			count++
			if d.Code != diagnostics.EscapeOuterPlace || len(d.RelatedInformation) == 0 || !strings.Contains(d.Message, "help:") {
				t.Fatal(d)
			}
		}
		expected := 0
		if file == "invalid.sec" {
			expected = 11
		}
		if count != expected {
			t.Fatal(file, count, errors)
		}
	}
}
