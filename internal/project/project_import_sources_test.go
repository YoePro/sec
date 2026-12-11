package project

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestProjectImportSourcesLoadsWholeModuleDirectory pins that a directory
// module containing a file named like the module still resolves to all of
// its production siblings, and that a file module keeps precedence.
// Rules: rules/projects/modules.md — §§3,8–9; rules/tooling/testing.md — §25.
func TestProjectImportSourcesLoadsWholeModuleDirectory(t *testing.T) {
	root := t.TempDir()
	write := func(rel string) {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("module x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("inside/lexer/lexer.sec")
	write("inside/lexer/token.sec")
	write("inside/lexer/diagnostics.sec")
	write("inside/lexer/lexer_test.sec")
	write("single.sec")
	write("single/other.sec")

	got, ok := ProjectImportSources(root, "inside/lexer")
	want := []string{
		filepath.Join(root, "inside", "lexer", "diagnostics.sec"),
		filepath.Join(root, "inside", "lexer", "lexer.sec"),
		filepath.Join(root, "inside", "lexer", "token.sec"),
	}
	if !ok || !reflect.DeepEqual(got, want) {
		t.Fatalf("directory module = %v, %v; want %v", got, ok, want)
	}

	got, ok = ProjectImportSources(root, "single")
	if !ok || !reflect.DeepEqual(got, []string{filepath.Join(root, "single.sec")}) {
		t.Fatalf("file module = %v, %v; want single.sec only", got, ok)
	}

	if got, ok := ProjectImportSources(root, "missing"); ok || len(got) != 0 {
		t.Fatalf("missing module = %v, %v; want none", got, ok)
	}
}
