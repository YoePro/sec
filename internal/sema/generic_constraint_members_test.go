package sema

import "testing"

const constraintMembersPrelude = `
interface HasValue { property Value: int { get } }
interface HasText { property Value: string { get } }
interface HasLevel { property Level: int { get set value } }
interface Capped { property Cap: int { get try set value ArithmeticError } }
interface Limits { static property Max: int { get } }
interface Make { static fn New() Self }
interface Sized { fn Size() int }
interface Big implements Sized { fn Max() int }
interface Bigger implements Big { fn Most() int }
interface Source[T] { fn Get() T }
interface Pipe[T] implements Source[T] { fn Put(x: T) int }
`

// A generic body may use every method and property its constraints guarantee,
// directly or through interface inheritance, and nothing else.
// Rules: rules/declarations/generics.md — §§ 12, 14, 15;
// rules/declarations/interfaces.md — §§ 3, 5, 6.
func TestConstraintMembersConformance(t *testing.T) {
	checkConformance(t, constraintMembersPrelude, []conformanceCase{
		{"read a property", "fn F[T: HasValue](v: ref T) int { return v.Value }\n", ""},
		{"write a read-only property", "fn F[T: HasValue](v: ref mut T) void { v.Value = 3 }\n", "property Value has no setter"},
		{"write a property", "fn F[T: HasLevel](v: ref mut T) int { v.Level = 3\n return v.Level }\n", ""},
		{"update a property", "fn F[T: HasLevel](v: ref mut T) void { v.Level += 3 }\n", ""},
		{"write through a shared reference", "fn F[T: HasLevel](v: ref T) void { v.Level = 3 }\n", "cannot assign to immutable place v.Level"},
		{"property without a constraint", "fn F[T](v: ref T) int { return v.Value }\n", "unknown member Value on T"},
		{"property type", "fn F[T: HasValue](v: ref T) string { return v.Value }\n", "must return string, got int"},
		{"differing property requirements", "fn F[T: HasValue & HasText](v: ref T) int { return v.Value }\n", "ambiguous property Value on T"},
		{"differing requirements that are not used", "fn G[T](v: ref T) string { return try v.ToString() { Err(_) => \"\" } }\nfn F[T: HasValue & HasText](v: ref T) string { return G(ref v) }\n", ""},
		{"fallible setter", "fn F[T: Capped](v: ref mut T) int { try v.Cap = 3 { Err(_) => { return 0 } }\n return v.Cap }\n", ""},
		{"fallible setter without try", "fn F[T: Capped](v: ref mut T) void { v.Cap = 3 }\n", "requires try"},
		{"static property", "fn F[T: Limits]() int { return T.Max }\n", ""},
		{"static property without a constraint", "fn F[T]() int { return T.Max }\n", "undefined variable T"},
		{"write a read-only static property", "fn F[T: Limits]() void { T.Max = 3 }\n", "property Max has no setter"},
		{"static method", "fn F[T: Make]() T { return T.New() }\n", ""},
		{"static method without a constraint", "fn F[T]() T { return T.New() }\n", "generic operation requires capability not guaranteed for T: no constraint declares New"},
		{"member of an implementation", "type W[T: HasLevel] struct { v: T }\nimpl W[T] { fn Go() int { v.Level += 1\n return self.v.Level } }\n", ""},
		{"inherited method", "fn F[T: Bigger](v: ref T) int { return v.Size() + v.Max() + v.Most() }\n", ""},
		{"inherited constraint", "fn G[T: Sized](v: ref T) int { return v.Size() }\nfn F[T: Bigger](v: ref T) int { return G(ref v) }\n", ""},
		{"weaker constraint", "fn G[T: Big](v: ref T) int { return v.Size() }\nfn F[T: Sized](v: ref T) int { return G(ref v) }\n", "type T does not satisfy constraint Big for T"},
		{"inherited generic constraint", "fn G[S: Source[int]](s: ref S) int { return s.Get() }\nfn F[S: Pipe[int]](s: ref S) int { return G(ref s) }\n", ""},
		{"other instance of a generic constraint", "fn G[S: Source[int]](s: ref S) int { return s.Get() }\nfn F[S: Pipe[string]](s: ref S) int { return G(ref s) }\n", "does not satisfy constraint Source[int]"},
		{"inherited type constraint", "type W[T: Sized] struct { v: T }\nfn F[T: Big](v: ref W[T]) int { return v.v.Size() }\n", ""},
		{"property under a guarantee", "@noPanic\nfn F[T: HasValue](v: ref T) int { return v.Value }\n", "does not satisfy @noPanic"},
	})
}

// An effect guarantee of a caller is proven with the accessor the concrete
// argument has, not with the open requirement.
// Rules: rules/compiler/monomorphization.md — §§ 5.4, 12.5.
func TestConstraintAccessorEffectsAreConcrete(t *testing.T) {
	const source = constraintMembersPrelude + `
type Calm struct { n: int }
impl Calm implements HasValue { property Value: int { get { return n } } }
type Wild struct { n: int }
impl Wild implements HasValue { property Value: int { get { panic "no" } } }
fn Read[T: HasValue](v: ref T) int { return v.Value }
`
	checkConformance(t, source, []conformanceCase{
		{"calm accessor", "@noPanic\nfn F(v: ref Calm) int { return Read(ref v) }\n", ""},
		{"panicking accessor", "@noPanic\nfn F(v: ref Wild) int { return Read(ref v) }\n", "does not satisfy @noPanic"},
	})
}
