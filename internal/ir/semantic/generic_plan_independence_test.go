package semantic

import (
	"fmt"
	"os"
	"testing"

	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

// Concrete nested generic identity and raw-pointer/target-sized type edges
// close without size, alignment, offset, ABI or machine-symbol information.
// Selected physical plans must not redefine that semantic type/specialization.
// Rules: rules/compiler/monomorphization.md — §§13.2–13.4;
// rules/compiler/generics_lowering.md — §§4–5.
func TestGenericClosurePlanIndependence(t *testing.T) {
	source, err := os.ReadFile("../../../testdata/generics/closure_boundary/layout_independent.sec")
	if err != nil {
		t.Fatal(err)
	}
	var ids string
	for _, width := range []uint16{0, 32, 64} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			p := parser.New(lexer.NewWithFile(string(source), "layout_independent.sec"))
			program := p.ParseProgram()
			if len(p.Errors()) != 0 {
				t.Fatal(p.Errors())
			}
			a := sema.NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: width})
			if errs := a.Analyze(program); len(errs) != 0 {
				t.Fatal(errs)
			}
			module, err := Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 17})
			if err != nil {
				t.Fatal(err)
			}
			if err := VerifyTypeConcreteness(module.Types); err != nil {
				t.Fatal(err)
			}
			if err := Verify(module); err != nil {
				t.Fatal(err)
			}
			if len(specializationIDs(module)) != 1 {
				t.Fatal("missing concrete generic demand")
			}
			key := ""
			for _, fn := range module.Functions {
				if fn.Specialization != nil {
					key = string(fn.ID)
				}
			}
			if ids == "" {
				ids = key
			} else if key != ids {
				t.Fatal("plan-dependent semantic specialization", key, ids)
			}
			wire, err := Serialize(module)
			if err != nil {
				t.Fatal(err)
			}
			restored, err := Deserialize(wire)
			if err != nil {
				t.Fatal(err)
			}
			if err := VerifyTypeConcreteness(restored.Types); err != nil {
				t.Fatal(err)
			}
		})
	}
	if err := VerifyTypeConcreteness(nil); err == nil {
		t.Fatal("missing type table accepted")
	}
}

// Semantic array extents and required nested types must close even when
// physical width and layout are deliberately deferred to the selected plan.
// Rules: rules/compiler/monomorphization.md — §§13.2–13.4;
// rules/compiler/generics_lowering.md — §§4–5.
func TestGenericClosureRequiresSemanticShape(t *testing.T) {
	for _, typ := range []Type{
		{Kind: TypeArray, Element: 1, Length: "N"},
		{Kind: TypeNamed, Name: "Box"},
		{Kind: TypeResult, Success: 1},
		{Kind: TypeRawPointer},
	} {
		table := NewTypeTable()
		table.Intern(Type{Kind: TypeInt, Name: "int", TargetSize: true})
		table.Intern(typ)
		if err := VerifyTypeConcreteness(table); err == nil {
			t.Fatal("unresolved semantic shape passed closure", typ)
		}
	}
}
