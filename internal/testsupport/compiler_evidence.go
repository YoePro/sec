package testsupport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// CompilerObligation associates a canonical owner/rule with the case/matrix
// requirements that together supply its evidence. One obligation can need several
// cases; one case can serve several obligations. Authors own coverage sufficiency.
// Rules: rules/compiler/compiler_testing.md §§9,44–45,51,60.
type CompilerObligation struct {
	ID       string                    `json:"id"`
	Owner    string                    `json:"owner"`
	Rule     string                    `json:"rule"`
	Bindings []CompilerEvidenceBinding `json:"bindings"`
}

type CompilerEvidenceBinding struct {
	CaseID        string `json:"case_id"`
	RequirementID string `json:"requirement_id"`
}

// CompilerCellHistory retains all attempts for one exact concrete matrix cell.
// Retry success cannot overwrite an earlier failure; quarantine is separate policy.
// Rules: rules/compiler/compiler_testing.md §§41–43,45,50–51.
type CompilerCellHistory struct {
	CellID     string
	Attempts   []CompilerCaseResult
	Quarantine *CompilerQuarantine
}

type CompilerCellEvidence struct {
	Cell         MatrixCell `json:"cell"`
	State        string     `json:"state"`
	FirstFailure int        `json:"first_failure,omitempty"`
	Attempts     int        `json:"attempts"`
	Reason       string     `json:"reason"`
}

type CompilerObligationEvidence struct {
	ID        string                 `json:"id"`
	Owner     string                 `json:"owner"`
	Rule      string                 `json:"rule"`
	Satisfied bool                   `json:"satisfied"`
	Cells     []CompilerCellEvidence `json:"cells"`
}

// AuditCompilerEvidence computes a detached deterministic obligation-to-execution
// graph. Missing, blocked, quarantined or failed cells remain explicit gaps. A
// not-applicable cell is never positive evidence; all-inapplicable coverage cannot
// close an obligation. This audits declared requirements, not global feature
// sufficiency or governance implementation state. Unknown/duplicate references
// abort transactionally instead of silently weakening the evidence graph.
// Rules: rules/compiler/compiler_testing.md §§9,41–45,50–53,60.
func AuditCompilerEvidence(suite CompilerSuite, obligations []CompilerObligation, histories []CompilerCellHistory) ([]CompilerObligationEvidence, error) {
	if err := ValidateCompilerSuite(suite); err != nil {
		return nil, err
	}
	if len(obligations) == 0 || len(obligations) > 1024 {
		return nil, fmt.Errorf("evidence graph needs bounded canonical obligations")
	}
	cases := map[string]CompilerTestCase{}
	cells := map[string]MatrixCell{}
	byCase := map[string][]MatrixCell{}
	for _, c := range suite.Cases {
		cases[c.ID] = c
		expanded, err := ExpandCompilerMatrix(c.ID, c.Matrix)
		if err != nil {
			return nil, err
		}
		byCase[c.ID] = expanded
		for _, cell := range expanded {
			cells[cell.ID] = cell
			if len(cells) > 16384 {
				return nil, fmt.Errorf("evidence graph exceeds 16384 concrete cells")
			}
		}
	}
	observed := map[string]CompilerCellEvidence{}
	for _, history := range histories {
		cell, ok := cells[history.CellID]
		if !ok {
			return nil, fmt.Errorf("history names unknown matrix cell")
		}
		if _, duplicate := observed[history.CellID]; duplicate {
			return nil, fmt.Errorf("duplicate cell history would overwrite evidence")
		}
		if cell.State != "ready" {
			return nil, fmt.Errorf("history claims execution of an excluded/blocked matrix cell")
		}
		if len(history.Attempts) > 4096 {
			return nil, fmt.Errorf("excessive compiler attempt history")
		}
		if len(history.Attempts) == 0 && history.Quarantine == nil {
			return nil, fmt.Errorf("empty observation is not execution evidence")
		}
		classification := CompilerCaseHistory{CaseID: cell.CaseID, Invocation: cell.ID, Quarantine: history.Quarantine}
		var firstInput [32]byte
		for index, attempt := range history.Attempts {
			if attempt.CaseID != cell.CaseID || !reflect.DeepEqual(attempt.Cell, cell) {
				return nil, fmt.Errorf("attempt belongs to a different case or concrete plan")
			}
			input := sha256.Sum256(attempt.Source)
			if index == 0 {
				firstInput = input
			} else if input != firstInput {
				return nil, fmt.Errorf("attempts under one invocation changed concrete inputs")
			}
			outcome := CompilerAttemptOutcome(attempt.State)
			switch outcome {
			case AttemptPassed:
				if err := checkCompilerCellPass(cases[cell.CaseID], cell, attempt); err != nil {
					return nil, fmt.Errorf("forged passing observation: %w", err)
				}
			case AttemptFailed, AttemptTimedOut, AttemptInfrastructureFailure:
			default:
				return nil, fmt.Errorf("unknown or unexecuted attempt state")
			}
			facts := slices.Clone(attempt.Actual)
			sort.Slice(facts, func(i, j int) bool {
				if facts[i].Kind == facts[j].Kind {
					return facts[i].Value < facts[j].Value
				}
				return facts[i].Kind < facts[j].Kind
			})
			canonical, _ := json.Marshal(struct {
				Input [32]byte
				Facts []CompilerFact
				State string
			}{input, facts, attempt.State})
			digest := sha256.Sum256(canonical)
			classification.Attempts = append(classification.Attempts, CompilerAttempt{Number: index + 1, Invocation: cell.ID, Outcome: outcome, ResultIdentity: hex.EncodeToString(digest[:]), Evidence: cell.ID + fmt.Sprintf("/attempt-%d", index+1)})
		}
		report, err := ClassifyCompilerCase(classification)
		if err != nil {
			return nil, err
		}
		observed[cell.ID] = CompilerCellEvidence{Cell: cloneCompilerCell(cell), State: string(report.Status), FirstFailure: report.FirstFailure, Attempts: len(report.Attempts), Reason: "observed compiler execution"}
		if report.Quarantine != nil {
			entry := observed[cell.ID]
			entry.Reason = report.Quarantine.Reason + " (" + report.Quarantine.Tracking + ")"
			observed[cell.ID] = entry
		}
	}
	out := []CompilerObligationEvidence{}
	seen := map[string]bool{}
	for _, obligation := range obligations {
		if strings.TrimSpace(obligation.ID) == "" || seen[obligation.ID] || strings.TrimSpace(obligation.Owner) == "" || strings.TrimSpace(obligation.Rule) == "" || len(obligation.Bindings) == 0 || len(obligation.Bindings) > 4096 {
			return nil, fmt.Errorf("obligation needs unique identity, canonical owner/rule and explicit bindings")
		}
		seen[obligation.ID] = true
		required := map[string]MatrixCell{}
		bindings := map[CompilerEvidenceBinding]bool{}
		for _, binding := range obligation.Bindings {
			c, ok := cases[binding.CaseID]
			if !ok || bindings[binding] {
				return nil, fmt.Errorf("unknown case or duplicate obligation binding")
			}
			bindings[binding] = true
			known := false
			for _, req := range c.Matrix.Requirements {
				known = known || req.ID == binding.RequirementID
			}
			if !known {
				return nil, fmt.Errorf("obligation refers to an unknown case requirement")
			}
			for _, cell := range byCase[c.ID] {
				if slices.Contains(cell.Obligations, binding.RequirementID) {
					required[cell.ID] = cell
				}
			}
		}
		result := CompilerObligationEvidence{ID: obligation.ID, Owner: obligation.Owner, Rule: obligation.Rule, Satisfied: true, Cells: []CompilerCellEvidence{}}
		positive := false
		for _, cell := range required {
			entry, ok := observed[cell.ID]
			if !ok {
				entry = CompilerCellEvidence{Cell: cloneCompilerCell(cell), State: cell.State, Reason: cell.Reason}
				if cell.State == "ready" {
					entry.State = "not-run"
					entry.Reason = "required execution has no observation"
				}
			}
			if entry.State == "passed" {
				positive = true
			} else if entry.State != "not-applicable" {
				result.Satisfied = false
			}
			result.Cells = append(result.Cells, entry)
		}
		if !positive {
			result.Satisfied = false
		}
		sort.Slice(result.Cells, func(i, j int) bool { return result.Cells[i].Cell.ID < result.Cells[j].Cell.ID })
		out = append(out, result)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
