package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// TestPartialWrites runs the checked writes to parts of constrained values: a
// refused write keeps the old value and reaches its handler, and one without
// try traps.
// Rules: rules/types/contracts.md — §§ 17.1, 17.3, 17.4.
func TestPartialWrites(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	fixture := "../../testdata/build/native/partial_writes.sec"
	var exit *exec.ExitError
	if err := runNativeProgram(t, fixture); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("status = %v, want 42 (another status names the failing case)", err)
	}
	source, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	violating := filepath.Join(t.TempDir(), "violating.sec")
	if err := os.WriteFile(violating, []byte(strings.Replace(string(source), "Panics(9) != 9", "Panics(3) != 9", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runNativeProgram(t, violating); !errors.As(err, &exit) || exit.Exited() {
		t.Fatalf("a repeated value without try did not trap: %v", err)
	}
}
