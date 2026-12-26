package main

import (
	"strings"
	"testing"
)

// Each reported operator error gets its one clear correction, and errors whose
// repair is a decision get none.
// Rules: rules/foundations/operators.md — § 111; rules/tooling/lsp.md — "Safe fixes".
func TestOperatorCodeActions(t *testing.T) {
	const uri = "file:///operator_fix.sec"
	for name, test := range map[string]struct{ body, want string }{
		"chain":        {"fn R(a: int, b: int, c: int) bool {\n    return a < b < c\n}\n", "return a < b && b < c\n"},
		"identity":     {"fn R(a: int, b: int) bool {\n    return a === b\n}\n", "return a == b\n"},
		"diamond":      {"fn R(a: int, b: int) bool {\n    return a <> b\n}\n", "return a != b\n"},
		"and":          {"fn R(a: bool, b: bool) bool {\n    return a and b\n}\n", "return a && b\n"},
		"not":          {"fn R(a: bool) bool {\n    return not a\n}\n", "return !a\n"},
		"rune zero":    {"fn R(r: rune) bool {\n    return r == 0\n}\n", "return r == 0r\n"},
		"char zero":    {"fn R(c: char) bool {\n    return c == 0\n}\n", "return c == 0t\n"},
		"concat":       {"fn R(n: int) Result[string, StringError] {\n    let s := \"x\" + n\n    return Ok(s)\n}\n", "let s := try \"x\" + n.ToString()\n"},
		"spaceship":    {"fn R(a: int, b: int) bool {\n    return a <=> b\n}\n", ""},
		"words on int": {"fn R(a: int, b: int) int {\n    return a and b\n}\n", ""},
		"effect chain": {"fn N() int {\n    return 1\n}\nfn R(a: int, c: int) bool {\n    return a < N() < c\n}\n", ""},
		"signedness":   {"fn R(a: int, b: uint) int {\n    return a + b\n}\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			source := "module main\n" + test.body
			actions := operatorCodeActions(uri, source, analyze(uri, source, sourceOverlay{}), sourceOverlay{})
			if test.want == "" {
				if len(actions) != 0 {
					t.Fatalf("offered an ambiguous fix: %+v", actions)
				}
				return
			}
			if len(actions) == 0 {
				t.Fatalf("no fix offered for %+v", analyze(uri, source, sourceOverlay{}))
			}
			if fixed := applyTextEdits(source, actions[0].Edit.Changes[uri]); !strings.Contains(fixed, test.want) {
				t.Fatalf("%s gives:\n%s", actions[0].Title, fixed)
			}
		})
	}
}
