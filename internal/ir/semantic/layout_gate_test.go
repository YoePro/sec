package semantic

import (
	"errors"
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

func layoutGateKey(t *testing.T, arch string) layout.CompilationPlanLayoutKey {
	t.Helper()
	definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	key, err := layout.LayoutKeyOf(plan, plan.Alignments)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func layoutGateStorageRef(t *testing.T, module *Module, function, name string) LayoutRefID {
	t.Helper()
	for _, s := range layoutRefFunction(t, module, function).Storages {
		if s.Name == name {
			return s.Layout
		}
	}
	t.Fatalf("no storage %s in %s", name, function)
	return 0
}

// TestLayoutStaticQueriesAndRepresentationEquivalents answers size, align,
// stride and field-offset queries from the plan-bound table, refuses an
// unknown field or unresolved layout, resolves a borrowed reference under its
// proven policy, and finds a governing layout ref for every representation
// equivalent in a built module.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 19, 32;
// rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — §§ 5, 6.
func TestLayoutStaticQueriesAndRepresentationEquivalents(t *testing.T) {
	module := buildLayoutRefModule(t, "amd64")
	pair := layoutGateStorageRef(t, module, "Probe", "pair")
	size, err := module.LayoutSizeOf(pair)
	if err != nil || size.Int64() != 16 {
		t.Fatalf("SizeOf = %v %v", size, err)
	}
	align, err := module.LayoutAlignOf(pair)
	if err != nil || align.Int64() != 8 {
		t.Fatalf("AlignOf = %v %v", align, err)
	}
	stride, err := module.LayoutStrideOf(pair)
	if err != nil || stride.Int64() != 16 {
		t.Fatalf("StrideOf = %v %v", stride, err)
	}
	offset, err := module.LayoutFieldOffset(pair, 1)
	if err != nil || offset.Int64() != 8 {
		t.Fatalf("FieldOffset(1) = %v %v", offset, err)
	}
	if _, err := module.LayoutFieldOffset(pair, 2); err == nil {
		t.Fatal("FieldOffset(2) of a two-field struct was answered")
	}
	if _, err := module.LayoutSizeOf(0); err == nil {
		t.Fatal("SizeOf without a layout was answered")
	}

	probe := layoutRefFunction(t, module, "Probe")
	var borrowed LayoutRecord
	for _, b := range probe.Blocks {
		for _, op := range b.Operations {
			if op.Kind == OpReferenceBorrowShared {
				borrowed, _ = module.LayoutRecordOf(op.Layout)
			}
		}
	}
	if borrowed.ReferencePolicy != layout.ReferencePolicyProven || borrowed.Proof != LayoutProofResolved || borrowed.SizeBytes.Int64() != 8 {
		t.Fatalf("borrowed reference layout = %+v", borrowed)
	}

	equivalents := RepresentationEquivalents()
	for _, name := range []string{RepresentationMaterialize, RepresentationProjectField, RepresentationProjectElement, RepresentationProjectVariant,
		RepresentationLoadValidated, RepresentationStoreValidated, RepresentationCheckValidity, RepresentationDischarge} {
		if len(equivalents[name]) == 0 {
			t.Fatalf("%s has no existing equivalent", name)
		}
	}
	layoutBearing := map[OpKind]string{}
	for name, kinds := range equivalents {
		if name == RepresentationDischarge {
			continue
		}
		for _, kind := range kinds {
			layoutBearing[kind] = name
		}
	}
	covered := map[string]bool{}
	for _, fn := range module.Functions {
		for _, b := range fn.Blocks {
			for _, op := range b.Operations {
				name, ok := layoutBearing[op.Kind]
				if !ok {
					continue
				}
				if RepresentationLayoutOf(fn, op) == 0 {
					t.Fatalf("%s %s (%s) has no governing layout\n%s", fn.ID, op.Kind, name, Format(module))
				}
				covered[name] = true
			}
		}
	}
	for _, name := range []string{RepresentationMaterialize, RepresentationProjectField, RepresentationProjectElement,
		RepresentationProjectVariant, RepresentationLoadValidated, RepresentationStoreValidated} {
		if !covered[name] {
			t.Fatalf("fixture exercises no %s equivalent\n%s", name, Format(module))
		}
	}
}

// TestExecutableLayoutGate admits a module whose aggregates all resolve
// under the emission plan, and rejects another plan and an unresolved
// aggregate storage with its state; a module analyzed without a plan has no
// table to gate.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 33.
func TestExecutableLayoutGate(t *testing.T) {
	module := buildLayoutRefModule(t, "amd64")
	if err := VerifyExecutableLayout(module, layoutGateKey(t, "amd64"), true); err != nil {
		t.Fatal(err)
	}
	if err := VerifyExecutableLayout(module, layoutGateKey(t, "armv7"), true); err == nil || !strings.Contains(err.Error(), "not the emission plan") {
		t.Fatalf("foreign plan: %v", err)
	}
	pair := layoutGateStorageRef(t, module, "Probe", "pair")
	record := &module.Layouts[pair-1]
	*record = LayoutRecord{ID: record.ID, Type: record.Type, Requirement: record.Requirement, Plan: record.Plan, Layout: record.Layout,
		Kind: record.Kind, Completeness: layout.LayoutUnsupported, Proof: LayoutProofUnresolved, Missing: []string{"probe"}}
	err := VerifyExecutableLayout(module, layoutGateKey(t, "amd64"), true)
	var unresolved *UnresolvedLayoutError
	if !errors.As(err, &unresolved) || unresolved.State != layout.LayoutUnsupported || !strings.Contains(err.Error(), "probe") {
		t.Fatalf("unresolved aggregate: %v", err)
	}
	if err := VerifyExecutableLayout(buildLayoutRefModule(t, ""), layoutGateKey(t, "amd64"), true); err != nil {
		t.Fatalf("module without a table: %v", err)
	}
}

// TestExecutableLayoutGateCoversOwnedDescriptors rejects an unresolved string,
// owning array or Arena storage of a representation-bearing emission and
// leaves the same logical value admitted before one.
// Rules: rules/memory/layout.md — §§ 20(6), 21(7)–(8);
// rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 33.
func TestExecutableLayoutGateCoversOwnedDescriptors(t *testing.T) {
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	const source = "module main\n\nfn Probe() Result[int, AllocationError] {\n    let mut text := \"a\"\n    let mut values: int[]\n    let mut memory := try Arena.WithCapacity(8)\n    if text == \"b\" { return Ok(1) }\n    text = \"b\"\n    values.Clear()\n    memory.Reset()\n    return Ok(0)\n}\n\nfn main() int {\n    return 0\n}\n"
	program := parser.New(lexer.NewWithFile(source, "gate.sec")).ParseProgram()
	for _, name := range []string{"text", "values", "memory"} {
		analyzer := sema.NewAnalyzerWithScalarPlan(plan)
		if errs := analyzer.Analyze(program); len(errs) != 0 {
			t.Fatal(errs)
		}
		module, err := Build(program, analyzer, BuildOptions{RequestedModule: "main", MaxPackage: 23})
		if err != nil {
			t.Fatal(err)
		}
		if err := VerifyExecutableLayout(module, layoutGateKey(t, "amd64"), true); err != nil {
			t.Fatal(err)
		}
		record := &module.Layouts[layoutGateStorageRef(t, module, "Probe", name)-1]
		*record = LayoutRecord{ID: record.ID, Type: record.Type, Requirement: record.Requirement, Plan: record.Plan, Layout: record.Layout,
			Kind: record.Kind, Completeness: layout.LayoutUnsupported, Proof: LayoutProofUnresolved, Missing: []string{"probe"}}
		var unresolved *UnresolvedLayoutError
		if err := VerifyExecutableLayout(module, layoutGateKey(t, "amd64"), true); !errors.As(err, &unresolved) {
			t.Fatalf("%s: %v", name, err)
		}
		if err := VerifyExecutableLayout(module, layoutGateKey(t, "amd64"), false); err != nil {
			t.Fatalf("%s before a representation: %v", name, err)
		}
	}
}

// TestLayoutTableRejectsStaleCacheAndIdentityDrift rejects a record that
// reuses another record's resolver layout with different facts, and struct
// or union records whose field or variant identities differ from their
// definitions.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 33;
// rules/mlir/semantic-ir/sec_semantic_ir_layout_package24.md — § 4.
func TestLayoutTableRejectsStaleCacheAndIdentityDrift(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*testing.T, *Module)
		want   string
	}{
		{"stale cache", func(t *testing.T, m *Module) {
			pair := layoutGateStorageRef(t, m, "Probe", "pair")
			for index := range m.Layouts {
				if m.Layouts[index].ID != pair {
					m.Layouts[index].Layout = m.Layouts[pair-1].Layout
					return
				}
			}
		}, "stale cache"},
		{"field identity", func(t *testing.T, m *Module) {
			pair := layoutGateStorageRef(t, m, "Probe", "pair")
			m.Layouts[pair-1].FieldOffsets = m.Layouts[pair-1].FieldOffsets[:1]
		}, "field offsets for 2 fields"},
		{"variant identity", func(t *testing.T, m *Module) {
			figure := layoutGateStorageRef(t, m, "Shape", "figure")
			m.Layouts[figure-1].Variants = m.Layouts[figure-1].Variants[:1]
		}, "variants for 2 variants"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			module := buildLayoutRefModule(t, "amd64")
			c.mutate(t, module)
			if err := Verify(module); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}
