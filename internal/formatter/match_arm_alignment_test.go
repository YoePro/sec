package formatter

import (
	"strings"
	"testing"
)

// Consecutive single-line expression arms of one match align `=>`; block arms,
// multiline arms, blank lines and standalone comments end a group, and a group
// over the padding limit keeps one space before `=>`.
// Rules: rules/tooling/formatter.md — § 18(3), § 9(10).
func TestMatchArmArrowAlignment(t *testing.T) {
	cases := []struct {
		name       string
		maxPadding int
		want       string
	}{
		{name: "rule example", want: `fn F(value: Option[int]) void {
    match value {
        Some(item) => Use(item)
        None       => HandleMissing()
    }
}
`},
		{name: "block arm and blank line end groups", want: `fn F(value: Shape) int {
    return match value {
        A(x)   => 10
        Bee(y) => 20
        Big(inner) => {
            return inner
        }
        C(x)    => 30
        Deer(y) => 40

        E(x)      => 50
        Fffffs(y) => 60
        // standalone comment
        G(x) => 70
        Hhhhhhhh(y) => Wide(
            80,
        )
        I(x) => 90
    }
}
`},
		{name: "padding limit", maxPadding: 2, want: `fn F(value: Shape) int {
    return match value {
        A(x) => 10
        LongPatternName(x) => x
    }
}
`},
	}
	for _, c := range cases {
		options := Options{MaxAlignmentPadding: c.maxPadding}
		if result := Format(Source{Text: c.want}, options); result.Malformed {
			t.Errorf("%s: input is malformed", c.name)
			continue
		}
		if got := Format(Source{Text: c.want}, options).Text; got != c.want {
			t.Errorf("%s: canonical form changed:\n%s\nwant:\n%s", c.name, got, c.want)
			continue
		}
		flat := c.want
		for strings.Contains(flat, "  =>") {
			flat = strings.ReplaceAll(flat, "  =>", " =>")
		}
		if got := Format(Source{Text: flat}, options).Text; got != c.want {
			t.Errorf("%s: unaligned input:\n%s\nwant:\n%s", c.name, got, c.want)
		}
	}
}
