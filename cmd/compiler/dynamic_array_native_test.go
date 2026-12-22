package main

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"sec/internal/testsupport"
)

const dynamicArrayFixtures = "../../testdata/build/native/dynamic-array/"

// TestDynamicArraysRun builds and runs owning dynamic arrays natively in the
// hosted allocation context: growth over 1000 appends, indexed reads, plain
// and compound writes, Clear, range append, RemoveAt, membership and SizeOf
// over scalar, text, decimal, enum, union, struct and named fixed-array
// elements; moves, conditional moves, owned parameters, returns in Result,
// Option and struct payloads and the end of loop-scoped owners; and the string
// arrays ToByteArray, ToCharArray and ToRuneArray with FromRuneArray and the
// text of char and rune arrays, whose input stays usable (the exit status
// names the failing case).
// Rules: rules/types/arrays.md; rules/memory/layout.md — § 21(7);
// rules/compiler/compiler_known_members.md — §§ 59-61, 63-67, 73;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 20-37, 54, 63-73.
func TestDynamicArraysRun(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	for _, fixture := range []string{"elements", "iteration", "owners", "text"} {
		t.Run(fixture, func(t *testing.T) {
			if err := runNativeProgram(t, dynamicArrayFixtures+fixture+".sec"); err != nil {
				t.Fatalf("status = %v, want 0 (another status names the failing case)", err)
			}
		})
	}
	// An index outside the initialized elements is the bounds panic endpoint.
	t.Run("outside", func(t *testing.T) {
		var exit *exec.ExitError
		if err := runNativeProgram(t, dynamicArrayFixtures+"outside.sec"); !errors.As(err, &exit) || exit.Exited() {
			t.Fatalf("an out-of-bounds element did not trap: %v", err)
		}
	})
}

// TestDynamicArrayRefusedAllocation limits the address space so the backing
// of a huge fill is refused: the failure is CollectionError.AllocationFailed
// and the partial array is destroyed, not a trap or a write past the backing.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 33, 63-67;
// rules/platform/target_profiles.md — § 41A(7).
func TestDynamicArrayRefusedAllocation(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil || runtime.GOOS != "linux" {
		t.Skip("needs clang and an address-space limit")
	}
	program := filepath.Join(t.TempDir(), "program")
	if _, stderr, code := runCLIForDiagnostics(t, "build", dynamicArrayFixtures+"refused.sec", "-o", program); code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Never run this program unlimited: && keeps it unstarted if the limit fails.
	err := exec.CommandContext(ctx, "sh", "-c", `ulimit -v 300000 && exec "$1"`, "sh", program).Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 33 {
		t.Fatalf("status = %v, want 33 (AllocationFailed)", err)
	}
}
