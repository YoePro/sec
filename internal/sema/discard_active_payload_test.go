package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestDiscardActivePayload uses canonical dominating/constructed variant facts
// and their invalidation. An unknown inner wrapper stays conservative, and a
// deferred guard must be evaluated at cleanup rather than registration time.
// Rules: rules/control-flow/discard.md — §§16(9),17–18;
// rules/control-flow/defer.md — §§9–11;
// rules/declarations/unions.md — §8.3.
func TestDiscardActivePayload(t *testing.T) {
	for _, kind := range []string{"valid", "invalid"} {
		data, err := os.ReadFile("../../testdata/sema/discard_active_payload_" + kind + ".sec")
		if err != nil {
			t.Fatal(err)
		}
		errors := analyzeSourceRaw(t, string(data))
		want := 0
		if kind == "invalid" {
			want = 9
		}
		if len(errors) != want {
			t.Fatalf("%s: want %d diagnostics, got %+v", kind, want, errors)
		}
		lines := strings.Split(string(data), "\n")
		seen := map[int]bool{}
		for _, diagnostic := range errors {
			if diagnostic.ID != diagnostics.NonDiscardableValue || diagnostic.Help == "" || diagnostic.Line <= 0 || !strings.Contains(lines[diagnostic.Line-1], "// reject") || seen[diagnostic.Line] {
				t.Fatalf("unregistered discard rejection: %+v", diagnostic)
			}
			seen[diagnostic.Line] = true
		}
	}
}

// TestDiscardGenericFixedObligation prevents template handling from hiding a
// fixed owned-handle payload while distinguishing an unknown E from proof that
// the program's open error universe contains an actual lifecycle obligation.
// Rules: rules/control-flow/discard.md — §18;
// rules/declarations/generics.md — §15A; MD-120 §4(4).
func TestDiscardGenericFixedObligation(t *testing.T) {
	data, err := os.ReadFile("../../testdata/sema/discard_generic_fixed_obligation_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	errors := analyzeSourceRaw(t, string(data))
	if len(errors) != 1 || errors[0].ID != diagnostics.NonDiscardableValue || !strings.Contains(errors[0].Message, "Sticky") {
		t.Fatal(errors)
	}
}
