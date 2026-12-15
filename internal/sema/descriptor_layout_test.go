package sema

import (
	"fmt"
	"strings"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// Source slices (ref T[]), owning dynamic arrays, StringView and Owner
// resolve to the selected descriptors on 64- and 32-bit plans; a safe reference keeps its policy
// unselected at the type level and stays unsupported (layout.md §§ 21(6)-(7),
// 20(9), 22(6), 25(7)).
func TestSourceDescriptorLayouts(t *testing.T) {
	source := `module main

type Holder struct { items: int[], flag: bool }
fn View(values: ref int[]) uint { return values.Len }
fn Peek(value: ref int) void { discard value }
fn Show(view: StringView) void { discard view }
type Node struct { value: int, next: Option[Owner[Node]] }
`
	for _, check := range []struct {
		arch                string
		holder, array       string
		holderSize, arrSize int64
	}{
		{"amd64", "items@0 flag@32", "data@0 len@8 capacity@16 allocator@24", 40, 32},
		{"armv7", "items@0 flag@16", "data@0 len@4 capacity@8 allocator@12", 20, 16},
	} {
		t.Run(check.arch, func(t *testing.T) {
			definition, _ := target.Find(target.Target{OS: "linux", Arch: check.arch})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			p := parser.New(lexer.NewWithFile(source, "descriptor_layout.sec"))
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
			offsets := func(got layout.ResolvedLayout) string {
				var out []string
				for _, field := range got.Fields {
					out = append(out, fmt.Sprintf("%s@%s", field.Name, field.Offset))
				}
				return strings.Join(out, " ")
			}
			holder := r.Resolve(a.LayoutRequirementOf(a.types["Holder"]))
			if !holder.Complete() || offsets(holder) != check.holder || holder.SizeBytes.Int64() != check.holderSize {
				t.Fatalf("Holder = %s %s size=%v %v", holder.Completeness, offsets(holder), holder.SizeBytes, holder.Missing)
			}
			array, _ := r.Layout(holder.Fields[0].Layout)
			if array.Descriptor != "dynamic-array" || offsets(array) != check.array || array.SizeBytes.Int64() != check.arrSize {
				t.Fatalf("int[] = %s %s", array.Descriptor, offsets(array))
			}
			view := a.functions["View"]
			if len(view) != 1 || len(view[0].Parameters) != 1 {
				t.Fatal("View signature")
			}
			slice := r.Resolve(a.LayoutRequirementOf(view[0].Parameters[0].Type))
			if !slice.Complete() || slice.Descriptor != "slice" || slice.SizeBytes.Int64() != 2*int64(plan.PointerWidthBits/8) {
				t.Fatalf("ref int[] = %+v", slice)
			}
			show := a.functions["Show"]
			if len(show) != 1 {
				t.Fatal("Show signature")
			}
			word := int64(plan.PointerWidthBits / 8)
			if got := r.Resolve(a.LayoutRequirementOf(show[0].Parameters[0].Type)); !got.Complete() || got.Descriptor != "string-view" || got.SizeBytes.Int64() != 2*word {
				t.Fatalf("StringView = %+v", got)
			}
			// Option[Owner[Node]]: tag then the {address, domain} payload.
			node := r.Resolve(a.LayoutRequirementOf(a.types["Node"]))
			if !node.Complete() || node.SizeBytes.Int64() != 4*word || offsets(node) != fmt.Sprintf("value@0 next@%d", word) {
				t.Fatalf("Node = %s %s size=%v %v", node.Completeness, offsets(node), node.SizeBytes, node.Missing)
			}
			peek := a.functions["Peek"]
			if len(peek) != 1 {
				t.Fatal("Peek signature")
			}
			reference := r.Resolve(a.LayoutRequirementOf(peek[0].Parameters[0].Type))
			if reference.Descriptor != "reference" || reference.Completeness != layout.LayoutUnsupported || !strings.Contains(strings.Join(reference.Missing, " "), "not selected") {
				t.Fatalf("ref int = %+v", reference)
			}
		})
	}
}
