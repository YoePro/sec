package cst

import (
	"testing"
)

// Only lines with entries of a section are one level inside its label. The
// template, labels, stack and noreturn are not entries.
// Rules: rules/tooling/formatter.md — § 34.
func TestAsmSectionRoles(t *testing.T) {
	const source = "module main\nfn F(value: int64) void {\n    unsafe {\n        asm {\n            \"nop\"\n            inputs: rdi(value)\n            outputs:\n                rax(a: int64),\n                rcx\n            clobbers: flags, memory\n            stack: 16\n            noreturn\n        }\n        asm \"nop\"\n        if value == 1 { return }\n    }\n}\n"
	parsed := Parse(source, "main.sec")
	var entries []string
	commas := 0
	for _, element := range parsed.Document.Elements {
		if element.HasRole(AsmSectionEntry) {
			entries = append(entries, element.Token.Lexeme)
		}
		if element.HasRole(SingleLineComma) {
			commas++
		}
	}
	if len(entries) != 2 || entries[0] != "rax" || entries[1] != "rcx" || commas != 1 {
		t.Fatalf("entries %v, %d commas", entries, commas)
	}
}
