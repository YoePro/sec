package secmlir

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
	"sec/internal/testsupport"
)

// TestPackage19PlannedStateTransitions takes Sema's transition/checked-extent
// plans through CFG construction, transport and actual schema-15 verification.
// Branches, loops and a deferred Reset rule out numbering source visits as
// runtime state, while allocations preserve epochs and Reset advances them.
// Rules: rules/mlir/packages/sec-mlir-dialect_package19.md §§70–76,121,139–140;
// rules/memory/arena.md §§16–17,31,39.
func TestPackage19PlannedStateTransitions(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source, err := os.ReadFile("../../../testdata/sema/arena_allocation_checks.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		t.Run(arch, func(t *testing.T) {
			module, err := buildPackage19TargetSource(t, string(source), "linux", arch)
			if err != nil {
				t.Fatal(err)
			}
			assertPackage19SliceDiscards(t, module, 4)
			data, err := semantic.Serialize(module)
			if err != nil {
				t.Fatal(err)
			}
			module, err = semantic.Deserialize(data)
			if err != nil {
				t.Fatal(err)
			}
			if err := semantic.Verify(module); err != nil {
				t.Fatal(err)
			}
			definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			scalar, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			output, err := EmitWithOptions(module, scalar, EmitOptions{DialectVersion: 15})
			if err != nil {
				t.Fatal(err)
			}
			command := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-allocation-contexts", "--sec-verify-places", "--sec-verify-reference-guards", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
			command.Stdin = bytes.NewReader(output)
			if result, err := command.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s\n%s", err, result, output)
			}
		})
	}
}

// assertPackage19SliceDiscards requires canonical holder-read/end metadata for
// each explicit slice discard; ending the holder must not release its Arena.
// Rules: rules/control-flow/discard.md §§3(5),5,9; P16 §63; P19 §35.
func assertPackage19SliceDiscards(t *testing.T, module *semantic.Module, want int) {
	t.Helper()
	count := 0
	for _, fn := range module.Functions {
		definitions := map[semantic.ValueID]semantic.Operation{}
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				for _, value := range op.Results {
					definitions[value.ID] = op
				}
				if op.Kind != semantic.OpReferenceEndBorrow || op.DiscardProvenance != semantic.DiscardExplicit {
					continue
				}
				count++
				if len(op.Operands) != 1 || op.Reference == nil || op.Reference.Borrow == 0 || op.Reference.Lifetime == 0 {
					t.Fatal("discard lost reference identity")
				}
				read := definitions[op.Operands[0]]
				if read.Kind != semantic.OpPlaceRead || read.PlaceReadMode != semantic.PlaceReadHolder || !reflect.DeepEqual(read.Reference, op.Reference) {
					t.Fatal("discard did not consume canonical holder facts")
				}
			}
		}
	}
	if count != want {
		t.Fatalf("explicit slice ends: %d, want %d", count, want)
	}
}

// TestPackage19HandledSliceDiscard covers terminating and recovering handlers,
// including a repeated no-op discard, transport and actual native verification.
// Rules: rules/control-flow/discard.md §§5,9; P15 §101; P19 §35.
func TestPackage19HandledSliceDiscard(t *testing.T) {
	tool := testsupport.RequireSecMLIROptPath(t)
	source, err := os.ReadFile("../../../testdata/lowering/package19_discard.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		t.Run(arch, func(t *testing.T) {
			module, err := buildPackage19TargetSource(t, string(source), "linux", arch)
			if err != nil {
				t.Fatal(err)
			}
			assertPackage19SliceDiscards(t, module, 2)
			data, err := semantic.Serialize(module)
			if err != nil {
				t.Fatal(err)
			}
			module, err = semantic.Deserialize(data)
			if err != nil {
				t.Fatal(err)
			}
			definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			scalar, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			output, err := EmitWithOptions(module, scalar, EmitOptions{DialectVersion: 15})
			if err != nil {
				t.Fatal(err)
			}
			command := exec.Command(tool, "--sec-verify-arenas", "--sec-verify-allocation-contexts", "--sec-verify-places", "--sec-verify-reference-guards", "--sec-verify-cleanups", "--sec-verify-destruction-plans", "--sec-verify-ownership", "-", "-o", os.DevNull)
			command.Stdin = bytes.NewReader(output)
			if result, err := command.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, result)
			}
		})
	}
}

// TestPackage19MixedRecoveryValidityBoundary requires valid source with mixed
// proven/dynamic origins to fail by a named construction boundary while the
// selected-policy representation remains open, never by malformed IR or a
// falsely uniform epoch certificate. Both observations and terminal uses apply.
// Rules: rules/mlir/packages/sec-mlir-dialect_package15.md §§102–103;
// rules/compiler/semantic_ir.md §§10,45; P19 §151.
func TestPackage19MixedRecoveryValidityBoundary(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/lowering/package19_discard_mixed_origin.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		for _, terminal := range []bool{false, true} {
			text := string(source)
			if terminal {
				text = strings.ReplaceAll(text, "discard values.Len", "discard values")
			}
			_, err := buildPackage19TargetSource(t, text, "linux", arch)
			var boundary *semantic.UnsupportedFeatureError
			if !errors.As(err, &boundary) || !strings.Contains(boundary.Feature, "joined origins") || boundary.Package != 19 || boundary.Location.Line == 0 {
				t.Fatalf("%s/terminal=%t: expected located mixed-policy boundary, got %v", arch, terminal, err)
			}
		}
	}
}
