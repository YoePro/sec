package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
	"sec/internal/sema"
	"sec/internal/testsupport"
)

// P19-20: an Arena a function reaches through a `ref mut Arena` parameter
// lowers New, Alloc, Reset and the headroom observation (including a Reset
// guarded by it) with caller-supplied backing: the callee
// borrows the domain through the parameter's referent Place, starts its
// state chain at entry, never creates or ends the domain and carries no
// retained loan or provider; the caller's policy decides capacity at run
// time. A nested FromBuffer over an allocation of a parent Arena and a caller
// that passes its FromBuffer Arena on lower in the same module. Everything
// verifies in Semantic IR and in the real dialect on 32- and 64-bit plans.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 9-10, 87, 97, 106, 113-115.
func TestPackage19ParameterArenaLowering(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

fn Cell(arena: ref mut Arena) Result[int64, AllocationError] {
    let cell := try arena.New[int64]()
    *cell = 4
    return Ok(*cell)
}

fn Count(arena: ref mut Arena) Result[uint, AllocationError] {
    let many := try arena.Alloc[int64](4u)
    many[0] = 1
    return Ok(many.Len)
}

fn Wipe(arena: ref mut Arena) void {
    arena.Reset()
}

fn Guarded(arena: ref mut Arena) void {
    if arena.HasResetHeadroom {
        arena.Reset()
    }
}

fn Nested() Result[int64, AllocationError] {
    let mut buffer: byte[256]
    let mut parent := Arena.FromBuffer(ref mut buffer[..])
    let bytes := try parent.Alloc[byte](64u)
    let mut child := Arena.FromBuffer(ref mut bytes[..])
    let cell := try child.New[int64]()
    *cell = 3
    return Ok(*cell)
}

fn Caller() Result[int64, AllocationError] {
    let mut buffer: byte[128]
    let mut arena := Arena.FromBuffer(ref mut buffer[..])
    let value := try Cell(ref mut arena)
    Wipe(ref mut arena)
    return Ok(value)
}

fn main() int {
    return 0
}
`
	for _, arch := range []string{"armv7", "amd64"} {
		module, err := buildPackage19TargetSource(t, source, "linux", arch)
		if err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		if err := semantic.Verify(module); err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		callerSupplied := map[semantic.OpKind]int{}
		for _, function := range module.Functions {
			for _, block := range function.Blocks {
				for _, op := range block.Operations {
					if op.Arena != nil && op.Arena.BackingKind == sema.ArenaBackingCallerSupplied {
						if op.Arena.RetainedBorrow != 0 || op.Arena.ProviderPlan != "" || op.Arena.StateBefore != 1 || op.Backing.Relation != string(sema.BackingRelationBorrowed) {
							t.Fatalf("%s: caller-supplied facts: %+v %+v", arch, op.Arena, op.Backing)
						}
						callerSupplied[op.Kind]++
					}
				}
			}
		}
		if callerSupplied[semantic.OpArenaNew] != 1 || callerSupplied[semantic.OpArenaAlloc] != 1 || callerSupplied[semantic.OpArenaReset] != 2 || callerSupplied[semantic.OpArenaHasResetHeadroom] != 1 {
			t.Fatalf("%s: want caller-supplied New, Alloc, two Resets and one headroom observation, got %v:\n%s", arch, callerSupplied, semantic.Format(module))
		}
		definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		plan, _ := definition.ScalarPlan()
		output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
		if err != nil {
			t.Fatalf("%s: %v", arch, err)
		}
		text := string(output)
		if strings.Count(text, `backing_kind = "caller-supplied"`) != 5 || !strings.Contains(text, `"sec.place.deref"`) {
			t.Fatalf("%s: schema-15 caller-supplied operations:\n%s", arch, text)
		}
		verify := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-allocation-contexts", "--sec-verify-places", "--sec-verify-reference-guards",
			"--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
		verify.Stdin = bytes.NewReader(output)
		if result, err := verify.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s\n%s", arch, err, result, text)
		}
	}
}

// The Semantic IR verifier rejects caller-supplied facts that would claim a
// loan, a provider, an own growth policy, ownership of the domain or a
// creation, and a nested child whose parent dependency or whole-slice extent
// is lost or contradicted (P19-20).
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 50, 97, 106.
func TestPackage19ParameterArenaVerifierRejects(t *testing.T) {
	source := `module main

fn Wipe(arena: ref mut Arena) Result[int64, AllocationError] {
    let cell := try arena.New[int64]()
    *cell = 1
    arena.Reset()
    return Ok(0)
}

fn Nested() Result[int64, AllocationError] {
    let mut buffer: byte[256]
    let mut parent := Arena.FromBuffer(ref mut buffer[..])
    let bytes := try parent.Alloc[byte](64u)
    let mut child := Arena.FromBuffer(ref mut bytes[..])
    let cell := try child.New[int64]()
    *cell = 3
    return Ok(*cell)
}

fn main() int {
    return 0
}
`
	for name, mutate := range map[string]func(*semantic.Operation) bool{
		"retained loan": func(op *semantic.Operation) bool {
			if op.Kind != semantic.OpArenaNew || op.Arena.BackingKind != sema.ArenaBackingCallerSupplied {
				return false
			}
			op.Arena.RetainedBorrow = 7
			return true
		},
		"provider": func(op *semantic.Operation) bool {
			if op.Kind != semantic.OpArenaReset {
				return false
			}
			op.Arena.ProviderPlan = "sec.system-heap.v1"
			return true
		},
		"own growth": func(op *semantic.Operation) bool {
			if op.Kind != semantic.OpArenaReset {
				return false
			}
			op.Arena.GrowthKind = "fixed"
			return true
		},
		"owned relation": func(op *semantic.Operation) bool {
			if op.Kind != semantic.OpArenaNew || op.Arena.BackingKind != sema.ArenaBackingCallerSupplied {
				return false
			}
			op.Backing.Relation = string(sema.BackingRelationOwned)
			return true
		},
		"creation": func(op *semantic.Operation) bool {
			if op.Kind != semantic.OpArenaCreateBorrowed || op.Arena.Parent != nil {
				return false
			}
			op.Arena.BackingKind, op.Arena.GrowthKind = sema.ArenaBackingCallerSupplied, sema.ArenaBackingCallerSupplied
			return true
		},
		"lost parent": func(op *semantic.Operation) bool {
			if op.Kind != semantic.OpArenaCreateBorrowed || op.Arena.Parent == nil {
				return false
			}
			op.Arena.Parent = nil
			return true
		},
		"whole with range": func(op *semantic.Operation) bool {
			if op.Kind != semantic.OpArenaCreateBorrowed || op.Arena.Parent == nil {
				return false
			}
			op.Arena.Parent.DynamicRange = 9
			return true
		},
	} {
		module, err := buildPackage19TargetSource(t, source, "linux", "amd64")
		if err != nil {
			t.Fatal(err)
		}
		if err := semantic.Verify(module); err != nil {
			t.Fatalf("baseline: %v", err)
		}
		mutated := false
		for _, function := range module.Functions {
			for _, block := range function.Blocks {
				for index := range block.Operations {
					if !mutated && block.Operations[index].Arena != nil && mutate(&block.Operations[index]) {
						mutated = true
					}
				}
			}
		}
		if !mutated {
			t.Fatalf("%s: no operation to mutate", name)
		}
		if err := semantic.Verify(module); err == nil {
			t.Errorf("%s: mutated module verified", name)
		}
	}
}
