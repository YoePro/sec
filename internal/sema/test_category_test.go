package sema

import (
	"os"
	"path/filepath"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestCompilerOwnedTestCategories distinguishes the actual project-root tests/
// tree from white-box tests and unrelated nested directories with that name.
// Rules: rules/tooling/testing.md §§4.3,8.1,39.4.
func TestCompilerOwnedTestCategories(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".sec"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte("[project]\nname='fixture'\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path     string
		category TestCategory
	}{
		{filepath.Join(root, "src", "case_test.sec"), TestWhiteBox},
		{filepath.Join(root, "tests", "integration", "case_test.sec"), TestIntegration},
		{filepath.Join(root, "src", "tests", "case_test.sec"), TestWhiteBox},
		{filepath.Join(t.TempDir(), "tests", "case_test.sec"), TestWhiteBox},
	} {
		t.Run(test.path, func(t *testing.T) {
			p := parser.New(lexer.NewWithFile("module example\ntest \"case\" {}\n", test.path))
			parsed := p.Parse()
			if parsed.HasErrors {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzer()
			a.SetCompilationMode(CompilationTest)
			if issues := a.Analyze(parsed.Program); len(issues) > 0 {
				t.Fatal(issues)
			}
			metadata := a.ResolvedTests()
			if len(metadata) != 1 || metadata[0].Category != test.category {
				t.Fatal(metadata)
			}
			byDeclaration, ok := a.ResolvedTestMetadataOf(metadata[0].Declaration)
			if !ok || byDeclaration.Category != test.category {
				t.Fatal(byDeclaration, ok)
			}
		})
	}
}
