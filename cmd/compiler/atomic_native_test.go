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

// TestNativeAtomicObjects runs every atomic operation natively: on each kind
// of element, in locals, fields, array elements, references and statics.
// Rules: rules/concurrency/atomics.md — §§ 9, 11-13, 17, 20-23, 31-32, 47.
func TestNativeAtomicObjects(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for _, name := range []string{"operations", "elements", "statics"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var exit *exec.ExitError
			if err := runNativeProgram(t, "../../testdata/build/native/atomics/"+name+".sec"); !errors.As(err, &exit) || exit.ExitCode() != 42 {
				t.Fatalf("status = %v, want 42 (another status names the failing case)", err)
			}
		})
	}
}

// TestNativeAtomicsBetweenThreads runs the program on four system threads: no
// modification is lost, and an acquire that reads a release store sees the
// ordinary writes before it.
// Rules: rules/concurrency/atomics.md — §§ 16-17, 20, 32, 38, 47.
func TestNativeAtomicsBetweenThreads(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	source := "../../testdata/build/native/atomics/threads"
	text, stderr, code := runCLIForDiagnostics(t, "emit-llvm", source+".sec", "--target", "linux-amd64", "-o", "-")
	if code != 0 {
		t.Fatalf("emit-llvm: %d %s", code, stderr)
	}
	// The requested orders reach the code generator unchanged.
	for _, want := range []string{"atomicrmw add ptr @", "monotonic, align 8", "acq_rel monotonic, align 4", "atomicrmw xchg ptr @", "i8 1 acquire, align 1", "release, align 1"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	dir := t.TempDir()
	ir, program := filepath.Join(dir, "sec.ll"), filepath.Join(dir, "program")
	// The C side owns main.
	if err := os.WriteFile(ir, []byte(strings.ReplaceAll(text, "@main()", "@sec_entry()")), 0o600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command(clang, "-Wno-override-module", "-O2", ir, source+".c", "-lpthread", "-o", program).CombinedOutput(); err != nil {
		t.Skipf("this host does not build the linux-amd64 program: %v\n%s", err, output)
	}
	var exit *exec.ExitError
	if err := exec.Command(program).Run(); !errors.As(err, &exit) || exit.ExitCode() != 42 {
		t.Fatalf("status = %v, want 42 (another status names the counter that lost a modification)", err)
	}
}
