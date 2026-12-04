package formatter

import (
	"strings"

	"sec/internal/cst"
)

// formatCSTLineComments normalizes only the margin immediately following a
// real lexer-owned // delimiter and removes trailing whitespace. Comment text
// is otherwise retained and is never discovered by scanning string or
// block-comment contents.
//
// Rules:
//   - rules/tooling/formatter.md — §6(8) no trailing whitespace
//   - rules/tooling/formatter.md — §12(1) non-empty line-comment margin
//   - rules/tooling/formatter.md — §12(2) empty line-comment form
//   - rules/tooling/formatter.md — §12(7) no aggressive prose reflow
//   - rules/foundations/lexical_structure.md — §5.4 /// is an ordinary comment
func formatCSTLineComments(text string) string {
	return runLayoutPass(text, lineCommentEdits)
}

// lineCommentEdits normalizes the margin after each real `//` delimiter.
// Rules: rules/tooling/formatter.md — §12(1)–(2), §12(7).
func lineCommentEdits(_ string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	replacements := []formatterReplacement{}
	for _, element := range document.Elements {
		if element.Kind != cst.Comment || !strings.HasPrefix(element.Text, "//") {
			continue
		}
		// § 6(8): trailing whitespace is never part of canonical comment text.
		content := strings.Trim(element.Text[2:], " \t")
		formatted := "//"
		if content != "" {
			formatted += " " + content
		}
		if formatted == element.Text {
			continue
		}
		replacements = append(replacements, formatterReplacement{
			start: element.Span.Start,
			end:   element.Span.End,
			text:  formatted,
		})
	}

	return replacements
}
