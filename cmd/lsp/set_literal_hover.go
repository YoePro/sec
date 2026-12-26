package main

import (
	"fmt"
	"strings"

	"sec/internal/lexer"
	"sec/internal/sema"
)

// setLiteralHover presents the resolved type and construction contract of a
// set literal at its first token: an empty literal is an allocation-free
// value; a nonempty one is either ordinary (panics with
// CollectionConstructionFailure) or protected by try (CollectionError), with
// its element count and dynamic or bounded capacity. Allocation context
// evidence is appended by the shared hover suffix.
//
// Rules:
//   - rules/collections/collections.md — §15.1A
//   - rules/corrections/applied/MD-137-set-literals-channel-capabilities-v0.1.1-correction-2026-11-24-20261201.md — §9(4)
//   - rules/foundations/grammar.md — §3(2), version attribution
//   - rules/tooling/lsp.md — "Hover"
func setLiteralHover(text string, analyzer *sema.Analyzer, token lexer.Token) (hoverResult, bool) {
	fact, ok := analyzer.SetLiteralFactAt(token.File, token.Line, token.Column)
	if !ok {
		return hoverResult{}, false
	}
	lines := []string{"```sec\nset literal: " + sema.TypeDisplayName(fact.Type) + "\n```"}
	switch {
	case fact.Empty:
		lines = append(lines, "Construction: empty set; no elements, no allocation")
	case fact.Plan != nil:
		mode := "ordinary; construction failure panics with CollectionConstructionFailure"
		if fact.Plan.Protected {
			mode = "protected by try; construction failure is " + sema.TypeDisplayName(fact.Plan.FailureType)
		}
		lines = append(lines, "Construction: "+mode)
		lines = append(lines, fmt.Sprintf("Elements: %d, evaluated once from left to right; equal elements form one member", len(fact.Plan.Elements)))
		capacity := "dynamic"
		if fact.Plan.Capacity != nil {
			capacity = "bounded to " + fact.Plan.Capacity.String() + " distinct members"
		}
		lines = append(lines, "Capacity: "+capacity)
	}
	lines = append(lines, "Set literals: since Sec 0.1.1")
	return hoverResult{Contents: markupContent{Kind: "markdown", Value: strings.Join(lines, "\n\n")}, Range: tokenRange(text, token)}, true
}
