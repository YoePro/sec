package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestSelectTimeoutUsesCanonicalDuration rejects implicit numeric units and
// typed-quantity conversions while accepting the ordinary temporal contract.
// Rules: rules/concurrency/select.md — §30(2–5);
// rules/types/temporal.md — §5 (MD-015); rules/tooling/diagnostics.md — §7.
func TestSelectTimeoutUsesCanonicalDuration(t *testing.T) {
	for _, tc := range []struct {
		name, params, preamble, operand string
		valid, zero                     bool
	}{
		{name: "duration_parameter", params: "timeout: duration", operand: "timeout", valid: true},
		{name: "time_literal", operand: "1<selecttick>", valid: true},
		{name: "zero_literal", operand: "0<selecttick>", valid: true, zero: true},
		{name: "metadata_identity", operand: "0<selectstep>", valid: true, zero: true},
		{name: "explicit_zero", operand: "duration(0<selectstep>)", valid: true, zero: true},
		{name: "typed_explicit", preamble: "let timeout := 0<selecttick>\n", operand: "duration(timeout)", valid: true, zero: true},
		{name: "bare_zero", operand: "0"},
		{name: "bare_integer", operand: "100"},
		{name: "bare_decimal", operand: "0.0"},
		{name: "numeric_parameter", params: "timeout: int", operand: "timeout"},
		{name: "wrong_dimension", operand: "0<selectlength>"},
		{name: "typed_implicit", preamble: "let timeout := 0<selecttick>\n", operand: "timeout"},
		{name: "fractional_nanosecond", operand: "0.5<selecttick>"},
		{name: "overflow", operand: "9223372036854775808<selecttick>"},
		{name: "bool", operand: "true"},
		{name: "string", operand: "\"wrong\""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "module main\nfn Probe(" + tc.params + ") void {\n" + tc.preamble + "select { after " + tc.operand + " => {} }\n}"
			a, statements, errors := analyzeSelectPlans(t, source)
			plan, planned := a.ResolvedSelectOf(statements[0])
			if tc.valid {
				assertSemaErrors(t, errors, nil)
				if !planned || len(plan.Candidates) != 1 || plan.Candidates[0].ZeroDuration != tc.zero || !isCoreDurationType(plan.Candidates[0].Operands[0].Type) {
					t.Fatalf("wrong duration plan: %+v", plan)
				}
				return
			}
			if planned {
				t.Fatal("invalid timeout acquired executable plan")
			}
			if len(errors) != 1 || errors[0].ID != diagnostics.DurationConversionInvalid || errors[0].Help == "" || !strings.Contains(errors[0].Message, "invalid after operand") {
				t.Fatalf("want one registered explanatory diagnostic, got %+v", errors)
			}
		})
	}
}

// TestSelectTimeoutRetainsConversionFailure keeps an explicit conversion's
// own primary diagnostic and publishes no usable select facts after failure.
// Rules: rules/concurrency/select.md — §30; rules/types/temporal.md — §5;
// rules/tooling/diagnostics.md — §§7–10.
func TestSelectTimeoutRetainsConversionFailure(t *testing.T) {
	a, statements, errors := analyzeSelectPlans(t, "module main\nfn Probe() void { select { after duration(0<selectlength>) => {} } }")
	if len(errors) != 1 || errors[0].ID != diagnostics.DurationConversionInvalid || !strings.Contains(errors[0].Message, "cannot convert") {
		t.Fatalf("conversion cascade: %+v", errors)
	}
	if _, ok := a.ResolvedSelectOf(statements[0]); ok {
		t.Fatal("invalid conversion acquired select facts")
	}
}
