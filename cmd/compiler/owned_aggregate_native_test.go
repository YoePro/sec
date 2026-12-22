package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// allocationCounter counts the process's malloc and free calls between load
// and exit, so an owner released twice or never leaves a nonzero balance.
const allocationCounter = `#define _GNU_SOURCE
#include <dlfcn.h>
#include <stdio.h>
#include <stdlib.h>
static int live, total, on;
void *malloc(size_t n) {
  static void *(*real)(size_t);
  if (!real) real = dlsym(RTLD_NEXT, "malloc");
  void *p = real(n);
  if (p && on) { live++; total++; }
  return p;
}
void free(void *p) {
  static void (*real)(void *);
  if (!real) real = dlsym(RTLD_NEXT, "free");
  if (p && on) live--;
  real(p);
}
__attribute__((constructor)) static void start(void) { on = 1; }
__attribute__((destructor)) static void stop(void) {
  on = 0;
  dprintf(2, "live=%d allocated=%d\n", live, total != 0);
}
`

// TestOwnedAggregatesRunAndReleaseOnce builds and runs aggregates that own
// Arenas and arrays: struct, union, Result and Option payloads, fixed and
// owning array elements, partial and conditional moves, replacement, discard,
// loop exits and reads and writes below an owning array's element. The exit
// status names a wrong value; the allocation balance at exit shows that every
// backing was returned exactly once on the paths taken.
// Rules: rules/memory/destruction.md — §§ 6-13, 16-17; rules/memory/arena.md —
// §§ 43-46; rules/mlir/packages/sec-mlir-dialect_package17.md — §§ 19-27, 38-44;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§ 28-31, 95.
func TestOwnedAggregatesRunAndReleaseOnce(t *testing.T) {
	testsupport.RequireSecMLIROptPath(t)
	clang, err := exec.LookPath("clang")
	if err != nil {
		t.Skip("clang unavailable")
	}
	fixtures, err := filepath.Glob("../../testdata/build/native/owned-aggregate/*.sec")
	if err != nil || len(fixtures) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	counter := ""
	if runtime.GOOS == "linux" {
		dir := t.TempDir()
		source := filepath.Join(dir, "count.c")
		if err := os.WriteFile(source, []byte(allocationCounter), 0o644); err != nil {
			t.Fatal(err)
		}
		counter = filepath.Join(dir, "count.so")
		if out, err := exec.Command(clang, "-shared", "-fPIC", "-o", counter, source).CombinedOutput(); err != nil {
			t.Fatalf("allocation counter: %v\n%s", err, out)
		}
	}
	for _, fixture := range fixtures {
		t.Run(strings.TrimSuffix(filepath.Base(fixture), ".sec"), func(t *testing.T) {
			program := filepath.Join(t.TempDir(), "program")
			if _, stderr, code := runCLIForDiagnostics(t, "build", fixture, "-o", program); code != 0 {
				t.Fatalf("build: %d\n%s", code, stderr)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			run := exec.CommandContext(ctx, program)
			if counter != "" {
				run.Env = append(os.Environ(), "LD_PRELOAD="+counter)
			}
			out, err := run.CombinedOutput()
			if err != nil {
				t.Fatalf("status = %v, want 0 (another status names the failing case)\n%s", err, out)
			}
			if counter != "" && !strings.Contains(string(out), "live=0 allocated=1") {
				t.Fatalf("allocations are not balanced: %s", out)
			}
		})
	}
}
