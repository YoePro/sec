package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// MD-137: typed set literals, empty or nonempty, are accepted by Sema without
// a capability boundary; construction is planned in Sema and its Semantic IR
// boundary is reported only when lowering is requested.
//
// Rules:
//   - rules/foundations/grammar.md — § 72A
//   - rules/collections/collections.md — § 15.1A
func TestSetLiteralCapabilityBoundary(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main

fn main() int {
	let a := { 1, 2 }
	discard a
	let b := set[int] {}
	discard b
	return 0
}
`)
	count := 0
	for _, err := range errors {
		if err.ID == diagnostics.CompilerCapabilityUnavailable && strings.Contains(err.Message, "set literal") {
			count++
		}
	}
	if count != 0 || len(errors) != 0 {
		t.Fatalf("typed set literals must not report a Sema boundary, got %v", errors)
	}
}
