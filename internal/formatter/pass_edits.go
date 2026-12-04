package formatter

import (
	"sort"

	"sec/internal/cst"
)

// formatPass is one formatter pass expressed as edits: it reads the shared
// CST snapshot of text and returns disjoint byte replacements against text,
// never a rebuilt or rescanned copy of it. The driver applies the edits, so a
// pass cannot depend on its own intermediate output.
// Rules: rules/tooling/formatter.md — §5(1)–(5), §29(1).
type formatPass func(text string, parsed cst.ParsedDocument) []formatterReplacement

// runFormatPass applies one pass that may read the AST to text through the
// shared parsed snapshot.
// Rules: rules/tooling/formatter.md — §5(1)–(5), §29(1).
func runFormatPass(text string, pass formatPass) string {
	return applyFormatPass(text, parseSnapshot(text), pass)
}

// runLayoutPass applies one layout pass through a snapshot that may have been
// carried forward from an earlier pass's parse (layoutSnapshot). Such a pass
// reads the concrete document and the AST's structure, and locates AST
// tokens only through Document.ASTIndexes and Document.ASTStart, never
// through their byte or line positions.
// Rules: rules/tooling/formatter.md — §5(1)–(5), § 25(1)–(2), §29(1).
func runLayoutPass(text string, pass formatPass) string {
	return applyFormatPass(text, layoutSnapshot(text), pass)
}

// applyFormatPass applies a pass's edits and, when they change only
// whitespace, carries the snapshot forward to the new text so the next layout
// pass needs no parse.
func applyFormatPass(text string, parsed cst.ParsedDocument, pass formatPass) string {
	edits := pass(text, parsed)
	if len(edits) == 0 {
		return text
	}
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	next := applyFormatterReplacements(text, edits)
	if next != text {
		if rebased, ok := parsed.Rebase(next); ok {
			if observeRebase != nil {
				observeRebase(next, rebased)
			}
			rememberLayoutSnapshot(next, rebased)
		}
	}
	return next
}

// observeRebase, when set by a test, sees every carried-forward snapshot.
var observeRebase func(text string, rebased cst.ParsedDocument)
