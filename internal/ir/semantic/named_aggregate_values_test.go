package semantic

import "testing"

// TestNamedArrayElementWrites covers a write to one element of a named fixed
// array: it goes through the array the type names, and a unique contract over the
// elements is checked first.
// Rules: rules/types/types.md — § 22.1; rules/types/contracts.md — §§ 9(8), 12.
func TestNamedArrayElementWrites(t *testing.T) {
	const declarations = `module main
type Pair int[2]
type Ids int[2] unique
`
	for _, tt := range []struct {
		name, body string
	}{
		{"replace", "fn F(v: Pair, i: int) Pair {\n let mut p := v\n p[i] = 3\n return p\n}\n"},
		{"borrow", "fn F(v: Pair) Pair {\n let mut p := v\n let r := ref mut p[1]\n *r = 3\n return p\n}\n"},
		{"unique read", "fn F(v: Ids) int {\n return v[1]\n}\n"},
		{"unique replace", "fn F(v: Ids) Ids {\n let mut p := v\n p[0] = 3\n return p\n}\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			module, err := analyzedModule(t, declarations+tt.body, 19)
			if err != nil {
				t.Fatal(err)
			}
			if err := Verify(module); err != nil {
				t.Fatal(err)
			}
		})
	}
}
