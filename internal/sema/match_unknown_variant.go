package sema

import "sec/internal/ast"

// reportUnknownMatchVariant rejects a bare name that is no variant of the
// subject. Only `_` matches the rest, so a misspelled variant never silently
// becomes the arm that catches everything.
// Rules: rules/control-flow/flowcontrol_match.md — §§ 6, 39.
func (a *Analyzer) reportUnknownMatchVariant(pattern *ast.Identifier, subjectType Type) {
	a.addErrorAtTokenWithMetadata(pattern.Token, "",
		"Name a variant of "+typeDisplayName(subjectType)+", or write _ to match every remaining state.",
		"%s has no variant %s", typeDisplayName(subjectType), pattern.Value)
}
