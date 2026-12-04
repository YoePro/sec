package formatter

import (
	"sec/internal/cst"
)

// alignDeclarationTrailingComments renders the shared CST's structural column
// plan once, after every pass that can move a structural column (indentation,
// executable blocks, parameter lists, CST roles with their struct field,
// parameter, enum value, named-type, register and binding columns, infix and
// continuation layout). Parser trivia owns attachment, CST delimiter parents
// own groups and columns are measured on CST elements; physical lines,
// spellings and existing indentation never infer declaration kinds.
// Rules: rules/tooling/formatter.md — §§9(8–10a),12(4–6a),15(4a),22(4a),29.
func alignDeclarationTrailingComments(text string, maxPadding int) string {
	return runLayoutPass(text, func(_ string, parsed cst.ParsedDocument) []formatterReplacement {
		return trailingCommentEdits(parsed, maxPadding)
	})
}

// trailingCommentEdits turns the CST comment-column plan into formatter edits.
// Rules: rules/tooling/formatter.md — §§9(8–10a),12(4–6a),15(4a),22(4a).
func trailingCommentEdits(parsed cst.ParsedDocument, maxPadding int) []formatterReplacement {
	if parsed.Malformed {
		return nil
	}
	changes := parsed.Document.CommentAlignment(maxPadding)
	edits := make([]formatterReplacement, 0, len(changes))
	for _, change := range changes {
		edits = append(edits, formatterReplacement{start: change.Start, end: change.End, text: change.Text})
	}
	return edits
}

const structuralColumnSpacing = cst.StructuralColumnSpacing
