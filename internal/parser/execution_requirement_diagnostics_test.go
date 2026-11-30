package parser

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
	"sec/internal/lexer"
)

// TestExecutionRequirementDiagnosticIdentities checks focused registry identities
// and help without changing the existing recovery/retained-AST contract.
// Rules: rules/tooling/diagnostics.md §29(7); grammar.md §101A; MD-138 T04-T05.
func TestExecutionRequirementDiagnosticIdentities(t *testing.T) {
	data, err := os.ReadFile("../../testdata/parser/execution_requirements_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]string{"empty": diagnostics.ParserExecutionRequirementEmpty, "repeated-entry": diagnostics.ParserExecutionRequirementRepeatedEntry, "repeated-clause": diagnostics.ParserExecutionRequirementRepeatedClause, "unknown": diagnostics.ParserExecutionRequirementEntry, "expression": diagnostics.ParserExecutionRequirementMalformed, "parameterized": diagnostics.ParserExecutionRequirementMalformed, "unclosed": diagnostics.ParserExecutionRequirementMalformed, "nested-repeat": diagnostics.ParserExecutionRequirementRepeatedClause}
	for _, part := range strings.Split(string(data), "// CASE ")[1:] {
		name, source, _ := strings.Cut(part, "\n")
		id, want := expected[name]
		if !want {
			continue
		}
		t.Run(name, func(t *testing.T) {
			p := New(lexer.NewWithFile(source, "requirements.sec"))
			p.ParseProgram()
			found := false
			for _, d := range p.Diagnostics() {
				if d.ID == id {
					found = true
					if d.Help == "" || d.Primary.File != "requirements.sec" || d.Primary.Line == 0 {
						t.Fatal(d)
					}
				}
			}
			if !found {
				t.Fatalf("want %s, got %v", id, p.Diagnostics())
			}
		})
	}
}
