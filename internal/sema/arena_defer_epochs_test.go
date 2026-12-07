package sema

import (
	"strings"
	"testing"
)

// A defer body runs at cleanup time, so Arena operations in it start from a
// symbolic cleanup-time epoch: a Reset in a defer and a later Reset in the
// function body never claim the same epoch transition, while a reference the
// defer captured stays current in the body until the body itself advances the
// domain. Deferred uses still block later Resets, including a Reset in a
// later-registered defer, and a read after the body's own Reset is stale.
// Rules: rules/control-flow/defer.md — §§ 9–11, 24; rules/memory/arena.md — §§ 38, 44;
// rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 139–140.
func TestArenaDeferBodyEpochs(t *testing.T) {
	const prefix = "module main\n\nfn F() Result[void, AllocationError] {\n    let mut buffer: byte[64]\n    let mut arena := Arena.FromBuffer(ref mut buffer[..])\n    let x := try arena.Alloc[int32](1u)\n"
	const suffix = "    return Ok()\n}\n"
	for name, tc := range map[string]struct {
		body, want string
	}{
		"read then reset in defer":    {"    defer {\n        let v := x[0]\n        discard v\n        arena.Reset()\n    }\n", ""},
		"body reset after defer read": {"    defer {\n        let v := x[0]\n        discard v\n    }\n    arena.Reset()\n", "while dependency x remains live"},
		"stale read in defer":         {"    defer {\n        arena.Reset()\n        let v := x[0]\n        discard v\n    }\n", "cannot use x after arena arena was reset"},
		"later defer resets":          {"    defer {\n        let v := x[0]\n        discard v\n    }\n    defer {\n        arena.Reset()\n    }\n", "while dependency x remains live"},
	} {
		t.Run(name, func(t *testing.T) {
			_, errs := analyzeSourceWithAnalyzerRaw(t, prefix+tc.body+suffix)
			if tc.want == "" {
				if len(errs) != 0 {
					t.Fatal(errs)
				}
				return
			}
			for _, err := range errs {
				if strings.Contains(err.Message, tc.want) {
					return
				}
			}
			t.Fatalf("want %q, got %v", tc.want, errs)
		})
	}

	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, "module main\n\nfn F() void {\n    let mut buffer: byte[64]\n    let mut arena := Arena.FromBuffer(ref mut buffer[..])\n    defer {\n        arena.Reset()\n    }\n    arena.Reset()\n}\n")
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	type transition struct{ before, after EpochDependencyID }
	seen := map[transition]int{}
	resets := 0
	for _, plan := range analyzer.arenaOperationPlans {
		if plan.Operation == ArenaOperationReset {
			resets++
			seen[transition{plan.EpochBefore, plan.EpochAfter}]++
		}
	}
	if resets != 2 || len(seen) != 2 {
		t.Fatalf("the deferred and the body Reset must claim distinct epoch transitions: %d Resets, %v", resets, seen)
	}
}
