package formatter

import "testing"

// The foreign `func` keyword and reversed type-header corrections are decided
// from CST tokens and delimiter groups, not from trimmed physical lines: a
// brace inside a string or comment, a parameter list that does not close on
// the line, a comment between the tokens or irregular header spacing keeps the
// source unchanged, and every accepted rewrite is a fixed point.
// Rules: rules/tooling/formatter.md — § 5(1)–(5), §§ 26, 27(1).
func TestDeclarationCorrectionsUseCSTTokens(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"func Parse(a: int) void {\n}\n", "fn Parse(a: int) void {\n}\n"},
		{"    func Parse() void { }\n", "    fn Parse() void { }\n"},
		{"func Parse(f: Map[(int)]) void {\n}\n", "fn Parse(f: Map[(int)]) void {\n}\n"},
		{"func Parse() string \"{\"\n", "func Parse() string \"{\"\n"},
		{"func Parse() void // {\n", "func Parse() void // {\n"},
		{"func Parse(\n) void {\n}\n", "func Parse(\n) void {\n}\n"},
		{"func Parse() void\n{\n}\n", "func Parse() void\n{\n}\n"},
		{"func /* c */ Parse() void {\n}\n", "func /* c */ Parse() void {\n}\n"},
		{"x := func Parse() void {\n}\n", "x := func Parse() void {\n}\n"},
		{"type struct User {\n}\n", "type User struct {\n}\n"},
		{"type union State\n", "type State union\n"},
		{"type register Status[8] {\n}\n", "type Status register[8] {\n}\n"},
		{"type struct  User {\n}\n", "type struct  User {\n}\n"},
		{"type struct User// c\n", "type struct User// c\n"},
		{"type register Status [8]\n", "type register Status [8]\n"},
		{"type register Word\n", "type register Word\n"},
	} {
		got := fixReversedTypeDeclarationOrder(fixForeignFunctionKeyword(test.input))
		if got != test.want {
			t.Errorf("%q corrected to %q, want %q", test.input, got, test.want)
			continue
		}
		if again := fixReversedTypeDeclarationOrder(fixForeignFunctionKeyword(got)); again != got {
			t.Errorf("%q is not a fixed point: %q", got, again)
		}
	}
}
