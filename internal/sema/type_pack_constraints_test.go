package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const constrainedPackPrelude = `module main
interface Sized { fn Size() int }
interface Named { fn Name() string }
type A struct { n: int }
type B struct { n: int }
type C struct { n: int }
impl A implements Sized, Named { fn Size() int { return n }
fn Name() string { return "a" } }
impl B implements Sized { fn Size() int { return n } }
impl C { fn Size() int { return n } }
fn Sum[...T: Sized](values: ...ref T) int { let mut t := 0
for v in values { t += v.Size() }
return t }
fn Both[...T: Sized & Named](values: ...ref T) int { if values.Len == 0 { return 0 }
return Sum(values...) }
`

// A constraint on a type pack holds for every element: the body may use it, a
// call checks each position, and a template forwards its pack only to a
// template whose constraints its own pack declares.
// Rules: rules/declarations/generics.md — §§ 12, 14, 16A(4);
// rules/compiler/monomorphization.md — § 5.4.
func TestTypePackConstraints(t *testing.T) {
	for name, test := range map[string]struct{ source, want string }{
		"every element conforms":    {"fn Use(a: ref A, b: ref B) int { return Sum(a, b, a) + Sum() }", ""},
		"narrower forward":          {"fn Use(a: ref A) int { return Both(a, a) }", ""},
		"member shape is not proof": {"fn Use(a: ref A, c: ref C) int { return Sum(a, c) }", "type C does not satisfy constraint Sized for T"},
		"every conjunct":            {"fn Use(a: ref A, b: ref B) int { return Both(a, b) }", "type B does not satisfy constraint Named for T"},
		"undeclared member":         {"fn Bad[...T: Sized](values: ...ref T) int { for v in values { discard v.Name() }\nreturn 0 }", "Name"},
		"weaker forwarding pack":    {"fn Bad[...T: Sized](values: ...ref T) int { return Both(values...) }", "type pack T does not satisfy constraint Named for T"},
		"unconstrained forward":     {"fn Bad[...T](values: ...ref T) int { return Sum(values...) }", "type pack T does not satisfy constraint Sized for T"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, constrainedPackPrelude+test.source+"\n")
			var found []Error
			for _, err := range errors {
				if err.Severity == diagnostics.SeverityError {
					found = append(found, err)
				}
			}
			if test.want == "" {
				if len(found) != 0 {
					t.Fatal(found)
				}
				return
			}
			if len(found) != 1 || !strings.Contains(found[0].Message, test.want) {
				t.Fatalf("want one error with %q, got %v", test.want, found)
			}
			if strings.Contains(name, "forward") && found[0].ID != diagnostics.GenericTypeConstraintUnsatisfied {
				t.Fatal(found[0].ID)
			}
		})
	}
}

// A forward that becomes concrete only inside a demanded template is proved at
// the source call, for a `[T]` body, a pack loop and a chain of both.
// Rules: rules/declarations/functions.md — § 38A(4)(6), (10)(2);
// rules/compiler/monomorphization.md — §§ 6.1-6.4, 7.2.
func TestTypePackForwardsInDemandedTemplates(t *testing.T) {
	const prelude = `module main
fn Two(a: ref int, b: ref int) uint { if *a == *b { return 2 }
return 0 }
fn Fwd[...T](values: ...ref T) uint { return Two(values...) }
fn Once[T](v: ref T) uint { return Fwd(v) }
fn Pair[T](v: ref T) uint { return Fwd(v, v) }
fn Each[...T](values: ...ref T) uint { let mut n: uint := 0
for v in values { n += Pair(v) }
return n }
`
	for name, test := range map[string]struct {
		body string
		want []string
	}{
		"valid chain":         {"let a := 1\nlet b := 2\nreturn Each(ref a, ref b)", nil},
		"undemanded template": {"return 0", nil},
		"arity":               {"let a := 1\nreturn Once(ref a)", []string{"Two expects 2 arguments, but this specialization expands to 1"}},
		"one loop position":   {"let a := 1\nlet s := \"x\"\nreturn Each(ref a, ref s)", []string{"pack position 0 of type string cannot be passed to parameter a of type ref int"}},
		"two source calls":    {"let a := 1\nlet s := \"x\"\nreturn Once(ref a) + Pair(ref s)", []string{"expands to 1", "of type string"}},
	} {
		t.Run(name, func(t *testing.T) {
			var found []Error
			for _, err := range analyzeSourceRaw(t, prelude+"fn Use() uint { "+test.body+" }\n") {
				if err.Severity == diagnostics.SeverityError {
					found = append(found, err)
				}
			}
			if len(found) != len(test.want) {
				t.Fatalf("want %v, got %v", test.want, found)
			}
			for index, want := range test.want {
				// Use begins on line 10; the forwarding call is the related site.
				if !strings.Contains(found[index].Message, want) || found[index].Line < 10 || found[index].PreviousLine != 4 {
					t.Fatalf("want %q at the source call, got %+v", want, found[index])
				}
			}
		})
	}
}
