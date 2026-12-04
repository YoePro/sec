package formatter

import (
	"strings"
	"testing"
)

// malformedRegions are uncertain regions of each kind the error-tolerant
// representation can report. Every source also holds untidy but valid code
// around the region (tabs, CRLF, trailing spaces, unaligned bindings), so a
// formatter that touched any byte would show it.
var malformedRegions = []struct{ kind, region string }{
	{"unclosed brace", "fn Broken() void {\r\n\tlet  x :=1   \r\n"},
	{"unclosed parenthesis", "fn Broken() void {\n    Call(a,   b\n}\n"},
	{"unclosed bracket", "fn Broken() void {\n    let xs := [1,  2\n}\n"},
	{"unmatched closer", "fn Broken() void {\n    A()\n}\n}  \n"},
	{"unterminated string", "fn Broken() void {\n    let s := \"half   typed\n}\n"},
	{"unterminated block comment", "/*  open\n   comment\nfn Broken() void {\n}\n"},
	{"unterminated raw string", "fn Broken() void {\n    let s := `raw\n\tdata  \n}\n"},
	{"missing token", "fn Broken( void {\n    A()\n}\n"},
	{"incomplete expression", "fn Broken() void {\n    let total := 1 +\n}\n"},
	{"incomplete declaration", "type Half struct {\n    X:\n}\n"},
	{"invalid character", "fn Broken() void {\n    let x := 1 $ 2\n}\n"},
}

// Malformed source keeps every byte of each protected uncertain region in
// ordinary formatting under every configuration, and the whole file is
// returned unchanged and reported malformed. With Language Corrections, only
// complete valid siblings may change, so the region's bytes survive exactly.
// Rules: rules/tooling/formatter.md — § 30(11), § 25(2)–(7), § 26(10).
func TestMalformedRegionsKeepExactBytes(t *testing.T) {
	prefix := "module main\n\nlet   first:=1\nlet second   := 2\n\n"
	suffix := "\nfn After() void {\n\tB()   \n}\n"
	ordinary := []Options{{}, {VerticalStyle: VerticalCompact, IndentationWidth: 2}, {IndentationWidth: 6, LineWidth: 40}}
	for _, test := range malformedRegions {
		for _, source := range []string{prefix + test.region, prefix + test.region + suffix} {
			for _, options := range ordinary {
				got := Format(Source{Text: source}, options)
				if !got.Malformed {
					t.Errorf("%s with %+v: not reported malformed", test.kind, options)
				}
				if got.Text != source {
					t.Errorf("%s with %+v changed malformed source:\n%q\nwant\n%q", test.kind, options, got.Text, source)
				}
			}
			got := Format(Source{Text: source}, Options{Fix: true})
			if !got.Malformed {
				t.Errorf("%s with corrections: not reported malformed", test.kind)
			}
			if !strings.Contains(got.Text, test.region) {
				t.Errorf("%s with corrections changed the uncertain region:\n%q\nwant it to contain\n%q", test.kind, got.Text, test.region)
			}
		}
	}
}

// With Language Corrections, a complete valid sibling next to a balanced
// parse-error region is corrected while the region keeps its bytes; an
// unbalanced delimiter makes the whole file uncertain and nothing changes
// (§ 25(5) permits, but does not require, formatting around it).
// Rules: rules/tooling/formatter.md — § 25(5), § 30(11).
func TestMalformedRegionSiblingCorrection(t *testing.T) {
	region := "type Half struct {\n    X:\n}\n"
	source := "module main\n\nfn Fixable(a: bool) void {\n    if (a) {\n        A()\n    }\n}\n\n" + region
	got := Format(Source{Text: source}, Options{Fix: true})
	if !got.Malformed || !strings.Contains(got.Text, "    if a {\n") || !strings.Contains(got.Text, region) {
		t.Errorf("balanced region, malformed=%v:\n%s", got.Malformed, got.Text)
	}
	unbalanced := "module main\n\nfn Fixable(a: bool) void {\n    if (a) {\n        A()\n    }\n}\n\nfn Broken() void {\n    Call(a,   b\n}\n"
	if got := Format(Source{Text: unbalanced}, Options{Fix: true}); !got.Malformed || got.Text != unbalanced {
		t.Errorf("unbalanced region, malformed=%v:\n%s", got.Malformed, got.Text)
	}
}
