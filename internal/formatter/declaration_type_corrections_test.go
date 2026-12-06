package formatter

import "testing"

// Foreign declaration shapes gain the Sec colon or lose the return arrow in a
// proven declaration context; other shapes stay.
// Rules: rules/tooling/formatter.md — § 27(2), § 27(3), § 27(4), § 27(5), § 26(15).
func TestForeignDeclarationFormCorrections(t *testing.T) {
	fixCases(t, []canonicalCase{
		{rule: "27(2) foreign return arrow",
			input: "fn Parse() -> int {\n    return 1\n}\n",
			want:  "fn Parse() int {\n    return 1\n}\n"},
		{rule: "27(3) let with foreign type placement",
			input: "fn F() int {\n    let value int = 3\n    let mut total int := 4\n    return value + total\n}\n",
			want:  "fn F() int {\n    let value:     int := 3\n    let mut total: int := 4\n    return value + total\n}\n"},
		{rule: "27(4) property with foreign type placement",
			input: "type Holder struct {\n    name: string,\n}\n\nimpl Holder {\n    property Name string {\n        get {\n            return name\n        }\n    }\n}\n",
			want:  "type Holder struct {\n    name: string,\n}\n\nimpl Holder {\n    property Name: string {\n        get {\n            return name\n        }\n    }\n}\n"},
		{rule: "27(5) parameters and stored fields",
			input: "type Point struct {\n    x int,\n    y int,\n}\n\nfn Move(point: Point, dx int, dy int) void {\n}\n",
			want:  "type Point struct {\n    x: int,\n    y: int,\n}\n\nfn Move(point: Point, dx: int, dy: int) void {\n}\n"},
	})
	// A let without initializer, a call `F(a b)`, a struct literal and a
	// `->` that is not a return arrow are not corrected.
	for _, input := range []string{
		"module main\n\nfn F() void {\n    let value int\n}\n",
		"module main\n\nfn F() void {\n    G(a b)\n}\n",
		"module main\n\nfn F() void {\n    let p := Point {\n        x 1,\n    }\n}\n",
		"module main\n\nfn F(->buffer: Buffer) void {\n}\n",
	} {
		if got := Format(Source{Text: input}, Options{Fix: true}); got.Text != input {
			t.Errorf("declaration correction changed an unproven form:\n%s", got.Text)
		}
	}
	input := "module main\n\nfn Parse(count int) -> int {\n    return count\n}\n"
	if got := Format(Source{Text: input}, Options{}); got.Text != input {
		t.Errorf("ordinary formatting corrected a declaration form:\n%s", got.Text)
	}
}

// Go-style prefix slices, angle-bracket generics and the Rust turbofish
// become Sec type syntax in proven positions; generic calls without proof
// and `c::` stay.
// Rules: rules/tooling/formatter.md — § 27(9), § 27(10), § 27(11), § 27(13a), § 26(15).
func TestForeignTypeSyntaxCorrections(t *testing.T) {
	fixCases(t, []canonicalCase{
		{rule: "27(9) prefix slices in parameter, field and return types",
			input: "type Holder struct {\n    data: []byte,\n    rows: [][]byte,\n}\n\nfn F(b: []byte) [][]int {\n    return Load()\n}\n",
			want:  "type Holder struct {\n    data: byte[],\n    rows: byte[][],\n}\n\nfn F(b: byte[]) int[][] {\n    return Load()\n}\n"},
		{rule: "27(10) angle-bracket generics, nested and with >>",
			input: "fn F(r: Result<string, int>) Option<int> {\n    let table: Map<string, Option<int>> := Load()\n    return None\n}\n",
			want:  "fn F(r: Result[string, int]) Option[int] {\n    let table: Map[string, Option[int]] := Load()\n    return None\n}\n"},
		{rule: "27(11) turbofish",
			input: "fn F() void {\n    let t := Parser::Parse::<Token>(input)\n    let u := Build::<int, Option<int>>(1)\n}\n",
			want:  "fn F() void {\n    let t := Parser.Parse[Token](input)\n    let u := Build[int, Option[int]](1)\n}\n"},
		{rule: "27(2) 27(5) 27(9) 27(10) composed in one run",
			input: "fn Parse(input []byte) -> Result<string, int> {\n    return Ok(\"\")\n}\n",
			want:  "fn Parse(input: byte[]) Result[string, int] {\n    return Ok(\"\")\n}\n"},
	})
	// A generic call whose `<` is not provably a delimiter, a comparison, a
	// fixed-size Go array prefix and the C qualification are not corrected.
	for _, input := range []string{
		"module main\n\nfn F() void {\n    let m := Make<int>(1)\n}\n",
		"module main\n\nfn F(a: int, b: int) bool {\n    return a < b\n}\n",
		"module main\n\nfn F(b: [4]byte) void {\n}\n",
		"module main\n\nfn F() int {\n    return c::abs::<int>(1)\n}\n",
	} {
		if got := Format(Source{Text: input}, Options{Fix: true}); got.Text != input {
			t.Errorf("type syntax correction changed an unproven form:\n%s", got.Text)
		}
	}
	input := "module main\n\nfn F(b: []byte) Result<int, int> {\n    return Ok(1)\n}\n"
	if got := Format(Source{Text: input}, Options{}); got.Text != input {
		t.Errorf("ordinary formatting corrected type syntax:\n%s", got.Text)
	}
}
