package formatter

import (
	"strings"
	"testing"
)

// grammar.md § 19(1): no space between a modifier name and `(`, one space
// between successive modifiers and before `{`; a field's modifiers stay
// between its type and tag. The result is a fixed point.
func TestFormatStructLayoutModifierSpacing(t *testing.T) {
	input := "module main\n\ntype Message struct pack (1)   minAlign( 8 ){\n    kind: byte,\n    value: uint32   minAlign (8)  `json:\"value\"`,\n    checksum: uint16 byteOffset( 2 * 8 ),\n}\n"
	result := Format(Source{Text: input}, Options{})
	if result.Malformed {
		t.Fatalf("malformed:\n%s", result.Text)
	}
	for _, want := range []string{
		"type Message struct pack(1) minAlign(8) {\n",
		"    value:    uint32 minAlign(8) `json:\"value\"`,\n",
		"    checksum: uint16 byteOffset(2 * 8),\n",
	} {
		if !strings.Contains(result.Text, want) {
			t.Fatalf("missing %q in\n%s", want, result.Text)
		}
	}
	again := Format(Source{Text: result.Text}, Options{})
	if again.Text != result.Text {
		t.Fatalf("formatting is not idempotent:\n%s\n---\n%s", result.Text, again.Text)
	}
}
