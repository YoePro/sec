package sema

import (
	"strings"
	"testing"

	"sec/internal/platform/assembly"
)

// A place in the text for the assembler is found again in the source, also
// after an alias of another length. Another template does not match.
// Rules: rules/platform/inline_assembly.md — §§ 127, 158.7.
func TestAsmSourceOffset(t *testing.T) {
	contract := assembly.Contract{Aliases: map[string]assembly.Alias{"src": {}, "count": {}, "cell": {}}}
	const source = "movq {cell}, {src}; addq {count}, {src}\nfrob {src}{k1}"
	const text = "movq (\x00), \x00; addq $12345, \x00\nfrob \x00{k1}"
	for _, word := range []string{"movq", "addq", "frob", "{k1}"} {
		if at, same := asmSourceOffset(source, contract, text, strings.Index(text, word)); !same || at != strings.Index(source, word) {
			t.Errorf("%s: %d %v, want %d", word, at, same, strings.Index(source, word))
		}
	}
	if at, _ := asmSourceOffset(source, contract, text, strings.Index(text, "345")); at != strings.Index(source, "{count}") {
		t.Errorf("inside an alias: %d", at)
	}
	if _, same := asmSourceOffset(source, contract, strings.Replace(text, "frob", "frop", 1), 0); same {
		t.Error("another template matches")
	}
}
