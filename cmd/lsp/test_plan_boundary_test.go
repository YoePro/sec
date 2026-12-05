package main

import (
	"path/filepath"
	"testing"

	"sec/internal/diagnostics"
)

// TestTestPlanBoundaryLSP keeps ordinary test-document analysis in an explicit
// test view, while production source retains its independent file/context gate.
// Rules: rules/tooling/testing.md §§4.2,25–26,39.3,40.1.
func TestTestPlanBoundaryLSP(t *testing.T) {
	text := "module calc\ntest \"case\" { testing.Expect(true) }\n"
	for _, test := range []struct{ file, want string }{
		{"calc_test.sec", ""},
		{"calc.sec", diagnostics.TestDeclarationOutsideTestFile},
	} {
		uri := uriFromPath(filepath.Join(t.TempDir(), test.file))
		items := analyze(uri, text)
		if test.want == "" {
			for _, item := range items {
				if item.Severity == 1 {
					t.Fatal(items)
				}
			}
			continue
		}
		found := false
		for _, item := range items {
			if item.Code == test.want {
				found = true
			}
			if item.Code == diagnostics.TestDeclarationOutsideTestPlan {
				t.Fatal("wrong source gate", items)
			}
		}
		if !found {
			t.Fatal("missing file-boundary diagnostic", items)
		}
	}
}
