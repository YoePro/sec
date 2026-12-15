package sema

import (
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/platform/target"
)

// The MD-019 § 11 layout rows resolve through the one canonical resolver
// from Sema's validated modifiers on Linux, Windows and a 32-bit plan.
// Rules: rules/memory/layout.md — §§ 27(6), 28(5)-(6), 29(5), 47.3(4);
// rules/declarations/struct.md — § 15A; MD-019 correction § 11.
func TestExplicitStructLayoutsResolve(t *testing.T) {
	source := `module main

type Plain struct { a: uint8, b: uint32 }
type Wide struct minAlign(16) { x: uint8 }
type FieldMin struct { a: uint8, b: uint8 minAlign(32) }
type Packed struct pack(1) { a: uint8, b: uint32, c: uint64 }
type PackedMin struct pack(1) minAlign(8) { a: uint8, b: uint32, c: uint64 }
type PackedField struct pack(1) { a: uint8, b: uint32 minAlign(8) }
type Block struct minAlign(16) { value: uint64 }
type Container struct pack(1) { tag: byte, block: Block }
type Offset struct { a: uint8 byteOffset(0), b: uint32 byteOffset(8) }
type Outer struct { lead: byte, inner: Packed }
`
	type want struct {
		size, align int64
		offsets     []int64
	}
	cases := map[string]want{
		"Plain":       {8, 4, []int64{0, 4}},
		"Wide":        {16, 16, []int64{0}},
		"FieldMin":    {64, 32, []int64{0, 32}},
		"Packed":      {13, 1, []int64{0, 1, 5}},
		"PackedMin":   {16, 8, []int64{0, 1, 5}},
		"PackedField": {16, 8, []int64{0, 8}},
		"Container":   {32, 16, []int64{0, 16}},
		"Offset":      {12, 4, []int64{0, 8}},
		"Outer":       {14, 1, []int64{0, 1}},
	}
	for _, platform := range []target.Target{{OS: "linux", Arch: "amd64"}, {OS: "windows", Arch: "amd64"}, {OS: "linux", Arch: "armv7"}} {
		t.Run(platform.OS+"-"+platform.Arch, func(t *testing.T) {
			definition, ok := target.Find(platform)
			if !ok {
				t.Fatal("target missing")
			}
			plan, err := definition.ScalarPlan()
			if err != nil {
				t.Fatal(err)
			}
			result := parser.New(lexer.NewWithFile(source, "explicit.sec")).Parse()
			if result.HasErrors {
				t.Fatalf("parse: %+v", result.Diagnostics)
			}
			a := NewAnalyzerWithScalarPlan(plan)
			if errs := a.Analyze(result.Program); len(errs) != 0 {
				t.Fatal(errs)
			}
			r, err := definition.LayoutResolver()
			if err != nil {
				t.Fatal(err)
			}
			for name, expected := range cases {
				got := r.Resolve(a.LayoutRequirementOf(a.types[name]))
				if !got.Complete() || got.SizeBytes.Int64() != expected.size || got.AlignBytes.Int64() != expected.align || len(got.Fields) != len(expected.offsets) {
					t.Fatalf("%s: %+v", name, got)
				}
				for index, offset := range expected.offsets {
					if got.Fields[index].Offset.Int64() != offset {
						t.Fatalf("%s field %d at %s, want %d", name, index, got.Fields[index].Offset, offset)
					}
				}
			}
			// Without the analyzer's modifiers the plain mapping keeps the
			// natural placement; only the analyzer view is the explicit one.
			if natural := r.Resolve(LayoutRequirementOf(a.types["Wide"])); natural.AlignBytes.Int64() != 1 {
				t.Fatalf("free mapping invented modifiers: %+v", natural)
			}
		})
	}
}
