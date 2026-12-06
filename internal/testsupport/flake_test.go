package testsupport

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func compilerHistory(outcomes ...CompilerAttemptOutcome) CompilerCaseHistory {
	history := CompilerCaseHistory{CaseID: "compiler.case", Invocation: "fixture+oracle+compiler+plan+options"}
	for i, outcome := range outcomes {
		history.Attempts = append(history.Attempts, CompilerAttempt{Number: i + 1, Invocation: history.Invocation, Outcome: outcome, ResultIdentity: string(outcome), Evidence: fmt.Sprintf("attempt-%d-artifact", i+1)})
	}
	return history
}

func TestCompilerFlakeClassification(t *testing.T) {
	for _, c := range []struct {
		name     string
		outcomes []CompilerAttemptOutcome
		status   CompilerCaseStatus
		first    int
	}{
		{"pass", []CompilerAttemptOutcome{AttemptPassed}, CasePassed, 0},
		{"repeat-pass", []CompilerAttemptOutcome{AttemptPassed, AttemptPassed}, CasePassed, 0},
		{"failure", []CompilerAttemptOutcome{AttemptFailed}, CaseFailed, 1},
		{"uniform-failure", []CompilerAttemptOutcome{AttemptFailed, AttemptFailed}, CaseFailed, 1},
		{"failure-then-success", []CompilerAttemptOutcome{AttemptFailed, AttemptPassed, AttemptPassed}, CaseIntermittent, 1},
		{"success-then-failure", []CompilerAttemptOutcome{AttemptPassed, AttemptFailed}, CaseIntermittent, 2},
		{"failure-surrounded-by-success", []CompilerAttemptOutcome{AttemptPassed, AttemptFailed, AttemptPassed}, CaseIntermittent, 2},
		{"skip", []CompilerAttemptOutcome{AttemptSkipped}, CaseSkipped, 0},
		{"repeat-skip", []CompilerAttemptOutcome{AttemptSkipped, AttemptSkipped}, CaseSkipped, 0},
		{"skip-is-not-retry-pass", []CompilerAttemptOutcome{AttemptFailed, AttemptSkipped}, CaseIntermittent, 1},
		{"applicability-drift", []CompilerAttemptOutcome{AttemptSkipped, AttemptPassed}, CaseIntermittent, 0},
		{"timeout", []CompilerAttemptOutcome{AttemptTimedOut}, CaseTimedOut, 1},
		{"timeout-then-pass", []CompilerAttemptOutcome{AttemptTimedOut, AttemptPassed}, CaseIntermittent, 1},
		{"infrastructure", []CompilerAttemptOutcome{AttemptInfrastructureFailure}, CaseInfrastructureFailure, 1},
		{"infrastructure-then-pass", []CompilerAttemptOutcome{AttemptInfrastructureFailure, AttemptPassed}, CaseIntermittent, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			history := compilerHistory(c.outcomes...)
			report, err := ClassifyCompilerCase(history)
			if err != nil || report.Status != c.status || report.ObservedStatus != c.status || report.FirstFailure != c.first || !reflect.DeepEqual(report.Attempts, history.Attempts) {
				t.Fatal(report, err)
			}
			if err := RequireCompilerCasePass(history); (err == nil) != (c.status == CasePassed) {
				t.Fatalf("pass gate: %v", err)
			}
			report.Attempts[0].Evidence = "tampered"
			report.Status = CasePassed
			if history.Attempts[0].Evidence == "tampered" {
				t.Fatal("report aliases producer history")
			}
			if err := RequireCompilerCasePass(history); (err == nil) != (c.status == CasePassed) {
				t.Fatal("forged report changed gate", err)
			}
		})
	}
	history := compilerHistory(AttemptPassed, AttemptPassed)
	history.Attempts[1].ResultIdentity = "different canonical output"
	report, err := ClassifyCompilerCase(history)
	if err != nil || report.Status != CaseIntermittent || RequireCompilerCasePass(history) == nil {
		t.Fatal(report, err)
	}
}

func TestCompilerQuarantineIsNotSkipOrPass(t *testing.T) {
	for _, outcomes := range [][]CompilerAttemptOutcome{nil, {AttemptPassed}, {AttemptFailed}, {AttemptFailed, AttemptPassed}, {AttemptInfrastructureFailure}} {
		history := compilerHistory(outcomes...)
		history.Quarantine = &CompilerQuarantine{Reason: "unresolved intermittent result", Owner: "compiler-testing", Tracking: "test-issue:123"}
		report, err := ClassifyCompilerCase(history)
		if err != nil || report.Status != CaseQuarantined || report.Quarantine.Tracking != "test-issue:123" || RequireCompilerCasePass(history) == nil {
			t.Fatal(report, err)
		}
		if len(outcomes) == 0 && report.ObservedStatus != CaseNotExecuted {
			t.Fatal(report)
		}
		report.Quarantine.Reason = "tampered"
		if history.Quarantine.Reason == "tampered" {
			t.Fatal("quarantine not detached")
		}
	}
}

func TestCompilerHistoryValidation(t *testing.T) {
	for _, c := range []struct {
		name   string
		mutate func(*CompilerCaseHistory)
	}{
		{"empty-case", func(h *CompilerCaseHistory) { h.CaseID = " " }},
		{"empty-invocation", func(h *CompilerCaseHistory) { h.Invocation = "" }},
		{"no-observations", func(h *CompilerCaseHistory) { h.Attempts = nil }},
		{"wrong-plan", func(h *CompilerCaseHistory) { h.Attempts[0].Invocation = "other-plan" }},
		{"missing-original", func(h *CompilerCaseHistory) { h.Attempts[0].Number = 2 }},
		{"unknown-outcome", func(h *CompilerCaseHistory) { h.Attempts[0].Outcome = "flaky-pass" }},
		{"missing-result", func(h *CompilerCaseHistory) { h.Attempts[0].ResultIdentity = "" }},
		{"missing-evidence", func(h *CompilerCaseHistory) { h.Attempts[0].Evidence = " " }},
		{"missing-quarantine-reason", func(h *CompilerCaseHistory) { h.Quarantine = &CompilerQuarantine{Owner: "o", Tracking: "issue"} }},
		{"missing-quarantine-owner", func(h *CompilerCaseHistory) { h.Quarantine = &CompilerQuarantine{Reason: "r", Tracking: "issue"} }},
		{"missing-quarantine-tracking", func(h *CompilerCaseHistory) { h.Quarantine = &CompilerQuarantine{Reason: "r", Owner: "o"} }},
		{"skip-quarantine", func(h *CompilerCaseHistory) {
			h.Attempts[0].Outcome = AttemptSkipped
			h.Quarantine = &CompilerQuarantine{Reason: "r", Owner: "o", Tracking: "issue"}
		}},
		{"bound", func(h *CompilerCaseHistory) { h.Attempts = make([]CompilerAttempt, 4097) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := compilerHistory(AttemptPassed)
			c.mutate(&h)
			if _, err := ClassifyCompilerCase(h); err == nil {
				t.Fatal("invalid history admitted")
			}
			if RequireCompilerCasePass(h) == nil {
				t.Fatal("invalid history passed")
			}
		})
	}
}

// TestCompilerFlakeProcessFixture is a real stateful subprocess: the exact same
// invocation rejects its valid control once, then succeeds on subsequent runs.
// It demonstrates the classification contract, not a bug in the Sec compiler.
// Rules: rules/compiler/compiler_testing.md §§41,53–54.
func TestCompilerFlakeProcessFixture(t *testing.T) {
	if len(os.Args) < 2 || !strings.HasPrefix(os.Args[len(os.Args)-1], "flake-state=") {
		return
	}
	state := strings.TrimPrefix(os.Args[len(os.Args)-1], "flake-state=")
	file, err := os.OpenFile(state, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		if err := file.Close(); err != nil {
			os.Exit(2)
		}
		fmt.Fprintln(os.Stderr, "fixture:1:1: error: transient valid-control rejection")
		os.Exit(1)
	}
	if !os.IsExist(err) {
		os.Exit(2)
	}
	os.Exit(0)
}

// TestCompilerRetryPreservesActualFailure uses the real process oracle, exact
// same tool/arguments and bounded attempts. Later successes must not pass the
// case or erase the first diagnostic artifact.
// Rules: rules/compiler/compiler_testing.md §§41–43,53–54.
func TestCompilerRetryPreservesActualFailure(t *testing.T) {
	tool, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"-test.run=^TestCompilerFlakeProcessFixture$", "--", "flake-state=" + filepath.Join(t.TempDir(), "state")}
	history := CompilerCaseHistory{CaseID: "selftest.retry-verifier", Invocation: "same-executable-arguments-fixture-plan"}
	for number := 1; number <= 3; number++ {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		failure := CheckVerifierAcceptance(ctx, tool, args)
		cancel()
		attempt := CompilerAttempt{Number: number, Invocation: history.Invocation, Outcome: AttemptPassed, ResultIdentity: "accepted-valid-control", Evidence: "valid-control accepted"}
		if failure != nil {
			attempt.Outcome = AttemptFailed
			attempt.ResultIdentity = "rejected-valid-control"
			attempt.Evidence = failure.Error()
		}
		history.Attempts = append(history.Attempts, attempt)
	}
	if history.Attempts[0].Outcome != AttemptFailed || history.Attempts[1].Outcome != AttemptPassed || history.Attempts[2].Outcome != AttemptPassed {
		t.Fatal(history)
	}
	report, err := ClassifyCompilerCase(history)
	if err != nil || report.Status != CaseIntermittent || report.FirstFailure != 1 || !strings.Contains(report.Attempts[0].Evidence, "transient valid-control rejection") {
		t.Fatal(report, err)
	}
	if RequireCompilerCasePass(history) == nil {
		t.Fatal("actual original failure erased by successful retries")
	}
}
