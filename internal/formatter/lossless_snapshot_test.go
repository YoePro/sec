package formatter

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// Source-sensitive tokens retain exact bytes, including literal CRLF, tabs and
// spaces, while the surrounding program receives canonical layout.
// Rules: rules/tooling/formatter.md — §§5,6(8),25,29(5–6).
func TestFormatPreservesSensitiveCSTBytes(t *testing.T) {
	data, err := os.ReadFile("../../testdata/formatter/lossless/sensitive.sec")
	if err != nil {
		t.Fatal(err)
	}
	literals := func(text string) []string {
		var result []string
		for _, e := range cst.Build(text, "").Elements {
			if e.Kind == cst.Token && (e.Token.Type == lexer.RAW_STRING || e.Token.Type == lexer.STRING) {
				result = append(result, e.Text)
			}
		}
		return result
	}
	for _, source := range []string{string(data), strings.ReplaceAll(string(data), "\n", "\r\n")} {
		for _, width := range []int{2, 4, 6} {
			got := Format(Source{Text: source}, Options{IndentationWidth: width})
			if got.Malformed || got.Text == source || !strings.Contains(got.Text, "\n"+strings.Repeat(" ", width)+"let text") {
				t.Fatal("valid syntax was not structurally formatted", got)
			}
			if !reflect.DeepEqual(literals(source), literals(got.Text)) {
				t.Fatal("literal bytes changed", literals(source), literals(got.Text))
			}
			if again := Format(Source{Text: got.Text}, Options{IndentationWidth: width}); again.Malformed || again.Text != got.Text {
				t.Fatal("not a fixed point", again)
			}
		}
	}
}

// Balanced delimiters do not imply a valid production. Ordinary formatting
// preserves even tabs, BOM, CRLF, comments and malformed expression bytes.
// Rules: rules/tooling/formatter.md — §25(1–9).
func TestFormatPreservesParserUncertainBytes(t *testing.T) {
	data, err := os.ReadFile("../../testdata/formatter/lossless/balanced_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	parsed := cst.Parse(string(data), "")
	if !parsed.Malformed || len(parsed.Document.Protected) == 0 || len(parsed.Document.ParserDiagnostics) == 0 {
		t.Fatal("parser uncertainty was lost")
	}
	for _, width := range []int{2, 4, 6} {
		for _, style := range []VerticalStyle{VerticalStructured, VerticalCompact} {
			got := Format(Source{Text: string(data)}, Options{IndentationWidth: width, VerticalStyle: style})
			if !got.Malformed || got.Text != string(data) {
				t.Fatal("uncertain source was altered", got)
			}
		}
	}
}

// A newline after '(' cannot choose a declaration in place of an ordinary
// call. An explicit := still selects the actual type-first declaration group.
// Rules: rules/foundations/grammar.md — §§41,46; formatter.md §§5,17,25.
func TestFormatMultilineCallAndDeclarationGrammar(t *testing.T) {
	data, err := os.ReadFile("../../testdata/formatter/lossless/grouped_calls.sec")
	if err != nil {
		t.Fatal(err)
	}
	parsed := cst.Parse(string(data), "")
	if parsed.Malformed {
		t.Fatal(parsed.Parse.Diagnostics)
	}
	got := Format(Source{Text: string(data)}, Options{})
	if got.Malformed || !strings.Contains(got.Text, "    Consume(\n        first,\n        second,") || !strings.Contains(got.Text, "    Code (\n        FIRST") {
		t.Fatal("grammar categories merged", got)
	}
}
