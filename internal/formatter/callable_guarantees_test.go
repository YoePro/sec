package formatter

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// TestCallableGuaranteeFormatting exercises parser-owned attachment, source
// order and literal/comment preservation for every MD-045 callable surface.
// Rules: rules/foundations/attributes.md — §§68(8–9),72(6),98(4);
// rules/tooling/formatter.md — §§16(14–17),25,29.
func TestCallableGuaranteeFormatting(t *testing.T) {
	cases := []struct{ name, source, want string }{
		{"named type", "@stackBound(bytes:1024) @noReentry type Calculator fn(int) int", "@stackBound(bytes: 1024)\n@noReentry\ntype Calculator fn(int) int"},
		{"effect type", "@noAlloc @noPanic @noBlock type Callback fn() void", "@noAlloc\n@noPanic\n@noBlock\ntype Callback fn() void"},
		{"measurements", "@stackBound(bytes:0x200,measurement:\"semantic\") @stackBound(bytes:1024) @noReentry fn F() void {}", "@stackBound(bytes: 0x200, measurement: \"semantic\")\n@stackBound(bytes: 1024)\n@noReentry\nfn F() void {\n}"},
		{"comments", "@noReentry // keep\n// contract\n@stackBound(bytes:64) type C fn() void", "@noReentry // keep\n// contract\n@stackBound(bytes: 64)\ntype C fn() void"},
		{"extern", "@noReentry @stackBound(bytes:64) extern \"C\" fn F() void", "@noReentry\n@stackBound(bytes: 64)\nextern \"C\" fn F() void"},
		{"interface", "interface I {\n@stackBound(bytes:64) @noReentry fn F() void\n}", "interface I {\n$@stackBound(bytes: 64)\n$@noReentry\n$fn F() void\n}"},
		{"method", "type S struct {}\n\nimpl S {\n@noReentry @stackBound(bytes:64) fn F() void {}\n}", "type S struct {}\n\nimpl S {\n$@noReentry\n$@stackBound(bytes: 64)\n$fn F() void {\n$}\n}"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, width := range []int{2, 4, 6} {
				options := Options{IndentationWidth: width}
				got := Format(Source{Text: "module main\n\n" + c.source + "\n"}, options)
				want := "module main\n\n" + strings.ReplaceAll(c.want, "$", strings.Repeat(" ", width)) + "\n"
				if got.Malformed || got.Text != want {
					t.Fatalf("width %d malformed=%v\ngot:\n%s\nwant:\n%s", width, got.Malformed, got.Text, want)
				}
				p := parser.New(lexer.New(got.Text))
				p.ParseProgram()
				if len(p.Errors()) != 0 {
					t.Fatal(p.Errors())
				}
				if twice := Format(Source{Text: got.Text}, options); twice.Text != got.Text {
					t.Fatalf("not idempotent:\n%s", twice.Text)
				}
			}
		})
	}
}

// TestInvalidCallableGuaranteeFormatting protects invalid inline attributes
// and unrelated target syntax rather than relocating them into valid syntax.
// Rules: rules/foundations/attributes.md — §68(8); rules/tooling/formatter.md — §25.
func TestInvalidCallableGuaranteeFormatting(t *testing.T) {
	for _, source := range []string{
		"type C @noReentry fn() void",
		"fn F(callback: @noReentry fn() void) void {}",
		"@noReentry type S struct {}",
	} {
		input := "module main\n\n" + source + "\n"
		got := Format(Source{Text: input}, Options{})
		if !got.Malformed || got.Text != input {
			t.Fatalf("invalid syntax changed:\n%s", got.Text)
		}
	}
}

// TestAdjacentCallableGuaranteeDeclarations keeps guarantees attached when
// neighboring type declarations participate in the ordinary alignment pass.
// Rules: rules/foundations/attributes.md — §98(4); rules/tooling/formatter.md — §§16,29.
func TestAdjacentCallableGuaranteeDeclarations(t *testing.T) {
	input := "module main\n\n@stackBound(bytes: 1024) @noReentry type Calculator fn(int) int\n@noAlloc @noPanic @noBlock type Callback fn() void\n"
	first := Format(Source{Text: input}, Options{})
	second := Format(Source{Text: first.Text}, Options{})
	if first.Malformed || second.Text != first.Text {
		t.Fatalf("unstable callable declarations:\n%s\nsecond:\n%s", first.Text, second.Text)
	}
	p := parser.New(lexer.New(first.Text))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 || len(program.Statements) != 3 {
		t.Fatalf("parse: %v", p.Errors())
	}
}
