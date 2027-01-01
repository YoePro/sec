package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The editor uses the project's target, whatever computer it runs on, and
// says that the instructions are still to be checked.
// Rules: rules/platform/inline_assembly.md — §§ 9, 129–131, 151.
func TestAsmContractLSP(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".sec"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "main.sec")
	uri := uriFromPath(path)
	const text = "module main\n\nfn main() int {\n    unsafe {\n        asm {\n            \"nop; ret\"\n            inputs: x1(int64(1i))\n            outputs: x0(result: int64)\n            clobbers: memory\n        }\n    }\n    return 0\n}\n"
	for _, test := range []struct {
		arch, source string
		codes        string
		hover        []string
	}{
		{"arm64", strings.Replace(strings.Replace(text, "; ret", "", 1), "x0(result: int64)", "x0", 1), "", []string{"Target: linux/arm64", "Dialect: GNU AArch64", "Contract: valid", "checked by the target's assembler", "x1: int64", "x0 (not used)", "any memory"}},
		{"arm64", strings.Replace(text, "x0(result: int64)", "x0", 1), "S1334", []string{"Contract: has errors"}},
		{"amd64", strings.Replace(strings.Replace(text, "; ret", "", 1), "x0(result: int64)", "x0", 1), "S1332 S1332", []string{"Contract: has errors"}},
	} {
		manifest := "[variant.default]\nos = \"linux\"\narch = \"" + test.arch + "\"\n\n[target.app]\nsource = \".\"\nvariants = [\"default\"]\n"
		if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(test.source), 0o644); err != nil {
			t.Fatal(err)
		}
		var codes []string
		for _, diagnostic := range analyze(uri, test.source) {
			if diagnostic.Severity == 1 {
				codes = append(codes, diagnostic.Code)
			}
		}
		if strings.Join(codes, " ") != test.codes {
			t.Errorf("%s: %v, want %s", test.arch, codes, test.codes)
		}
		hover, ok := hoverForSource(uri, test.source, offsetPosition(test.source, strings.Index(test.source, "asm")+1))
		for _, want := range test.hover {
			if !ok || !strings.Contains(hover.Contents.Value, want) {
				t.Errorf("%s: no %q in %q", test.arch, want, hover.Contents.Value)
			}
		}
	}
}
