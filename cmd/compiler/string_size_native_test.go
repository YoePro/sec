package main

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// P24-26: the type form string.SizeOf (and StringView.SizeOf) is the
// descriptor size from the canonical layout service, folded to a constant;
// value-form SizeOf stays the UTF-8 payload byte count and Len the scalar
// count. The program runs natively and checks all three.
// Rules: rules/memory/layout.md — §§ 20(3), 20(6), 20(9);
// rules/collections/collections.md — § 3.1 (MD-058).
func TestStringSizeObservationsBuildAndRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	source := "../../testdata/build/native/string_size_observations.sec"
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-ir", source)
	if code != 0 || !strings.Contains(stdout, "string.byte-len") || !strings.Contains(stdout, "string.rune-len") {
		t.Fatalf("emit-ir: %d %s\n%s", code, stderr, stdout)
	}
	program := filepath.Join(t.TempDir(), "string_size_observations")
	if _, stderr, code := runCLIForDiagnostics(t, "build", source, "-o", program); code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := exec.CommandContext(ctx, program).Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("status = %v, want 42 (another status names the failing check)", err)
	}
}
