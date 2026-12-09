package sema

import (
	"strings"
	"testing"

	"sec/internal/diagnostics"
)

// TestSelectDefaultReachability covers both directions of default/timeout
// exclusion, exact explicit/custom-unit conversions, unknown durations and
// diagnostic recovery without publishing invalid lowering facts.
// Rules: rules/concurrency/select.md — §§30–34;
// rules/types/temporal.md — §5; rules/tooling/diagnostics.md — §§7–12.
func TestSelectDefaultReachability(t *testing.T) {
	explanation, ok := diagnostics.Explain(diagnostics.UnreachableArm)
	if !ok || !strings.Contains(explanation.Details, "rules/concurrency/select.md") {
		t.Fatal("S3003 explanation omits select reachability", explanation)
	}
	for _, tc := range []struct {
		name, params, preamble, branches string
		count                            int
		message, label                   string
	}{
		{name: "positive_literal", branches: "after 1<selecttick> => {}\n default => {}", count: 1, message: "timeout branch is unreachable", label: "default branch"},
		{name: "positive_explicit", branches: "after duration(1<selectstep>) => {}\n default => {}", count: 1, message: "timeout branch is unreachable", label: "default branch"},
		{name: "zero_literal", branches: "after 0<selecttick> => {}\n default => {}", count: 1, message: "default branch is unreachable", label: "earlier zero-duration after"},
		{name: "zero_explicit", branches: "after duration(0<selectstep>) => {}\n default => {}", count: 1, message: "default branch is unreachable", label: "earlier zero-duration after"},
		{name: "zero_binding_conversion", preamble: "let timeout := 0<selectstep>\n", branches: "after duration(timeout) => {}\n default => {}", count: 1, message: "default branch is unreachable", label: "earlier zero-duration after"},
		{name: "multiple_zero", branches: "after 0<selecttick> => {}\n after 0<selectstep> => {}\n default => {}", count: 1, message: "default branch is unreachable", label: "earlier zero-duration after"},
		{name: "multiple_positive", branches: "after 1<selecttick> => {}\n after 1<selectstep> => {}\n default => {}", count: 2, message: "timeout branch is unreachable", label: "default branch"},
		{name: "dynamic", params: "timeout: duration", branches: "after timeout => {}\n default => {}"},
		{name: "ordinary_call", branches: "after Timeout() => {}\n default => {}"},
		{name: "sole_timeout", branches: "after 1<selecttick> => {}"},
		{name: "sole_default", branches: "default => {}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "module main\nfn Probe(" + tc.params + ") void {\n" + tc.preamble + "select {\n" + tc.branches + "\n}\n}\nfn Timeout() duration { return duration(1<selecttick>) }\n"
			a, statements, errors := analyzeSelectPlans(t, source)
			if len(errors) != tc.count {
				t.Fatalf("want %d errors, got %+v", tc.count, errors)
			}
			_, planned := a.ResolvedSelectOf(statements[0])
			if planned != (tc.count == 0) {
				t.Fatalf("invalid/valid select plan: %v", planned)
			}
			for _, err := range errors {
				if err.ID != diagnostics.UnreachableArm || err.Severity != diagnostics.SeverityError || !strings.Contains(err.Message, tc.message) || err.Help == "" || err.RelatedLabel != tc.label || err.PreviousLine == 0 {
					t.Fatalf("incomplete unreachable-branch diagnostic: %+v", err)
				}
				if tc.label == "default branch" && err.Line >= err.PreviousLine {
					t.Fatal("wrong timeout/default primary location", err)
				}
				if tc.label == "earlier zero-duration after" && err.Line <= err.PreviousLine {
					t.Fatal("wrong default/zero primary location", err)
				}
			}
		})
	}
}
