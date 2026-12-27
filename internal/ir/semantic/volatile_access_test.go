package semantic

import (
	"strings"
	"testing"

	"sec/internal/ast"
	"sec/internal/layout"
	"sec/internal/sema"
)

// volatileInput analyzes a fixture for a target with the given pointer width,
// which decides which volatile accesses are one machine access.
// Rules: rules/platform/volatile.md §§14–15.
func volatileInput(t *testing.T, width uint16, file string) (*ast.Program, *sema.Analyzer) {
	t.Helper()
	program := sliceBoundaryProgram(t, file)
	a := sema.NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: width})
	if errs := a.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	return program, a
}

// The access width is the pointee's exact width on the selected target. A
// value wider than one machine access, and a register with its own access
// contract, keep the unverified plan.
// Rules: rules/platform/volatile.md §§14–15,37,42.
func TestVolatilePlanFollowsTarget(t *testing.T) {
	for _, tc := range []struct {
		width uint16
		want  []string
	}{
		{64, []string{"single-access access-bytes=8", "single-access access-bytes=8", "single-access access-bytes=2", "single-access access-bytes=1", "unverified"}},
		{32, []string{"unverified", "single-access access-bytes=4", "single-access access-bytes=2", "single-access access-bytes=1", "unverified"}},
	} {
		program, a := volatileInput(t, tc.width, "semantic_ir/volatile_snapshot/register.sec")
		module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 23})
		if err != nil {
			t.Fatal(err)
		}
		if err := Verify(module); err != nil {
			t.Fatal(err)
		}
		for index, name := range []string{"Wide", "Native", "Half", "Flag", "Read"} {
			fn := loopFunction(t, module, name)
			text := ""
			for _, block := range fn.Blocks {
				for _, op := range block.Operations {
					if op.Volatile != nil {
						text = op.Volatile.PhysicalPlan
						if op.Volatile.AccessBytes != 0 {
							text += " access-bytes=" + string(rune('0'+op.Volatile.AccessBytes))
						}
					}
				}
			}
			if text != tc.want[index] {
				t.Errorf("%d-bit %s: plan %q, want %q", tc.width, name, text, tc.want[index])
			}
		}
	}
}

// A copied local snapshot causes no new physical read; distinct reads remain
// distinct operations and never become own.move-from-place on external storage.
// Rules: rules/memory/copy_move.md §§19,30.6; rules/platform/volatile.md §§3,9.
func TestVolatileSnapshotBoundary(t *testing.T) {
	program, a := volatileInput(t, 64, "semantic_ir/volatile_snapshot/main.sec")
	module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 23})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	serialized, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Deserialize(serialized)
	if err != nil {
		t.Fatal(err)
	}
	again, err := Serialize(restored)
	if err != nil || string(again) != string(serialized) {
		t.Fatalf("volatile serialization is not stable: %v", err)
	}
	if Format(restored) != Format(module) {
		t.Fatal("volatile facts lost in serialization")
	}
	text := Format(module)
	for _, want := range []string{"volatile.read", "volatile.write", "physical-plan=single-access access-bytes=4", "authorization=call-prefix@", "authorization=unsafe-block@"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %s in %s", want, text)
		}
	}
	if countOperations(loopFunction(t, module, "User"), OpDirectCall) != 1 {
		t.Fatal("ordinary lookalike call was reinterpreted")
	}
	var ordered []OpKind
	for _, block := range loopFunction(t, module, "Ordered").Blocks {
		for _, op := range block.Operations {
			if op.Kind == OpDirectCall || op.Kind == OpVolatileWrite {
				ordered = append(ordered, op.Kind)
			}
		}
	}
	if len(ordered) != 3 || ordered[0] != OpDirectCall || ordered[1] != OpDirectCall || ordered[2] != OpVolatileWrite {
		t.Fatal("operand evaluation duplicated or reordered", ordered)
	}
	for _, tc := range []struct {
		name          string
		reads, writes int
	}{{"Snapshot", 2, 1}, {"Borrowed", 1, 0}, {"Discarded", 1, 0}, {"Unused", 1, 0}, {"Direct", 1, 0}, {"Ordered", 0, 1}, {"User", 0, 0}, {"Nominal", 1, 0}, {"Nested", 1, 0}, {"MovedSnapshot", 1, 0}} {
		fn := loopFunction(t, module, tc.name)
		reads, writes := 0, 0
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				switch op.Kind {
				case OpVolatileRead:
					reads++
				case OpVolatileWrite:
					writes++
				}
				if (op.Kind == OpVolatileRead || op.Kind == OpVolatileWrite) && (op.Ownership != nil || op.Reference != nil || op.Storage != 0) {
					t.Fatal("physical access acquired ownership", op)
				}
			}
		}
		if reads != tc.reads || writes != tc.writes {
			t.Fatalf("%s: reads=%d writes=%d", tc.name, reads, writes)
		}
	}
}

// Malformed IR cannot recast hardware storage as an owned Place, attach a
// borrow, assert synchronization or claim an invented verified physical plan.
// Rules: rules/memory/copy_move.md §19; rules/platform/volatile.md §§9–12.
func TestVolatileAccessVerifierRejectsContradictions(t *testing.T) {
	cases := map[string]func(*Operation){
		"missing contract":          func(op *Operation) { op.Volatile = nil },
		"invented plan":             func(op *Operation) { op.Volatile.PhysicalPlan = "verified" },
		"plan without proof":        func(op *Operation) { op.Volatile.PhysicalPlan = VolatilePlanUnverified },
		"wrong access width":        func(op *Operation) { op.Volatile.AccessBytes = 8 },
		"missing unsafe provenance": func(op *Operation) { op.Volatile.Authorization = "" },
		"wrong member":              func(op *Operation) { op.Volatile.MemberID = "CKM-RAWPTR-READ" },
		"ownership move":            func(op *Operation) { op.Ownership = &OwnershipFacts{} },
		"borrow":                    func(op *Operation) { op.Reference = &ReferenceMetadata{} },
		"synchronization":           func(op *Operation) { op.AtomicOrder = "SeqCst" },
		"missing pointer":           func(op *Operation) { op.Operands = nil },
		"wrong pointee":             func(op *Operation) {},
		"extra result":              func(op *Operation) { op.Results = append(op.Results, op.Results[0]) },
		"metadata on ordinary op":   func(op *Operation) { op.Kind = OpOwnMoveFromPlace },
	}
	// Each mutation starts from an independently parsed, verified source module.
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			program, a := volatileInput(t, 64, "semantic_ir/volatile_snapshot/main.sec")
			module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 23})
			if err != nil {
				t.Fatal(err)
			}
			fn := loopFunction(t, module, "Snapshot")
			var access *Operation
			for _, block := range fn.Blocks {
				for i := range block.Operations {
					if block.Operations[i].Kind == OpVolatileRead {
						access = &block.Operations[i]
						break
					}
				}
				if access != nil {
					break
				}
			}
			if access == nil {
				t.Fatal("missing volatile read")
			}
			mutate(access)
			if name == "wrong pointee" {
				access.Results[0].Type = module.Types.Intern(Type{Kind: TypeBool})
			}
			if err := Verify(module); err == nil {
				t.Fatal("accepted contradictory volatile access")
			}
		})
	}
}

// A string is managed storage of several words, so one physical access cannot
// store it (Sema already rejects the read). No partial Semantic IR escapes this boundary.
// Rules: rules/memory/copy_move.md §19.3; rules/platform/volatile.md §§9–11.
func TestVolatileManagedDecodeBoundary(t *testing.T) {
	program, a := sliceBoundaryInput(t, "semantic_ir/volatile_snapshot/managed.sec")
	module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 23})
	if module != nil || err == nil || !strings.Contains(err.Error(), "managed or unsupported value representation") {
		t.Fatalf("module=%v err=%v", module, err)
	}
}
