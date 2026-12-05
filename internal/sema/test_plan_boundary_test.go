package sema

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/diagnostics"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// newTestCompilationAnalyzer explicitly selects the test plan for unit fixtures;
// the production constructor must never infer a mode from a source filename.
// Rules: rules/tooling/testing.md §§25–26.
func newTestCompilationAnalyzer() *Analyzer {
	a := NewAnalyzer()
	a.SetCompilationMode(CompilationTest)
	return a
}

// TestTestDeclarationRequiresTestPlan checks the independent file/mode gates,
// source-mapped mandatory diagnostic, recovery isolation and context reset.
// Rules: rules/tooling/testing.md §§4.2,25–26,33.1,40.1–40.2.
func TestTestDeclarationRequiresTestPlan(t *testing.T) {
	for _, test := range []struct {
		name, file string
		mode       CompilationMode
		want       string
	}{
		{"default production", "example_test.sec", "", diagnostics.TestDeclarationOutsideTestPlan},
		{"explicit production", "example_test.sec", CompilationProduction, diagnostics.TestDeclarationOutsideTestPlan},
		{"test plan", "example_test.sec", CompilationTest, ""},
		{"wrong file in test plan", "example.sec", CompilationTest, diagnostics.TestDeclarationOutsideTestFile},
		{"wrong file in production", "example.sec", CompilationProduction, diagnostics.TestDeclarationOutsideTestFile},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := "module sample\ntest \"case\" { testing.Expect(true) }\n"
			parsed := parser.New(lexer.NewWithFile(source, test.file)).Parse()
			if parsed.HasErrors {
				t.Fatal(parsed.Diagnostics)
			}
			a := NewAnalyzer()
			if test.mode != "" {
				a.SetCompilationMode(test.mode)
			}
			issues := a.Analyze(parsed.Program)
			if test.want == "" {
				if len(issues) != 0 || len(a.ResolvedTests()) != 1 {
					t.Fatal(issues, a.ResolvedTests())
				}
				return
			}
			if len(issues) != 1 || issues[0].ID != test.want || issues[0].File != test.file || issues[0].Line != 2 || issues[0].Column != 1 || issues[0].EndColumn <= issues[0].Column {
				t.Fatal(issues)
			}
			if test.want == diagnostics.TestDeclarationOutsideTestPlan && !strings.Contains(issues[0].Help, "sec test") {
				t.Fatal(issues)
			}
			definition, ok := diagnostics.Lookup(test.want)
			if !ok || !definition.Mandatory || definition.DefaultSeverity != diagnostics.SeverityError {
				t.Fatal(definition, ok)
			}
			if len(a.ResolvedTests()) != 0 {
				t.Fatal("production leaked test metadata")
			}
			declaration := parsed.Program.Statements[1].(*ast.TestDeclaration)
			if _, ok := a.ResolvedTestMetadataOf(declaration); ok {
				t.Fatal("invalid declaration has metadata")
			}
			call := declaration.Body.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.CallExpression)
			if _, ok := a.ResolvedTestingOperationOf(call); ok {
				t.Fatal("invalid test body established a testing context")
			}
			for _, node := range a.CallGraph().Nodes() {
				if node.Kind == CallableBodyTest {
					t.Fatal("invalid test body established a callable", node)
				}
			}
		})
	}
}

// TestTestPlanMetadataDoesNotSurviveModeChanges rejects stale test context when
// an analyzer is reused for production, without losing later test analysis.
// Rules: rules/tooling/testing.md §§25–26,33.1.
func TestTestPlanMetadataDoesNotSurviveModeChanges(t *testing.T) {
	parsed := parser.New(lexer.NewWithFile("module sample\ntest \"case\" {}\n", "reuse_test.sec")).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	a := NewAnalyzer()
	for _, mode := range []CompilationMode{CompilationTest, CompilationProduction, CompilationTest} {
		a.SetCompilationMode(mode)
		issues := a.Analyze(parsed.Program)
		if mode == CompilationTest {
			if len(issues) != 0 || len(a.ResolvedTests()) != 1 {
				t.Fatal(issues, a.ResolvedTests())
			}
		} else {
			if len(issues) != 1 || issues[0].ID != diagnostics.TestDeclarationOutsideTestPlan || len(a.ResolvedTests()) != 0 {
				t.Fatal(issues, a.ResolvedTests())
			}
			for _, node := range a.CallGraph().Nodes() {
				if node.Kind == CallableBodyTest {
					t.Fatal("stale test callable", node)
				}
			}
		}
	}
}

// TestMalformedTestHeadersNeverEstablishTestFacts checks parser/Sema recovery
// without claiming invalid declarations are executable test boundaries.
// Rules: rules/tooling/testing.md §§5.5–5.6,33,40.1,43.1.
func TestMalformedTestHeadersNeverEstablishTestFacts(t *testing.T) {
	for _, header := range []string{"test \"bad\"(value: int)", "test \"bad\" bool", "test \"bad\" Result[void, error]"} {
		source := "module sample\n" + header + " { testing.Expect(true) }\nfn After() void {}\n"
		parsed := parser.New(lexer.NewWithFile(source, "malformed_test.sec")).Parse()
		found := false
		for _, issue := range parsed.Diagnostics {
			if issue.ID == diagnostics.ParserInvalidTestDeclaration {
				found = true
			}
		}
		if !found {
			t.Fatal("missing controlled header diagnostic", parsed.Diagnostics)
		}
		a := newTestCompilationAnalyzer()
		a.Analyze(parsed.Program)
		if len(a.ResolvedTests()) != 0 {
			t.Fatal("malformed header registered a test")
		}
		for _, node := range a.CallGraph().Nodes() {
			if node.Kind == CallableBodyTest {
				t.Fatal("malformed header registered a callable", node)
			}
		}
		if _, ok := a.Functions()["After"]; !ok {
			t.Fatal("recovery lost following function")
		}
	}
}
