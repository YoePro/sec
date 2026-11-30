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

// MD-136 T07: independent default Arena fields in distinct default-initialized
// structs, an omitted field of an explicit literal and a nested struct each
// lower to their own arena.create-default with a fresh domain; nothing is
// copied from one compact default and no backing is shared. The module
// verifies in Semantic IR and in the real dialect.
// Rules: rules/memory/arena.md — § 131(15); rules/types/default_values.md — § 65B(3);
// rules/mlir/packages/sec-mlir-dialect_package19.md — § 166.
func TestPackage19DefaultArenaFields(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source := `module main

type Holder struct {
    arena: Arena,
    count: int,
}

type Outer struct {
    inner: Holder,
    spare: Arena,
}

fn F() int {
    let mut first: Holder
    let mut second: Holder
    let mut third := Holder { count: 3 }
    let mut outer: Outer
    first.count = 1
    second.count = 2
    outer.inner.count = 4
    return first.count + second.count + third.count + outer.inner.count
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
	domains := map[uint32]bool{}
	creations := 0
	for _, function := range module.Functions {
		for _, block := range function.Blocks {
			for _, op := range block.Operations {
				if op.Kind == semantic.OpArenaCreateDefault {
					creations++
					domains[op.Backing.Domain] = true
					if op.Arena.BackingKind != "none" || op.Arena.CapacityPlan != "empty-default" {
						t.Fatalf("default field Arena facts: %+v", op.Arena)
					}
				}
			}
		}
	}
	if creations != 5 || len(domains) != 5 {
		t.Fatalf("want five default creations with distinct domains, got %d creations over %d domains:\n%s", creations, len(domains), semantic.Format(module))
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, _ := definition.ScalarPlan()
	output, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 15})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(output), `"sec.arena.create_default"`) != 5 {
		t.Fatalf("schema-15 default creations:\n%s", output)
	}
	verify := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-places", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
	verify.Stdin = bytes.NewReader(output)
	if result, err := verify.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s\n%s", err, result, output)
	}
}

// A fixed array of default Arenas would need one fresh domain per element;
// one compact array default cannot express that, so it stops at a named
// boundary instead of sharing a domain (MD-136 § 6(3)).
// Rules: rules/memory/arena.md — § 131(15).
func TestPackage19DefaultArenaArrayFailsClosed(t *testing.T) {
	source := "module main\n\nfn F() void {\n    let mut pool: Arena[2]\n    discard pool\n}\n\nfn main() int {\n    return 0\n}\n"
	if module, err := buildPackage19TargetSource(t, source, "linux", "amd64"); err == nil {
		t.Fatalf("Arena[2] default lowered:\n%s", semantic.Format(module))
	} else {
		t.Logf("boundary: %v", err)
	}
}
