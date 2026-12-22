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

// P19 § 140: a defer that reads an Arena allocation captures the slice
// holder's Place and reads it when the body runs, validating the view's
// epoch at that use (a Reset in between fails the read instead of reusing
// stale storage). The defer registers after the Arena's own cleanup, so the
// dependent use runs before the Arena is destroyed. Semantic IR and the real
// dialect verify the module.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 139, 140;
// rules/control-flow/defer.md — §§ 9–11; rules/memory/arena.md — § 31.
func TestPackage19DeferReadsArenaAllocation(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

fn F() Result[int32, AllocationError] {
    let mut buffer: byte[64]
    let mut arena := Arena.FromBuffer(ref mut buffer[..])
    let values := try arena.Alloc[int32](2u)
    defer {
        let first := values[0]
        discard first
    }
    return Ok(values[1])
}

fn main() int {
    return 0
}
`
	module, err := buildPackage19TargetSource(t, source, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if err := semantic.Verify(module); err != nil {
		t.Fatal(err)
	}
	var arenaOrdinal, deferOrdinal uint32
	var region *semantic.Region
	for _, block := range module.Functions[0].Blocks {
		for _, op := range block.Operations {
			switch op.Kind {
			case semantic.OpCleanupTrackOwned:
				arenaOrdinal = op.Cleanup.Ordinal
			case semantic.OpCleanupDeferRegister:
				deferOrdinal, region = op.Cleanup.Ordinal, op.Region
			}
		}
	}
	if region == nil || arenaOrdinal == 0 || deferOrdinal <= arenaOrdinal {
		t.Fatalf("defer must register after the Arena cleanup (arena %d, defer %d):\n%s", arenaOrdinal, deferOrdinal, semantic.Format(module))
	}
	validated := false
	for _, block := range region.Blocks {
		for _, op := range block.Operations {
			if op.Kind == semantic.OpReferenceIsValid && op.Reference != nil && op.Reference.Validity == semantic.ReferenceDynamicEpoch {
				validated = true
			}
		}
	}
	if !validated {
		t.Fatalf("the defer body does not validate the Arena view when it runs:\n%s", semantic.Format(module))
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, _ := definition.ScalarPlan()
	output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
	if err != nil {
		t.Fatal(err)
	}
	verify := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-places", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, output)
	}
}

// P19-21a: Reset and New/Alloc inside a defer reach the Arena owner through
// the writable capture Place. The region's state-version chain starts at a
// fresh cleanup-time version and its epochs at Sema's cleanup-time epoch, so
// the deferred Reset and a later Reset of the function body share neither a
// state version nor an epoch transition. A Release in a defer consumes the
// owner and cancels its automatic destruction (P19-21a-release).
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§ 121, 139–140;
// rules/control-flow/defer.md — §§ 9–11, 24–25.
func TestPackage19ArenaOperationsInsideDefer(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

fn F() void {
    let mut buffer: byte[64]
    let mut arena := Arena.FromBuffer(ref mut buffer[..])
    defer {
        let scratch := arena.Alloc[int32](2u)
        discard scratch
        arena.Reset()
    }
    arena.Reset()
}

fn main() int {
    return 0
}
`
	module, err := buildPackage19TargetSource(t, source, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if err := semantic.Verify(module); err != nil {
		t.Fatal(err)
	}
	type facts struct{ stateBefore, stateAfter, epochBefore, epochAfter uint32 }
	var body, deferred []facts
	var region *semantic.Region
	for _, block := range module.Functions[0].Blocks {
		for _, op := range block.Operations {
			if op.Kind == semantic.OpArenaReset {
				body = append(body, facts{op.Arena.StateBefore, op.Arena.StateAfter, op.Arena.EpochBefore, op.Arena.EpochAfter})
			}
			if op.Kind == semantic.OpCleanupDeferRegister {
				region = op.Region
			}
		}
	}
	allocations := 0
	for _, block := range region.Blocks {
		for _, op := range block.Operations {
			switch op.Kind {
			case semantic.OpArenaAlloc:
				allocations++
			case semantic.OpArenaReset:
				deferred = append(deferred, facts{op.Arena.StateBefore, op.Arena.StateAfter, op.Arena.EpochBefore, op.Arena.EpochAfter})
			}
		}
	}
	if len(body) != 1 || len(deferred) != 1 || allocations != 1 {
		t.Fatalf("want one body Reset, one deferred Alloc and Reset:\n%s", semantic.Format(module))
	}
	b, d := body[0], deferred[0]
	if b.stateAfter == d.stateAfter || b.stateBefore == d.stateBefore || b.epochBefore == d.epochBefore || b.epochAfter == d.epochAfter {
		t.Fatalf("deferred Reset %+v shares state or epoch with the body Reset %+v", d, b)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, _ := definition.ScalarPlan()
	output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
	if err != nil {
		t.Fatal(err)
	}
	verify := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-places", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, output)
	}

	// P19-21a-release: a deferred Release consumes the captured owner and
	// cancels its automatic DestroyArena, which runs after the defer.
	release := "module main\n\nfn F() void {\n    let mut buffer: byte[64]\n    let mut arena := Arena.FromBuffer(ref mut buffer[..])\n    defer {\n        arena.Release()\n    }\n    arena.Reset()\n}\n\nfn main() int {\n    return 0\n}\n"
	module, err = buildPackage19TargetSource(t, release, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if err := semantic.Verify(module); err != nil {
		t.Fatal(err)
	}
	var arenaAction uint32
	var kinds []string
	for _, block := range module.Functions[0].Blocks {
		for _, op := range block.Operations {
			if op.Kind == semantic.OpCleanupTrackOwned {
				arenaAction = op.Cleanup.Action
			}
			if op.Kind == semantic.OpCleanupDeferRegister {
				for _, inner := range op.Region.Blocks {
					for _, deferred := range inner.Operations {
						kind := string(deferred.Kind)
						if deferred.Kind == semantic.OpCleanupCancel && deferred.Cleanup.Action == arenaAction {
							kind += ":owner"
						}
						kinds = append(kinds, kind)
					}
				}
			}
		}
	}
	if got := strings.Join(kinds, " "); !strings.Contains(got, "own.move-from-place arena.release cleanup.cancel:owner") {
		t.Fatalf("deferred Release must move the owner out, release it and cancel its cleanup, got %s:\n%s", got, semantic.Format(module))
	}
	output, err = EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
	if err != nil {
		t.Fatal(err)
	}
	verify = exec.Command(tool, "--sec-verify-arenas", "--sec-verify-places", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, output)
	}
}

// TestPackage19DeferredArenaDemand checks that a domain created in a defer
// body is visible to the function-level demand verifier.
// Rules: rules/mlir/dialect-versions/sec_mlir_dialect_v15.md §10;
// rules/mlir/packages/sec-mlir-dialect_package19.md §§127,130.
func TestPackage19DeferredArenaDemand(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source, err := os.ReadFile("../../../testdata/semantic_ir/arena_defer_local.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := buildPackage19TargetSource(t, string(source), "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sec.arena_demand_summary", "sec.cleanup.defer_register", "sec.arena.create_borrowed", `bytes = "11"`, `capacity_bytes = "64"`} {
		if !bytes.Contains(output, []byte(want)) {
			t.Fatalf("missing %q:\n%s", want, output)
		}
	}
	verify := exec.Command(tool, "--sec-verify-arenas", "-", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, result)
	}
}
