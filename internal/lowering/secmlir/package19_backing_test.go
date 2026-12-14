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

// TestPackage19LogicalBacking checks P19-04 at its logical boundary: empty
// fixed backing, checked exhaustion, canonical target layout, static backing
// and retained authority through an owner move, serialization and schema 15.
// This neither requires nor claims physical provider execution.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§9–20,72–76;
// rules/memory/arena.md — §§10,17,40,45.
func TestPackage19LogicalBacking(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source, err := os.ReadFile("../../../testdata/lowering/package19_backing/logical.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		t.Run(arch, func(t *testing.T) {
			module, err := buildPackage19TargetSource(t, string(source), "linux", arch)
			if err != nil {
				t.Fatal(err)
			}
			data, err := semantic.Serialize(module)
			if err != nil {
				t.Fatal(err)
			}
			module, err = semantic.Deserialize(data)
			if err != nil {
				t.Fatal(err)
			}
			creations, allocations, resets, releases := 0, 0, 0, 0
			for _, function := range module.Functions {
				for _, block := range function.Blocks {
					for _, op := range block.Operations {
						switch op.Kind {
						case semantic.OpArenaCreateBorrowed:
							creations++
						case semantic.OpArenaNew, semantic.OpArenaAlloc:
							allocations++
							if op.Arena.LayoutPlan == "" || op.Arena.CapacityPlan != "borrowed-fixed-bytes" {
								t.Fatal("lost canonical allocation layout/capacity", op.Arena)
							}
						case semantic.OpArenaReset:
							resets++
						case semantic.OpArenaRelease, semantic.OpArenaDestroy:
							releases++
						default:
							continue
						}
						if op.Backing == nil || op.Backing.Origin != "Arena" || op.Backing.Authority != "ExternalOwner" ||
							op.Backing.Relation != "Borrowed" || op.Backing.Stability != "Stable" || op.Backing.Space != "ordinary" ||
							op.Arena.BackingKind != "borrowed" || op.Arena.GrowthKind != "fixed" || op.Arena.RetainedBorrow == 0 {
							t.Fatalf("borrowed backing contract lost in %s: %+v", function.Name, op)
						}
					}
				}
			}
			if creations != 4 || allocations != 3 || resets != 2 || releases != 2 {
				t.Fatalf("incomplete source coverage: creates=%d allocations=%d resets=%d releases=%d", creations, allocations, resets, releases)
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
			// Implicit destruction is represented by the registered resource
			// cleanup, not by an eagerly emitted arena.release operation.
			for _, name := range []string{"Fixed", "Exhaustion"} {
				body := package19FunctionText(t, string(output), name)
				if !strings.Contains(body, `destruction_plan = "destroy::struct:Arena"`) ||
					!strings.Contains(body, `"sec.cleanup.run_function"`) {
					t.Fatalf("%s lost its implicit Arena cleanup:\n%s", name, body)
				}
			}
			verify := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-allocation-contexts", "--sec-verify-places",
				"--sec-verify-reference-guards", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
			verify.Stdin = bytes.NewReader(output)
			if result, err := verify.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s\n%s", err, result, output)
			}
		})
	}
}
