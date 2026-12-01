package formatter

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
)

// MD-053: attributed interface method requirements keep every guarantee on
// its own line before the requirement it annotates; the formatter neither
// adds, removes nor moves a guarantee, and a second pass is stable (MD053-T44).
// Rules: rules/declarations/interfaces.md — § 2 Amendment MD-053;
// rules/foundations/grammar.md — § 27(7); rules/tooling/formatter.md — § 16.
func TestInterfaceMethodEffectGuaranteeFormatting(t *testing.T) {
	source := "module main\n\ninterface Counter {\n  @noAlloc   @noPanic\n    @noBlock\n fn Value() int\n\n        @noAlloc\n  mut fn Reset() void\n    @noBlock\n  static fn Create() Self\n}\n"
	for _, width := range []int{2, 4, 6} {
		indent := strings.Repeat(" ", width)
		options := Options{IndentationWidth: width}
		got := Format(Source{Text: source}, options).Text
		p := parser.New(lexer.New(got))
		program := p.ParseProgram()
		if len(p.Errors()) != 0 {
			t.Fatalf("parse: %v\n%s", p.Errors(), got)
		}
		want := "interface Counter {\n" +
			indent + "@noAlloc\n" + indent + "@noPanic\n" + indent + "@noBlock\n" + indent + "fn Value() int\n\n" +
			indent + "@noAlloc\n" + indent + "mut fn Reset() void\n" +
			indent + "@noBlock\n" + indent + "static fn Create() Self\n}\n"
		if !strings.Contains(got, want) {
			t.Fatalf("width %d: missing\n%s\nin\n%s", width, want, got)
		}
		if count := strings.Count(got, "@no"); count != 5 {
			t.Fatalf("width %d: %d guarantees after formatting, want 5\n%s", width, count, got)
		}
		if len(program.Statements) != 2 {
			t.Fatalf("width %d: statements = %d", width, len(program.Statements))
		}
		if twice := Format(Source{Text: got}, options).Text; twice != got {
			t.Fatalf("not idempotent\n%s\n%s", got, twice)
		}
	}
}
