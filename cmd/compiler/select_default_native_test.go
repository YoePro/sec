package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sec/internal/testsupport"
)

// TestSelectDefaultRunsNatively exercises the sole-default form through the
// single source-to-native track: exactly one body, nested selections, return,
// loop continue and branch-scoped locals. No waiting select is enabled.
// Rules: rules/concurrency/select.md — §§33,35,38,44,55–56;
// rules/compiler/compiler_pipeline.md — §§32–34;
// rules/memory/destruction.md — §13.
func TestSelectDefaultRunsNatively(t *testing.T) {
	source := `module main
@noBlock
fn Returning() int {
 select { default => { return 7 } }
}
fn Scoped() int {
 let mut value := 0
 select { default => {
  let branchValue := 10
  value = value + 1 + branchValue
 } }
 return value
}
fn Looping() int {
 let mut count := 0
 let mut sum := 0
 while count < 3 {
  count = count + 1
  select { default => {
   if count == 2 { continue }
   sum = sum + 1
  } }
  sum = sum + 10
 }
 return sum
}
fn Nested() int {
 select { default => {
  select { default => { return 9 } }
 } }
}
fn main() int {
 if Returning() != 7 { return 1 }
 if Scoped() != 11 { return 2 }
 if Looping() != 22 { return 3 }
 if Nested() != 9 { return 4 }
 return 0
}
`
	runImmediateSelectNatively(t, source, "select.default-commit", 5)
}

// runImmediateSelectNatively checks emitted IR and executes a binary built on
// the canonical track, with no alternate runtime or synthetic select protocol.
// Rules: rules/compiler/compiler_pipeline.md — §§32–34;
// rules/concurrency/select.md — §§31,33,55–56.
func runImmediateSelectNatively(t *testing.T, source, marker string, count int) {
	t.Helper()
	testsupport.RequireSecMLIROptPath(t)
	if _, err := exec.LookPath("clang"); err != nil {
		t.Skip("clang unavailable")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "select.sec")

	if err := os.WriteFile(file, []byte(source+"\n"+selectDurationUnits(t)), 0600); err != nil {
		t.Fatal(err)
	}
	ir, stderr, code := runCLIForDiagnostics(t, "emit-ir", file, "-o", "-")
	if code != 0 || strings.Count(ir, marker) != count {
		t.Fatalf("emit-ir: %d %s\n%s", code, stderr, ir)
	}
	program := filepath.Join(dir, "select")
	if _, stderr, code := runCLIForDiagnostics(t, "build", file, "-o", program); code != 0 {
		t.Fatalf("build: %d %s", code, stderr)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, program).CombinedOutput(); err != nil {
		t.Fatalf("native default select: %v\n%s", err, output)
	}
}
