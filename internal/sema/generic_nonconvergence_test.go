package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// A template that calls itself with a parameter replaced by a type properly
// containing it demands ever larger specializations, so Sema reports
// non-convergence at the call and terminates (BUG-000023). Finite cycles with
// unchanged or permuted arguments, including mutual recursion, stay valid.
//
// Rules: rules/compiler/monomorphization.md — §§ 18.3, 18.5, 18.7.
func TestGenericSelfRecursionWithGrowingArgumentIsRejected(t *testing.T) {
	errors := analyzeSourceRaw(t, `
module main

type Box[T] struct {
    Value: T,
}

fn Grow[T](value: T, n: int) int {
    if n <= 0 {
        return 0
    }
    return Grow(Box[T] { Value: value }, n - 1)
}

fn Same[T](value: T, n: int) int {
    if n <= 0 {
        return 0
    }
    return Same(<-value, n - 1)
}

fn Swap[A, B](left: A, right: B, n: int) int {
    if n <= 0 {
        return 0
    }
    return Swap(<-right, <-left, n - 1)
}

fn First[T](value: T, n: int) int {
    if n <= 0 {
        return 0
    }
    return Second(<-value, n - 1)
}

fn Second[T](value: T, n: int) int {
    return First(<-value, n)
}

fn main() int {
    return Grow(1, 3) + Same(1, 2) + Swap(1, true, 2) + First(1, 2)
}
`)
	if len(errors) != 1 || errors[0].ID != diagnostics.NonConvergingSpecialization ||
		!strings.Contains(errors[0].Message, "specializes T as Box[T]") || errors[0].Line != 12 {
		t.Fatalf("errors = %v, want one S1198 at the Grow recursion", errors)
	}
}

// Growth is found through any number of templates, but only where
// something concrete demands it. A
// by-value cycle stays a layout failure, and finite cycles stay valid.
//
// Rules: rules/compiler/monomorphization.md — §§ 18.2–18.6;
// rules/memory/layout.md — § 25(3).
func TestNonConvergenceIsProvenOverTheDemandedGraph(t *testing.T) {
	const mutual = "fn Q[A](n: int) int {\n    if n == 0 { return 0 }\n    return R[Option[A]](n - 1)\n}\nfn R[A](n: int) int {\n    if n == 0 { return 0 }\n    return Q[A](n - 1)\n}\n"
	for name, test := range map[string]struct {
		source, message string
		line            int
		id              string
	}{
		"mutual recursion": {source: mutual + "fn main() int { return Q[int](3) }", line: 5, message: "recursion through R specializes A as Option[A]"},
		"undemanded":       {source: mutual + "fn main() int { return 0 }"},
		"larger step outside the cycle": {source: "type Box[T] struct { v: T }\nfn A[T](n: int) int {\n    if n == 0 { return 0 }\n    return B[T, Box[T]](n - 1)\n}\n" +
			"fn B[U, V](n: int) int { return A[U](n) + C[V](n) }\nfn C[W](n: int) int {\n    let x: Option[W] := None\n    discard x\n    return n\n}\nfn main() int { return A[int](2) }"},
		"permuted":     {source: "fn P[A, B](n: int) int {\n    if n == 0 { return 0 }\n    return P[B, A](n - 1)\n}\nfn main() int { return P[int, bool](3) }"},
		"finite types": {source: "type Tree[T] struct { v: T, next: Tree[T][] }\ntype Flip[A, B] struct { v: A, w: B, next: Flip[B, A][] }\nfn F(a: ref Tree[int], b: ref Flip[int, int]) int { return a.v + b.v }"},
		"by-value growth": {source: "type Grow[T] struct { v: T, next: Option[Grow[Option[T]]] }\nfn F(g: ref Grow[int]) int { return g.v }",
			line: 3, message: "infinite size", id: diagnostics.RecursiveStructLayout},
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, "module main\n\n"+test.source+"\n")
			if test.message == "" {
				assertSemaErrors(t, errors, nil)
				return
			}
			id := test.id
			if id == "" {
				id = diagnostics.NonConvergingSpecialization
			}
			if len(errors) != 1 || errors[0].ID != id || errors[0].Line != test.line || !strings.Contains(errors[0].Message, test.message) {
				t.Fatalf("errors = %v, want one %s at line %d with %q", errors, id, test.line, test.message)
			}
		})
	}
}

// A template body may use only what its constraints declare. A type that has
// the needed members without declaring the conformance is neither accepted by
// the body nor as an argument.
//
// Rules: rules/compiler/monomorphization.md — §§ 5, 10; rules/declarations/generics.md — §§ 11, 14.
func TestTemplatesUseOnlyDeclaredConstraints(t *testing.T) {
	const types = `module main

interface Sized {
    fn Size() int
}
type Plain struct { n: int }
impl Plain {
    fn Size() int { return n }
}
type Declared struct { n: int }
impl Declared implements Sized {
    fn Size() int { return n }
}
fn Measure[T: Sized](v: ref T) int { return v.Size() }
`
	for name, test := range map[string]struct{ body, message string }{
		"declared conformance":  {body: "fn F(v: ref Declared) int { return Measure(ref v) }"},
		"matching members only": {body: "fn F(v: ref Plain) int { return Measure(ref v) }", message: "type Plain does not satisfy constraint Sized for T"},
		"method":                {body: "fn G[T](v: ref T) int { return v.Size() }", message: "Size"},
		"operator":              {body: "fn G[T](a: T, b: T) T { return a + b }", message: "operator + requires numeric operands"},
		"field":                 {body: "fn G[T](a: ref T) bool { return a.n == 1 }", message: "unknown member n on T"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, types+test.body+"\n")
			if test.message == "" {
				assertSemaErrors(t, errors, nil)
				return
			}
			if len(errors) == 0 || !strings.Contains(errors[0].Message, test.message) {
				t.Fatalf("errors = %v, want %q", errors, test.message)
			}
		})
	}
}
