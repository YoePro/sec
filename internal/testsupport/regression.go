package testsupport

import (
	"bytes"
	"context"
	"fmt"
	"strings"
)

// FailurePredicate identifies the violated contract, rather than a coincidental
// crash, diagnostic count or textual output. Producers must classify observations
// at the earliest applicable owning compiler phase.
// Rules: rules/compiler/compiler_testing.md §§62–66.
type FailurePredicate struct{ Phase, Contract, Invariant string }

// Regression records stable provenance independently of fixture names and test
// layout. BeforeFix is demonstrated evidence when available; otherwise its
// absence must be explained. CurrentOracle refers to current canonical semantics.
// Rules: rules/compiler/compiler_testing.md §§62–66,70.
type Regression struct {
	CaseID, Tracking, OriginalInput, PreservedInput string
	Configuration, Plan, Replay, CurrentOracle      string
	Predicate                                       FailurePredicate
	BeforeFix, BeforeFixUnavailable, AfterFix       string
}

// Validate checks that historical evidence cannot silently replace the current
// contract or lose the concrete reproducer and invocation needed for replay.
// It validates producer-supplied evidence, not the truth of an arbitrary string.
// Rules: rules/compiler/compiler_testing.md §§62–66,70.
func (r Regression) Validate() error {
	for _, s := range []string{r.CaseID, r.Tracking, r.OriginalInput, r.PreservedInput, r.Configuration, r.Plan, r.Replay, r.CurrentOracle, r.AfterFix, r.Predicate.Phase, r.Predicate.Contract, r.Predicate.Invariant} {
		if strings.TrimSpace(s) == "" {
			return fmt.Errorf("regression needs stable identity, replay, current oracle and concrete failure/fix evidence")
		}
	}
	if (strings.TrimSpace(r.BeforeFix) == "") == (strings.TrimSpace(r.BeforeFixUnavailable) == "") {
		return fmt.Errorf("regression needs either demonstrated pre-fix evidence or an explicit reason it is unavailable")
	}
	return nil
}

// ReductionResult keeps a faithful best candidate even when its explicit work
// budget is exhausted. Complete means deletion minimization converged, not that
// the input is globally minimal. Original artifacts are never overwritten.
// Rules: rules/compiler/compiler_testing.md §§33,63.
type ReductionResult struct {
	Input    []byte
	Attempts int
	Complete bool
}

// ReduceRegression deletes contiguous line groups only when the exact original
// predicate still holds. Syntax errors, other phases/invariants and ordinary
// success cannot replace that failure. An observer error or cancellation aborts
// without publishing a candidate as verified. Input and observer buffers detach.
// No fuzz campaign, source rewrite or source-language shrinking API is introduced.
// Rules: rules/compiler/compiler_testing.md §§33,43,53–54,63.
func ReduceRegression(ctx context.Context, input []byte, want FailurePredicate, budget int, observe func(context.Context, []byte) (FailurePredicate, error)) (ReductionResult, error) {
	if ctx == nil || observe == nil || budget < 1 || budget > 10000 || len(input) == 0 || len(input) > 1<<20 || strings.TrimSpace(want.Phase) == "" || strings.TrimSpace(want.Contract) == "" || strings.TrimSpace(want.Invariant) == "" {
		return ReductionResult{}, fmt.Errorf("reduction needs bounded input/budget, context, observer and an exact failure predicate")
	}
	attempts := 0
	check := func(data []byte) (bool, error) {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		attempts++
		got, err := observe(ctx, bytes.Clone(data))
		if err != nil {
			return false, err
		}
		if err = ctx.Err(); err != nil {
			return false, err
		}
		return got == want, nil
	}
	ok, err := check(input)
	if err != nil {
		return ReductionResult{}, err
	}
	if !ok {
		return ReductionResult{}, fmt.Errorf("original input does not reproduce the required failure predicate")
	}
	lines := bytes.SplitAfter(bytes.Clone(input), []byte("\n"))
	if len(lines[len(lines)-1]) == 0 {
		lines = lines[:len(lines)-1]
	}
	parts := 2
	for len(lines) > 0 {
		size := (len(lines) + parts - 1) / parts
		reduced := false
		for start := 0; start < len(lines); start += size {
			if attempts >= budget {
				return ReductionResult{bytes.Join(lines, nil), attempts, false}, nil
			}
			end := min(start+size, len(lines))
			candidate := append(append([][]byte{}, lines[:start]...), lines[end:]...)
			ok, err := check(bytes.Join(candidate, nil))
			if err != nil {
				return ReductionResult{}, err
			}
			if ok {
				lines = candidate
				parts = max(2, parts-1)
				reduced = true
				break
			}
		}
		if reduced {
			continue
		}
		if parts >= len(lines) {
			break
		}
		parts = min(len(lines), parts*2)
	}
	return ReductionResult{bytes.Join(lines, nil), attempts, true}, nil
}

// RegressionRetirement exposes every obligation that loses its last evidence.
// Replacements list actual remaining cases, never merely a retirement reason.
// Rules: rules/compiler/compiler_testing.md §§60,65,70.
type RegressionRetirement struct {
	CaseID, Reason, Review string
	Obligations            []string
	Replacements           map[string][]string
}

// AuditRegressionRetirement reports uncovered obligations in their declared
// order; a caller must track these gaps rather than treating retirement as a pass.
// Rules: rules/compiler/compiler_testing.md §§60,65,70.
func AuditRegressionRetirement(r RegressionRetirement) ([]string, error) {
	if strings.TrimSpace(r.CaseID) == "" || strings.TrimSpace(r.Reason) == "" || strings.TrimSpace(r.Review) == "" || len(r.Obligations) == 0 {
		return nil, fmt.Errorf("retirement needs identity, reason, review and affected obligations")
	}
	seen := map[string]bool{}
	gaps := []string{}
	for _, o := range r.Obligations {
		if strings.TrimSpace(o) == "" || seen[o] {
			return nil, fmt.Errorf("retirement obligations must be nonempty and unique")
		}
		seen[o] = true
		cases := map[string]bool{}
		for _, c := range r.Replacements[o] {
			if strings.TrimSpace(c) == "" || c == r.CaseID || cases[c] {
				return nil, fmt.Errorf("replacement must identify a distinct remaining case")
			}
			cases[c] = true
		}
		if len(cases) == 0 {
			gaps = append(gaps, o)
		}
	}
	for o := range r.Replacements {
		if !seen[o] {
			return nil, fmt.Errorf("replacement names an undeclared obligation")
		}
	}
	return gaps, nil
}
