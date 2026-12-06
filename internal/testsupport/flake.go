package testsupport

import (
	"fmt"
	"strings"
)

// CompilerAttemptOutcome is an observed compiler-test result, not a source Sec
// testing outcome. A timeout or infrastructure fault is never a successful retry.
// Rules: rules/compiler/compiler_testing.md §§28(5),41–43,53.
type CompilerAttemptOutcome string

const (
	AttemptPassed                CompilerAttemptOutcome = "passed"
	AttemptFailed                CompilerAttemptOutcome = "failed"
	AttemptSkipped               CompilerAttemptOutcome = "skipped"
	AttemptTimedOut              CompilerAttemptOutcome = "timed-out"
	AttemptInfrastructureFailure CompilerAttemptOutcome = "infrastructure-failure"
)

// CompilerAttempt retains every original observation in execution order.
// Invocation identifies the same fixture, oracle, compiler/tool configuration,
// selected plan and declared test dimensions. ResultIdentity identifies the
// canonical observed result, not incidental timestamps or diagnostic formatting.
// Evidence points to the concrete failure/skip/replay record. Producers supply
// these identities from their actual runs; this service does not invent them.
// Rules: rules/compiler/compiler_testing.md §§19,40–43,54.
type CompilerAttempt struct {
	Number         int
	Invocation     string
	Outcome        CompilerAttemptOutcome
	ResultIdentity string
	Evidence       string
}

// CompilerQuarantine is explicit applicable-test policy with investigation
// provenance, not a skipped prerequisite or permission to count passing evidence.
// Rules: rules/compiler/compiler_testing.md §42(2)–(5).
type CompilerQuarantine struct {
	Reason   string
	Owner    string
	Tracking string
}

// CompilerCaseHistory is one case under identical declared inputs. A quarantined
// case may be held without execution; ordinary cases require at least one attempt.
// No runner, retry scheduling or source-language API is defined here.
// Rules: rules/compiler/compiler_testing.md §§41–43.
type CompilerCaseHistory struct {
	CaseID     string
	Invocation string
	Attempts   []CompilerAttempt
	Quarantine *CompilerQuarantine
}

type CompilerCaseStatus string

const (
	CasePassed                CompilerCaseStatus = "passed"
	CaseFailed                CompilerCaseStatus = "failed"
	CaseSkipped               CompilerCaseStatus = "skipped"
	CaseTimedOut              CompilerCaseStatus = "timed-out"
	CaseInfrastructureFailure CompilerCaseStatus = "infrastructure-failure"
	CaseIntermittent          CompilerCaseStatus = "intermittent"
	CaseQuarantined           CompilerCaseStatus = "quarantined"
	CaseNotExecuted           CompilerCaseStatus = "not-executed"
)

// CompilerCaseClassification preserves observations independently from quarantine
// policy. FirstFailure is the original one-based failing/timeout/infrastructure
// attempt, or zero when absent. Results and policy are detached from the producer.
// Rules: rules/compiler/compiler_testing.md §§41–43.
type CompilerCaseClassification struct {
	CaseID         string
	Invocation     string
	Status         CompilerCaseStatus
	ObservedStatus CompilerCaseStatus
	FirstFailure   int
	Attempts       []CompilerAttempt
	Quarantine     *CompilerQuarantine
}

// ClassifyCompilerCase never lets later success erase a failure. Inconsistent
// canonical results under identical declared inputs stay intermittent, including
// a skip/execute discrepancy. Uniform failures remain failed observations, not
// proof that future runs must fail. Quarantine is separately visible and never
// makes a case eligible for passing conformance evidence.
// Rules: rules/compiler/compiler_testing.md §§41(1)–(5),42(1)–(6),43,53–54.
func ClassifyCompilerCase(history CompilerCaseHistory) (CompilerCaseClassification, error) {
	report := CompilerCaseClassification{CaseID: history.CaseID, Invocation: history.Invocation, ObservedStatus: CaseNotExecuted}
	if strings.TrimSpace(history.CaseID) == "" || strings.TrimSpace(history.Invocation) == "" {
		return report, fmt.Errorf("compiler case needs stable case and invocation identities")
	}
	if len(history.Attempts) > 4096 {
		return report, fmt.Errorf("compiler case %q exceeds 4096-attempt classification bound", history.CaseID)
	}
	if history.Quarantine != nil {
		q := *history.Quarantine
		if strings.TrimSpace(q.Reason) == "" || strings.TrimSpace(q.Owner) == "" || strings.TrimSpace(q.Tracking) == "" {
			return report, fmt.Errorf("compiler case %q quarantine needs reason, owner and tracking provenance", history.CaseID)
		}
		report.Quarantine = &q
	} else if len(history.Attempts) == 0 {
		return report, fmt.Errorf("compiler case %q has no observed attempts", history.CaseID)
	}
	for index, attempt := range history.Attempts {
		if attempt.Number != index+1 {
			return report, fmt.Errorf("compiler case %q attempt sequence must retain the original contiguous execution order", history.CaseID)
		}
		if attempt.Invocation != history.Invocation {
			return report, fmt.Errorf("compiler case %q mixes declared inputs at attempt %d", history.CaseID, attempt.Number)
		}
		if strings.TrimSpace(attempt.ResultIdentity) == "" || strings.TrimSpace(attempt.Evidence) == "" {
			return report, fmt.Errorf("compiler case %q attempt %d lacks canonical result or evidence", history.CaseID, attempt.Number)
		}
		var status CompilerCaseStatus
		switch attempt.Outcome {
		case AttemptPassed:
			status = CasePassed
		case AttemptFailed:
			status = CaseFailed
		case AttemptSkipped:
			status = CaseSkipped
			if report.Quarantine != nil {
				return report, fmt.Errorf("compiler case %q mixes inapplicable skip with applicable quarantine", history.CaseID)
			}
		case AttemptTimedOut:
			status = CaseTimedOut
		case AttemptInfrastructureFailure:
			status = CaseInfrastructureFailure
		default:
			return report, fmt.Errorf("compiler case %q has unknown attempt outcome %q", history.CaseID, attempt.Outcome)
		}
		if report.FirstFailure == 0 && attempt.Outcome != AttemptPassed && attempt.Outcome != AttemptSkipped {
			report.FirstFailure = attempt.Number
		}
		if index == 0 {
			report.ObservedStatus = status
		} else if attempt.Outcome != history.Attempts[0].Outcome || attempt.ResultIdentity != history.Attempts[0].ResultIdentity {
			report.ObservedStatus = CaseIntermittent
		}
	}
	report.Attempts = append([]CompilerAttempt(nil), history.Attempts...)
	report.Status = report.ObservedStatus
	if report.Quarantine != nil {
		report.Status = CaseQuarantined
	}
	return report, nil
}

// RequireCompilerCasePass is the conformance gate: skipped, quarantined,
// intermittent, incomplete and operationally failed cases cannot count as passed.
// It reclassifies the original history rather than trusting a mutable report.
// Rules: rules/compiler/compiler_testing.md §§41–42,53–54.
func RequireCompilerCasePass(history CompilerCaseHistory) error {
	report, err := ClassifyCompilerCase(history)
	if err != nil {
		return err
	}
	if report.Status != CasePassed {
		return fmt.Errorf("compiler case %q is %s (observed %s; first failure attempt %d), not passing conformance evidence", report.CaseID, report.Status, report.ObservedStatus, report.FirstFailure)
	}
	return nil
}
