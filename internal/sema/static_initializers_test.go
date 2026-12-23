package sema

import (
	"os"
	"sec/internal/layout"
	"sec/internal/lexer"
	"sec/internal/parser"
	"strings"
	"testing"
)

// Static materialization uses initial values and canonical definition bindings,
// including forward and function-local dependencies. Published values are isolated.
// Rules: rules/declarations/static.md §§3–4,15–16; rules/compiler/compile_time_evaluation.md §47.
func TestResolvedStaticScalarInitializers(t *testing.T) {
	file := "../../testdata/semantic_ir/static_cte/scalars.sec"
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, width := range []uint16{32, 64} {
		p := parser.New(lexer.NewWithFile(string(source), file))
		program := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatal(p.Errors())
		}
		a := NewAnalyzerWithScalarPlan(layout.ResolvedScalarPlan{PointerWidthBits: width})
		if errs := a.Analyze(program); len(errs) > 0 {
			t.Fatal(errs)
		}
		expected := map[string]string{"Base": "42", "Forward": "52", "Later": "10", "Negative": "-3", "Remainder": "-1", "Bits": "4099", "Count": "42", "InitialCount": "43", "Shadow::Seed": "3", "Shadow::Local": "6", "Step::calls": "6", "Other::Seed": "5", "Other::Local": "10", "WideSeed": "1606938044258990275541962092341162602522202993782792835301376", "Wide": "3213876088517980551083924184682325205044405987565585670602752"}
		for _, binding := range a.ResolvedStaticDeclarations() {
			name := binding.Name
			if binding.Function != "" {
				name = binding.Function + "::" + name
			}
			if name == "Ready" || name == "IsRounded" {
				want := name == "Ready" || width == 32
				if binding.Initializer.Bool == nil || *binding.Initializer.Bool != want {
					t.Fatalf("%d %s: %+v", width, name, binding.Initializer)
				}
				*binding.Initializer.Bool = !want
				actual, _ := a.ResolvedStaticOf(binding.Declaration.Name)
				if *actual.Initializer.Bool != want {
					t.Fatal("mutable bool snapshot")
				}
				continue
			}
			want, exists := expected[name]
			if !exists || binding.Initializer.Integer == nil || binding.Initializer.Integer.String() != want {
				t.Fatalf("%d %s initializer %+v want %s", width, name, binding.Initializer, want)
			}
			binding.Initializer.Integer.SetInt64(999)
			again, _ := a.ResolvedStaticOf(binding.Declaration.Name)
			if again.Initializer.Integer.String() != want {
				t.Fatal("mutable integer snapshot")
			}
			delete(expected, name)
		}
		if len(expected) > 0 {
			t.Fatal("missing initializers", expected)
		}
		if errs := a.Analyze(program); len(errs) > 0 {
			t.Fatal(errs)
		}
		for _, binding := range a.ResolvedStaticDeclarations() {
			if binding.Initializer.Integer != nil && binding.Initializer.Integer.Int64() == 999 {
				t.Fatal("facts leaked across analysis")
			}
		}
	}
}

// Invalid source never publishes materialization facts, nor falls back to a
// runtime initializer. Rules: rules/declarations/static.md §§15–16.
func TestInvalidStaticScalarInitializers(t *testing.T) {
	for _, name := range []string{"overflow_invalid.sec", "cycle_invalid.sec", "capture_invalid.sec", "runtime_invalid.sec"} {
		file := "../../testdata/semantic_ir/static_cte/" + name
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		p := parser.New(lexer.NewWithFile(string(data), file))
		program := p.ParseProgram()
		if len(p.Errors()) > 0 {
			t.Fatal(p.Errors())
		}
		a := NewAnalyzer()
		if errors := a.Analyze(program); len(errors) == 0 {
			t.Fatalf("accepted %s", name)
		}
		for _, binding := range a.ResolvedStaticDeclarations() {
			if binding.Initializer.Integer != nil || binding.Initializer.Bool != nil {
				t.Fatalf("invalid initializer published: %s", name)
			}
		}
	}
}

// static.md § 16: initialization order does not depend on source order, also
// when the type comes from the initializer; a cycle is still reported.
// Rules: rules/declarations/static.md — §§ 3, 6, 16.
func TestUntypedStaticsReadLaterStatics(t *testing.T) {
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, `module main
static let A := B + 1
static let B := C
static let C := 5
type K struct { n: int }
impl K {
    static let X := K.Y
    static let Y := 2.5
}
`)
	if len(errs) != 0 {
		t.Fatalf("errors = %v", errs)
	}
	for name, want := range map[string]string{"A": "int", "B": "int", "K.X": "decimal"} {
		if symbol, ok := analyzer.symbols.lookup(name); !ok || typeDisplayName(symbol.Type) != want {
			t.Fatalf("%s = %s, want %s", name, typeDisplayName(symbol.Type), want)
		}
	}
	_, errs = analyzeSourceWithAnalyzerRaw(t, "module main\nstatic let A := B\nstatic let B := A\n")
	if len(errs) == 0 || !strings.Contains(errs[len(errs)-1].Message, "cyclic static initialization: A -> B -> A") {
		t.Fatalf("errors = %v", errs)
	}
}

// The static storage of a generic owner is read before its declaration under
// its template type, which every concrete instance substitutes; a cycle is
// reported once.
//
// Rules:
//   - rules/declarations/static.md — §§ 6, 14, 16
//   - rules/declarations/generics.md — §§ 8, 17
func TestUntypedStaticsOfAGenericOwnerReadLaterStatics(t *testing.T) {
	analyzer, errs := analyzeSourceWithAnalyzerRaw(t, `module main
type Box[T] struct { value: T }
impl Box[T] {
    static let A := Box[T].B + 1
    static let B := Box[T].C
    static let C := 5
    static let D := Box[T].E
    static let E: Option[T] := None
}
static let Read := Box[bool].D
`)
	if len(errs) != 0 {
		t.Fatalf("errors = %v", errs)
	}
	for name, want := range map[string]string{"Box.A": "int", "Box.B": "int", "Box.D": "Option[T]", "Read": "Option[bool]"} {
		if symbol, ok := analyzer.symbols.lookup(name); !ok || typeDisplayName(symbol.Type) != want {
			t.Errorf("%s = %s, want %s", name, typeDisplayName(symbol.Type), want)
		}
	}
	_, errs = analyzeSourceWithAnalyzerRaw(t, `module main
type Box[T] struct { value: T }
impl Box[T] {
    static let A := Box[T].B
    static let B := Box[T].A
}
`)
	if len(errs) != 1 || !strings.Contains(errs[0].Message, "cyclic static initialization: Box.A -> Box.B -> Box.A") {
		t.Fatalf("errors = %v", errs)
	}
}
