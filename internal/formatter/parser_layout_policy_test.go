package formatter

import (
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// Formatting must preserve the layout-sensitive parse, including the distinction
// between an explicit generic call and calling an indexed value. Newly admitted
// whitespace continuations must also remain valid and reach a fixed point.
// Rules: rules/foundations/grammar.md §§17,19,48,76(2)–(3);
// rules/tooling/formatter.md §§5,6,25.
func TestParserLayoutFormattingPreservesSyntax(t *testing.T) {
	for _, source := range []string{
		"module main\nfn F() void { let x := source [Index]() }\n",
		"module main\nfn F() void { let x := source\n[Index]() }\n",
		"module main\nfn F() void { let x := source[Index]() }\n",
		"module main\ntype Email string regex\n\"abc\"\n",
		"module main\ntype Money decimal\nscale\n2\n",
		"module main\ntype Box struct { value: int\nminAlign(8) }\n",
		"module main\nfn Make() fn() int { return\nfn() int { return 1 } }\n",
	} {
		before := parser.New(lexer.New(source)).Parse()
		if before.HasErrors {
			t.Fatal(source, before.Diagnostics)
		}
		result := Format(Source{Text: source}, Options{})
		after := parser.New(lexer.New(result.Text)).Parse()
		if result.Malformed || after.HasErrors || before.Program.String() != after.Program.String() {
			t.Fatalf("syntax changed:\n%s\n=>\n%s\n%+v", source, result.Text, after.Diagnostics)
		}
		again := Format(Source{Text: result.Text}, Options{})
		if again.Text != result.Text {
			t.Fatalf("not idempotent:\n%s\n=>\n%s", result.Text, again.Text)
		}
	}
}
