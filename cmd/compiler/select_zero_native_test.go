package main

import (
	"os"
	"testing"
)

// TestSelectZeroRunsNatively verifies an immediate timeout through source,
// Sema, explicit verified IR, MLIR and the executed binary. It needs no timer
// provider and preserves return, branch scope, fallthrough and loop control.
// Rules: rules/concurrency/select.md — §§7,31–32,35,38,44,55–56;
// rules/compiler/compiler_pipeline.md — §§32–34.
func TestSelectZeroRunsNatively(t *testing.T) {
	runImmediateSelectNatively(t, `module main
@noBlock
fn Returning() int {
 select { after duration(0<selectstep>) => { return 7 } }
}
fn Scoped() int {
 let mut value := 0
 select { after 0<selecttick> => {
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
  select { after 0<selecttick> => {
   if count == 2 { continue }
   sum = sum + 1
  } }
  sum = sum + 10
 }
 return sum
}
fn Nested() int {
 select { after 0<selecttick> => {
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
`, "select.zero-timeout-commit", 4)
}

// selectDurationUnits supplies ordinary time/length unit metadata for select
// fixtures without relying on unit-name heuristics in the implementation.
// Rules: rules/concurrency/select.md — §30; rules/types/units.md — Unit metadata.
func selectDurationUnits(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../testdata/sema/select_duration/units.sec")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
