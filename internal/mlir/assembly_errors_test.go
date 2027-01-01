package mlir

import (
	"strings"
	"testing"
)

// A column of the assembler is a place in the template also on the first line,
// after labels that got a number and after operands that got a register.
// Rules: rules/platform/inline_assembly.md — §§ 127, 158.7.
func TestAssemblyTemplateOffset(t *testing.T) {
	const operand = AssemblyOperand
	for _, test := range []struct{ template, shown, word string }{
		{"nop; frob", "        nop; frob", "frob"},
		{"\tnop; frob", "                nop; frob", "frob"},
		{"nop\n  frob", "  frob", "frob"},
		{"nop\njmp .Lx; .Lx: frob", "jmp .Lx12; .Lx12: frob", "frob"},
		{"movq " + operand + ", " + operand + "; frob " + operand, "        movq %r10, %rax; frob %rax", "frob"},
		{"nop\nmovq (" + operand + "), %rax; frob", "movq (%r10), %rax; frob", "frob"},
	} {
		line := strings.Count(test.template, "\n") + 1
		column := strings.Index(test.shown, test.word) + 1
		if line == 1 {
			column -= 7 * (1 + strings.Count(test.template, "\t")) // a shown tab is one column
		}
		if got, want := templateOffset(test.template, test.shown, line, column), strings.Index(test.template, test.word); got != want {
			t.Errorf("%q: %d, want %d", test.template, got, want)
		}
	}
}
