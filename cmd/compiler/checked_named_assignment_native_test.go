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

// P22-19: `try target = Percent(raw)` into a local, a field and a constant
// element runs natively through the ConversionError channel, intrinsic
// OutOfRange and contract violations alike, with propagation and local
// handlers, and a failed check leaves the destination unchanged; the
// Semantic IR marks each validated construction with its try commit plan.
// The native track does not lower references yet, so the referent form is
// checked through Semantic IR: its store follows the commit.
// Rules: rules/mlir/packages/sec-mlir-dialect_package22.md — § 20;
// rules/types/contracts.md — §§ 12(2), 13; rules/errors/errorhandling.md — § 23.
func TestCheckedNamedAssignmentRuns(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	source := "../../testdata/build/native/checked_named_assignment.sec"
	text, stderr, code := runCLIForDiagnostics(t, "emit-ir", source, "-o", "-")
	if code != 0 {
		t.Fatalf("emit-semantic-ir: %d %s", code, stderr)
	}
	if got := strings.Count(text, "{commit=try:copy:!"); got != 4 {
		t.Fatalf("try commit plans = %d, want 4:\n%s", got, text)
	}
	referent := filepath.Join(t.TempDir(), "referent.sec")
	if err := os.WriteFile(referent, []byte(`module main

type Percent int8 range 0..100

fn Store(raw: int, r: ref mut Percent) Result[void, ConversionError] {
    try *r = Percent(raw)
    return Ok()
}

fn main() int {
    return 0
}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	ir, stderr, code := runCLIForDiagnostics(t, "emit-ir", referent, "-o", "-")
	if code != 0 || !strings.Contains(ir, "{commit=try:copy:!") {
		t.Fatalf("referent emit-ir: %d %s\n%s", code, stderr, ir)
	}
	commit := strings.Index(ir, "{commit=try:copy:!")
	if write := strings.LastIndex(ir, "place.write"); write < commit {
		t.Fatalf("referent store must follow the commit:\n%s", ir)
	}
	var exit *exec.ExitError
	if err := runNativeProgram(t, source); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("status = %v, want 42 (another status names the failing case)", err)
	}
}
