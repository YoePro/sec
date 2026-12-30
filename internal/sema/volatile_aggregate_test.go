package sema

import (
	"os"
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// A concrete aggregate's ordinary layout is not an explicit physical access
// contract, even for empty structs, named wrappers or generic specializations.
// Ordinary pointer operations and user methods retain their separate semantics.
// Rules: rules/platform/volatile.md — §§33,37;
// rules/memory/raw_pointers.md — §§11–13.
func TestVolatileAggregateEligibility(t *testing.T) {
	for _, valid := range []bool{true, false} {
		name := "volatile_aggregate_invalid.sec"
		if valid {
			name = "volatile_aggregate_valid.sec"
		}
		t.Run(name, func(t *testing.T) {
			source, err := os.ReadFile("../../testdata/sema/" + name)
			if err != nil {
				t.Fatal(err)
			}
			a, errors := analyzeSourceWithAnalyzerRaw(t, string(source))
			want := 20
			if valid {
				want = 0
			}
			if len(errors) != want {
				t.Fatalf("got %d errors, want %d: %v", len(errors), want, errors)
			}
			for _, err := range errors {
				if err.ID != diagnostics.RawPointerInvalidOperation || !strings.Contains(err.Message, "requires an explicit physical layout and access contract for aggregate") || err.Line == 0 || err.Column == 0 {
					t.Fatalf("unexpected diagnostic: %+v", err)
				}
				if !strings.Contains(err.Help, "ordinary Sec layout") || !strings.Contains(err.Help, "unsafe") {
					t.Fatalf("missing physical-contract help: %+v", err)
				}
			}
			if !valid {
				for _, node := range a.CallGraph().Nodes() {
					for _, effect := range a.CallGraph().EffectSummary(node.ID).DirectEffects {
						if effect.Kind == EffectVolatileRead || effect.Kind == EffectVolatileWrite {
							t.Fatalf("rejected aggregate access published an effect: %+v", effect)
						}
					}
				}
			}
		})
	}
}

// A volatile read produces only types for which every bit pattern is valid;
// writes of the same types store a valid value and are accepted.
// Rules: rules/platform/volatile.md — §§35–36.
func TestVolatileReadValidity(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/volatile_read_validity_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	errors := analyzeSourceRaw(t, string(source))
	want := []string{"produce a bool", "produce a rune", "produce a Mode", "produce a Level", "produce a string"}
	if len(errors) != len(want) {
		t.Fatalf("diagnostics: %+v", errors)
	}
	for index, text := range want {
		if errors[index].ID != diagnostics.RawPointerInvalidOperation || !strings.Contains(errors[index].Message, text) || errors[index].Line != index+8 {
			t.Errorf("diagnostic %d = %+v, want %q", index, errors[index], text)
		}
	}
}

// Function values, interface values and errors own or borrow storage, so their
// bits cannot be read from physical storage either; the raw address can.
// Rules: rules/platform/volatile.md — §36.
func TestVolatileManagedReadIsRejected(t *testing.T) {
	source, err := os.ReadFile("../../testdata/sema/volatile_managed_read_invalid.sec")
	if err != nil {
		t.Fatal(err)
	}
	errors := analyzeSourceRaw(t, string(source))
	want := []string{"fn", "Measured", "error", "c::fn"}
	if len(errors) != len(want) {
		t.Fatalf("diagnostics: %+v", errors)
	}
	for index, text := range want {
		if errors[index].ID != diagnostics.RawPointerInvalidOperation || !strings.Contains(errors[index].Message, "cannot produce a "+text) || errors[index].Line != index+7 {
			t.Errorf("diagnostic %d = %+v, want %q", index, errors[index], text)
		}
	}
}
