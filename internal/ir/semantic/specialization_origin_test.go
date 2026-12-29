package semantic

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"sec/internal/lexer"
	"sec/internal/parser"
	"sec/internal/sema"
)

const specializationOriginSource = `module main
interface Sized {
    fn Size() int
}
type Packet struct {
    n: int
}
impl Packet implements Sized {
    fn Size() int {
        return n
    }
}
type Box[T] struct {
    value: T
}
impl Box[T] {
    property First: int {
        get {
            return 1
        }
    }
    fn Pick[U](other: U) U {
        return <-other
    }
}
impl extends Packet {
    property Plain: int {
        get {
            return n
        }
    }
}
fn Inner[T: Sized](v: ref T) int {
    return v.Size()
}
fn Outer[T: Sized](v: ref T) int {
    return Inner[T](v)
}
fn main() int {
    let p := Packet{ n: 3 }
    let b := Box[int]{ value: 1 }
    let c := b.Pick[bool](true)
    if c {
        return Inner(p) + Outer(p) + p.Plain
    }
    return Outer[Packet](p)
}
`

// buildOriginModule builds source with one specialization budget.
func buildOriginModule(t *testing.T, source string, limit int) (*Module, error) {
	t.Helper()
	p := parser.New(lexer.NewWithFile(source, "origin.sec"))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		t.Fatal(p.Errors())
	}
	a := sema.NewAnalyzer()
	if errs := a.Analyze(program); len(errs) != 0 {
		t.Fatal(errs)
	}
	return Build(program, a, BuildOptions{RequestedModule: "main", MaxPackage: 19, SpecializationLimit: limit})
}

// Each specialization says what it comes from: its source-level name, the
// declaration, its constraints and every distinct call that asked for it.
// Rules: rules/compiler/generics_lowering.md — § 7;
// rules/compiler/monomorphization.md — §§ 7.2, 20.1, 20.8.
func TestSpecializationOrigin(t *testing.T) {
	module, err := buildOriginModule(t, specializationOriginSource, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(module); err != nil {
		t.Fatal(err)
	}
	origins := map[string]*SpecializationOrigin{}
	for _, fn := range module.Functions {
		if (fn.Specialization != nil) != (fn.SpecializationOrigin != nil) {
			t.Errorf("%s lacks its origin", fn.ID)
		}
		if fn.SpecializationOrigin != nil {
			origins[fn.SpecializationOrigin.Name] = fn.SpecializationOrigin
		}
	}
	inner, outer, pick := origins["Inner[Packet]"], origins["Outer[Packet]"], origins["Box[int].Pick[bool]"]
	if len(origins) != 3 || inner == nil || outer == nil || pick == nil {
		t.Fatalf("origins: %v", origins)
	}
	line := func(text string) int {
		return strings.Count(specializationOriginSource[:strings.Index(specializationOriginSource, text)], "\n") + 1
	}
	if inner.Declaration.Line != line("fn Inner") || pick.Declaration.Line != line("fn Pick") {
		t.Errorf("declarations: %v %v", inner.Declaration, pick.Declaration)
	}
	if want := []SpecializationConstraint{{Parameter: "T", Interface: "main::Sized"}}; !reflect.DeepEqual(inner.Constraints, want) {
		t.Errorf("constraints %v, want %v", inner.Constraints, want)
	}
	requesters := func(origin *SpecializationOrigin) []string {
		var found []string
		for _, request := range origin.Requests {
			found = append(found, string(request.Requester))
		}
		return found
	}
	if got := requesters(outer); !reflect.DeepEqual(got, []string{"main::main()", "main::main()"}) {
		t.Errorf("Outer is requested by %q", got)
	}
	if got := requesters(inner); len(got) != 2 || got[0] != "main::main()" || !strings.HasPrefix(got[1], "main::Outer[T=main::Packet]") {
		t.Errorf("Inner is requested by %q", got)
	}
	data, err := Serialize(module)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := Deserialize(data)
	if err != nil || Format(restored) != Format(module) {
		t.Fatalf("the origin does not survive serialization: %v", err)
	}
}

// The budget counts canonical generic specializations: neither repeated
// requests nor the accessor of an ordinary type count.
// Rules: rules/compiler/monomorphization.md — §§ 18.7, 18.8, 23.12.
func TestSpecializationCountIsStructural(t *testing.T) {
	if _, err := buildOriginModule(t, specializationOriginSource, 3); err != nil {
		t.Fatalf("three specializations exceed a budget of three: %v", err)
	}
	var limit *SpecializationLimitError
	if _, err := buildOriginModule(t, specializationOriginSource, 2); !errors.As(err, &limit) || limit.Requested != 3 {
		t.Fatalf("want the third specialization to exceed the budget, got %v", err)
	}
}

// A failure inside a nested specialization names the chain that demanded it,
// the same in every build, and keeps its own class.
// Rules: rules/compiler/monomorphization.md — §§ 20.4, 20.5, 21;
// rules/compiler/generics_lowering.md — § 8.
func TestSpecializationFailureTrace(t *testing.T) {
	source := `module main
let mut Cell := 1
fn Where() ref int { return ref Cell }
fn Inner[T](v: T) T {
    let g: fn() ref int := Where
    discard *g()
    return <-v
}
fn Outer[T](v: T) T {
    return Inner[T](<-v)
}
fn main() int {
    return Outer[int](0)
}
`
	for range 5 {
		_, err := buildOriginModule(t, source, 0)
		var trace *SpecializationTraceError
		if !errors.As(err, &trace) {
			t.Fatalf("no trace: %v", err)
		}
		if want := []string{"Outer[int] (origin.sec:13:12)", "Inner[int] (origin.sec:10:12)"}; !reflect.DeepEqual(trace.Trace, want) {
			t.Fatalf("trace %q, want %q", trace.Trace, want)
		}
	}
}
