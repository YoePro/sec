package sema

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// TestPublishedDecimalStatics preserves representation, target grid and detached
// CTE snapshots at every analysis depth, independent of later runtime writes.
// Rules: rules/compiler/compile_time_evaluation.md — §§32,47;
// rules/declarations/static.md — §§15–16; MD-049 §§12–13.
func TestPublishedDecimalStatics(t *testing.T) {
	data, err := os.ReadFile("../../testdata/semantic_ir/decimal_statics/matrix.sec")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range []string{"armv7", "amd64"} {
		definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
		plan, _ := definition.ScalarPlan()
		for _, depth := range []AnalysisDepth{AnalysisInteractive, AnalysisStandard, AnalysisDeep} {
			t.Run(arch+"/"+string(depth), func(t *testing.T) {
				parsed := parser.New(lexer.NewWithFile(string(data), "decimal_statics.sec")).Parse()
				if parsed.HasErrors {
					t.Fatal(parsed.Diagnostics)
				}
				a := NewAnalyzerWithScalarPlanAndDepth(plan, depth)
				if errors := a.Analyze(parsed.Program); len(errors) != 0 {
					t.Fatal(errors)
				}
				statics := a.ResolvedStaticDeclarations()
				if len(statics) != 12 {
					t.Fatal("missing materializations", len(statics))
				}
				want := map[string]string{"Scaled": "120/2", "Short": "12/1", "Zero": "0/3", "Negative": "-1230/2", "Power": "1/-3", "Wide": "922337203685477580812345/0", "Fixed": "150/2", "Made": "120/2", "Mutable": "450/2", "saved": "120/2"}
				encoded, err := json.Marshal(statics)
				if err != nil {
					t.Fatal(err)
				}
				for _, s := range statics {
					if pair, check := want[s.Name]; check {
						value := s.Initializer.Scalar
						if value == nil || value.Decimal == nil || fmt.Sprintf("%s/%d", value.Decimal.Coefficient, value.Decimal.Scale) != pair {
							t.Fatalf("%s lost scale-bearing value: %+v", s.Name, value)
						}
						delete(want, s.Name)
					}
					var mutate func(ResolvedStaticInitializer)
					mutate = func(value ResolvedStaticInitializer) {
						if value.Scalar != nil && value.Scalar.Decimal != nil {
							value.Scalar.Decimal.Coefficient.SetInt64(999)
							value.Scalar.Decimal.Scale = 99
						}
						for _, child := range value.Components {
							mutate(child)
						}
						if value.Variant != nil && value.Variant.Payload != nil {
							mutate(*value.Variant.Payload)
						}
					}
					mutate(s.Initializer)
				}
				if len(want) != 0 {
					t.Fatal("missing declared statics", want)
				}
				after, err := json.Marshal(a.ResolvedStaticDeclarations())
				if err != nil {
					t.Fatal(err)
				}
				if string(after) != string(encoded) {
					t.Fatal("published decimal initializer aliases canonical facts")
				}
			})
		}
	}
}

// TestInvalidDecimalStaticsPublishNoValue keeps proven grid/width failures as
// compile-time diagnostics rather than inventing a rounded static initializer.
// Rules: rules/declarations/static.md — §§15–16; MD-049 §§12–13.
func TestInvalidDecimalStaticsPublishNoValue(t *testing.T) {
	for _, name := range []string{"grid_invalid.sec", "width_invalid.sec"} {
		data, err := os.ReadFile("../../testdata/semantic_ir/decimal_statics/" + name)
		if err != nil {
			t.Fatal(err)
		}
		parsed := parser.New(lexer.NewWithFile(string(data), name)).Parse()
		if parsed.HasErrors {
			t.Fatal(parsed.Diagnostics)
		}
		a := NewAnalyzer()
		if errors := a.Analyze(parsed.Program); len(errors) == 0 {
			t.Fatal("accepted", name)
		}
		for _, s := range a.ResolvedStaticDeclarations() {
			if s.Initializer.Scalar != nil {
				t.Fatal("invalid declaration published a value", s)
			}
		}
	}
}
