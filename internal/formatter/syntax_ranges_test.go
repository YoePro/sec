package formatter

import (
	"os"
	"strings"
	"testing"
)

// Range selection uses exact parser-owned declaration boundaries with full
// layout context, keeping attributes/comments and unselected neighbors intact.
// Rules: rules/tooling/formatter.md — §§5,25,28–29.
func TestFormattingUsesGrammarSyntaxRanges(t *testing.T) {
	data, err := os.ReadFile("../../testdata/formatter/syntax_nodes/valid.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, lineEnding := range []string{"\n", "\r\n"} {
		source := strings.ReplaceAll(string(data), "\n", lineEnding)
		before := strings.Index(source, "// function documentation")
		after := strings.Index(source, "fn Neighbor")
		cursor := strings.Index(source, "let café")
		for _, width := range []int{2, 4, 6} {
			edit, changed := RangeEdit(Source{Text: source}, Options{IndentationWidth: width}, cursor, cursor)
			if width == 4 && lineEnding == "\n" && !changed {
				continue
			}
			if !changed {
				t.Fatal("expected selected canonical edit", width, lineEnding)
			}
			if edit.Start < before || edit.End > after {
				t.Fatal("selected grammar edit escapes declaration", edit)
			}
			result := source[:edit.Start] + edit.NewText + source[edit.End:]
			if !strings.HasPrefix(result, source[:before]) || !strings.HasSuffix(result, source[after:]) || !strings.Contains(result, "@noPanic\nfn Evaluate") {
				t.Fatal("attributes/comments or unselected bytes changed")
			}
			if again, changed := RangeEdit(Source{Text: result}, Options{IndentationWidth: width}, strings.Index(result, "let café"), strings.Index(result, "let café")); changed {
				t.Fatal("grammar selection is not idempotent", again)
			}
		}
	}
}
