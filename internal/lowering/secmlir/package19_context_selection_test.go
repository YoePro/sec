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

// package19SelectedContextContract supplies the resolved result of explicit or
// compiler-local selection to actual P18 array growth. The callable allocates
// without requiring an ambient input: the producer, rather than a lexical Arena
// scan or a hidden caller argument, selects the capability. OriginPlan is the
// existing opaque resolved-proof identity; constructing its source proof remains
// P19-10B. This fixture implements neither that producer nor physical backing.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§52–59,128,154.
func package19SelectedContextContract(t *testing.T, arch, origin string) (*semantic.Module, *semantic.Function) {
	t.Helper()
	m, fn := package19ArrayArenaContract(t, arch, false, false)
	if len(fn.Parameters) != 1 || !fn.Parameters[0].HiddenAllocationContext {
		t.Fatal("fixture lost its ambient input")
	}
	withoutCallABIs(m)
	fn.Parameters = nil
	fn.RequiresAllocationContext = false
	var selection semantic.AllocationContextFacts
	found := false
	for _, b := range fn.Blocks {
		for i := range b.Operations {
			op := &b.Operations[i]
			if op.Kind != semantic.OpAllocationContextFromArena {
				continue
			}
			selection = *op.AllocationContext
			if origin == semantic.ContextCompilerLocal {
				selection.Origin = origin
				selection.Domain = 0
				selection.OriginPlan = "resolved-local-backing-lifetime-noescape-failure-profile-proof"
				op.Kind = semantic.OpAllocationContextCompilerLocal
				op.Operands = nil
			} else if origin != semantic.ContextExplicitArena {
				t.Fatalf("unexpected fixture origin %q", origin)
			}
			facts := selection
			op.AllocationContext = &facts
			found = true
		}
	}
	if !found {
		t.Fatal("missing selected-context producer")
	}
	for _, b := range fn.Blocks {
		for i := range b.Operations {
			op := &b.Operations[i]
			if op.Kind == semantic.OpDynamicArrayGrowBacking {
				facts := selection
				op.AllocationContext = &facts
			}
		}
	}
	if fn.MayAllocate != "may-allocate" {
		t.Fatalf("lost positive allocation effect: %q", fn.MayAllocate)
	}
	if err := semantic.Verify(m); err != nil {
		t.Fatalf("resolved context without ambient input: %v\n%s", err, semantic.Format(m))
	}
	return m, fn
}

// TestPackage19SelectedContextMatrix closes P19-36's explicit/local producer
// rows at the logical IR boundary. Both widths roundtrip real growth and cleanup
// with no ambient input. Local selection without its resolved proof is rejected
// independently by Go admission and native verification. Source producers remain
// the existing unsplit P19-10B, not another completed implementation stage.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§55,59,128,154.
func TestPackage19SelectedContextMatrix(t *testing.T) {
	for _, arch := range []string{"armv7", "amd64"} {
		for _, origin := range []string{semantic.ContextExplicitArena, semantic.ContextCompilerLocal} {
			t.Run(arch+"/"+origin, func(t *testing.T) {
				m, fn := package19SelectedContextContract(t, arch, origin)
				wire, err := semantic.Serialize(m)
				if err != nil {
					t.Fatal(err)
				}
				restored, err := semantic.Deserialize(wire)
				if err != nil {
					t.Fatal(err)
				}
				definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
				plan, err := definition.ScalarPlan()
				if err != nil {
					t.Fatal(err)
				}
				output, err := EmitWithOptions(restored, plan, EmitOptions{DialectVersion: 15})
				if err != nil {
					t.Fatal(err)
				}
				text := string(output)
				body := package19FunctionText(t, text, fn.Name)
				if strings.Contains(body, "sec.hidden_allocation_context") || strings.Contains(body, "sec.requires_allocation_context = true") {
					t.Fatalf("selection acquired an ambient requirement:\n%s", body)
				}
				producer := `"sec.alloc_context.from_arena"`
				if origin == semantic.ContextCompilerLocal {
					producer = `"sec.alloc_context.compiler_local"`
				}
				if !strings.Contains(body, producer) || !strings.Contains(body, `sec.may_allocate = "may-allocate"`) || !strings.Contains(body, `"sec.dynamic_array.grow_backing"`) {
					t.Fatalf("selected capability does not reach allocating operations:\n%s", body)
				}
				if origin == semantic.ContextCompilerLocal {
					for _, b := range fn.Blocks {
						for i := range b.Operations {
							op := &b.Operations[i]
							if op.AllocationContext != nil {
								facts := *op.AllocationContext
								facts.OriginPlan = ""
								op.AllocationContext = &facts
							}
						}
					}
					if err := semantic.Verify(m); err == nil || !strings.Contains(err.Error(), "resolved origin plan") {
						t.Fatalf("missing local proof admitted: %v", err)
					}
					if data, err := semantic.Serialize(m); err == nil || len(data) != 0 || !strings.Contains(err.Error(), "resolved origin plan") {
						t.Fatal("missing local proof serialized")
					}
					if data, err := EmitWithOptions(m, plan, EmitOptions{DialectVersion: 15}); err == nil || len(data) != 0 || !strings.Contains(err.Error(), "resolved origin plan") {
						t.Fatal("missing local proof emitted")
					}
				}
				// Native admission is optional in ordinary Go runs; all public IR and
				// emitter checks above run even when the native tool is unavailable.
				t.Run("native", func(t *testing.T) {
					tool := testsupport.RequireSecMLIROptPath(t)
					verify := func(input []byte, want string) {
						t.Helper()
						cmd := exec.Command(tool, "--sec-verify-allocation-contexts", "--sec-verify-arenas", "--sec-verify-places", "--sec-verify-dynamic-arrays", "--sec-verify-storage-transitions", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
						cmd.Stdin = bytes.NewReader(input)
						result, err := cmd.CombinedOutput()
						if want == "" {
							if err != nil {
								t.Fatalf("valid context: %v\n%s\n%s", err, result, input)
							}
						} else if err == nil || !strings.Contains(string(result), want) {
							t.Fatalf("want %q: %v\n%s", want, err, result)
						}
					}
					verify(output, "")
					if origin == semantic.ContextCompilerLocal {
						verify(package19UncheckedDialect(t, m, plan.PointerWidthBits), "resolved origin plan")
					}
				})
			})
		}
	}
}
