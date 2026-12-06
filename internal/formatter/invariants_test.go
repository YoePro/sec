package formatter

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/lexer"
	"sec/internal/parser"
)

// invariantOptions are the configurations the invariant tests run under.
var invariantOptions = []Options{{}, {VerticalStyle: VerticalCompact, IndentationWidth: 2}, {Fix: true}}

// importEntries lists every import of a valid source as alias/path entries,
// duplicates included, in sorted order.
func importEntries(t *testing.T, source string) []string {
	t.Helper()
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatalf("parse: %v\n%s", p.Errors(), source)
	}
	entries := []string{}
	for _, statement := range program.Statements {
		if node, ok := statement.(*ast.ImportStatement); ok {
			entries = append(entries, node.Alias+" "+node.Path)
		}
	}
	sort.Strings(entries)
	return entries
}

// Ordinary formatting and Language Corrections never remove an import:
// duplicate, unused, aliased, attributed, grouped and commented imports all
// survive while the import region is sorted and grouped.
// Rules: rules/tooling/formatter.md — § 31(7), § 13, § 30(14).
func TestFormattingNeverRemovesImports(t *testing.T) {
	inputs := []string{
		"module main\n\nimport \"b/beta\"\nimport \"a/alpha\"\nimport \"b/beta\"\nimport x \"c/gamma\" // unused\n\nfn F() void {\n}\n",
		"module main\n\nimport (\n    // Standard library.\n    \"str\"\n    \"str\"\n\n    y \"z/last\"\n    \"a/first\"\n)\n@when(true)\nimport \"sample\"\n\nfn F() void {\n}\n",
	}
	for _, input := range inputs {
		want := importEntries(t, input)
		for _, options := range invariantOptions {
			got := Format(Source{Text: input}, options)
			if got.Malformed {
				t.Fatalf("options %+v: malformed\n%s", options, input)
			}
			if entries := importEntries(t, got.Text); strings.Join(entries, "\n") != strings.Join(want, "\n") {
				t.Errorf("options %+v changed the imports:\n%v\nwant\n%v\n%s", options, entries, want, got.Text)
			}
		}
	}
}

// obsoleteSyntax counts the historical Sec and foreign spellings that are
// never canonical output: `func` declarations, `type Name = ...`, the
// historical consuming parameter `name: <- Type`, a `->` return arrow after
// a parameter list, the removed `C::` qualification and attribute-based
// `@test` functions. Comments and literal contents are tokens of their own
// and never match.
func obsoleteSyntax(source string) map[string]int {
	var tokens []lexer.Token
	l := lexer.New(source)
	for token := l.NextToken(); token.Type != lexer.EOF; token = l.NextToken() {
		if token.Type != lexer.COMMENT {
			tokens = append(tokens, token)
		}
	}
	counts := map[string]int{}
	for i := 0; i+1 < len(tokens); i++ {
		current, next := tokens[i], tokens[i+1]
		switch {
		case current.Type == lexer.IDENT && current.Lexeme == "func" && next.Type == lexer.IDENT && (i == 0 || tokens[i-1].Line != current.Line):
			counts["func declaration"]++
		case current.Type == lexer.TYPE && next.Type == lexer.IDENT && i+2 < len(tokens) && tokens[i+2].Type == lexer.ASSIGN:
			counts["type Name ="]++
		case current.Type == lexer.COLON && next.Type == lexer.MOVE_ASSIGN:
			counts["name: <- Type"]++
		case current.Type == lexer.RPAREN && next.Type == lexer.CONSUME_ARROW:
			counts[") -> Return"]++
		case current.Lexeme == "C" && next.Type == lexer.DOUBLE_COLON:
			counts["C::"]++
		case current.Type == lexer.AT && next.Lexeme == "test":
			counts["@test"]++
		}
	}
	return counts
}

// The formatter never uses obsolete Sec syntax as canonical output: over every
// formatter fixture and configuration, the output holds no obsolete spelling
// that its input did not already hold (malformed or ordinary-formatting input
// is preserved, § 26(3), § 27(35)), and the corrections that replace an
// obsolete form leave none of it behind.
// Rules: rules/tooling/formatter.md — § 31(9), § 1(6), § 26(3), § 27(1), § 27(33), § 27(35).
func TestFormattingEmitsNoObsoleteSyntax(t *testing.T) {
	var files []string
	if err := filepath.Walk("../../testdata/formatter", func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && strings.HasSuffix(path, ".sec") {
			files = append(files, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no formatter fixtures")
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		before := obsoleteSyntax(string(data))
		for _, options := range invariantOptions {
			for form, count := range obsoleteSyntax(Format(Source{Text: string(data)}, options).Text) {
				if count > before[form] {
					t.Errorf("%s with %+v: output has %d %q, input %d", file, options, count, form, before[form])
				}
			}
		}
	}
	for _, input := range []string{
		"module main\n\nfunc F() void {\n}\n",
		"module main\n\ntype Meters = int\n",
		"module main\n\nfn Fire(buffer: <- Buffer) void {\n}\n",
	} {
		if remaining := obsoleteSyntax(Format(Source{Text: input}, Options{Fix: true}).Text); len(remaining) != 0 {
			t.Errorf("correction left obsolete syntax %v:\n%s", remaining, input)
		}
		if kept := obsoleteSyntax(Format(Source{Text: input}, Options{}).Text); len(kept) == 0 {
			t.Errorf("ordinary formatting rewrote obsolete syntax:\n%s", input)
		}
	}
}

// The obsolete-syntax detector recognizes each form it checks, and not the
// canonical spellings or comment text.
func TestObsoleteSyntaxDetector(t *testing.T) {
	obsolete := "func F(value: <- Buffer) -> int {\n}\ntype Meters = int\nlet x := C::size_t\n@test\nfn T() void {\n}\n"
	if got := obsoleteSyntax(obsolete); len(got) != 6 {
		t.Errorf("detected %v in\n%s", got, obsolete)
	}
	canonical := "// func F(value: <- Buffer) -> int\nfn F(->value: Buffer) int {\n}\ntype Meters int\nlet x := c::size_t\ntest \"t\" {\n}\n"
	if got := obsoleteSyntax(canonical); len(got) != 0 {
		t.Errorf("detected %v in canonical\n%s", got, canonical)
	}
}
