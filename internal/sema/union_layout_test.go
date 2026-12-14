package sema

import (
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// Source unions, Option and Result resolve to the native tagged-union layout
// on 64- and 32-bit plans: smallest tag first, declaration-index tag values,
// one shared payload area at AlignUp(tag, payloadAlign), no niche.
// Rules: rules/memory/layout.md — §§ 15(9), 16(5).
func TestSourceTaggedUnionLayouts(t *testing.T) {
	source := `module main

type Fail enum error { Bad }
type Figure union {
    Empty
    Point(uint16)
    Pair { a: uint8, b: uint32 }
}
type Holder struct { o: Option[uint32], r: Result[uint16, Fail], v: Result[void, Fail], s: Figure }
`
	for _, arch := range []string{"amd64", "armv7"} {
		t.Run(arch, func(t *testing.T) {
			definition, _ := target.Find(target.Target{OS: "linux", Arch: arch})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			p := parser.New(lexer.NewWithFile(source, "union_layout.sec"))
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
			check := func(name string, got layout.ResolvedLayout, size, align, offset int64, variants ...string) {
				t.Helper()
				if !got.Complete() || got.Kind != layout.LayoutVariant || got.SizeBytes.Int64() != size || got.AlignBytes.Int64() != align || len(got.Variants) != len(variants) {
					t.Fatalf("%s: %+v", name, got)
				}
				for index, variant := range got.Variants {
					if variant.Name != variants[index] || variant.Tag.Int64() != int64(index) || variant.Offset.Int64() != offset {
						t.Fatalf("%s variant %d: %+v", name, index, variant)
					}
				}
				if got.Fields[0].Name != "tag" || got.Fields[0].Offset.Sign() != 0 {
					t.Fatalf("%s tag: %+v", name, got.Fields)
				}
				tag, _ := r.Layout(got.Fields[0].Layout)
				if tag.SizeBytes.Int64() != 1 {
					t.Fatalf("%s tag width: %+v", name, tag)
				}
			}
			// Fail is a target-sized enum: P bytes, aligned P.
			ptr := int64(plan.PointerWidthBits / 8)
			holder := a.types["Holder"]
			check("Figure", r.Resolve(LayoutRequirementOf(a.types["Figure"])), 12, 4, 4, "Empty", "Point", "Pair")
			check("Option", r.Resolve(LayoutRequirementOf(holder.Fields[0].Type)), 8, 4, 4, "Some", "None")
			check("Result", r.Resolve(LayoutRequirementOf(holder.Fields[1].Type)), 2*ptr, ptr, ptr, "Ok", "Err")
			void := r.Resolve(LayoutRequirementOf(holder.Fields[2].Type))
			check("Result[void]", void, 2*ptr, ptr, ptr, "Ok", "Err")
			if void.Variants[0].Payload != 0 || void.Variants[1].Payload == 0 {
				t.Fatalf("void payloads %+v", void.Variants)
			}
			whole := r.Resolve(LayoutRequirementOf(holder))
			if !whole.Complete() || whole.SizeBytes.Int64() != 8+4*ptr+12+(ptr-4) || whole.Fields[3].Offset.Int64() != 8+4*ptr {
				t.Fatalf("holder %+v", whole)
			}
		})
	}
}
