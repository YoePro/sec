package semantic

import (
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

const layoutRefSource = `module main
type Pair struct { flag: bool, n: int64, }
fn Read(value: ref Pair) int64 { return value.n }
fn Probe() int64 {
	let mut pair := Pair { flag: true, n: 2 }
	pair.n = 3
	let values := [1, 2, 3]
	let mut slots := [int64(1), int64(2)]
	slots[1] = 7
	return Read(ref pair) + values[1] + slots[0]
}
type Figure union { Dot Line(int64) }
fn Shape() int64 {
	let mut figure: Figure := Figure.Line(4)
	figure = Figure.Dot
	return match figure {
		Dot => int64(1)
		Line(length) => length
	}
}
`

func buildLayoutRefModule(t *testing.T, arch string) *Module {
	t.Helper()
	p := parser.New(lexer.NewWithFile(layoutRefSource, "layout_refs.sec"))
	program := p.ParseProgram()
	if errors := p.Errors(); len(errors) != 0 {
		t.Fatal(errors)
	}
	a := sema.NewAnalyzer()
	if arch != "" {
		definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		plan, err := definition.ScalarPlan()
		if err != nil {
			t.Fatal(err)
		}
		a = sema.NewAnalyzerWithScalarPlan(plan)
	}
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 23})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatalf("%v\n%s", err, Format(module))
	}
	return module
}

// TestLayoutRefsAttachPlanScopedRecords attaches one plan-scoped layout
// record per materialized type to storage, Places and layout-sensitive
// operations, with exact size/align/stride/offsets, padding, union variants
// and load admission per plan, and attaches
// nothing without a selected plan.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 31, 32.
func TestLayoutRefsAttachPlanScopedRecords(t *testing.T) {
	for _, c := range []struct {
		arch                string
		size, align, offset string
		pointer             uint16
	}{
		{"amd64", "16", "8", "8", 64},
		{"armv7", "16", "8", "8", 32},
	} {
		t.Run(c.arch, func(t *testing.T) {
			module := buildLayoutRefModule(t, c.arch)
			if module.LayoutPlan == nil || module.LayoutPlan.PointerWidthBits != c.pointer {
				t.Fatalf("layout plan = %+v", module.LayoutPlan)
			}
			records := map[LayoutRefID]LayoutRecord{}
			for _, record := range module.Layouts {
				records[record.ID] = record
			}
			probe := layoutRefFunction(t, module, "Probe")
			var pair LayoutRecord
			for _, s := range probe.Storages {
				if s.Name == "pair" {
					pair = records[s.Layout]
				}
			}
			if pair.Proof != LayoutProofResolved || pair.Kind != layout.LayoutStruct || pair.SizeBytes.String() != c.size ||
				pair.AlignBytes.String() != c.align || pair.StrideBytes.String() != c.size || len(pair.FieldOffsets) != 2 || pair.FieldOffsets[1].String() != c.offset {
				t.Fatalf("pair storage layout = %+v\n%s", pair, Format(module))
			}
			if len(pair.Padding) != 1 || pair.Padding[0].Offset != 1 || pair.Padding[0].Length != 7 || pair.Admission != layout.LoadValidate {
				t.Fatalf("pair padding/validity = %+v %s", pair.Padding, pair.Admission)
			}
			var figure LayoutRecord
			for _, s := range layoutRefFunction(t, module, "Shape").Storages {
				if s.Name == "figure" {
					figure = records[s.Layout]
				}
			}
			if figure.Kind != layout.LayoutVariant || len(figure.Variants) != 2 || figure.Variants[1].Name != "Line" ||
				figure.Variants[1].Tag.Int64() != 1 || figure.Variants[1].Offset.Int64() != 8 || figure.Admission == "" {
				t.Fatalf("figure layout = %+v\n%s", figure, Format(module))
			}
			seen := map[OpKind]bool{}
			placed := false
			for _, b := range probe.Blocks {
				for _, op := range b.Operations {
					if op.Layout != 0 {
						seen[op.Kind] = true
					}
					if op.Place != nil && op.Place.Layout != 0 {
						placed = true
					}
				}
			}
			for _, b := range layoutRefFunction(t, module, "Shape").Blocks {
				for _, op := range b.Operations {
					if op.Layout != 0 {
						seen[op.Kind] = true
					}
				}
			}
			for _, kind := range []OpKind{OpStructConstruct, OpArrayConstruct, OpReferenceBorrowShared, OpUnionConstruct} {
				if !seen[kind] {
					t.Fatalf("%s carries no layout ref\n%s", kind, Format(module))
				}
			}
			if !placed {
				t.Fatalf("no Place carries a layout ref\n%s", Format(module))
			}
			if text := Format(module); !strings.Contains(text, "layouts {") || !strings.Contains(text, "proof=resolved size="+c.size) {
				t.Fatalf("layout table not printed:\n%s", text)
			}
			if _, err := Deserialize(mustSerialize(t, module)); err != nil {
				t.Fatalf("round trip: %v", err)
			}
		})
	}
	module := buildLayoutRefModule(t, "")
	if module.LayoutPlan != nil || len(module.Layouts) != 0 {
		t.Fatalf("layouts without a plan: %+v", module.Layouts)
	}
}

// TestLayoutRefsVerifierRejectsInconsistentRefs rejects a ref to a missing
// record or a record of another type, a ref on an operation that is not
// layout sensitive, a record of another plan and a proof state that
// contradicts completeness.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 31.
func TestLayoutRefsVerifierRejectsInconsistentRefs(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Module)
		want   string
	}{
		{"missing record", func(m *Module) { layoutRefStorage(m).Layout = LayoutRefID(len(m.Layouts) + 1) }, "names missing layout"},
		{"wrong type", func(m *Module) {
			s := layoutRefStorage(m)
			for _, record := range m.Layouts {
				if record.Type != s.Type {
					s.Layout = record.ID
					return
				}
			}
		}, "of type"},
		{"not sensitive", func(m *Module) {
			fn := layoutRefFunction(t, m, "Probe")
			for bi := range fn.Blocks {
				for oi := range fn.Blocks[bi].Operations {
					op := &fn.Blocks[bi].Operations[oi]
					if op.Kind == OpConstInt {
						op.Layout = 1
						return
					}
				}
			}
		}, "not layout sensitive"},
		{"other plan", func(m *Module) { m.Layouts[0].Plan.PointerWidthBits = 16 }, "another plan"},
		{"proof mismatch", func(m *Module) { m.Layouts[0].Completeness = layout.LayoutIncomplete }, "resolved proof without complete facts"},
		{"unresolved with facts", func(m *Module) { m.Layouts[0].Proof = LayoutProofUnresolved }, "unresolved but carries layout facts"},
		{"resolved without admission", func(m *Module) { m.Layouts[0].Admission = "" }, "resolved proof without complete facts"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			module := buildLayoutRefModule(t, "amd64")
			c.mutate(module)
			err := Verify(module)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want %q", err, c.want)
			}
		})
	}
}

func layoutRefFunction(t *testing.T, module *Module, name string) *Function {
	t.Helper()
	for _, fn := range module.Functions {
		if fn.Name == name {
			return fn
		}
	}
	t.Fatalf("%s not built", name)
	return nil
}

func layoutRefStorage(module *Module) *Storage {
	for _, fn := range module.Functions {
		for index := range fn.Storages {
			if fn.Storages[index].Name == "pair" {
				return &fn.Storages[index]
			}
		}
	}
	return nil
}

func mustSerialize(t *testing.T, module *Module) []byte {
	t.Helper()
	data, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
