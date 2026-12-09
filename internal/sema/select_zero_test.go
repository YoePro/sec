package sema

import (
	"os"
	"strings"
	"testing"
)

// TestSelectZeroReadiness retains only proved pure-zero readiness. A dynamic
// function result (even one returning zero) is not erased, mutable values are
// not constants, and ordinary operand/body waits still have blocking effects.
// Rules: rules/concurrency/select.md — §§7,30–32,35;
// rules/concurrency/blocking.md — §3; rules/foundations/attributes.md — @noBlock.
func TestSelectZeroReadiness(t *testing.T) {
	for _, tc := range []struct {
		name, declarations, params, operand, preamble string
		ready                                         bool
	}{
		{name: "zero", operand: "0<selecttick>", ready: true},
		{name: "signed_zero", operand: "+0<selecttick>", ready: true},
		{name: "explicit_zero", operand: "duration(0<selectstep>)", ready: true},
		{name: "positive", operand: "1<selecttick>"},
		{name: "parameter", params: "timeout: duration", operand: "timeout"},
		{name: "mutable", preamble: "let mut timeout := duration(0<selecttick>)\n", operand: "timeout"},
		{name: "call", declarations: "fn Timeout() duration { return duration(0<selecttick>) }", operand: "Timeout()"},
		{name: "blocking_operand", params: "observer: ProcessObserver", operand: "Wait(observer)", declarations: "fn Wait(observer: ProcessObserver) duration { discard observer.Wait()\n return duration(0<selecttick>) }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := "module main\n" + tc.declarations + "\nfn Probe(" + tc.params + ") void { " + tc.preamble + "select { after " + tc.operand + " => {} } }"
			a, statements, errors := analyzeSelectPlans(t, source)
			assertSemaErrors(t, errors, nil)
			plan, ok := a.ResolvedSelectOf(statements[0])
			if !ok || plan.Candidates[0].ZeroDuration != tc.ready || plan.MayWait == tc.ready || !plan.HasTimeout {
				t.Fatalf("wrong zero-readiness facts: %+v", plan)
			}
		})
	}
	for _, tc := range []struct{ params, body, want string }{
		{body: "select { after 0<selecttick> => {} }"},
		{body: "select { after +0<selecttick> => {} }"},
		{params: "observer: ProcessObserver", body: "select { after 0<selecttick> => { discard observer.Wait() } }", want: "ProcessObserver.Wait"},
		{body: "select { after 1<selecttick> => {} }", want: "select without default"},
	} {
		_, _, errors := analyzeSelectPlans(t, "module main\n@noBlock\nfn Probe("+tc.params+") void { "+tc.body+" }")
		if tc.want == "" {
			assertSemaErrors(t, errors, nil)
			continue
		}
		found := false
		for _, err := range errors {
			if strings.Contains(err.Message, tc.want) {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing %q blocking effect: %+v", tc.want, errors)
		}
	}
}

// TestSelectReturningBranchesDoNotNeedDefault prevents a fictitious no-branch
// path while retaining diagnostics for real fallthrough in a selected body.
// Rules: rules/concurrency/select.md — §§4(4),35;
// rules/concurrency/cancellation.md — §§14,26.
func TestSelectReturningBranchesDoNotNeedDefault(t *testing.T) {
	for _, tc := range []struct {
		branches string
		valid    bool
	}{
		{"after 0<selecttick> => { return 7 }", true},
		{"after 1<selecttick> => { return 7 }", true},
		{"after 0<selecttick> => { return 7 } after 1<selecttick> => { return 8 }", true},
		{"after 0<selecttick> => { return 7 } after 1<selecttick> => {}", false},
		{"after 0<selecttick> => {}", false},
	} {
		_, _, errors := analyzeSelectPlans(t, "module main\nfn Probe() int { select { "+tc.branches+" } }")
		if tc.valid {
			assertSemaErrors(t, errors, nil)
			continue
		}
		found := false
		for _, err := range errors {
			if strings.Contains(err.Message, "must return int") {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing return diagnostic for %s: %+v", tc.branches, errors)
		}
	}
}

// selectDurationUnits supplies ordinary time/length unit metadata for select
// fixtures without relying on unit-name heuristics in the implementation.
// Rules: rules/concurrency/select.md — §30; rules/types/units.md — Unit metadata.
func selectDurationUnits(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile("../../testdata/sema/select_duration/units.sec")
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
