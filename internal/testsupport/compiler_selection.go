package testsupport

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
)

const CompilerSelectionSchema = "sec.compiler-test-selection/v1"

// CompilerSelectionPlan is an inspectable selection output, not execution or
// conformance evidence. Excluded cases retain their required cells: a scheduler
// exclusion never makes a normative requirement not-applicable or passed.
// Rules: rules/compiler/compiler_testing.md §§44–46,50–52.
type CompilerSelectionPlan struct {
	Schema string                  `json:"schema"`
	Cases  []CompilerCaseSelection `json:"cases"`
}

type CompilerCaseSelection struct {
	CaseID   string       `json:"case_id"`
	Fixture  string       `json:"fixture"`
	Contract string       `json:"contract"`
	Selected bool         `json:"selected"`
	Reason   string       `json:"reason"`
	Cells    []MatrixCell `json:"cells"`
}

// PlanCompilerSelection validates the entire suite before exposing a detached,
// deterministic selection plan, including case exclusions and cell capability
// reasons. It uses the same matrix authority as execution, without opening
// fixtures, invoking observers or borrowing target facts from the host.
// Rules: rules/compiler/compiler_testing.md §§44–46,50–54.
func PlanCompilerSelection(suite CompilerSuite, selected []string) (CompilerSelectionPlan, error) {
	if err := ValidateCompilerSuite(suite); err != nil {
		return CompilerSelectionPlan{}, err
	}
	known := map[string]bool{}
	for _, c := range suite.Cases {
		known[c.ID] = true
	}
	chosen := map[string]bool{}
	for _, id := range selected {
		if !known[id] || chosen[id] {
			return CompilerSelectionPlan{}, fmt.Errorf("unknown/duplicate compiler case selector %q", id)
		}
		chosen[id] = true
	}
	cases := slices.Clone(suite.Cases)
	sort.Slice(cases, func(i, j int) bool { return cases[i].ID < cases[j].ID })
	plan := CompilerSelectionPlan{Schema: CompilerSelectionSchema, Cases: []CompilerCaseSelection{}}
	cellCount := 0
	for _, c := range cases {
		cells, err := ExpandCompilerMatrix(c.ID, c.Matrix)
		if err != nil {
			return CompilerSelectionPlan{}, err
		}
		cellCount += len(cells)
		if cellCount > 16384 {
			return CompilerSelectionPlan{}, fmt.Errorf("selection plan exceeds 16384 concrete cells")
		}
		entry := CompilerCaseSelection{CaseID: c.ID, Fixture: c.Fixture, Contract: c.Contract, Selected: len(selected) == 0 || chosen[c.ID], Cells: cells}
		switch {
		case len(selected) == 0:
			entry.Reason = "selected by complete suite"
		case entry.Selected:
			entry.Reason = "selected by explicit case identity"
		default:
			entry.Reason = "excluded by explicit case selection; requirements remain outstanding"
		}
		plan.Cases = append(plan.Cases, entry)
	}
	return plan, nil
}

// String gives humans the same concrete plans, dimensions, prerequisites,
// obligations and reasons as the JSON-serializable selection. It does not
// convert planned readiness into a successful test result.
// Rules: rules/compiler/compiler_testing.md §52(3–5).
func (p CompilerSelectionPlan) String() string {
	var out strings.Builder
	fmt.Fprintf(&out, "%s\n", p.Schema)
	for _, c := range p.Cases {
		status := "excluded"
		if c.Selected {
			status = "selected"
		}
		fmt.Fprintf(&out, "%q: %s (%s)\n", c.CaseID, status, c.Reason)
		fmt.Fprintf(&out, "  fixture=%q contract=%q\n", c.Fixture, c.Contract)
		for _, cell := range c.Cells {
			dimensions, _ := json.Marshal(cell.Dimensions)
			capabilities, _ := json.Marshal(cell.Capabilities)
			fmt.Fprintf(&out, "  %s %s plan=%q target=%q variant=%q abi=%q intent=%q\n", cell.ID, cell.State, cell.PlanID, cell.Target, cell.Variant, cell.ABI, cell.Intent)
			fmt.Fprintf(&out, "    %s; dimensions=%s capabilities=%s obligations=%q\n", cell.Reason, dimensions, capabilities, cell.Obligations)
		}
	}
	return out.String()
}
