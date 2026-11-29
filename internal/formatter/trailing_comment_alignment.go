package formatter

import (
	"sec/internal/cst"
	"sort"
	"strings"
)

// alignDeclarationTrailingComments renders the shared CST's structural column
// plan. Parser trivia owns attachment and CST delimiter parents own groups;
// line spellings and existing indentation no longer infer declaration kinds.
// Rules: rules/tooling/formatter.md — §§9(8–10a),12(4–6a),15(4a),22(4a).
func alignDeclarationTrailingComments(lines []string, _ int, maxPadding int) []string {
	text := strings.Join(lines, "\n")
	parsed := cst.Parse(text, "")
	if parsed.Malformed {
		return lines
	}
	changes := parsed.Document.CommentAlignment(maxPadding)
	sort.Slice(changes, func(i, j int) bool { return changes[i].Start > changes[j].Start })
	for _, edit := range changes {
		text = text[:edit.Start] + edit.Text + text[edit.End:]
	}
	return strings.Split(text, "\n")
}

const structuralColumnSpacing = cst.StructuralColumnSpacing
