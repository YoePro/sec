package main

import (
	"strings"
	"testing"

	"sec/internal/testsupport"
)

// `atomic.Fence(order)` resolves in the core atomic namespace, requires one
// explicit compile-time MemoryOrder (no default), accepts Acquire, Release,
// AcqRel and SeqCst and rejects Relaxed with the canonical diagnostic; a
// local value named `atomic` keeps ordinary method lookup.
//
// Rules:
//   - rules/concurrency/atomics.md — §§ 3(3), 24, 25(5), 26, 45(9), 48
func TestAtomicFenceSurface(t *testing.T) {
	for _, file := range []string{"atomic_fence_valid.sec", "atomic_fence_shadowed_valid.sec"} {
		if _, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/"+file); code != 0 {
			t.Fatalf("%s: %d %s", file, code, stderr)
		}
	}
	_, stderr, code := runCLIForDiagnostics(t, "check", "../../testdata/sema/atomic_fence_invalid.sec")
	if code == 0 {
		t.Fatal("invalid fences accepted")
	}
	for _, want := range []string{
		"S1171]: MemoryOrder.Relaxed is not valid for atomic.Fence; allowed orders: Acquire, Release, AcqRel, SeqCst",
		"S1171]: atomic.Fence requires exactly one MemoryOrder argument, got 0",
		"S1170]: atomic.Fence order argument order cannot be evaluated at compile time",
		"S1171]: atomic.Fence order must be MemoryOrder, got int",
	} {
		if !strings.Contains(stderr, want) {
			t.Errorf("missing %q in:\n%s", want, stderr)
		}
	}
	if strings.Contains(stderr, "undefined variable atomic") || strings.Contains(stderr, "unknown function or type atomic.Fence") {
		t.Errorf("atomic.Fence was not resolved:\n%s", stderr)
	}
}

// The fence keeps its order from Semantic IR through Sec MLIR to LLVM. On a
// target whose atomic facts are not verified, emission fails closed with no
// output, as a missing proof and not as a source error (MD-095).
// Rules: rules/concurrency/atomics.md — §§ 37A(12), 40(2), 47(9).
func TestAtomicFenceEmitRoutes(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	file := "../../testdata/sema/atomic_fence_lowering_valid.sec"
	for command, want := range map[string]string{"emit-ir": "atomic.fence order=Release", "emit-sec-mlir": `"sec.atomic.fence"() {order = "Release"}`, "emit-llvm": "fence release"} {
		args := []string{command, file, "--target", "linux-amd64"}
		if command == "emit-llvm" {
			args = append(args, "-o", "-")
		}
		stdout, stderr, code := runCLIForDiagnostics(t, args...)
		if code != 0 || !strings.Contains(stdout, want) {
			t.Errorf("%s: %d %s %s", command, code, stdout, stderr)
		}
	}
	stdout, stderr, code := runCLIForDiagnostics(t, "emit-sec-mlir", file, "--target", "linux-armv6")
	if code == 0 || stdout != "" || !strings.Contains(stderr, "[S1265]") || !strings.Contains(stderr, "insufficient atomic capability evidence") || !strings.Contains(stderr, "atomic.Fence in main::Publish() cannot be verified for Ordinary") {
		t.Fatalf("unverified target: %d %q %s", code, stdout, stderr)
	}
}
