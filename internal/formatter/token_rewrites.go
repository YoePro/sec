package formatter

import (
	"slices"
	"strings"

	"sec/internal/cst"
	"sec/internal/lexer"
)

// formatRewritePhase applies every ordinary-formatting rewrite that changes
// tokens, before any layout pass: module-level static removal, the import
// region and the CST token rewrites. All three are computed on the gate
// snapshot and applied together, so a valid document is parsed once for its
// rewrites; when two of their edits touch the same bytes the rewrites run one
// after another instead, each on its own snapshot.
//
// Rules:
//   - rules/tooling/formatter.md — § 5(1)–(5), § 13, § 29(1)
//   - rules/declarations/static.md — §§3,25
func formatRewritePhase(text string, compact bool) string {
	parsed := parseSnapshot(text)
	phases := [][]formatterReplacement{tokenRewriteEdits(text, parsed)}
	if strings.Contains(text, "static") {
		phases = append(phases, moduleStaticEdits(text, parsed))
	}
	if strings.Contains(text, "import") {
		phases = append(phases, importRegionEdits(text, parsed, compact))
	}
	edits := []formatterReplacement{}
	for i, phase := range phases {
		phase = slices.DeleteFunc(phase, func(edit formatterReplacement) bool { return text[edit.start:edit.end] == edit.text })
		for _, edit := range phase {
			for _, other := range phases[:i] {
				for _, earlier := range other {
					if edit.start < earlier.end && earlier.start < edit.end || edit.start == earlier.start {
						return formatCSTTokenRewrites(formatImportRegion(formatModuleStatic(text), compact))
					}
				}
			}
		}
		phases[i] = phase
		edits = append(edits, phase...)
	}
	return applyFormatPass(text, parsed, func(string, cst.ParsedDocument) []formatterReplacement { return edits })
}

// formatCSTTokenRewrites applies the ordinary-formatting rewrites that change
// tokens rather than whitespace (see formatRewritePhase): a parser-proven postfix `++`/`--` statement alias becomes
// `+= 1`/`-= 1`, and an accepted unit metadata spelling becomes its canonical
// name. Identical spellings in other grammatical positions are untouched.
//
// Rules:
//   - rules/foundations/operators.md — "Increment and decrement aliases"
//   - rules/types/units.md — "Unit metadata"
//   - rules/tooling/formatter.md — § 5(1)–(5), § 29(1)
func formatCSTTokenRewrites(text string) string {
	return runFormatPass(text, tokenRewriteEdits)
}

// tokenRewriteEdits computes the edits of formatCSTTokenRewrites against one
// shared snapshot.
func tokenRewriteEdits(text string, parsed cst.ParsedDocument) []formatterReplacement {
	replacements := []formatterReplacement{}
	for _, element := range parsed.Document.Elements {
		start, end := element.Span.Start, element.Span.End
		switch {
		case element.HasRole(cst.PostfixMutationAlias):
			for start > 0 && isHorizontalFormatterByte(text[start-1]) {
				start--
			}
			alias := " += 1"
			if element.Token.Type == lexer.DECREMENT {
				alias = " -= 1"
			}
			replacements = append(replacements, formatterReplacement{start: start, end: end, text: alias})
		case element.HasRole(cst.UnitMetadataName):
			if canonical, known := canonicalUnitMetadataName(element.Text); known && canonical != element.Text {
				replacements = append(replacements, formatterReplacement{start: start, end: end, text: canonical})
			}
		}
	}
	return replacements
}
