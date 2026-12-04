package formatter

import (
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// Sorting and grouping keep every import and move attached comments with
// their import: a leading comment and a trailing comment travel with the
// import they belong to, scattered imports are gathered with their comments,
// and a group heading stays at the top of its group.
// Rules: rules/tooling/formatter.md — § 30(14), § 13(3), § 13(5), § 13(6), § 13(8), § 13(11), § 13(12).
func TestImportSortingMovesAttachedComments(t *testing.T) {
	checkCanonicalCases(t, []canonicalCase{
		{
			rule:  "30(14) scattered imports with leading and trailing comments",
			input: "module main\n\n// About zeta.\nimport \"z/zeta\" // z trailing\nimport \"a/alpha\" // a trailing\n\nfn F() void {\n}\n\n// About beta.\nimport b \"m/beta\"\n",
			want:  "module main\n\nimport (\n    \"a/alpha\" // a trailing\n    // About beta.\n    b \"m/beta\"\n    // About zeta.\n    \"z/zeta\" // z trailing\n)\n\nfn F() void {\n}\n",
		},
		{
			rule:  "30(14) grouped imports keep headings and attached comments",
			input: "module main\n\nimport (\n    \"z/zeta\" // z\n    // About alpha.\n    \"a/alpha\"\n\n    // Group two.\n    \"y/yy\"\n    \"b/bb\"\n)\n",
			want:  "module main\n\nimport (\n    // About alpha.\n    \"a/alpha\"\n    \"z/zeta\" // z\n\n    // Group two.\n    \"b/bb\"\n    \"y/yy\"\n)\n",
		},
	})
}

// testNames returns the exact source spelling of every test-name string.
func testNames(t *testing.T, source string) []string {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse: %v\n%s", p.Errors(), source)
	}
	names := []string{}
	for _, statement := range program.Statements {
		if node, ok := statement.(*ast.TestDeclaration); ok {
			if node.Name != nil {
				names = append(names, source[node.Name.Token.ByteStart:node.Name.Token.ByteEnd])
			}
		}
	}
	return names
}

// `test "name" { ... }` declarations round-trip through every configuration
// with the test-name string preserved byte for byte: inner spacing, escapes,
// non-ASCII text and names wider than the preferred width.
// Rules: rules/tooling/formatter.md — § 30(13), § 24(1), § 24(3), § 24(5), § 24(6).
func TestTestDeclarationNamesRoundTrip(t *testing.T) {
	input := "module main\n\ntest   \"  spaced  name\\t with \\\"quotes\\\" and å \"{\n    Run()\n}\n\ntest \"The parser correctly preserves all comments surrounding a malformed generic declaration\" {\n    Run()\n}\n"
	want := testNames(t, input)
	if len(want) != 2 {
		t.Fatalf("names: %q", want)
	}
	for _, options := range append(invariantOptions, Options{LineWidth: 40}) {
		got := Format(Source{Text: input}, options)
		if got.Malformed {
			t.Fatalf("options %+v: malformed", options)
		}
		names := testNames(t, got.Text)
		if len(names) != len(want) || names[0] != want[0] || names[1] != want[1] {
			t.Errorf("options %+v changed test names:\n%q\nwant\n%q", options, names, want)
		}
		if again := Format(Source{Text: got.Text}, options).Text; again != got.Text {
			t.Errorf("options %+v is not idempotent:\n%s", options, again)
		}
	}
}
