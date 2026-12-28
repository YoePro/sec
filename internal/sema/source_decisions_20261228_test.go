package sema

import (
	"strings"
	"testing"
)

// decidedSource is one program of the owner decisions of 2026-12-28 with the
// diagnostics it must give, each as the parts its message or help contains.
type decidedSource struct {
	name   string
	source string
	want   [][]string
}

// checkDecidedSources analyzes every program and compares its diagnostics.
func checkDecidedSources(t *testing.T, cases []decidedSource) {
	t.Helper()
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, "module main\n"+test.source)
			if len(errors) != len(test.want) {
				t.Fatalf("got %d diagnostics, want %d: %+v", len(errors), len(test.want), errors)
			}
			for index, parts := range test.want {
				text := errors[index].ID + " " + errors[index].Message + " " + errors[index].Help
				for _, part := range parts {
					if !strings.Contains(text, part) {
						t.Errorf("diagnostic %q lacks %q", text, part)
					}
				}
			}
		})
	}
}

// A type nested in a generic implementation is one type per instance of its
// owner, whether or not it uses the owner's parameters.
// Rules: rules/declarations/generics.md — § 23A; rules/declarations/impl.md — §§ 9-10.
func TestNestedTypesBelongToOneGenericInstance(t *testing.T) {
	const box = `
type Box[T] struct { item: T }
impl Box[T] {
    type Mark struct { item: T }
    type Plain struct { count: int }
    enum Kind { Full, Empty }
    fn Marked() Mark { return Mark { item: self.item } }
    fn Counted() Plain { return Plain { count: 1 } }
    fn State() Kind { return Kind.Full }
}
`
	checkDecidedSources(t, []decidedSource{
		{"written with the owner's arguments", box + `
fn Use(box: Box[int]) int {
    let mark: Box[int].Mark := box.Marked()
    let plain: Box[int].Plain := box.Counted()
    let made := Box[int].Mark { item: 4 }
    if box.State() == Box[int].Kind.Full { return mark.item + made.item }
    return plain.count
}`, nil},
		{"another instance is another type", box + `
fn Use(box: Box[int]) void {
    let mark: Box[bool].Mark := box.Marked()
}`, [][]string{{"Box[bool].Mark", "Box[int].Mark"}}},
		{"also without the parameter", box + `
fn Use(box: Box[int]) void {
    let plain: Box[bool].Plain := box.Counted()
}`, [][]string{{"Box[bool].Plain", "Box[int].Plain"}}},
		{"the template names no type", box + `
fn Use(mark: Box.Mark) void {
}`, [][]string{{"must be named as Box[T].Mark"}}},
		{"arguments on an owner that takes none", `
type Car struct { id: int }
impl Car {
    type Engine struct { power: int }
}
fn Use(engine: Car[int].Engine) void {
}`, [][]string{{"Car is not generic"}}},
	})
}

// A type whose stored parts demand ever larger instances of itself is rejected
// at its declaration, unused as well; finite recursion through indirection is not.
// Rules: rules/compiler/monomorphization.md — § 18.5; rules/declarations/generics.md — § 24.
func TestNonConvergingTypesAreRejected(t *testing.T) {
	checkDecidedSources(t, []decidedSource{
		{"direct growth", `
type Grow[T] struct { value: T, next: Grow[Option[T]][] }`, [][]string{{"S1198", "Grow", "Option[T]", "never converge"}}},
		{"growth through another type", `
type A[T] struct { value: T, next: B[T][] }
type B[T] struct { value: T, next: A[Option[T]][] }`, [][]string{{"S1198", "never converge"}}},
		{"linked list", `
type Node[T] struct { value: T, next: Node[T][] }
fn Use(node: ref Node[int]) int { return node.value }`, nil},
		{"finite cycle of swapped arguments", `
type Swap[A, B] struct { first: A, second: B, next: Swap[B, A][] }`, nil},
	})
}

// Only _ matches the rest: a bare name that is no variant is an error.
// Rules: rules/control-flow/flowcontrol_match.md — §§ 6(2a), 39.
func TestOnlyUnderscoreMatchesTheRest(t *testing.T) {
	const kind = `
type K enum { A, B }
`
	checkDecidedSources(t, []decidedSource{
		{"unknown name", kind + `
fn Use(k: K) int {
    match k {
        A => { return 1 }
        other => { return 2 }
        _ => { return 3 }
    }
    return 4
}`, [][]string{{"K has no variant other", "write _"}}},
		{"underscore", kind + `
fn Use(k: K) int {
    match k {
        A => { return 1 }
        _ => { return 2 }
    }
}`, nil},
	})
}

// A type with its own free, or a part that has one, derives no equality; an
// ordinary comparison method serves instead.
// Rules: rules/foundations/operators.md — § 51(7).
func TestCustomFreeDerivesNoEquality(t *testing.T) {
	const handle = `
type Handle struct { id: int }
impl Handle {
    fn Equals(other: ref Handle) bool { return self.id == other.id }
    free { }
}
`
	checkDecidedSources(t, []decidedSource{
		{"direct", handle + `
fn Same() bool {
    let a := Handle { id: 1 }
    let b := Handle { id: 1 }
    return a == b
}`, [][]string{{"S1019", "Handle has its own free", "Equals"}}},
		{"through a field", handle + `
type Pair struct { first: Handle, count: int }
fn Same() bool {
    let a := Pair { first: Handle { id: 1 }, count: 1 }
    let b := Pair { first: Handle { id: 1 }, count: 1 }
    return a == b
}`, [][]string{{"S1019", "Handle has its own free"}}},
		{"by method", handle + `
fn Same(a: ref Handle, b: ref Handle) bool { return a.Equals(b) }`, nil},
	})
}

// A named type over bool is a condition and a logical operand; the operators
// return plain bool and nothing else converts.
// Rules: rules/foundations/operators.md — §§ 15.3, 75; rules/control-flow/flowcontrol_if.md — § 4.
func TestNamedBoolIsACondition(t *testing.T) {
	const flag = `
type Flag bool
`
	checkDecidedSources(t, []decidedSource{
		{"conditions and operators", flag + `
fn Use(f: Flag, b: bool) bool {
    if f { return !f }
    while f { break }
    return f && b || !f
}`, nil},
		{"the result is plain bool", flag + `
fn Use(f: Flag) Flag { return f && f }`, [][]string{{"bool", "Flag"}}},
		{"no implicit conversion", flag + `
fn Use(f: Flag) bool { return f }`, [][]string{{"bool", "Flag"}}},
	})
}

// A parameter may be named like a field, a branch that only this target rules
// out is no error, and an array element is never moved out alone.
// Rules: rules/foundations/names_scopes_visibility.md — § 8;
// rules/tooling/diagnostics.md — § 21(2b); rules/memory/ownership.md — § 18.1.
func TestDecidedNamesBranchesAndArrayMoves(t *testing.T) {
	checkDecidedSources(t, []decidedSource{
		{"parameter named like a field", `
type Counter struct { value: int }
impl Counter {
    init(value: int) { self.value = value }
    fn Set(value: int) void { self.value = value }
}`, nil},
		{"branch for another target", `
fn Width() int {
    if uint.SizeOf == 8 { return 64 } else { return 32 }
}`, nil},
		{"move out of a fixed array", `
type Handle struct { id: int }
impl Handle { free { } }
fn Take(handle: Handle) void { }
fn Use() void {
    let pair: Handle[2] := [Handle { id: 1 }, Handle { id: 2 }]
    Take(<-pair[0])
}`, [][]string{{"Sec 0.1.x moves a fixed array only as a whole", "Move the whole array"}}},
	})
}

// An interface is a contract and no owned type: a parameter borrows a view of
// it or names a constrained concrete type.
// Rules: rules/declarations/interfaces.md — § 7.
func TestInterfaceIsNoValueParameter(t *testing.T) {
	const reader = `
interface Reader { fn Read() int }
interface Source[T] { fn Next() T }
type File struct { n: int }
impl File implements Reader { fn Read() int { return self.n } }
type Pipe struct { n: int }
impl Pipe implements Reader { fn Read() int { return self.n + 1 } }
`
	rejected := func(display, name string) [][]string {
		return [][]string{{"S1172", "parameter \"" + name + "\" cannot have interface type " + display + " by value", name + ": ref " + display, "[T: " + display + "](" + name + ": T)"}}
	}
	checkDecidedSources(t, []decidedSource{
		{"by value", reader + `
fn Use(value: Reader) int { return value.Read() }`, rejected("Reader", "value")},
		{"complete generic instance", reader + `
fn Use(value: Source[int]) int { return value.Next() }`, rejected("Source[int]", "value")},
		{"consuming", reader + `
fn Use(-> value: Reader) int { return value.Read() }`, rejected("Reader", "value")},
		{"variadic", reader + `
fn Use(values: ...Reader) int { return 0 }`, rejected("Reader", "values")},
		{"method", reader + `
impl extends File { fn Join(other: Reader) int { return other.Read() } }`, rejected("Reader", "other")},
		{"requirement", reader + `
interface Joiner { fn Join(other: Reader) int }`, rejected("Reader", "other")},
		{"lambda", reader + `
fn Use() int {
    let read := fn(value: Reader) int { return value.Read() }
    return 0
}`, rejected("Reader", "value")},
		{"function type", reader + `
fn Use(read: fn(Reader) int) int { return 0 }`, [][]string{{"S1172", "a function type cannot take interface type Reader by value", "ref Reader"}}},
		{"views and constraints", reader + `
fn View(value: ref Reader) int { return value.Read() }
fn Two(left: ref Reader, right: ref Reader) int { return left.Read() + right.Read() }
fn Owned[T: Reader](value: T) int { return value.Read() }
fn Same[T: Reader](left: ref T, right: ref T) int { return left.Read() + right.Read() }
fn Use() int {
    let file := File { n: 1 }
    let pipe := Pipe { n: 2 }
    return View(ref file) + Two(ref file, ref pipe) + Same(ref file, ref file) + Owned(pipe)
}`, nil},
		{"one parameter is one type", reader + `
fn Same[T: Reader](left: ref T, right: ref T) int { return left.Read() + right.Read() }
fn Use() int {
    let file := File { n: 1 }
    let pipe := Pipe { n: 2 }
    return Same(ref file, ref pipe)
}`, [][]string{{"Same"}}},
	})
}
