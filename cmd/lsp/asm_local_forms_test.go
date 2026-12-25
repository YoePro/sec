package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAsmLocalFormsLSP shares the compiler's ordinary fallthrough and unsafe
// rules for output-free asm in a project-selected target configuration.
// Rules: rules/platform/inline_assembly.md §§11–12,30,42,64–66;
// rules/tooling/lsp.md — diagnostics.
func TestAsmLocalFormsLSP(t *testing.T) {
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
		file string
		want []string
	}{
		{"asm_local_forms.sec", nil},
		{"asm_local_forms_invalid.sec", []string{"asm is only allowed inside unsafe", "function MissingReturn must return int32"}},
	} {
		source, err := os.ReadFile("../../testdata/platform/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, source, 0644); err != nil {
			t.Fatal(err)
		}
		var messages []string
		for _, diagnostic := range analyze(uriFromPath(path), string(source)) {
			if diagnostic.Severity == 1 {
				messages = append(messages, diagnostic.Message)
			}
		}
		if len(messages) != len(tc.want) {
			t.Fatalf("%s: %v", tc.file, messages)
		}
		for i, want := range tc.want {
			if !strings.Contains(messages[i], want) {
				t.Fatalf("want %s, got %v", want, messages)
			}
		}
	}
}
