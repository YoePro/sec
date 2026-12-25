package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestAsmLocalForms accepts ordinary assembly without inventing outputs or
// termination, while retaining lexical unsafe and Sec return obligations.
// Rules: rules/platform/inline_assembly.md §§3,11–12,30,42,64–66,87–88.
func TestAsmLocalForms(t *testing.T) {
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		file string
		want []string
	}{
		{"asm_local_forms.sec", nil},
		{"asm_local_forms_invalid.sec", []string{
			"asm is only allowed inside unsafe", "function MissingReturn must return int32",
		}},
	} {
		data, err := os.ReadFile("../../testdata/platform/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		p := parser.New(lexer.NewWithFile(string(data), tc.file))
		parsed := p.Parse()
		if parsed.HasErrors {
			t.Fatal(p.Errors())
		}
		errors := NewAnalyzerWithScalarPlan(plan).Analyze(parsed.Program)
		if len(errors) != len(tc.want) {
			t.Fatalf("%s: %v", tc.file, errors)
		}
		for i, diagnostic := range errors {
			if !strings.Contains(diagnostic.Message, tc.want[i]) {
				t.Fatal(diagnostic)
			}
		}
	}
}
