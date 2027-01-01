package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The editor shows the whole contract, follows a symbol alias to its
// declaration, and reports the same errors as the command line.
// Rules: rules/platform/inline_assembly.md — §§ 129–131, 158.2, 158.8.
func TestAsmSectionsLSP(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".sec"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := "[variant.default]\nos = \"linux\"\narch = \"amd64\"\n\n[target.app]\nsource = \".\"\nvariants = [\"default\"]\n"
	if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	uri := uriFromPath(filepath.Join(root, "main.sec"))
	const text = `module main

let mut Counter: int64 := 0

fn Bump() void { Counter = Counter + 1 }

fn F(value: int64) void {
    unsafe {
        @noAlloc
        asm {
            "call {bump}; movq {src}, {counter}(%rip)"
            inputs: reg(src: value), imm(eight: 4 + 4)
            symbols: bump(Bump), counter(Counter)
            clobbers: flags
            memory: readwrite(Counter.Ptr, 8)
            stack: 64
            noreturn
        }
    }
}
`
	for _, diagnostic := range analyze(uri, text) {
		if diagnostic.Severity == 1 {
			t.Errorf("unexpected %s: %s", diagnostic.Code, diagnostic.Message)
		}
	}
	hover, ok := hoverForSource(uri, text, offsetPosition(text, strings.Index(text, "asm {")+1))
	for _, want := range []string{"reg: int64 as src", "imm 8 as eight", "bump is fn Bump", "counter is static", "reads and writes 8 bytes at Counter.Ptr", "at most 64 bytes", "Trusted, not checked: @noAlloc", "calls bump, then never continues"} {
		if !ok || !strings.Contains(hover.Contents.Value, want) {
			t.Errorf("no %q in %s", want, hover.Contents.Value)
		}
	}
	// The attributes of an asm are those three, and no declaration attribute.
	prefix := strings.Index(text, "@noAlloc") + 1
	items, _ := attributeCompletionItems(strings.Replace(text, "@noAlloc", "@", 1), prefix)
	var names []string
	for _, item := range items {
		names = append(names, item.Label)
	}
	if strings.Join(names, " ") != "noAlloc noPanic noBlock" {
		t.Errorf("completes %v", names)
	}
	for use, declaration := range map[string]string{"bump(Bump": "fn Bump", "counter(Counter": "mut Counter"} {
		at := strings.Index(text, use) + strings.Index(use, "(") + 2
		want := offsetPosition(text, strings.Index(text, declaration)+strings.LastIndex(declaration, " ")+1)
		found := definitionsForSource(uri, text, offsetPosition(text, at))
		if len(found) != 1 || found[0].Range.Start != want {
			t.Errorf("%s goes to %v, want %v", use, found, want)
		}
	}
	invalid, err := os.ReadFile("../../testdata/platform/asm_sections_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for _, diagnostic := range analyze(uri, string(invalid)) {
		if strings.HasPrefix(diagnostic.Code, "S13") {
			codes = append(codes, diagnostic.Code)
		}
	}
	if strings.Join(codes, " ") != "S1342 S1335 S1335 S1343 S1343 S1343" {
		t.Errorf("editor reports %v", codes)
	}
}
