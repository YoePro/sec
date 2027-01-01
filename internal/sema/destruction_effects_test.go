package sema

import (
	"strings"
	"testing"
)

type destructionEffectCase struct{ name, source string }

// destructionEffectPrelude declares B, whose free does what the guarantee
// under test forbids, and producers that keep every guarantee themselves.
const destructionEffectPrelude = `module main
static let mut Seen: int := 0
type E enum error { Bad, Other }
type B struct { n: int }
impl B {
    free { EFFECT }
    fn Get() int { return n }
}
type C struct { b: B }
type U union { A(B), N }
@noPanic fn Look(b: ref B) int { return b.n }
@noPanic fn Two(b: ref B, c: ref B) bool { return b.n == c.n }
@noPanic fn NewB() B { return B { n: 1 } }
@noPanic fn NewC() C { return C { b: B { n: 1 } } }
@noPanic fn NewO() Option[B] { return Some(B { n: 1 }) }
@noPanic fn NewU() U { return U.A(B { n: 1 }) }
@noPanic fn NewR() Result[B, E] { return Ok(B { n: 1 }) }
@noPanic fn NewA() B[2] { return [B { n: 1 }, B { n: 1 }] }
@noPanic fn NewD() B[] { return [] }
`

// destroyingCases end a B in the guaranteed callable.
var destroyingCases = []destructionEffectCase{
	{"moves into a dereferenced place", `@noPanic fn X(g: ref mut B, ->b: B) void { *g <- b }`},
	{"clears a list", `@noPanic fn X() void {
    let mut b: B[] := []
    b.Clear()
}`},
	{"lends a temporary in a getter", `type W struct { k: int }
impl W {
    property P: int {
        @noPanic get { return Look(NewB()) }
    }
}`},
	{"replaces through a reference", `@noPanic fn X(g: ref mut B) void { *g = NewB() }`},
	{"replaces an element", `@noPanic fn X(g: ref mut B[2]) void { g[0] = NewB() }`},
	{"replaces a field", `@noPanic fn X(g: ref mut C) void { g.b = NewB() }`},
	{"replaces a local", `@noPanic fn X() void { let mut c := NewB()
 c = NewB()
 Seen = c.n }`},
	{"replaces an option", `@noPanic fn X(g: ref mut Option[B]) void { *g = None }`},
	{"keeps a value on one path", `@noPanic fn X(->b: B, c: bool) Option[B] { if c { return Some(b) }
 return None }`},
	{"removes a map entry", `@noPanic fn X(g: ref mut map[int, B]) void { discard g.Remove(1) }`},
	{"lends a temporary", `@noPanic fn X() void { Seen = Look(NewB()) }`},
	{"discards a temporary", `@noPanic fn X() void { discard NewB() }`},
	{"leaves both payloads unbound", `@noPanic fn X() void { match NewR() { Ok(_) => { }
 Err(_) => { } } }`},
	{"reads a field of a temporary", `@noPanic fn X() void { Seen = NewB().n }`},
	{"reads a nested field of a temporary", `@noPanic fn X() void { Seen = NewC().b.n }`},
	{"indexes a temporary array", `@noPanic fn X() void { Seen = NewA()[0].n }`},
	{"tests a temporary", `@noPanic fn X() bool { return NewO() is Some }`},
	{"reads the length of a temporary", `@noPanic fn X() void { discard NewD().Len }`},
	{"lends a literal", `@noPanic fn X() void { Seen = Look(B { n: 1 }) }`},
	{"binds a payload", `@noPanic fn X() void { match NewO() { Some(b) => { Seen = b.n }
 None => { } } }`},
	{"leaves a union payload unbound", `@noPanic fn X() void { match NewU() { A(_) => { }
 N => { } } }`},
	{"leaves an option payload unbound", `@noPanic fn X() void { match NewO() { Some(_) => { }
 None => { } } }`},
	{"calls a method on a temporary", `@noPanic fn X() void { Seen = NewB().Get() }`},
	{"drops a statement value", `@noPanic fn X() void { NewB() }`},
	{"binds a handled result", `@noPanic fn X() void { let b := try NewR() { Err(_) => { return } }
 Seen = b.n }`},
	{"lends two temporaries", `@noPanic fn X() bool { return Two(NewB(), NewB()) }`},
	{"sets an init field twice", `type W struct { b: B }
impl W { @noPanic init(->v: B, ->u: B) { b <- v
 b <- u } }`},
	{"replaces a field of self", `type W struct { b: B }
impl W { @noPanic fn Set(->v: B) void { b <- v } }`},
	{"replaces a static", `static let mut G: Option[B] := None
@noPanic fn X() void { G = None }`},
	{"ends a closure environment", `@noPanic fn X(->b: B) int { let f := capture(<-b) fn() int { return b.n }
 return f() }`},
	{"discards in defer", `@noPanic fn X(->b: B) int { defer { discard b }
 return 1 }`},
	{"compares a field of a temporary", `@noPanic fn X(a: int) bool { return NewB().n == a }`},
	{"discards in a specialization", `fn Drop[T](->v: T) void { discard v }
@noPanic fn X(->b: B) void { Drop(<-b) }`},
	{"replaces in a specialization", `fn Swap[T](a: ref mut T, ->v: T) void { *a <- v }
@noPanic fn X(a: ref mut B) void { Swap(a, NewB()) }`},
	{"binds in a condition", `@noPanic fn X() int { if NewO() is Some(b) { return b.n }
 return 0 }`},
	{"keeps an array", `@noPanic fn X() void { let a: B[1] := [NewB()]
 Seen = a[0].n }`},
	{"propagates past an owner", `@noPanic fn R() Result[int, E] { return Ok(1) }
@noPanic fn X(->b: B) Result[B, E] { let v := try R()
 Seen = v
 return Ok(b) }`},
	{"returns an error after setting a field", `type W struct { b: B }
impl W { @noPanic init(->v: B, x: bool) E { b <- v
 if x { return Err(E.Bad) } } }`},
	{"propagates after setting a field", `@noPanic fn Try() Result[int, E] { return Err(E.Bad) }
type W struct { b: B, n: int }
impl W { @noPanic init(->v: B) E { b <- v
 n = try Try() } }`},
	{"discards in a loop", `@noPanic fn X(r: bool) void { while r { discard NewB() } }`},
	{"propagates past an init parameter", `@noPanic fn Try() Result[int, E] { return Err(E.Bad) }
type W struct { b: B, n: int }
impl W { @noPanic init(->v: B) E { n = try Try()
 b <- v } }`},
}

// keepingCases give every B away or only look at it.
var keepingCases = []destructionEffectCase{
	{"moves into an array", `@noPanic fn X(->b: B) B[1] { return [<-b] }`},
	{"returns on both paths", `@noPanic fn X(->b: B, c: bool) B { if c { return b }
 return b }`},
	{"moves through a local", `@noPanic fn X(->b: B) C { let c :<- b
 return C { b: <-c } }`},
	{"returns a parameter", `@noPanic fn X(->b: B) B { return b }`},
	{"reads through a reference", `@noPanic fn X(b: ref B) int { return b.n }`},
	{"returns a produced value", `@noPanic fn X() B { return NewB() }`},
	{"wraps a parameter", `@noPanic fn X(->b: B) Option[B] { return Some(b) }`},
	{"forwards a trivial value", `fn Id[T](->v: T) T { return v }
@noPanic fn X() int { return Id(3) }`},
	{"forwards in a specialization", `fn Id[T](->v: T) T { return v }
@noPanic fn X(->b: B) B { return Id(<-b) }`},
	{"replaces a trivial value in a specialization", `fn Swap[T](a: ref mut T, ->v: T) void { *a <- v }
@noPanic fn X(a: ref mut int) void { Swap(a, 2) }`},
	{"returns from a loop", `@noPanic fn X(c: bool) B { let mut b := NewB()
 while c { return b }
 return b }`},
	{"sets a field", `type W struct { b: B }
impl W { @noPanic init(->v: B) { b <- v } }`},
	{"sets a field through self", `type W struct { b: B }
impl W { @noPanic init(->v: B) { self.b <- v } }`},
	{"takes a payload", `@noPanic fn X() Option[B] { match NewO() { Some(b) => { return Some(b) }
 None => { return None } } }`},
	{"handles an error locally", `@noPanic fn R() Result[int, E] { return Ok(1) }
@noPanic fn X(->b: B) B { let v := try R() { Err(_) => 3 }
 Seen = v
 return b }`},
	{"gives the owner away in the handler", `@noPanic fn X(->b: B) Result[B, E] { let v := try NewR() { Err(_) => { return Ok(b) } }
 return Ok(v) }`},
	{"returns an error before setting a field", `type W struct { b: B }
impl W { @noPanic init(v: int, x: bool) E { if x { return Err(E.Bad) }
 b = B { n: v } } }`},
	{"loops over a range", `@noPanic fn X() void { for i in 0..<3 { discard i } }`},
	{"returns the closure", `@noCopy type Read fn() int
@noPanic fn X(->b: B) Read { return Read(capture(<-b) fn() int { return b.n }) }`},
}

// TestDestructionCountsForGuarantees checks that a guarantee covers the
// destructor of every value the callable ends, and of no value it gives away.
// Rules: rules/memory/destruction.md — §§ 6-9, 13-14;
// rules/foundations/attributes.md — @noAlloc, @noPanic, @noBlock verification.
func TestDestructionCountsForGuarantees(t *testing.T) {
	guarantees := []struct{ attribute, effect string }{
		{"@noPanic", `if n == 77 { panic "x" }`},
		{"@noAlloc", `let mut kept: int[] := []
        discard kept.Append(n)`},
	}
	for _, guarantee := range guarantees {
		check := func(test destructionEffectCase, destroys bool) {
			for _, position := range []string{"@noPanic init", "@noPanic get", "capture(<-b) fn"} {
				if guarantee.attribute == "@noAlloc" && strings.Contains(test.source, position) {
					return // Not a position of @noAlloc, or the closure allocates itself.
				}
			}
			t.Run(guarantee.attribute+"/"+test.name, func(t *testing.T) {
				t.Parallel()
				source := strings.Replace(destructionEffectPrelude, "EFFECT", guarantee.effect, 1) + test.source + "\nfn main() int { return 0 }\n"
				errors := analyzeSourceRaw(t, strings.ReplaceAll(source, "@noPanic", guarantee.attribute))
				found := false
				for _, reported := range errors {
					if text := reported.Error(); !strings.Contains(text, "does not satisfy "+guarantee.attribute) || !strings.Contains(text, "B.free") && !strings.Contains(text, "@free:B") {
						t.Fatalf("unexpected diagnostic: %v", reported)
					}
					found = true
				}
				if found != destroys {
					t.Fatalf("destructor counted = %v, want %v", found, destroys)
				}
			})
		}
		for _, test := range destroyingCases {
			check(test, true)
		}
		for _, test := range keepingCases {
			check(test, false)
		}
	}
}
