package cst

import (
	"sec/internal/lexer"
	"sec/internal/parser"
	"testing"
)

// TestCallableGuaranteeRoles projects only accepted declaration attributes onto
// real CST tokens, with lossless spelling and shared argument-list delimiters.
// Rules: rules/foundations/grammar.md — §§14(12),27(8),101(5);
// rules/tooling/formatter.md — §§5,16(14–17),25.
func TestCallableGuaranteeRoles(t *testing.T) {
	for _, tc := range []struct {
		source      string
		lists, ends int
	}{
		{"@stackBound(bytes: 0x200, measurement: \"semantic\")\n@noReentry\ntype C fn(int) int", 1, 2},
		{"@noAlloc\n@noPanic\n@noBlock\ntype C fn() void", 0, 3},
		{"interface I {\n@stackBound(bytes: 64)\n@noReentry\nmut fn F() void\n}", 1, 2},
		{"type C @noReentry fn() void", 0, 0},
		{"fn F(value: @noReentry fn() void) void {}", 0, 0},
		{"@noReentry type S struct {}", 0, 0},
		{"@when(true) type C fn() void", 0, 0},
		{"@noReentry type C ref fn() void", 0, 0},
		{"@stackBound(bytes: ,)\ntype C fn() void", 0, 0},
	} {
		t.Run(tc.source, func(t *testing.T) {
			source := "module main\n" + tc.source + "\n"
			p := parser.New(lexer.New(source))
			program := p.ParseProgram()
			doc := Build(source, "")
			doc.ApplyProgramRoles(program)
			lists, ends := 0, 0
			text := ""
			for _, element := range doc.Elements {
				text += element.Text
				if element.HasRole(AttributeArgumentListOpen) {
					lists++
				}
				if element.HasRole(AttachedAttributeEnd) {
					ends++
				}
			}
			if text != source {
				t.Fatal("CST lost source bytes")
			}
			if lists != tc.lists || ends != tc.ends {
				t.Fatalf("lists=%d ends=%d, want %d/%d; diagnostics=%v", lists, ends, tc.lists, tc.ends, p.Errors())
			}
		})
	}
}
