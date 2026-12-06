package testsupport

import (
	"reflect"
	"testing"
)

func mutationFixture(id string, outcome MutationOutcome) MutationResult {
	result := MutationResult{ID: id, Contract: "verifier:reject-invalid-ownership", RunIdentity: "baseline+mutant/same-tool-plan-tests", Outcome: outcome, Evidence: "captured concrete run", BaselinePassed: true}
	if outcome == MutationKilled {
		result.FailedAssertion = "TestNegativeVerifierContract/use-after-move"
	}
	if outcome == MutationEquivalent {
		result.Review = &MutationReview{Reviewer: "reviewer", Evidence: "the changed branch is unreachable under this contract", Disposition: "equivalent"}
	}
	return result
}

func TestMutationOutcomeReview(t *testing.T) {
	var results []MutationResult
	for _, outcome := range []MutationOutcome{MutationKilled, MutationSurvived, MutationEquivalent, MutationUnbuildable, MutationTimedOut, MutationInfrastructureFailure} {
		results = append(results, mutationFixture(string(outcome), outcome))
	}
	report, err := AuditMutationResults(results)
	if err != nil {
		t.Fatal(err)
	}
	for _, outcome := range []MutationOutcome{MutationKilled, MutationSurvived, MutationEquivalent, MutationUnbuildable, MutationTimedOut, MutationInfrastructureFailure} {
		if report.Counts[outcome] != 1 {
			t.Fatal(report)
		}
	}
	if !reflect.DeepEqual(report.NeedsReview, []string{"survived"}) || len(report.Inconclusive) != 3 {
		t.Fatal(report)
	}
	if RequireMutationReview(results) == nil {
		t.Fatal("incomplete campaign passed")
	}
	if results[1].Outcome != MutationSurvived {
		t.Fatal("green mutant silently became equivalent")
	}
	results[1].Review = &MutationReview{Reviewer: "reviewer", Evidence: "negative oracle does not exercise this branch", Disposition: "tracked-gap", Tracking: "governance/testing.yaml#mutation-testing"}
	report, err = AuditMutationResults(results[:3])
	if err != nil || len(report.TrackedGaps) != 1 || len(report.NeedsReview) != 0 {
		t.Fatal(report, err)
	}
	if err := RequireMutationReview(results[:3]); err != nil {
		t.Fatal(err)
	}
	if report.Counts[MutationSurvived] != 1 {
		t.Fatal("tracked gap disappeared from outcomes")
	}
	// Inspection is independent of producer ordering and returned data is fresh.
	reverse := []MutationResult{results[5], results[4], results[3], results[2], results[1], results[0]}
	first, _ := AuditMutationResults(results)
	second, _ := AuditMutationResults(reverse)
	if !reflect.DeepEqual(first, second) {
		t.Fatal(first, second)
	}
	first.Counts[MutationKilled] = 99
	for i := range first.Results {
		if first.Results[i].Review != nil {
			first.Results[i].Review.Evidence = "tampered"
		}
	}
	again, _ := AuditMutationResults(results)
	if again.Counts[MutationKilled] != 1 || !reflect.DeepEqual(again, second) {
		t.Fatal("report mutated producer")
	}
}

func TestMutationReviewRejectsInvalidEvidence(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*MutationResult)
	}{
		{"unknown-outcome", func(r *MutationResult) { r.Outcome = "pass" }},
		{"missing-contract", func(r *MutationResult) { r.Contract = " " }},
		{"missing-run", func(r *MutationResult) { r.RunIdentity = "" }},
		{"missing-evidence", func(r *MutationResult) { r.Evidence = "" }},
		{"failed-baseline", func(r *MutationResult) { r.BaselinePassed = false }},
		{"no-failed-assertion", func(r *MutationResult) { r.FailedAssertion = "" }},
		{"unreviewed-equivalent", func(r *MutationResult) { r.Outcome = MutationEquivalent; r.FailedAssertion = ""; r.Review = nil }},
		{"false-kill", func(r *MutationResult) { r.Outcome = MutationTimedOut }},
		{"killed-review", func(r *MutationResult) { r.Review = &MutationReview{} }},
		{"empty-review", func(r *MutationResult) {
			r.Outcome = MutationSurvived
			r.FailedAssertion = ""
			r.Review = &MutationReview{}
		}},
		{"unknown-disposition", func(r *MutationResult) {
			r.Outcome = MutationSurvived
			r.FailedAssertion = ""
			r.Review = &MutationReview{Reviewer: "r", Evidence: "e", Disposition: "approved"}
		}},
		{"untracked-gap", func(r *MutationResult) {
			r.Outcome = MutationSurvived
			r.FailedAssertion = ""
			r.Review = &MutationReview{Reviewer: "r", Evidence: "e", Disposition: "tracked-gap"}
		}},
		{"equivalent-gap", func(r *MutationResult) {
			r.Outcome = MutationEquivalent
			r.FailedAssertion = ""
			r.Review = &MutationReview{Reviewer: "r", Evidence: "e", Disposition: "tracked-gap", Tracking: "issue"}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := mutationFixture("mutant", MutationKilled)
			test.change(&r)
			if _, err := AuditMutationResults([]MutationResult{r}); err == nil {
				t.Fatal("invalid evidence admitted")
			}
		})
	}
	if _, err := AuditMutationResults(nil); err == nil {
		t.Fatal("empty campaign admitted")
	}
	r := mutationFixture("same", MutationKilled)
	if _, err := AuditMutationResults([]MutationResult{r, r}); err == nil {
		t.Fatal("duplicate identities admitted")
	}
}

// TestMutationReviewOracleFaults deliberately weakens a real assertion adapter.
// This small campaign exercises the review consumer; it is not evidence that all
// soundness-critical compiler mutation campaigns have been implemented.
// Rules: rules/compiler/compiler_testing.md §§54,56–58.
func TestMutationReviewOracleFaults(t *testing.T) {
	want := FactExpectation[int]{Mode: FactsExactly, Required: []int{1}}
	bad := []int{2}
	if CheckFacts(bad, want) == nil || CheckFacts([]int{1}, want) != nil {
		t.Fatal("broken baseline oracle")
	}
	for _, c := range []struct {
		id      string
		oracle  func() error
		outcome MutationOutcome
	}{
		{"erase-required-facts", func() error { return nil }, MutationKilled},
		{"identity-equivalent", func() error { return CheckFacts(bad, want) }, MutationSurvived},
	} {
		// The concrete contract test requires rejection of the invalid fact.
		got := MutationSurvived
		if c.oracle() == nil {
			got = MutationKilled
		}
		if got != c.outcome {
			t.Fatal(c.id, got)
		}
		result := mutationFixture(c.id, got)
		if got == MutationKilled {
			result.FailedAssertion = "invalid-fact-must-be-rejected"
		}
		if err := RequireMutationReview([]MutationResult{result}); (err == nil) != (got == MutationKilled) {
			t.Fatal(c.id, err)
		}
		if got == MutationSurvived {
			result.Review = &MutationReview{Reviewer: "test-fixture", Evidence: "identity transformation changes no oracle result", Disposition: "equivalent"}
			if err := RequireMutationReview([]MutationResult{result}); err != nil {
				t.Fatal(err)
			}
		}
	}
}
