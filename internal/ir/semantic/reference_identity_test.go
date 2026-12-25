package semantic

import (
	"strings"
	"testing"
)

// References to a type without storage may share one address, so comparing
// them natively is refused instead of answering from the address.
// Rules: rules/memory/references.md — § 20(3); rules/memory/layout.md — § 24(2)-(3).
func TestReferenceEqualityNeedsStorage(t *testing.T) {
	for name, tc := range map[string]struct {
		declaration string
		refused     bool
	}{
		"empty struct":         {"type T struct { }", true},
		"struct of empty ones": {"type E struct { }\ntype T struct { A: E, B: E, }", true},
		"array of empty ones":  {"type E struct { }\ntype T struct { A: E[4], }", true},
		"stored field":         {"type E struct { }\ntype T struct { A: E, N: int, }", false},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := analyzedModule(t, "module main\n"+tc.declaration+"\nfn Same(a: ref T, b: ref T) bool { return a == b }\n", 19)
			if refused := err != nil && strings.Contains(err.Error(), "type without storage"); refused != tc.refused || !tc.refused && err != nil {
				t.Fatalf("refused = %v (%v), want %v", refused, err, tc.refused)
			}
		})
	}
}
