package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// Every lifetime, borrow and reference-authority error has a stable identity,
// a repair, and the source that caused it: a related location or an escape
// cause path. The CLI and the editor read the same facts.
//
// Rules:
//   - rules/tooling/diagnostics.md — §§ 8(2), 9(1)-(7)
//   - rules/memory/borrowing.md — §§ 5.2, 5.4(5)-(6), 7, 14.4, 22
//   - rules/memory/lifetime_analysis.md — § 10.2(3)
//   - rules/analysis/escape_analysis.md — "Cause paths"
func TestLifetimeDiagnosticMatrix(t *testing.T) {
	data, err := os.ReadFile("../../testdata/tooling/lifetime_matrix_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(string(data), "\n// case: ")
	if len(parts) != 71 {
		t.Fatalf("cases: %d", len(parts)-1)
	}
	for _, part := range parts[1:] {
		name, source, _ := strings.Cut(part, "\n")
		t.Run(name, func(t *testing.T) {
			p := parser.New(lexer.New(parts[0] + "\n" + source))
			result := p.Parse()
			if result.HasErrors {
				t.Fatalf("parse errors: %v", p.Errors())
			}
			errors := NewAnalyzer().Analyze(result.Program)
			if len(errors) == 0 {
				t.Fatal("no error")
			}
			for _, err := range errors {
				if err.ID == "" || err.Help == "" || err.Line == 0 {
					t.Errorf("incomplete diagnostic: %+v", err)
				}
				// The range itself is the source of a missing explicit ref.
				if err.ID != "S1169" && len(err.RelatedLocations()) == 0 && len(err.EscapeCauses) == 0 {
					t.Errorf("no cause: [%s] %s", err.ID, err.Message)
				}
			}
		})
	}
}
