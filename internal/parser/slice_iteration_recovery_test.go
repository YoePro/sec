package parser

import (
	"sec/internal/lexer"
	"testing"
)

// TestSliceInForIterable preserves slice syntax when an iteration body follows.
// Rules: rules/foundations/grammar.md — SliceExpression, ForStatement.
func TestSliceInForIterable(t *testing.T) {
	for _, source := range []string{
		"fn F() void { for value in source[start..<end] { if value == 0 { return } } }",
		"fn F() void { for value in source[start..<end] {\n if value == 0 { return }\n } }",
		"fn F() void { return source[start..<end] }",
		"fn F() void { let piece := source[begin..<end] }",
		"fn F() void { let piece := source[start..<end].Bytes }",
		"fn F() void { for index in start..<end { if index == 0 { return } } }",
	} {
		r := New(lexer.New(source)).Parse()
		if r.HasErrors {
			t.Fatalf("%s: %+v", source, r.Diagnostics)
		}
	}
}
