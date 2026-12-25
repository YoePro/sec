package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

const constructionMoveTypes = `module main
type H struct { n: int }
impl H { free { } }
type Two struct { a: H, b: H }
type U union { N, V { a: H, b: H } }
type G[T] struct { a: T, b: T }
`

// One owned Place cannot initialize two fields of the same struct or union
// payload, with an explicit marker or in a returned literal.
// Rules: rules/memory/copy_move.md §§ 9.2, 10; rules/memory/destruction.md § 14.2.
func TestConstructionMovesEachPlaceOnce(t *testing.T) {
	for name, test := range map[string]struct {
		body  string
		valid bool
	}{
		"returned struct":         {body: `fn F(x: H) Two { return Two { a: x, b: x } }`},
		"returned union":          {body: `fn F(x: H) U { return U.V { a: x, b: x } }`},
		"returned generic struct": {body: `fn F(x: H) G[H] { return G[H] { a: x, b: x } }`},
		"marked then unmarked":    {body: `fn F(x: H) Two { return Two { a: <-x, b: x } }`},
		"marked twice":            {body: "fn F(x: H) Two {\n let t := Two { a: <-x, b: <-x }\n return t }"},
		"marked union twice":      {body: "fn F(x: H) U {\n let t := U.V { a: <-x, b: <-x }\n return t }"},
		"field after its owner":   {body: `fn F(x: Two) G[Two] { return G[Two] { a: x, b: Two { a: x.a, b: H { n: 1 } } } }`},
		"distinct places":         {body: `fn F(x: H, y: H) Two { return Two { a: x, b: y } }`, valid: true},
		"distinct union places":   {body: `fn F(x: H, y: H) U { return U.V { a: x, b: y } }`, valid: true},
		"disjoint fields":         {body: `fn F(x: Two) Two { return Two { a: x.b, b: x.a } }`, valid: true},
		"distinct marked places":  {body: "fn F(x: H, y: H) Two {\n let t := Two { a: <-x, b: <-y }\n return t }", valid: true},
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, constructionMoveTypes+test.body)
			if test.valid {
				assertSemaErrors(t, errors, nil)
				return
			}
			if len(errors) != 1 || errors[0].ID != diagnostics.UseAfterMove || !strings.Contains(errors[0].Message, "use of moved value") {
				t.Fatalf("got %v, want one use-after-move", errors)
			}
		})
	}
}

// Generic union literals take their arguments from the qualifier or the
// expected type; generic named scalars and named bool, char and rune convert
// like their non-generic and numeric counterparts.
// Rules: rules/declarations/unions.md § 5; rules/declarations/generics.md;
// rules/types/conversion.md — named types.
func TestGenericLiteralsAndNamedScalars(t *testing.T) {
	const types = `module main
type Opt[T] union { Nothing, Two { x: T, y: int } }
type User struct { n: int }
type Order struct { n: int }
type Lim[T] uint8 range 0..99
type Wrap[T] T
type Flag bool
type Letter char
type Mark rune
`
	for name, test := range map[string]struct {
		body string
		want string
	}{
		"explicit union arguments": {body: `fn F() Opt[int] { return Opt[int].Two { x: 1, y: 2 } }`},
		"expected union arguments": {body: `fn F() Opt[int] { return Opt.Two { x: 1, y: 2 } }`},
		"missing union arguments":  {body: "fn F() int {\n let o := Opt.Two { x: 1, y: 2 }\n return 0 }", want: "requires 1 generic arguments, got 0"},
		"wrong union field":        {body: `fn F() Opt[int] { return Opt[int].Two { x: true, y: 2 } }`, want: "payload field x"},
		"named literal":            {body: "fn F() uint8 {\n let l: Lim[User] := 7\n return uint8(l) }"},
		"named literal range":      {body: "fn F() uint8 {\n let l: Lim[User] := 120\n return uint8(l) }", want: "120"},
		"distinct arguments":       {body: "fn P(l: Lim[User]) uint8 { return uint8(l) }\nfn F(l: Lim[Order]) uint8 { return P(l) }", want: "Lim"},
		"named parameter":          {body: "fn F() int {\n let w: Wrap[int] := 5\n return int(w) }"},
		"named bool":               {body: "fn F(f: Flag) bool { return bool(f) }\nfn G(b: bool) Flag { return Flag(b) }"},
		"named char":               {body: `fn F(c: Letter) char { return char(c) }`},
		"named rune":               {body: "fn F(r: Mark) rune { return rune(r) }\nfn G(r: rune) Mark { return Mark(r) }"},
	} {
		t.Run(name, func(t *testing.T) {
			errors := analyzeSourceRaw(t, types+test.body)
			if test.want == "" {
				assertSemaErrors(t, errors, nil)
				return
			}
			if len(errors) == 0 || !strings.Contains(errors[0].Message, test.want) {
				t.Fatalf("got %v, want %q", errors, test.want)
			}
		})
	}
}
