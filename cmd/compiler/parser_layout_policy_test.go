package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Batch parsing and editor parsing admit the same ordinary-whitespace grammar.
// Rules: rules/foundations/lexical_structure.md §§3–4;
// rules/foundations/grammar.md §§17,32,48,101; rules/compiler/parser_recovery.md §76.
func TestParserLayoutCLIContinuations(t *testing.T) {
	for _, source := range []string{
		"module main\ntype Email string regex\n\"abc\"\n",
		"module main\ntype Money decimal\nscale\n2\n",
		"module main\nfn Make() fn() int { return\nfn() int { return 1 } }\n",
	} {
		file := filepath.Join(t.TempDir(), "main.sec")
		if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
		_, stderr, code := runCLIForDiagnostics(t, "parse", file, "--diagnostic-format", "json")
		if code != 0 {
			t.Fatal(source, code, stderr)
		}
	}
}
