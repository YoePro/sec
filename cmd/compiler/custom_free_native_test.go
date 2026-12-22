package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"sec/internal/testsupport"
)

// TestImportedCustomFreeRuns builds owners declared in another module: values
// made there, literals made here, a generic owner specialized here, and an
// entry module that names nothing of the other module but the type, so that
// only the destruction demands its `free`.
// Rules: rules/memory/destruction.md — §§ 7, 15; rules/compiler/linking.md —
// §§ 9, 15.
func TestImportedCustomFreeRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	const fixture = "../../testdata/build/native/imported_free"
	if err := runNativeProgram(t, filepath.Join(fixture, "main.sec")); err != nil {
		t.Fatalf("status = %v, want 0 (another status names the failing case)", err)
	}
	module, err := os.ReadFile(filepath.Join(fixture, "res", "res.sec"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "res"), 0o755); err != nil {
		t.Fatal(err)
	}
	entry := `module main

import "res"

fn Work(log: RawPtr[int]) void {
    let two := res.Handle { id: 2, log: log }
}

fn main() int {
    let mut log := 0
    unsafe {
        Work(log.Ptr)
    }
    return log - 2
}
`
	for path, text := range map[string]string{"res/res.sec": string(module), "main.sec": entry} {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := runNativeProgram(t, filepath.Join(dir, "main.sec")); err != nil {
		t.Fatalf("only the destruction names res: status = %v, want 0", err)
	}
}
