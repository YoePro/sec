package semantic

import (
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
	"sec/internal/sema"
)

const projectionSource = `module main
type E struct { }
type S struct { e: E, n: int64, }
type Figure union { Dot Line(int64) }
fn Field(v: ref S) int64 { return v.n }
fn Constant() int64 {
	let values := [int64(1), int64(2), int64(3)]
	return values[1]
}
fn Dynamic(i: int) int64 {
	let mut values := [int64(1), int64(2), int64(3)]
	values[i] = 4
	return values[i]
}
fn Empty(i: int) int {
	let mut none: int[0] := []
	return none[i]
}
fn Variant(figure: Figure) int64 {
	return match figure {
		Dot => int64(0)
		Line(length) => length
	}
}
`

func buildProjectionModule(t *testing.T, arch string) *Module {
	t.Helper()
	p := parser.New(lexer.NewWithFile(projectionSource, "projection.sec"))
	program := p.ParseProgram()
	if errors := p.Errors(); len(errors) != 0 {
		t.Fatal(errors)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	a := sema.NewAnalyzerWithScalarPlan(plan)
	if errors := a.Analyze(program); len(errors) != 0 {
		t.Fatal(errors)
	}
	module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 23})
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	return module
}

func projectionModels(t *testing.T, module *Module, function string, kind OpKind) []LayoutProjection {
	t.Helper()
	fn := layoutRefFunction(t, module, function)
	var models []LayoutProjection
	for _, b := range fn.Blocks {
		for _, op := range b.Operations {
			if op.Kind != kind {
				continue
			}
			model, ok, err := ProjectionModelOf(module, fn, op)
			if err != nil || !ok {
				t.Fatalf("%s %s: %v %v\n%s", function, kind, ok, err, Format(module))
			}
			models = append(models, model)
		}
	}
	if len(models) == 0 {
		t.Fatalf("%s has no %s\n%s", function, kind, Format(module))
	}
	return models
}

// TestProjectionModelsUseRecordedLayout derives field, element and variant
// projections from the resolved base layout and their existing proofs: the
// recorded field offset (a zero-sized field keeps its own identity), exact
// index × stride for a proven constant index, index/stride/guard for a
// runtime check, no element address for N = 0, and the active-variant tag,
// payload offset and payload action. The executable gate accepts the module.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 34–38.
func TestProjectionModelsUseRecordedLayout(t *testing.T) {
	for _, c := range []struct {
		arch   string
		stride int64
	}{{"amd64", 8}, {"armv7", 8}} {
		t.Run(c.arch, func(t *testing.T) {
			module := buildProjectionModule(t, c.arch)
			field := projectionModels(t, module, "Field", OpPlaceField)[0]
			if field.Kind != LayoutProjectField || field.Field != 1 || field.Offset.Int64() != 0 || field.Proof != ProjectionProofFieldIdentity {
				t.Fatalf("field model = %+v", field)
			}
			if offset, err := module.LayoutFieldOffset(field.Base, 0); err != nil || offset.Int64() != 0 {
				t.Fatalf("zero-sized field identity: %v %v", offset, err)
			}
			constant := projectionModels(t, module, "Constant", OpArrayExtract)[0]
			if constant.Offset == nil || constant.Offset.Int64() != c.stride || constant.NoElement {
				t.Fatalf("constant element model = %+v", constant)
			}
			for _, kind := range []OpKind{OpArrayExtract, OpArrayReplace} {
				dynamic := projectionModels(t, module, "Dynamic", kind)[0]
				if dynamic.Offset != nil || dynamic.Stride.Int64() != c.stride || dynamic.Guard == 0 || dynamic.Index != layoutRefFunction(t, module, "Dynamic").Parameters[0].Value.ID {
					t.Fatalf("dynamic %s model = %+v", kind, dynamic)
				}
			}
			empty := projectionModels(t, module, "Empty", OpArrayExtract)[0]
			if !empty.NoElement || empty.Offset != nil {
				t.Fatalf("N = 0 model = %+v", empty)
			}
			variant := projectionModels(t, module, "Variant", OpUnionUnwrapPayload)[0]
			if variant.Tag.Int64() != 1 || variant.Offset.Int64() != 8 || variant.Proof != ProjectionProofActiveVariant || variant.Action != UnionPayloadCopyTrivial {
				t.Fatalf("variant model = %+v", variant)
			}
			if err := VerifyExecutableLayout(module, layoutGateKey(t, c.arch), true); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestProjectionModelsRejectUnprovenProjections rejects a static bounds
// proof into a zero-length array, a constant index outside the array, a
// variant outside the layout and a union payload Place without an
// active-variant proof.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — §§ 34–38.
func TestProjectionModelsRejectUnprovenProjections(t *testing.T) {
	cases := []struct {
		name     string
		function string
		kind     OpKind
		mutate   func(*Operation)
		want     string
	}{
		{"static proof into N=0", "Empty", OpArrayExtract, func(op *Operation) {
			op.ArrayCheckKind, op.ArrayProofKind, op.ArrayGuard = ArrayIndexProvenSafe, ArrayIndexProofConstant, 0
		}, "zero-length array"},
		{"constant outside", "Constant", OpArrayExtract, func(op *Operation) { op.Integer = mustBigInt("3") }, "outside layout"},
		{"variant outside", "Variant", OpUnionUnwrapPayload, func(op *Operation) { op.UnionVariant = 7 }, "outside layout"},
		{"dynamic without guard", "Dynamic", OpArrayExtract, func(op *Operation) { op.ArrayGuard = 0 }, "bounds guard"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			module := buildProjectionModule(t, "amd64")
			fn := layoutRefFunction(t, module, c.function)
			for bi := range fn.Blocks {
				for oi := range fn.Blocks[bi].Operations {
					op := &fn.Blocks[bi].Operations[oi]
					if op.Kind != c.kind {
						continue
					}
					c.mutate(op)
					_, _, err := ProjectionModelOf(module, fn, *op)
					if err == nil || !strings.Contains(err.Error(), c.want) {
						t.Fatalf("got %v, want %q", err, c.want)
					}
					return
				}
			}
			t.Fatalf("no %s in %s", c.kind, c.function)
		})
	}
}
