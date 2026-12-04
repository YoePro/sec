package formatter

import "testing"

// Array, struct and set literals use the comma-list layout: a literal that
// fits stays single-line without a trailing comma, typed braced literals read
// `Point { x: 1 }`, a half-packed or width-broken literal becomes one element
// per line with a trailing comma and its closing delimiter on its own line,
// and an authored multiline array of simple scalars (literals, names, negated
// values and scalar ranges) keeps its rows while complex elements take one
// line each.
// Rules: rules/tooling/formatter.md — § 8(6), § 10(4)–(6), § 11(1)–(3), § 15(2).
func TestCollectionLiteralLayout(t *testing.T) {
	for _, c := range []struct {
		name, input, want string
		width             uint64
	}{
		{"packed scalar rows kept", "fn F() void {\n    let xs := [\n        1, 2, 3,\n        4, -5, 6\n    ]\n    Use(xs)\n}\n", "fn F() void {\n    let xs := [\n        1, 2, 3,\n        4, -5, 6,\n    ]\n    Use(xs)\n}\n", 0},
		{"packed single row kept", "fn F() void {\n    let xs := [\n        0x10r, 0x20r,\n    ]\n    Use(xs)\n}\n", "fn F() void {\n    let xs := [\n        0x10r, 0x20r,\n    ]\n    Use(xs)\n}\n", 0},
		{"scalar ranges pack", "fn F() void {\n    let xs := [\n        1..2, 4..<9,\n        12\n    ]\n    Use(xs)\n}\n", "fn F() void {\n    let xs := [\n        1..2, 4..<9,\n        12,\n    ]\n    Use(xs)\n}\n", 0},
		{"complex elements one per line", "fn F() void {\n    let xs := [\n        Point{ x: 1 }, Point{ x: 2 },\n    ]\n    Use(xs)\n}\n", "fn F() void {\n    let xs := [\n        Point { x: 1 },\n        Point { x: 2 },\n    ]\n    Use(xs)\n}\n", 0},
		{"array width break", "fn F() void {\n    let names := [\"alpha\", \"beta\", \"gamma\", \"delta\", \"epsilon\", \"zeta\", \"eta\", \"theta\"]\n    Use(names)\n}\n", "fn F() void {\n    let names := [\n        \"alpha\",\n        \"beta\",\n        \"gamma\",\n        \"delta\",\n        \"epsilon\",\n        \"zeta\",\n        \"eta\",\n        \"theta\",\n    ]\n    Use(names)\n}\n", 60},
		{"struct literal half-packed", "fn F() void {\n    let p := Point{\n        x: 1, y: 2,\n    }\n    Use(p)\n}\n", "fn F() void {\n    let p := Point {\n        x: 1,\n        y: 2,\n    }\n    Use(p)\n}\n", 0},
		{"struct literal hugging fits", "fn F() void {\n    let p := Point{x: 1,\n        y: 2}\n    Use(p)\n}\n", "fn F() void {\n    let p := Point { x: 1, y: 2 }\n    Use(p)\n}\n", 0},
		{"array closing delimiter", "fn F() void {\n    let xs := [\n        1,\n        2]\n    Use(xs)\n}\n", "fn F() void {\n    let xs := [\n        1,\n        2,\n    ]\n    Use(xs)\n}\n", 0},
		{"single-line literals kept", "fn F() void {\n    let p  := Point { x: 1, y: 2 }\n    let xs := [1, 2]\n    Use(p, xs)\n}\n", "fn F() void {\n    let p  := Point { x: 1, y: 2 }\n    let xs := [1, 2]\n    Use(p, xs)\n}\n", 0},
		{"single-line trailing comma dropped", "fn F() void {\n    let p := Point{x: 1, y: 2,}\n    let xs := [1, 2,]\n    Use(p, xs)\n}\n", "fn F() void {\n    let p  := Point { x: 1, y: 2 }\n    let xs := [1, 2]\n    Use(p, xs)\n}\n", 0},
		{"empty typed literal", "fn F() void {\n    let p := Point{}\n    Use(p)\n}\n", "fn F() void {\n    let p := Point {}\n    Use(p)\n}\n", 0},
	} {
		options := Options{LineWidth: c.width}
		got := Format(Source{Text: c.input}, options)
		if got.Malformed || got.Text != c.want {
			t.Errorf("%s (malformed=%v):\n%s\nwant:\n%s", c.name, got.Malformed, got.Text, c.want)
			continue
		}
		if again := Format(Source{Text: got.Text}, options).Text; again != got.Text {
			t.Errorf("%s is not idempotent:\n%s", c.name, again)
		}
	}
}
