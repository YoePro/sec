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

// TestPackage19NoAllocContract retains effective guarantees through transport
// and actual dialect verification. Forged body/call summaries must fail there
// independently of the Go verifier, including a helper without the annotation.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§51–62,130,154.
func TestPackage19NoAllocContract(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source, err := os.ReadFile("../../../testdata/lowering/package19_noalloc.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		t.Run(arch, func(t *testing.T) {
			m, err := buildPackage19TargetSource(t, string(source), "linux", arch)
			if err != nil {
				t.Fatal(err)
			}
			data, err := semantic.Serialize(m)
			if err != nil {
				t.Fatal(err)
			}
			m, err = semantic.Deserialize(data)
			if err != nil {
				t.Fatal(err)
			}
			for _, fn := range m.Functions {
				if !fn.NoAlloc || fn.MayAllocate != "allocation-free" || fn.RequiresAllocationContext {
					t.Fatalf("lost guarantee: %+v", fn)
				}
			}
			def, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			plan, err := def.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			output, err := EmitWithOptions(m, plan, EmitOptions{DialectVersion: 15})
			if err != nil {
				t.Fatal(err)
			}
			run := func(text []byte, want string) {
				t.Helper()
				cmd := exec.Command(tool, "--sec-verify-allocation-contexts", "--sec-verify-arenas", "-", "-o", os.DevNull)
				cmd.Stdin = bytes.NewReader(text)
				result, err := cmd.CombinedOutput()
				if want == "" {
					if err != nil {
						t.Fatalf("%v: %s", err, result)
					}
					return
				}
				if err == nil || !strings.Contains(string(result), want) {
					t.Fatalf("want %q: %v: %s", want, err, result)
				}
			}
			run(output, "")
			run(bytes.Replace(output, []byte(`sec.no_alloc = true`), []byte(`sec.no_alloc = "true"`), 1), "sec.no_alloc must be a boolean")
			run(bytes.ReplaceAll(output, []byte(`sec.may_allocate = "allocation-free"`), []byte(`sec.may_allocate = "unknown"`)), "@noAlloc requires an allocation-free contract")
			// A valid Arena allocation body cannot acquire the guarantee by
			// altering just its function attributes, regardless of context.
			allocating, err := os.ReadFile("../../../testdata/sema/arena_allocation_checks.sec")
			if err != nil {
				t.Fatal(err)
			}
			am, err := buildPackage19TargetSource(t, string(allocating), "linux", arch)
			if err != nil {
				t.Fatal(err)
			}
			text, err := EmitWithOptions(am, plan, EmitOptions{DialectVersion: 15})
			if err != nil {
				t.Fatal(err)
			}
			text = bytes.ReplaceAll(text, []byte(`sec.may_allocate = "may-allocate"`), []byte(`sec.no_alloc = true, sec.may_allocate = "allocation-free"`))
			run(text, "@noAlloc function contains an allocation effect")
		})
	}
}
