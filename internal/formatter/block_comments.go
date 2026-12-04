package formatter

import (
	"strings"

	"sec/internal/cst"
)

// formatCSTBlockComments canonicalizes standalone multiline block comments
// from lossless CST comment tokens. Inline comments and comments whose text
// contains `/*` remain outside this first slice: block comments do not nest
// (lexical_structure.md § 5.3), but such text is often quoted code whose
// layout the broader grammar-aware comment model must own.
//
// Rules:
//   - rules/tooling/formatter.md — §12(8) multiline aligned-star form
//   - rules/tooling/formatter.md — §12(10) documentation comment form
//   - rules/tooling/formatter.md — §12(11) paragraph separation
//   - rules/tooling/formatter.md — §12(12) surrounding indentation
//   - rules/tooling/formatter.md — §12(14) preformatted preservation
func formatCSTBlockComments(text string) string {
	return runLayoutPass(text, blockCommentEdits)
}

// blockCommentEdits re-indents standalone multiline block comments of one
// snapshot.
// Rules: rules/tooling/formatter.md — §12.
func blockCommentEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	document := parsed.Document
	replacements := []formatterReplacement{}
	for _, element := range document.Elements {
		if element.Kind != cst.Comment || !strings.Contains(element.Text, "\n") ||
			!strings.HasPrefix(element.Text, "/*") || !strings.HasSuffix(element.Text, "*/") {
			continue
		}
		indent, standalone := standaloneCommentIndent(text, element.Span)
		if !standalone || hasNestedBlockComment(element.Text) {
			continue
		}
		formatted, ok := alignedBlockComment(element.Text, indent)
		if !ok || formatted == element.Text {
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

// applyBlockCommentColumns places the star lines of every standalone
// multiline block comment one column right of the comment's planned column,
// so the aligned-star form (§ 12(8)) is written once by the indentation
// emission at the comment's final indentation.
// Rules: rules/tooling/formatter.md — §12(8), §12(12).
func applyBlockCommentColumns(text string, parsed cst.ParsedDocument, plan linePlan) {
	for _, element := range parsed.Document.Elements {
		if element.Kind != cst.Comment || !strings.Contains(element.Text, "\n") ||
			!strings.HasPrefix(element.Text, "/*") || !strings.HasSuffix(element.Text, "*/") {
			continue
		}
		if _, standalone := standaloneCommentIndent(text, element.Span); !standalone || hasNestedBlockComment(element.Text) {
			continue
		}
		first, last := plan.row(element.Span.Start), plan.row(element.Span.End-1)
		column := plan.rowColumn(first) + 1
		for row := first + 1; row <= last; row++ {
			plan.columns[row] = column
		}
	}
}

func standaloneCommentIndent(text string, span cst.Span) (string, bool) {
	lineStart := strings.LastIndex(text[:span.Start], "\n") + 1
	prefix := text[lineStart:span.Start]
	if strings.Trim(prefix, " \t") != "" {
		return "", false
	}
	lineEnd := len(text)
	if offset := strings.IndexByte(text[span.End:], '\n'); offset >= 0 {
		lineEnd = span.End + offset
	}
	if strings.Trim(text[span.End:lineEnd], " \t\r") != "" {
		return "", false
	}
	return prefix, true
}

// hasNestedBlockComment reports `/*` text inside a block comment.
func hasNestedBlockComment(comment string) bool {
	return strings.Contains(comment[2:len(comment)-2], "/*")
}

func alignedBlockComment(comment, indent string) (string, bool) {
	documentation := strings.HasPrefix(comment, "/**")
	openerLength := 2
	opener := "/*"
	if documentation {
		openerLength = 3
		opener = "/**"
	}
	inner := comment[openerLength : len(comment)-2]
	rawLines := strings.Split(inner, "\n")
	// Text written on the opener line has no indentation of its own.
	if len(rawLines) > 0 {
		rawLines[0] = strings.TrimLeft(rawLines[0], " \t")
	}
	for len(rawLines) > 0 && strings.TrimSpace(rawLines[0]) == "" {
		rawLines = rawLines[1:]
	}
	for len(rawLines) > 0 && strings.TrimSpace(rawLines[len(rawLines)-1]) == "" {
		rawLines = rawLines[:len(rawLines)-1]
	}

	base := commentContentBase(rawLines, len(indent))
	lines := make([]string, 0, len(rawLines))
	lastBlank := false
	for _, raw := range rawLines {
		content := blockCommentLineContent(raw, base)
		blank := content == ""
		if blank && lastBlank {
			continue
		}
		lines = append(lines, content)
		lastBlank = blank
	}

	var result strings.Builder
	result.WriteString(opener)
	for _, line := range lines {
		result.WriteByte('\n')
		result.WriteString(indent)
		result.WriteString(" *")
		if line != "" {
			result.WriteByte(' ')
			result.WriteString(line)
		}
	}
	result.WriteByte('\n')
	result.WriteString(indent)
	result.WriteString(" */")
	return result.String(), true
}

// commentContentBase returns the indentation width that belongs to the comment
// layout rather than to its text: the smaller of the opener's indentation and
// the least-indented plain (non-star) content line. An opener moved further
// right than its body therefore cannot make ordinary lines look preformatted.
//
// Rules:
//   - rules/tooling/formatter.md — §12(12) surrounding indentation, §12(14) preformatted preservation
func commentContentBase(rawLines []string, openerIndent int) int {
	base := openerIndent
	for _, raw := range rawLines {
		trimmed := strings.TrimLeft(raw, " \t")
		if strings.TrimSpace(trimmed) == "" || strings.HasPrefix(trimmed, "*") {
			continue
		}
		if width := len(raw) - len(trimmed); width < base {
			base = width
		}
	}
	return base
}

// blockCommentLineContent extracts the text of one comment line. A line in the
// aligned-star form keeps only the text after its star, and is preformatted
// only when that text is itself indented by at least four columns; a plain
// line is preformatted when it is indented four or more columns past base.
//
// Rules:
//   - rules/tooling/formatter.md — §12(8) multiline aligned-star form, §12(14) preformatted preservation
func blockCommentLineContent(raw string, base int) string {
	raw = strings.TrimRight(raw, "\r")
	trimmedLeft := strings.TrimLeft(raw, " \t")
	if strings.HasPrefix(trimmedLeft, "*") {
		text := strings.TrimPrefix(strings.TrimPrefix(trimmedLeft, "*"), " ")
		if len(text)-len(strings.TrimLeft(text, " \t")) >= 4 {
			return text
		}
		return strings.TrimSpace(text)
	}
	leading := len(raw) - len(trimmedLeft)
	if leading > base {
		raw = raw[base:]
	} else {
		raw = trimmedLeft
	}
	if len(raw)-len(strings.TrimLeft(raw, " \t")) >= 4 {
		return raw
	}
	return strings.TrimSpace(raw)
}
