package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAsmScalarFloatsLSP uses the ordinary compiler analysis to accept scalar
// XMM operands and reject incompatible representations in the editor.
// Rules: rules/platform/inline_assembly.md §§18–24,26,28–31;
// rules/tooling/lsp.md — diagnostics.
func TestAsmScalarFloatsLSP(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".sec"), 0755); err != nil {
		t.Fatal(err)
	}
	manifest := "[variant.default]\nos = \"linux\"\narch = \"amd64\"\n\n[target.app]\nsource = \".\"\nvariants = [\"default\"]\n"
	if err := os.WriteFile(filepath.Join(root, ".sec", "sec.toml"), []byte(manifest), 0644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "main.sec")
	for _, tc := range []struct {
		file   string
		errors int
	}{
		{"asm_scalar_floats.sec", 0},
		{"asm_scalar_floats_invalid.sec", 7},
	} {
		source, err := os.ReadFile("../../testdata/platform/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, source, 0644); err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, diagnostic := range analyze(uriFromPath(path), string(source)) {
			if diagnostic.Severity != 1 {
				continue
			}
			count++
			if xmm16 := diagnostic.Code == "S1332" && strings.Contains(diagnostic.Message, "xmm16"); !xmm16 && (diagnostic.Code != "S1207" || !strings.Contains(diagnostic.Message, "float")) {
				t.Fatal(diagnostic)
			}
		}
		if count != tc.errors {
			t.Fatalf("%s: %d errors, want %d", tc.file, count, tc.errors)
		}
	}
}
