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

// package19ArrayArenaContract selects actual local Arena authority for the P18
// growth operations of a source-built non-trivial owning array. Explicit source
// init selection remains P19-10B; this fixture tests the logical integration of
// its resolved result, not a new source producer or physical allocation.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§59,104,160.
func package19ArrayArenaContract(t *testing.T, arch string, clear bool, release bool) (*semantic.Module, *semantic.Function) {
	t.Helper()
	source, err := os.ReadFile("../../../testdata/lowering/package19_array_arena_dependency.sec")
	if err != nil {
		t.Fatal(err)
	}
	if clear {
		source = bytes.Replace(source, []byte("    }\n    arena.Reset()"), []byte("        values.Clear()\n    }\n    arena.Reset()"), 1)
	}
	if release {
		source = bytes.Replace(source, []byte("arena.Reset()"), []byte("arena.Release()"), 1)
	}
	m, err := buildPackage19TargetSource(t, string(source), "linux", arch)
	if err != nil {
		t.Fatal(err)
	}
	var fn *semantic.Function
	for _, f := range m.Functions {
		if f.Name == "Ordered" {
			fn = f
		}
	}
	if fn == nil {
		t.Fatal("missing Ordered")
	}
	definitions := map[semantic.ValueID]semantic.Operation{}
	var arenaPlace semantic.ValueID
	var domain uint32
	for _, b := range fn.Blocks {
		for _, op := range b.Operations {
			for _, v := range op.Results {
				definitions[v.ID] = op
			}
			if op.Kind == semantic.OpArenaReset || op.Kind == semantic.OpArenaRelease {
				arenaPlace = op.Operands[0]
				if op.Kind == semantic.OpArenaRelease {
					arenaPlace = definitions[arenaPlace].Operands[0]
				}
				domain = op.Backing.Domain
			}
		}
	}
	root := definitions[arenaPlace]
	if root.Kind != semantic.OpPlaceStorageRoot || domain == 0 {
		t.Fatalf("missing actual Arena root: %s", semantic.Format(m))
	}
	place := root
	place.Results = append([]semantic.Value(nil), root.Results...)
	place.Results[0].ID = 61000
	context := semantic.Value{ID: 61001, Type: m.Types.InternAllocationContext(), Ownership: semantic.OwnershipCompilerTemporary}
	facts := &semantic.AllocationContextFacts{Value: context.ID, Origin: semantic.ContextExplicitArena, OriginPlan: "resolved-explicit-array-arena", Domain: domain}
	producer := semantic.Operation{Kind: semantic.OpAllocationContextFromArena, Operands: []semantic.ValueID{place.Results[0].ID}, Results: []semantic.Value{context}, AllocationContext: facts}
	inserted := false
	for _, b := range fn.Blocks {
		var operations []semantic.Operation
		for _, op := range b.Operations {
			if op.Kind == semantic.OpDynamicArrayGrowBacking {
				selection := *facts
				op.AllocationContext = &selection
			}
			operations = append(operations, op)
			if op.Kind == semantic.OpOwnInitializePlace && definitions[op.Operands[0]].Kind == semantic.OpPlaceStorageRoot && definitions[op.Operands[0]].Storage == root.Storage {
				operations = append(operations, place, producer)
				inserted = true
			}
		}
		b.Operations = operations
	}
	if !inserted {
		t.Fatal("missing initialized Arena storage")
	}

	if err := semantic.Verify(m); err != nil {
		t.Fatalf("valid integration: %v\n%s", err, semantic.Format(m))
	}
	return m, fn
}

// TestPackage19ArrayArenaDestruction verifies that element destruction ends the
// array dependency before Arena reset. Moving Reset ahead of destruction keeps
// valid SSA and Arena state, but must be rejected independently by both IR and
// native context verification. Clear retains backing and cannot discharge it.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§104,160;
// rules/mlir/packages/sec-mlir-dialect_package18.md — §§32,54.
func TestPackage19ArrayArenaDestruction(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	for _, configuration := range []struct {
		arch  string
		width uint16
	}{{"armv7", 32}, {"amd64", 64}} {
		for _, clear := range []bool{false, true} {
			for _, release := range []bool{false, true} {
				name := configuration.arch
				if release {
					name += "/release"
				}
				if clear {
					name += "/clear"
				}
				t.Run(name, func(t *testing.T) {
					m, fn := package19ArrayArenaContract(t, configuration.arch, clear, release)
					data, err := semantic.Serialize(m)
					if err != nil {
						t.Fatal(err)
					}
					m, err = semantic.Deserialize(data)
					if err != nil {
						t.Fatal(err)
					}
					for _, f := range m.Functions {
						if f.Name == fn.Name {
							fn = f
							break
						}
					}
					definition, _ := target.Find(target.Target{OS: "linux", Arch: configuration.arch})
					plan, _ := definition.ScalarPlan()
					output, err := EmitWithOptions(m, plan, EmitOptions{DialectVersion: 15})
					if err != nil {
						t.Fatal(err)
					}
					verify := func(input []byte, want string) {
						t.Helper()
						cmd := exec.Command(tool, "--sec-verify-allocation-contexts", "--sec-verify-arenas", "--sec-verify-dynamic-arrays", "--sec-verify-storage-transitions", "--sec-verify-places", "--sec-verify-destruction-plans", "--sec-verify-cleanups", "--sec-verify-ownership", "-", "-o", os.DevNull)
						cmd.Stdin = bytes.NewReader(input)
						result, err := cmd.CombinedOutput()
						if want == "" {
							if err != nil {
								t.Fatalf("native positive: %v\n%s\n%s", err, result, input)
							}
						} else if err == nil || !strings.Contains(string(result), want) {
							t.Fatalf("native negative want %q: %v\n%s\n%s", want, err, result, input)
						}
					}
					verify(output, "")
					if !strings.Contains(string(output), "destroy-elements-reverse") {
						t.Fatal("missing non-trivial reverse destruction plan")
					}
					// Removing the SSA selection must not restore the old numeric-only
					// P18 admission when this function carries P19 contexts.
					for _, b := range fn.Blocks {
						for i := range b.Operations {
							op := &b.Operations[i]
							if op.Kind == semantic.OpDynamicArrayGrowBacking {
								op.AllocationContext = nil
							}
						}
					}
					if err := semantic.Verify(m); err == nil || !strings.Contains(err.Error(), "selected allocation context") {
						t.Fatalf("missing context accepted: %v", err)
					}
					verify(package19UncheckedDialect(t, m, configuration.width), "selected allocation context")
					m, fn = package19ArrayArenaContract(t, configuration.arch, clear, release)

					var cleanup semantic.Operation
					found := false
					for _, b := range fn.Blocks {
						for i, op := range b.Operations {
							if op.Kind == semantic.OpCleanupRunScope {
								cleanup = op
								b.Operations = append(b.Operations[:i:i], b.Operations[i+1:]...)
								found = true
								break
							}
						}
					}
					if !found {
						t.Fatal("missing owning array scope destruction")
					}
					for _, b := range fn.Blocks {
						for i, op := range b.Operations {
							if op.Kind == semantic.OpArenaReset || op.Kind == semantic.OpArenaRelease {
								b.Operations = append(b.Operations[:i+1:i+1], append([]semantic.Operation{cleanup}, b.Operations[i+1:]...)...)
								break
							}
						}
					}

					want := "while owning array domain"
					if err := semantic.Verify(m); err == nil || !strings.Contains(err.Error(), want) {
						t.Fatalf("IR negative: %v\n%s", err, semantic.Format(m))
					}
					verify(package19UncheckedDialect(t, m, configuration.width), want)
				})
			}
		}
	}
}
