package sema

import (
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// P24-29: derived struct equality never observes padding. The resolved
// equality plan reads exactly the stored fields in declaration order, and on
// both 64- and 32-bit plans no compared field overlaps a recorded padding
// range of the struct, although the struct has interior and tail padding.
// Rules: rules/mlir/packages/sec-mlir-dialect_package24.md — § 27;
// rules/declarations/struct.md — § 13.
func TestStructEqualityNeverReadsPadding(t *testing.T) {
	source := `module main

type Record struct { flag: bool, n: int64, mark: byte }

fn Same(a: Record, b: Record) bool {
    return a == b
}
`
	for _, arch := range []string{"amd64", "armv7"} {
		t.Run(arch, func(t *testing.T) {
			definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			p := parser.New(lexer.NewWithFile(source, "equality_padding.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := NewAnalyzerWithScalarPlan(plan)
			if errors := a.Analyze(program); len(errors) != 0 {
				t.Fatal(errors)
			}
			r, err := definition.LayoutResolver()
			if err != nil {
				t.Fatal(err)
			}
			record := r.Resolve(a.LayoutRequirementOf(a.types["Record"]))
			padding, err := r.PaddingOf(record.ID)
			if err != nil || padding.PaddingFree {
				t.Fatalf("Record padding = %+v %v", padding, err)
			}
			if len(a.structEqualities) != 1 {
				t.Fatalf("equality plans = %d", len(a.structEqualities))
			}
			for _, equality := range a.structEqualities {
				if equality.Unavailable != "" || len(equality.Fields) != len(record.Fields) {
					t.Fatalf("equality plan = %+v", equality)
				}
				for position, field := range equality.Fields {
					if field.Index != position {
						t.Fatalf("field order = %+v", equality.Fields)
					}
					placed := record.Fields[field.Index]
					fieldLayout, _ := r.Layout(placed.Layout)
					start, end := placed.Offset.Int64(), placed.Offset.Int64()+fieldLayout.SizeBytes.Int64()
					for _, gap := range padding.Ranges {
						if start < gap.Offset+gap.Length && gap.Offset < end {
							t.Fatalf("field %s [%d,%d) overlaps padding %+v", placed.Name, start, end, gap)
						}
					}
				}
			}
		})
	}
}
