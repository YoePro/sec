package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
	"sec/internal/testsupport"
)

// P19-05 (P19 §§ 21-31, 143-145): safe typed allocation through schema-15
// Sec MLIR. New[T] and Alloc[T](count) of trivially destructible T carry
// layout, default and capacity plans and publish a mutable reference/slice
// candidate on the success edge only; repeated allocation keeps the epoch
// (prior allocations stay valid) and advances only the state version; a
// zero-element Alloc and a zero-sized T are valid allocations; the module
// passes the Arena, allocation-context, Place, reference and ownership
// verifiers. Non-trivial T is rejected in Sema (S1074,
// TestArenaTypedAllocationRequirementsUseDistinctDiagnostics).
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 21-31, 143-145.
func TestPackage19SafeTypedAllocation(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

type Empty struct {}

type Cell struct {
    value: int64,
}

fn Typed() Result[int64, AllocationError] {
    let mut buffer: byte[256]
    let mut arena := Arena.FromBuffer(ref mut buffer[..])
    let first := try arena.New[Cell]()
    let second := try arena.New[Cell]()
    let none := try arena.Alloc[int64](0u)
    let empty := try arena.New[Empty]()
    discard empty
    let many := try arena.Alloc[int64](4u)
    first.value = 1
    second.value = 2
    many[0] = 3
    if none.Len != 0u {
        return Ok(0)
    }
    return Ok(first.value + second.value + many[0])
}

fn main() int {
    return 0
}
`
	module, err := buildPackage19TargetSource(t, source, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	var allocations []semantic.Operation
	for _, function := range module.Functions {
		for _, block := range function.Blocks {
			for _, op := range block.Operations {
				if op.Kind == semantic.OpArenaNew || op.Kind == semantic.OpArenaAlloc {
					allocations = append(allocations, op)
				}
			}
		}
	}
	if len(allocations) != 5 {
		t.Fatalf("want five allocations, got %d:\n%s", len(allocations), semantic.Format(module))
	}
	epoch := allocations[0].Arena.EpochBefore
	for index, op := range allocations {
		f := op.Arena
		if f.EpochBefore != epoch || f.EpochAfter != epoch || f.StateAfter <= f.StateBefore || f.LayoutPlan == "" || f.DefaultPlan == "" || f.CapacityPlan == "" || !f.FailureAtomic {
			t.Fatalf("allocation %d must keep the epoch, advance the state and carry its plans: %+v", index, f)
		}
		if index > 0 && f.StateBefore != allocations[index-1].Arena.StateAfter {
			t.Fatalf("allocation %d does not continue the state chain", index)
		}
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, _ := definition.ScalarPlan()
	output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
	if err != nil {
		t.Fatal(err)
	}
	text := string(output)
	if strings.Count(text, `"sec.arena.new"`) != 3 || strings.Count(text, `"sec.arena.alloc"`) != 2 {
		t.Fatalf("schema-15 allocations:\n%s", text)
	}
	verify := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-allocation-contexts", "--sec-verify-places", "--sec-verify-reference-guards",
		"--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, text)
	}
}

// TestPackage19ImpossibleAllocationResult keeps the checked allocation and
// both Result arms when source deliberately handles exhaustion directly.
// Rules: rules/memory/arena.md §89(3)-(5); P19 §§83,113–114.
func TestPackage19ImpossibleAllocationResult(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source, err := os.ReadFile("../../../testdata/sema/arena_impossible_result.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		t.Run(arch, func(t *testing.T) {
			module, err := buildPackage19TargetSource(t, string(source), "linux", arch)
			if err != nil {
				t.Fatal(err)
			}
			definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{`"sec.arena.alloc"`, `"sec.result.is_err"`} {
				if !strings.Contains(string(output), want) {
					t.Fatalf("missing %s:\n%s", want, output)
				}
			}
			verify := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-allocation-contexts", "-", "-o", os.DevNull)
			verify.Stdin = bytes.NewReader(output)
			if result, err := verify.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, result)
			}
		})
	}
}
