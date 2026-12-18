package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Recovery may supply independent diagnostics, but never authorizes emitting
// invalid callable/ownership facts through the compiler's ordinary IR boundary.
// Rules: rules/compiler/parser_recovery.md §§15,76.1–76.4,82.3.
func TestRecoveryAdmissionCLI(t *testing.T) {
	directory := t.TempDir()
	file := filepath.Join(directory, "main.sec")
	const source = "module main\nfn Broken(value:) int { return 1 }\nfn Work() int {\n let result := Broken(1)\n discard result\n return @\n let independent: int := false\n}\n"
	if err := os.WriteFile(file, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, command := range []string{"check", "emit-ir"} {
		artifact := filepath.Join(directory, "invalid.ir")
		args := []string{command, file, "--diagnostic-format=json"}
		if command == "emit-ir" {
			args = append(args, "-o", artifact)
		}
		_, output, code := runCLIForDiagnostics(t, args...)
		if code == 0 {
			t.Fatal("invalid source accepted")
		}
		for _, cascade := range []string{"unknown function", "undefined variable", "must return", "unreachable"} {
			if strings.Contains(output, cascade) {
				t.Fatalf("dependent diagnostic %q: %s", cascade, output)
			}
		}
		if _, err := os.Stat(artifact); !os.IsNotExist(err) {
			t.Fatal("invalid source emitted IR", err)
		}
	}
}
