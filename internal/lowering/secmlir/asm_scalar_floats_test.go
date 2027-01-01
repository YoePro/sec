package secmlir

import (
	"os"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/platform/target"
)

// TestAsmScalarFloatEmission retains each source float width, XMM constraint
// and explicit clobber through Semantic IR and schema-20 emission.
// Rules: rules/platform/inline_assembly.md §§18–24,30–31,37–40.
func TestAsmScalarFloatEmission(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/platform/asm_scalar_floats.sec")
	if err != nil {
		t.Fatal(err)
	}
	module, err := buildPackage19TargetSource(t, string(source), "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	wantBits := map[string]uint16{"AddSingles": 32, "AddDoubles": 64, "CopySingle": 32}
	seen := 0
	for _, fn := range module.Functions {
		for _, block := range fn.Blocks {
			for _, op := range block.Operations {
				if op.Kind != semantic.OpInlineAsm {
					continue
				}
				bits, ok := wantBits[fn.Name]
				if !ok || len(op.Results) != 1 {
					t.Fatalf("unexpected asm in %s", fn.Name)
				}
				typ, ok := module.Types.Lookup(op.Results[0].Type)
				if !ok || typ.Kind != semantic.TypeFloat || typ.BitWidth != bits || typ.TargetSize {
					t.Fatalf("%s result: %+v", fn.Name, typ)
				}
				seen++
			}
		}
	}
	if seen != len(wantBits) {
		t.Fatalf("got %d asm operations", seen)
	}
	definition, _ := target.Find(target.Target{OS: "linux", Arch: "amd64"})
	plan, err := definition.ScalarPlan()
	if err != nil {
		t.Fatal(err)
	}
	data, err := EmitWithOptions(module, plan, EmitOptions{DialectVersion: 20})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`inputs = ["xmm1", "xmm2"], outputs = ["xmm0"], clobbers = [], output_aliases = ["result"]} : (f32, f32) -> f32`,
		`inputs = ["xmm1", "xmm2"], outputs = ["xmm0"], clobbers = [], output_aliases = ["result"]} : (f64, f64) -> f64`,
		`inputs = ["xmm15"], outputs = ["xmm0"], clobbers = ["xmm14"], output_aliases = ["result"]} : (f32) -> f32`,
	} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("missing %s:\n%s", want, data)
		}
	}
}
