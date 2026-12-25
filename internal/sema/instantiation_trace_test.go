package sema

import (
	"reflect"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const instantiationTraceTemplates = `module main
@noCopy
type Held struct {
    n: int
}
fn Inner[A, B](p: RawPtr[A], q: RawPtr[B], n: int) void {
    if n > 0 {
        Inner[B, A](q, p, n - 1)
    }
    unsafe {
        discard p.Read()
    }
}
fn Middle[T](p: RawPtr[T]) void {
    unsafe {
        Inner[int, T](null, p, 1)
    }
}
fn Side[T](p: RawPtr[T]) void {
    unsafe {
        Inner[int, T](null, p, 2)
    }
}
fn Outer[T](p: RawPtr[T]) void {
    Middle[T](p)
    Side[T](p)
}
`

// A failure of a nested specialization is reported once per concrete call,
// with the first chain in source order. The failing specialization here is
// only reached by a recursion that swaps its arguments.
// Rules: rules/compiler/monomorphization.md — §§ 20.3–20.5, 21, 23.13.
func TestNestedInstantiationTrace(t *testing.T) {
	source := instantiationTraceTemplates + "fn main() void {\n    unsafe {\n        Outer[Held](null)\n        Outer[int](null)\n    }\n}\n"
	for range 5 {
		errors := analyzeSourceRaw(t, source)
		if len(errors) != 1 || errors[0].ID != diagnostics.RawPointerInvalidOperation || errors[0].Line != strings.Count(source[:strings.Index(source, "Outer[Held]")], "\n")+1 {
			t.Fatalf("want one error at the concrete call, got %v", errors)
		}
		var trace []string
		for _, note := range errors[0].DiagnosticProvenance().Notes {
			trace = append(trace, note.Message)
		}
		if want := []string{"while instantiating Outer[Held]", "-> Middle[Held]", "-> Inner[int, Held]", "-> Inner[Held, int]"}; !reflect.DeepEqual(trace, want) {
			t.Fatalf("trace %q, want %q", trace, want)
		}
	}
}

// An error of the template itself is reported at the template only, however
// many specializations are demanded.
// Rules: rules/compiler/monomorphization.md — §§ 5.1, 20.2.
func TestTemplateErrorIsReportedOnce(t *testing.T) {
	errors := analyzeSourceRaw(t, `module main
fn Broken[T](v: T) int {
    discard v
    return "text"
}
fn main() int {
    return Broken[int](1) + Broken[bool](true) + Broken[string]("a")
}
`)
	if len(errors) != 1 || errors[0].Line != 4 || len(errors[0].Instantiations) != 0 {
		t.Fatalf("want one error in the template, got %v", errors)
	}
}

// Explicit arguments give null and None their target type.
// Rules: rules/declarations/generics.md — §§ 18, 20; rules/platform/ffi.md — § 11.
func TestExplicitArgumentsGiveArgumentContext(t *testing.T) {
	const templates = "module main\nfn Take[T](p: RawPtr[T], o: Option[T]) void {\n    discard p\n    discard o\n}\nfn main() void {\n    unsafe {\n        "
	if errors := analyzeSourceRaw(t, templates+"Take[int](null, None)\n    }\n}\n"); len(errors) != 0 {
		t.Fatalf("explicit arguments: %v", errors)
	}
	if errors := analyzeSourceRaw(t, templates+"Take(null, None)\n    }\n}\n"); len(errors) == 0 {
		t.Fatal("nothing fixes T, but the call was accepted")
	}
}
