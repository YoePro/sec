package testsupport

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSourceMatrixNamesAgreeWithTheirErrors checks that a program cannot be
// counted as rejected without saying why, or as valid while naming an error.
// Rules: rules/compiler/compiler_testing.md — §§ 33, 64.
func TestSourceMatrixNamesAgreeWithTheirErrors(t *testing.T) {
	for _, test := range []struct {
		name, source string
		ok           bool
	}{
		{"a_valid.sec", "module main\n", true},
		{"a_invalid.sec", "// want: no value\nmodule main\n", true},
		{"a_invalid.sec", "module main\n", false},
		{"a_valid.sec", "// want: no value\n", false},
		{"a.sec", "module main\n", false},
	} {
		directory := t.TempDir()
		if err := os.WriteFile(filepath.Join(directory, test.name), []byte(test.source), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadSourceMatrix(directory); (err == nil) != test.ok {
			t.Errorf("%s %q: %v", test.name, test.source, err)
		}
	}
	if _, err := LoadSourceMatrix(t.TempDir()); err == nil {
		t.Error("an empty matrix was accepted")
	}
}
