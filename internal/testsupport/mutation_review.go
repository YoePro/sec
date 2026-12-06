package testsupport

import (
	"fmt"
	"sort"
	"strings"
)

// MutationOutcome keeps evidence gaps distinct from detected semantic faults.
// No process failure, timeout or green test suite implies a killed/equivalent
// mutant. Producers classify their own execution evidence explicitly.
// Rules: rules/compiler/compiler_testing.md §§56–58.
type MutationOutcome string

const (
	MutationKilled                MutationOutcome = "killed"
	MutationSurvived              MutationOutcome = "survived"
	MutationEquivalent            MutationOutcome = "equivalent"
	MutationUnbuildable           MutationOutcome = "unbuildable"
	MutationTimedOut              MutationOutcome = "timed-out"
	MutationInfrastructureFailure MutationOutcome = "infrastructure-failure"
)

// MutationReview records accountable evidence for equivalence/irrelevance or
// a separately tracked non-equivalent survivor gap. A review does not change a
// survivor's observed outcome. These are in-memory contracts, not a persistent
// compiler-test metadata format.
// Rules: rules/compiler/compiler_testing.md §58(3)–(6).
type MutationReview struct {
	Reviewer    string
	Evidence    string
	Disposition string // equivalent, irrelevant, tracked-gap
	Tracking    string // required for tracked-gap
}

// MutationResult retains stable mutant/contract/run identities and concrete
// evidence. Killed requires a passing baseline and a named relevant assertion
// failure. Build faults, deadlines and infrastructure failures remain inconclusive.
// Rules: rules/compiler/compiler_testing.md §§54,56–58.
type MutationResult struct {
	ID              string
	Contract        string
	RunIdentity     string
	Outcome         MutationOutcome
	Evidence        string
	BaselinePassed  bool
	FailedAssertion string
	Review          *MutationReview
}

// MutationReviewReport provides deterministic inspection without a misleading
// mutation score. TrackedGaps remain gaps even when all required reviews exist.
// Rules: rules/compiler/compiler_testing.md §58.
type MutationReviewReport struct {
	Results      []MutationResult
	Counts       map[MutationOutcome]int
	NeedsReview  []string
	Inconclusive []string
	TrackedGaps  []string
}

// AuditMutationResults validates every observation, preserves all six outcome
// classes and identifies survivors needing review. Equivalence is accepted only
// with explicit reviewer evidence; a successful mutant remains Survived otherwise.
// Rules: rules/compiler/compiler_testing.md §§53–54,58.
func AuditMutationResults(results []MutationResult) (MutationReviewReport, error) {
	report := MutationReviewReport{Counts: map[MutationOutcome]int{MutationKilled: 0, MutationSurvived: 0, MutationEquivalent: 0, MutationUnbuildable: 0, MutationTimedOut: 0, MutationInfrastructureFailure: 0}}
	if len(results) == 0 {
		return report, fmt.Errorf("empty mutation campaign is not evidence")
	}
	seen := map[string]bool{}
	for _, result := range results {
		if strings.TrimSpace(result.ID) == "" || strings.TrimSpace(result.Contract) == "" || strings.TrimSpace(result.RunIdentity) == "" || strings.TrimSpace(result.Evidence) == "" {
			return report, fmt.Errorf("mutation %q lacks identity, contract, run or evidence", result.ID)
		}
		if seen[result.ID] {
			return report, fmt.Errorf("duplicate mutation identity %q", result.ID)
		}
		seen[result.ID] = true
		if _, ok := report.Counts[result.Outcome]; !ok {
			return report, fmt.Errorf("mutation %q has unknown outcome %q", result.ID, result.Outcome)
		}
		if result.Outcome == MutationKilled || result.Outcome == MutationSurvived || result.Outcome == MutationEquivalent {
			if !result.BaselinePassed {
				return report, fmt.Errorf("mutation %q lacks a passing baseline", result.ID)
			}
		}
		if result.Outcome == MutationKilled {
			if strings.TrimSpace(result.FailedAssertion) == "" {
				return report, fmt.Errorf("killed mutation %q lacks a relevant failed assertion", result.ID)
			}
		} else if result.FailedAssertion != "" {
			return report, fmt.Errorf("mutation %q has a failed assertion without killed outcome", result.ID)
		}
		if review := result.Review; review != nil {
			if result.Outcome != MutationSurvived && result.Outcome != MutationEquivalent {
				return report, fmt.Errorf("mutation %q cannot carry survivor review", result.ID)
			}
			if strings.TrimSpace(review.Reviewer) == "" || strings.TrimSpace(review.Evidence) == "" {
				return report, fmt.Errorf("mutation %q review lacks reviewer or evidence", result.ID)
			}
			switch review.Disposition {
			case "equivalent", "irrelevant":
				if review.Tracking != "" {
					return report, fmt.Errorf("mutation %q has contradictory gap tracking", result.ID)
				}
			case "tracked-gap":
				if result.Outcome != MutationSurvived || strings.TrimSpace(review.Tracking) == "" {
					return report, fmt.Errorf("mutation %q gap requires survivor outcome and tracking reference", result.ID)
				}
				report.TrackedGaps = append(report.TrackedGaps, result.ID)
			default:
				return report, fmt.Errorf("mutation %q has unknown review disposition", result.ID)
			}
		} else if result.Outcome == MutationEquivalent {
			return report, fmt.Errorf("equivalent mutation %q lacks reviewed evidence", result.ID)
		} else if result.Outcome == MutationSurvived {
			report.NeedsReview = append(report.NeedsReview, result.ID)
		}
		copyResult := result
		if result.Review != nil {
			review := *result.Review
			copyResult.Review = &review
		}
		report.Results = append(report.Results, copyResult)
		report.Counts[result.Outcome]++
		switch result.Outcome {
		case MutationUnbuildable, MutationTimedOut, MutationInfrastructureFailure:
			report.Inconclusive = append(report.Inconclusive, result.ID)
		}
	}
	sort.Slice(report.Results, func(i, j int) bool { return report.Results[i].ID < report.Results[j].ID })
	sort.Strings(report.NeedsReview)
	sort.Strings(report.Inconclusive)
	sort.Strings(report.TrackedGaps)
	return report, nil
}

// RequireMutationReview is the campaign acceptance gate. Explicitly tracked
// gaps satisfy review, never conformance; inconclusive runs must be retried or
// diagnosed and cannot be counted as detected faults.
// Rules: rules/compiler/compiler_testing.md §58(1)–(6).
func RequireMutationReview(results []MutationResult) error {
	report, err := AuditMutationResults(results)
	if err != nil {
		return err
	}
	if len(report.NeedsReview) > 0 || len(report.Inconclusive) > 0 {
		return fmt.Errorf("mutation review incomplete: unreviewed=%v inconclusive=%v", report.NeedsReview, report.Inconclusive)
	}
	return nil
}
