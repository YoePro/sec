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

// TestPackage19ArenaParameterHolders preserves the caller-supplied Arena
// domain through moved mutable holders and copied shared holders. Operations
// borrow the caller's domain; no Arena creation, destruction or provider is
// synthesized. HasResetHeadroom consumes Sema's origin decision.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md — §§10,106,113–115;
// rules/memory/copy_move.md — §§2,4.4; rules/memory/arena.md — §132.
func TestPackage19ArenaParameterHolders(t *testing.T) {
	data, err := os.ReadFile("../../../testdata/semantic_ir/arena_parameter_holders.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		t.Run(arch, func(t *testing.T) {
			module, err := buildPackage19TargetSource(t, string(data), "linux", arch)
			if err != nil {
				t.Fatal(err)
			}
			if err := semantic.Verify(module); err != nil {
				t.Fatal(err)
			}
			for _, fn := range module.Functions {
				domains := map[uint32]bool{}
				for _, block := range fn.Blocks {
					for _, op := range block.Operations {
						if op.Arena == nil {
							continue
						}
						if op.Arena.BackingKind != sema.ArenaBackingCallerSupplied || op.Arena.GrowthKind != sema.ArenaBackingCallerSupplied || op.Arena.RetainedBorrow != 0 || op.Arena.ProviderPlan != "" || op.Backing.Relation != string(sema.BackingRelationBorrowed) {
							t.Fatal("caller backing was changed", op)
						}
						switch op.Kind {
						case semantic.OpArenaNew, semantic.OpArenaAlloc, semantic.OpArenaReset, semantic.OpArenaHasResetHeadroom:
						default:
							t.Fatal("reference holder acquired Arena ownership", op.Kind)
						}
						domains[op.Backing.Domain] = true
					}
				}
				want := 1
				if fn.Name == "Distinct" {
					want = 2
				}
				if fn.Name == "main" {
					want = 0
				}
				if len(domains) != want {
					t.Fatal(fn.Name, domains)
				}
			}
			encoded, err := semantic.Serialize(module)
			if err != nil {
				t.Fatal(err)
			}
			restored, err := semantic.Deserialize(encoded)
			if err != nil {
				t.Fatal(err)
			}
			definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			plan, _ := definition.ScalarPlan()
			output, err := EmitWithOptions(restored, plan, EmitOptions{DialectVersion: 15})
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{`"sec.arena.new"`, `"sec.arena.alloc"`, `"sec.arena.reset"`, `"sec.arena.has_reset_headroom"`, `backing_kind = "caller-supplied"`, `"sec.place.deref"`} {
				if !strings.Contains(string(output), want) {
					t.Fatalf("missing %s: %s", want, output)
				}
			}
			t.Run("dialect", func(t *testing.T) {
				tool := testsupport.RequireSecMLIROptPath(t)
				verify := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-allocation-contexts", "--sec-verify-places", "--sec-verify-reference-guards", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
				verify.Stdin = bytes.NewReader(output)
				if result, err := verify.CombinedOutput(); err != nil {
					t.Fatalf("%v\n%s\n%s", err, result, output)
				}
			})
		})
	}
}
