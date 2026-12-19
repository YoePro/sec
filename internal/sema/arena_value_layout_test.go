package sema

import (
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// The builtin Arena resolves as the owner-selected value {base, cursor,
// capacity, allocator} (MD-168), never as an empty struct, and places as a
// field like any other pointer-aligned value; a user type spelled Arena
// keeps its own layout.
// Rules: rules/memory/layout.md — § 21(8); rules/memory/arena.md — §§ 7(5)–(7), 114A.
func TestSourceArenaValueLayout(t *testing.T) {
	source := "module main\n\ntype Holder struct {\n    flag: bool,\n    arena: Arena,\n}\n"
	for _, tc := range []struct {
		arch                 string
		size, offset, holder int64
	}{{"amd64", 32, 8, 40}, {"armv7", 16, 4, 20}} {
		t.Run(tc.arch, func(t *testing.T) {
			definition, _ := target.Find(target.Target{OS: "linux", Arch: tc.arch})
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			p := parser.New(lexer.NewWithFile(source, "arena_layout.sec"))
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
			requirement := LayoutRequirementOf(builtinTypes()["Arena"])
			if requirement.Kind != layout.LayoutDescriptor || requirement.Descriptor != "arena" {
				t.Fatalf("Arena requirement %+v", requirement)
			}
			arena := r.Resolve(requirement)
			if !arena.Complete() || arena.SizeBytes.Int64() != tc.size || len(arena.Fields) != 4 || arena.Fields[3].Name != "allocator" {
				t.Fatalf("Arena %+v", arena)
			}
			holder := r.Resolve(LayoutRequirementOf(a.types["Holder"]))
			if !holder.Complete() || holder.SizeBytes.Int64() != tc.holder || holder.Fields[1].Offset.Int64() != tc.offset {
				t.Fatalf("Holder %+v", holder)
			}
			if size, ok := a.ResolvedTypeSizeOf(builtinTypes()["Arena"]); !ok || size.Int64() != tc.size {
				t.Fatalf("Arena.SizeOf %v %v", size, ok)
			}
		})
	}
}
