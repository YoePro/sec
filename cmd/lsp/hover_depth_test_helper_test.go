package main

import (
	"testing"

	"sec/internal/sema"
)

// withHoverDepth runs the rest of t with every hover presented at depth,
// as if the project manifest selected `lsp_depth = "<depth>"`.
func withHoverDepth(t *testing.T, depth sema.AnalysisDepth) {
	t.Helper()
	previous := hoverPresentationDepth
	hoverPresentationDepth = func(string, sourceOverlay) sema.AnalysisDepth { return depth }
	t.Cleanup(func() { hoverPresentationDepth = previous })
}

// withDeepHover presents every hover of t at the deep depth, which shows the
// full call-graph and effect section.
func withDeepHover(t *testing.T) {
	t.Helper()
	withHoverDepth(t, sema.AnalysisDeep)
}
