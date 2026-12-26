package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// The editor shows the same reference and lifetime errors as the compiler, in
// the same order, with the same identity, position, repair and causes.
// Rules: rules/memory/reference_model.md — §§ 79(1), 79(3);
// rules/tooling/diagnostics.md — §§ 9(1)-(7), 15; rules/tooling/lsp.md — "Shared diagnostic model".
func TestLifetimeMatrixParityLSP(t *testing.T) {
	data, err := os.ReadFile("../../testdata/tooling/lifetime_matrix_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "main.sec")
	parsed := parser.New(lexer.NewWithFile(string(data), path)).Parse()
	if parsed.HasErrors {
		t.Fatal("parse errors")
	}
	want := sema.NewAnalyzer().Analyze(parsed.Program)
	got := []diagnostic{}
	for _, value := range analyze(uriFromPath(path), string(data)) {
		if value.Severity == 1 {
			got = append(got, value)
		}
	}
	if len(want) < strings.Count(string(data), "// case: ") || len(got) != len(want) {
		t.Fatalf("compiler %d errors, editor %d", len(want), len(got))
	}
	for index, value := range got {
		expected := want[index]
		if value.Code != expected.ID || value.Range.Start.Line+1 != expected.Line || !strings.Contains(value.Message, expected.Help) {
			t.Errorf("compiler [%s] %d:%d %s\neditor [%s] %+v %s", expected.ID, expected.Line, expected.Column, expected.Message, value.Code, value.Range, value.Message)
		}
		if len(value.RelatedInformation) < len(expected.RelatedLocations()) {
			t.Errorf("%d:%d: %d causes, editor links %d", expected.Line, expected.Column, len(expected.RelatedLocations()), len(value.RelatedInformation))
		}
	}
}
