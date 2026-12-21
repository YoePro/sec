package main

import (
	"strings"
	"testing"
)

// MD-053: inside an interface body `@` before a method requirement offers
// only the verified effect guarantees with @stackBound and @noReentry, and hover on a written guarantee
// presents it as the requirement's conformance contract rather than a
// verified body (MD053-T45).
//
// Rules:
//   - rules/foundations/attributes.md — § 68(7), (9), "LSP completion", "LSP behavior"
//   - rules/declarations/interfaces.md — §§ 2, 6 Amendment MD-053
func TestInterfaceMethodEffectGuaranteeTooling(t *testing.T) {
	for source, want := range map[string]string{
		"module main\n\ninterface Counter {\n    @|\n    fn Value() int\n}\n":          "noAlloc,noPanic,noBlock,stackBound,noReentry",
		"module main\n\ninterface Counter {\n    @|\n    mut fn Reset() void\n}\n":     "noAlloc,noPanic,noBlock,stackBound,noReentry",
		"module main\n\ninterface Counter {\n    @|\n    static fn Create() Self\n}\n": "noAlloc,noPanic,noBlock,stackBound,noReentry",
		"module main\n\nimpl Reader {\n    @|\n    fn Read() void {}\n}\n":             "target,when,interrupt,isr,interruptSafe,noAlloc,noPanic,noBlock,stackBound,noReentry",
	} {
		offset := strings.Index(source, "|")
		text := source[:offset] + source[offset+1:]
		items, ok := attributeCompletionItems(text, offset)
		if !ok {
			t.Fatalf("%q is not an attribute completion site", source)
		}
		if got := completionLabels(items); got != want {
			t.Errorf("%q completions = %s, want %s", source, got, want)
		}
	}

	text := "module main\n\ninterface Counter {\n    @noAlloc\n    @noPanic\n    fn Value() int\n}\n"
	result, ok := hoverForSource("file:///interface_effects.sec", text, position{Line: 3, Character: 6})
	if !ok {
		t.Fatal("no hover on an interface method guarantee")
	}
	for _, want := range []string{"**@noAlloc**", "Allowed on: a function, method or interface method requirement", "Status: interface requirement contract", "Effective guarantees: `noAlloc` (written), `noPanic` (written)"} {
		if !strings.Contains(result.Contents.Value, want) {
			t.Errorf("hover is missing %q:\n%s", want, result.Contents.Value)
		}
	}
}
