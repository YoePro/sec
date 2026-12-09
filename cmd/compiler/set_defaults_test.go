package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// MD137 T09-T12: source checking accepts the allocation-free default and empty
// literals. Set executable support retains its separate named lowering gate.
// Rules: rules/types/default_values.md — §31A; rules/compiler/compiler_pipeline.md — §§32–34.
func TestEmptySetDefaultsCLI(t *testing.T) {
	path := filepath.Join(t.TempDir(), "main.sec")
	const source = `module main
 type Holder struct { items: set[fn() void, 3], }
 @noAlloc
 @noPanic
 @noBlock
 fn Defaults() void {
   let mut dynamic: set[fn() void]
   discard dynamic
   let mut bounded: set[fn() void, 3]
   discard bounded
   let mut holder: Holder
   discard holder
   let omitted := Holder {}
   discard omitted
   let explicit := set[int] {}
   discard explicit
   let contextual: set[int] := {}
   discard contextual
 }
 `
	if err := os.WriteFile(path, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	if stdout, stderr, code := runCLIForDiagnostics(t, "check", path); code != 0 {
		t.Fatal(code, stdout, stderr)
	}
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", path, "-o", "-")
	if code != 4 || stdout != "" || !strings.Contains(stderr, "[unsupported-lowering]") || !strings.Contains(stderr, "set") {
		t.Fatal(code, stdout, stderr)
	}
}
