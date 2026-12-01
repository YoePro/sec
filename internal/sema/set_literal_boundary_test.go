package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// MD-137: until set literal typing lands, every nonempty syntactically valid set
// literal reports one compiler capability boundary (not a language error),
// and a literal the parser already rejected adds no Sema cascade.
//
// Rules:
//   - rules/foundations/grammar.md — § 72A
//   - rules/collections/collections.md — § 15.1A
func TestSetLiteralCapabilityBoundary(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main

fn main() int {
	let a := { 1, 2 }
	let b := set[int] {}
	return 0
}
`)
	count := 0
	for _, err := range errors {
		if err.ID == diagnostics.CompilerCapabilityUnavailable && strings.Contains(err.Message, "set literal") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("want one nonempty set literal capability boundaries, got %v", errors)
	}
}
