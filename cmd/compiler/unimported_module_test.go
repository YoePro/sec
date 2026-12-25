package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A module that only another module imports is reported as not imported, also
// when a parameter elsewhere, or in core, has the module's name.
// Rules: rules/projects/modules.md — §§ 5, 10, 12.
func TestCLIReportsModuleHiddenByUnrelatedName(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"low/low.sec":   "module low\n\nfn L() int {\n    return 1\n}\n",
		"high/high.sec": "module high\n\nimport \"low\"\n\nfn H() int {\n    return low.L()\n}\n",
		"main.sec":      "module main\n\nimport \"high\"\n\nfn Other(low: int) int {\n    return low\n}\n\nfn main() int {\n    return high.H() + low.L() + Other(1)\n}\n",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, stderr, code := runCLIForDiagnostics(t, "check", filepath.Join(dir, "main.sec"))
	if code == 0 || !strings.Contains(stderr, "S1313") {
		t.Fatalf("unimported module accepted (%d):\n%s", code, stderr)
	}
}
