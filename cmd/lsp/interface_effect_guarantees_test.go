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

// Hover shows the declared contract of a requirement at its declaration, its
// interface and a call through a view, and on the implementing method also what
// is proven beyond it; a program with an error claims no proof (MD053-T45).
//
// Rules:
//   - rules/declarations/interfaces.md — §§ 6–7 Amendment MD-053
//   - rules/tooling/lsp.md — § 13(4)
func TestInterfaceGuaranteeHoverSeparatesContractFromProof(t *testing.T) {
	const source = `module main

interface Counter {
    @noAlloc
    fn Value() int
    fn Plain() int
}

type Box struct {
    n: int
}

impl Box implements Counter {
    fn Value() int {
        return self.n
    }
    fn Plain() int {
        panic "no"
    }
}

fn read(counter: ref Counter) int {
    return counter.Value() + counter.Plain()
}

fn direct(box: ref Box) int {
    return box.Value()
}
`
	hoverAt := func(text, line, name string) string {
		t.Helper()
		start := strings.Index(text, line)
		if start < 0 {
			t.Fatalf("no line %q", line)
		}
		offset := start + strings.Index(line, name)
		number := strings.Count(text[:offset], "\n")
		column := offset - strings.LastIndex(text[:offset], "\n") - 1
		result, ok := hoverForSource("file:///interface_contracts.sec", text, position{Line: number, Character: column})
		if !ok {
			t.Fatalf("no hover on %q in %q", name, line)
		}
		return result.Contents.Value
	}
	const proven = "Proven for this implementation: `@noAlloc`, `@noPanic`, `@noBlock`"
	for _, test := range []struct {
		line, name string
		want, not  []string
	}{
		{"interface Counter {", "Counter", []string{"    @noAlloc\n    fn Value() int\n    fn Plain() int"}, []string{"Proven"}},
		{"    fn Value() int\n    fn Plain", "Value", []string{"Declared effect guarantees: `@noAlloc`."}, []string{"@noPanic", "Proven"}},
		{"    fn Plain() int\n}", "Plain", []string{"Declared effect guarantees: none."}, []string{"Proven"}},
		{"counter.Value() +", "Value", []string{"Declared effect guarantees: `@noAlloc`."}, []string{"@noPanic", "Proven"}},
		{"counter.Plain()", "Plain", []string{"Declared effect guarantees: none."}, []string{"Proven"}},
		{"    fn Value() int {", "Value", []string{"Implements `Counter.Value`, which declares `@noAlloc`.", proven}, nil},
		{"    fn Plain() int {", "Plain", []string{"Implements `Counter.Plain`, which declares no effect guarantees.", "`@noAlloc`"}, []string{"`@noPanic`"}},
		{"return box.Value()", "Value", []string{"which declares `@noAlloc`.", proven}, nil},
	} {
		got := hoverAt(source, test.line, test.name)
		for _, want := range test.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s in %q: missing %q in\n%s", test.name, test.line, want, got)
			}
		}
		for _, not := range test.not {
			if strings.Contains(got, not) {
				t.Errorf("%s in %q: unexpected %q in\n%s", test.name, test.line, not, got)
			}
		}
	}
	broken := strings.Replace(source, "return box.Value()", "return absent", 1)
	if got := hoverAt(broken, "    fn Value() int {", "Value"); strings.Contains(got, "Proven") || !strings.Contains(got, "which declares `@noAlloc`.") {
		t.Errorf("a program with an error claims a proof:\n%s", got)
	}
}
