package secmlir

import (
	"bytes"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/testsupport"
)

// TestPackage18PartialConstruction covers initialized-prefix cleanup with
// owned elements, failure before/after the first commit, successful forwarding
// and Clear's valid empty-with-backing state at the P18 semantic boundary.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§32–34,54,125;
// rules/collections/collections.md — §§6.7A,6.8; rules/memory/destruction.md — §17.3.
func TestPackage18PartialConstruction(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/semantic_ir/package18_partial_construction.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct {
		arch  string
		width uint16
	}{{"armv7", 32}, {"amd64", 64}} {
		t.Run(target.arch, func(t *testing.T) {
			module, err := buildPackage18Source(t, string(data), target.arch, target.width)
			if err != nil {
				t.Fatal(err)
			}
			if err := semantic.Verify(module); err != nil {
				t.Fatal(err)
			}
			plans := map[string]semantic.DestructionPlanRecord{}
			for _, plan := range module.DestructionPlans {
				plans[plan.ID] = plan
			}
			functions := 0
			for _, fn := range module.Functions {
				if fn.Name != "Construct" && fn.Name != "ConstructFallible" && fn.Name != "EmptyWithBacking" {
					continue
				}
				functions++
				appends, propagation, clears, tracked := 0, 0, 0, 0
				for _, block := range fn.Blocks {
					for _, op := range block.Operations {
						switch op.Kind {
						case semantic.OpDynamicArrayAppendPrepared:
							appends++
						case semantic.OpCleanupRunFunction:
							if op.Cleanup.Exit == "error-propagation" {
								propagation++
							}
						case semantic.OpCleanupTrackOwned:
							plan := plans[op.Cleanup.DestructionPlan]
							typ, _ := module.Types.Lookup(plan.Type)
							element, _ := module.Types.Lookup(typ.Element)
							if typ.Kind == semantic.TypeDynamicArray && element.Kind == semantic.TypeDynamicArray {
								tracked++
								if !slices.Equal(plan.BackingTransitions, []string{"destroy-elements-reverse", "end-domain", "reclaim-per-allocation-plan"}) {
									t.Fatal("prefix cleanup must destroy only initialized elements in reverse order before backing cleanup", plan)
								}
							}
						case semantic.OpDynamicArrayClear:
							clears++
							if op.Ownership == nil || plans[op.Ownership.DestructionPlan].Kind != "dynamic-array" {
								t.Fatal("Clear must destroy owned nested elements", op)
							}
						}
					}
				}
				want := 2
				if fn.Name == "EmptyWithBacking" {
					want = 1
				}
				wantPropagation := want
				if fn.Name == "ConstructFallible" {
					wantPropagation++
				}
				if appends != want || propagation != wantPropagation || tracked != 1 {
					t.Fatalf("%s: append/propagation/owner tracks = %d/%d/%d\n%s", fn.Name, appends, propagation, tracked, semantic.Format(module))
				}
				if fn.Name == "EmptyWithBacking" && clears != 1 {
					t.Fatal("missing Clear")
				}
			}
			if functions != 3 {
				t.Fatal("missing construction functions", functions)
			}
			output, err := EmitWithOptions(module, testPlan(target.width), EmitOptions{DialectVersion: 14})
			if err != nil {
				t.Fatal(err)
			}
			tool := testsupport.RequireSecMLIROptPath(t)
			verify := exec.Command(tool, "--sec-verify-dynamic-arrays", "--sec-verify-storage-transitions", "--sec-verify-places", "--sec-verify-slice-guards", "--sec-verify-reference-guards", "--sec-verify-borrow-semantics", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
			verify.Stdin = bytes.NewReader(output)
			if result, err := verify.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s\n%s", err, result, output)
			}
			if strings.Contains(string(output), "sec.storage.reclaim") {
				t.Fatal("Arena-backed arrays must not reclaim individual allocations")
			}
		})
	}
}

// TestPackage18PartialConstructionRejectsInvalidDestruction ensures a runtime
// capacity cannot become a live-element destruction count and the initialized
// prefix cannot be destroyed forward or after the backing has ended.
// Rules: rules/mlir/packages/sec-mlir-dialect_package18.md — §§32–34,54;
// rules/compiler/semantic_ir.md — §127 (initialized prefix and destruction).
func TestPackage18PartialConstructionRejectsInvalidDestruction(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/semantic_ir/package18_partial_construction.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, mutation := range []string{"capacity", "forward", "backing-first"} {
		t.Run(mutation, func(t *testing.T) {
			module, err := buildPackage18Source(t, string(data), "amd64", 64)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for i := range module.DestructionPlans {
				plan := &module.DestructionPlans[i]
				typ, _ := module.Types.Lookup(plan.Type)
				element, _ := module.Types.Lookup(typ.Element)
				if typ.Kind != semantic.TypeDynamicArray || element.Kind != semantic.TypeDynamicArray {
					continue
				}
				found = true
				switch mutation {
				case "capacity":
					plan.ElementCount = "capacity"
				case "forward":
					plan.BackingTransitions[0] = "destroy-elements-forward"
				case "backing-first":
					plan.BackingTransitions[0], plan.BackingTransitions[1] = plan.BackingTransitions[1], plan.BackingTransitions[0]
				}
				break
			}
			if !found {
				t.Fatal("missing non-trivial array destruction plan")
			}
			if err := semantic.Verify(module); err == nil {
				t.Fatal("invalid prefix destruction was accepted")
			}
			if output, err := EmitWithOptions(module, testPlan(64), EmitOptions{DialectVersion: 14}); err == nil || len(output) != 0 {
				t.Fatal("invalid prefix destruction reached MLIR emission", err)
			}
		})
	}
}
