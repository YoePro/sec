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

// TestAggregateMembership runs constrained structs, fixed arrays and unions
// with payloads: every way to build one and every write to a part accepts the
// listed values only, and a violation without try traps.
// Rules: rules/types/contracts.md — §§ 5(3)-(5), 12, 17.1, 17.4.
func TestAggregateMembership(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	fixture := "../../testdata/build/native/aggregate_membership.sec"
	var exit *exec.ExitError
	if err := runNativeProgram(t, fixture); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("status = %v, want 42 (another status names the failing case)", err)
	}
	source, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	violating := filepath.Join(t.TempDir(), "violating.sec")
	if err := os.WriteFile(violating, []byte(strings.Replace(string(source), "Panics(1) != 1", "Panics(5) != 1", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := runNativeProgram(t, violating); !errors.As(err, &exit) || exit.Exited() {
		t.Fatalf("a value outside the list without try did not trap: %v", err)
	}
}
