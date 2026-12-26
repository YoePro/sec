package formatter

import "testing"

// TestForeignTypeSyntaxKeepsQuantities corrects foreign generic brackets and
// leaves the unit annotation of a quantity type alone, also inside them.
// Rules: rules/tooling/formatter.md — § 27(10); rules/types/units.md — § 14.
func TestForeignTypeSyntaxKeepsQuantities(t *testing.T) {
	for input, want := range map[string]string{
		"a: int<rpm>":                 "a: int<rpm>",
		"a: Level<rpm>":               "a: Level<rpm>",
		"a: float64<m/s>":             "a: float64<m/s>",
		"a: Result<int<rpm>, string>": "a: Result[int<rpm>, string]",
		"a: list<int<rpm>>":           "a: list[int<rpm>]",
		"a: Option<Item>":             "a: Option[Item]",
		"a: Box<string>":              "a: Box[string]",
		"a: []int<rpm>":               "a: int<rpm>[]",
	} {
		prefix, suffix := "module main\n\nfn F(", ") int<rpm> {\n    return 1\n}\n"
		if got := fixForeignTypeSyntax(prefix + input + suffix); got != prefix+want+suffix {
			t.Errorf("%s became:\n%s", input, got)
		}
	}
}
