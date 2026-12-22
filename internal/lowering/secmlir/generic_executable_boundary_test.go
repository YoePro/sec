package secmlir

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"sec/internal/ir/semantic"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// executableGenericInput obtains compiler-owned generic facts from source;
// negative tests alter IR only after the source has passed Sema and closure.
// Rules: rules/compiler/generics_lowering.md — §§4,7–8.
func executableGenericInput(t *testing.T, file string, width uint16) (*semantic.Module, error) {
	t.Helper()
	data, err := os.ReadFile("../../../testdata/generics/closure_boundary/" + file)
	if err != nil {
		t.Fatal(err)
	}
	parsed := parser.New(lexer.NewWithFile(string(data), file)).Parse()
	if parsed.HasErrors {
		t.Fatal(parsed.Diagnostics)
	}
	a := sema.NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: width})
	if errs := a.Analyze(parsed.Program); len(errs) != 0 {
		t.Fatal(errs)
	}
	return semantic.Build(parsed.Program, a, semantic.BuildOptions{RequestedModule: "main", MaxPackage: 17})
}

// Every supported executable schema requires concrete types, signatures,
// specialization metadata and selected operations. No schema downgrade or
// target width may admit template parameters or deferred constraint dispatch.
// Rules: rules/compiler/generics_lowering.md — §§4,7–8;
// rules/compiler/monomorphization.md — §§13.1–13.6.
func TestGenericExecutableEmissionBoundary(t *testing.T) {
	mutations := []struct {
		name   string
		change func(*semantic.Module)
	}{
		{"parameter", func(m *semantic.Module) { m.Types.Intern(semantic.Type{Kind: "generic", Name: "T"}) }},
		{"partial nominal", func(m *semantic.Module) {
			m.Types.Intern(semantic.Type{Kind: semantic.TypeStruct, Name: "Partial", TypeArgs: []semantic.TypeID{99999}})
		}},
		{"signature", func(m *semantic.Module) { m.Functions[0].ReturnType = 99999 }},
		{"ownership", func(m *semantic.Module) { m.Structs[0].CopyClassification = "conditional" }},
		{"specialization", func(m *semantic.Module) {
			for _, f := range m.Functions {
				if f.Specialization != nil {
					f.Specialization.Arguments[0].Type = 99999
					return
				}
			}
			panic("missing fixture specialization")
		}},
		{"constraint operation", func(m *semantic.Module) {
			b := m.Functions[0].Blocks[0]
			b.Operations = append([]semantic.Operation{{Kind: "generic.constraint.call"}}, b.Operations...)
		}},
		{"unresolved call target", func(m *semantic.Module) {
			for _, f := range m.Functions {
				for _, b := range f.Blocks {
					for i := range b.Operations {
						if b.Operations[i].Kind == semantic.OpDirectCall {
							b.Operations[i].Callee = "template.T.Size"
							return
						}
					}
				}
			}
			panic("missing fixture call")
		}},
	}
	for _, width := range []uint16{32, 64} {
		for schema := uint32(11); schema <= 16; schema++ {
			t.Run(fmt.Sprintf("%d/schema%d", width, schema), func(t *testing.T) {
				good, err := executableGenericInput(t, "emission.sec", width)
				if err != nil {
					t.Fatal(err)
				}
				first, err := EmitWithOptions(good, testPlan(width), EmitOptions{DialectVersion: schema})
				if schema < 13 {
					var boundary *UnsupportedLoweringError
					if first != nil || !errors.As(err, &boundary) {
						t.Fatal("older schema lost its ownership-operation boundary", err)
					}
				} else if err != nil || len(first) == 0 {
					t.Fatal("concrete generic rejected", err)
				}
				for _, mutation := range mutations {
					t.Run(mutation.name, func(t *testing.T) {
						m, err := executableGenericInput(t, "emission.sec", width)
						if err != nil {
							t.Fatal(err)
						}
						mutation.change(m)
						output, err := EmitWithOptions(m, testPlan(width), EmitOptions{DialectVersion: schema})
						var gap *UnsupportedLoweringError
						if err == nil || output != nil || errors.As(err, &gap) {
							t.Fatalf("unresolved compiler IR admitted or classified as a representation gap: %q, %v", output, err)
						}
					})
				}
			})
		}
	}
}

// A constraint call is a direct call of the method the concrete argument
// implements the requirement with: no dictionary, no interface value and no
// dispatch reaches the module.
// Rules: rules/compiler/monomorphization.md — §§10.2–10.3;
// rules/compiler/generics_lowering.md — §§3–4,8.
func TestGenericConstraintCallsAreDirect(t *testing.T) {
	for _, width := range []uint16{32, 64} {
		m, err := executableGenericInput(t, "constraint_boundary.sec", width)
		if err != nil {
			t.Fatal(err)
		}
		size, direct := semantic.FunctionID(""), 0
		for _, fn := range m.Functions {
			if strings.Contains(string(fn.ID), "Size") {
				size = fn.ID
			}
		}
		for _, fn := range m.Functions {
			for _, block := range fn.Blocks {
				for _, op := range block.Operations {
					if op.Kind == semantic.OpDirectCall && size != "" && op.Callee == size {
						direct++
					}
				}
			}
		}
		if direct != 1 {
			t.Fatalf("width %d: %d direct calls of %q, want 1", width, direct, size)
		}
	}
}
