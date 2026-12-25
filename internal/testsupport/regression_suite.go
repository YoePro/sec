package testsupport

import (
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
)

// CompilerRegressionBinding preserves a historical regression identity while
// linking it explicitly to current obligations and their ordinary case/matrix
// executions. File names and Go test names need not encode the defect identity.
// Rules: rules/compiler/compiler_testing.md §§64–66,70.
type CompilerRegressionBinding struct {
	RegressionID string
	Obligations  []string
}

type CompilerRegressionAudit struct {
	FixtureRoot string // Repository-relative root of Suite fixture identities.
	Suite       CompilerSuite
	Catalog     CorpusCatalog
	Bindings    []CompilerRegressionBinding
	Obligations []CompilerObligation
	Histories   []CompilerCellHistory
}

// CompilerRegressionEvidence joins preserved provenance and actual current-rule
// evidence. AfterFix text and historical failure evidence cannot manufacture a
// successful execution. A retirement review must retain every affected obligation.
// Rules: rules/compiler/compiler_testing.md §§60,62–66,70.
type CompilerRegressionEvidence struct {
	Provenance  Regression
	Satisfied   bool
	Obligations []CompilerObligationEvidence
}

// PlanCompilerRegressionSelection selects historical regression identities
// through their current ordinary case/obligation bindings. Controls needed by
// those obligations stay selected. Planning ignores execution history and never
// converts missing observations into positive evidence.
// Rules: rules/compiler/compiler_testing.md §§52–54,64–66,70.
func PlanCompilerRegressionSelection(request CompilerRegressionAudit, selected []string) (CompilerSelectionPlan, error) {
	request.Histories = nil
	rows, err := AuditCompilerRegressions(request)
	if err != nil {
		return CompilerSelectionPlan{}, err
	}
	known := map[string]bool{}
	for _, row := range rows {
		known[row.Provenance.CaseID] = true
	}
	chosen := map[string]bool{}
	for _, id := range selected {
		if !known[id] || chosen[id] {
			return CompilerSelectionPlan{}, fmt.Errorf("unknown/duplicate regression selector")
		}
		chosen[id] = true
	}
	cases := map[string]bool{}
	for _, row := range rows {
		if len(selected) != 0 && !chosen[row.Provenance.CaseID] {
			continue
		}
		for _, obligation := range row.Obligations {
			for _, cell := range obligation.Cells {
				cases[cell.Cell.CaseID] = true
			}
		}
	}
	ids := []string{}
	for id := range cases {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return PlanCompilerSelection(request.Suite, ids)
}

// AuditCompilerRegressions binds every curated regression to its current
// fixture, canonical oracle and concrete obligation evidence. Unexecuted or
// unrelated green cases cannot replace the preserved reproducer. This checks
// declared coverage; feature owners still judge semantic sufficiency.
// Rules: rules/compiler/compiler_testing.md §§53–54,60,62–66,68–70.
func AuditCompilerRegressions(request CompilerRegressionAudit) ([]CompilerRegressionEvidence, error) {
	if !fs.ValidPath(request.FixtureRoot) || strings.Contains(request.FixtureRoot, "\\") {
		return nil, fmt.Errorf("regression audit needs a repository-relative fixture root")
	}
	entries, err := request.Catalog.Select(CorpusRegression)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 || len(entries) > 1024 || len(entries) != len(request.Bindings) {
		return nil, fmt.Errorf("every curated regression needs one explicit evidence binding")
	}
	graph, err := AuditCompilerEvidence(request.Suite, request.Obligations, request.Histories)
	if err != nil {
		return nil, err
	}
	evidence := map[string]CompilerObligationEvidence{}
	for _, obligation := range graph {
		evidence[obligation.ID] = obligation
	}
	definitions := map[string]CompilerObligation{}
	for _, obligation := range request.Obligations {
		definitions[obligation.ID] = obligation
	}
	cases := map[string]CompilerTestCase{}
	for _, c := range request.Suite.Cases {
		cases[c.ID] = c
	}
	bindings := map[string][]string{}
	for _, b := range request.Bindings {
		if _, duplicate := bindings[b.RegressionID]; duplicate || b.RegressionID == "" || len(b.Obligations) == 0 || len(b.Obligations) > 1024 {
			return nil, fmt.Errorf("regression bindings need unique identities and explicit obligations")
		}
		ids := slices.Clone(b.Obligations)
		sort.Strings(ids)
		for i, id := range ids {
			if _, ok := definitions[id]; !ok || i > 0 && ids[i-1] == id {
				return nil, fmt.Errorf("unknown/duplicate regression obligation")
			}
		}
		bindings[b.RegressionID] = ids
	}
	out := []CompilerRegressionEvidence{}
	for _, entry := range entries {
		ids, ok := bindings[entry.ID]
		if !ok || !fs.ValidPath(entry.Input) || strings.Contains(entry.Input, "\\") {
			return nil, fmt.Errorf("regression must have a bound repository-relative preserved fixture")
		}
		row := CompilerRegressionEvidence{Provenance: *entry.Regression, Satisfied: true, Obligations: []CompilerObligationEvidence{}}
		for _, id := range ids {
			matching := map[string]bool{}
			for _, binding := range definitions[id].Bindings {
				c := cases[binding.CaseID]
				if path.Join(request.FixtureRoot, c.Fixture) == entry.Input && c.Contract == entry.Oracle {
					matching[c.ID] = true
				}
			}
			if len(matching) == 0 {
				return nil, fmt.Errorf("regression %q is not exercised by obligation %q with its current fixture/oracle", entry.ID, id)
			}
			observed := cloneRegressionObligation(evidence[id])
			reproduced := false
			for _, cell := range observed.Cells {
				if matching[cell.Cell.CaseID] && cell.State == "passed" {
					reproduced = true
				}
			}
			row.Satisfied = row.Satisfied && observed.Satisfied && reproduced
			row.Obligations = append(row.Obligations, observed)
		}
		out = append(out, row)
	}
	return out, nil
}

// AuditCompilerRegressionRetirement verifies a review against every obligation
// of the previous audit and actual replacement-suite evidence. Naming a passing
// but unrelated case, fabricating a retired-ID alias or omitting affected scope
// cannot certify retirement. Returned gaps require review/tracking, not a pass.
// No corpus entry or fixture is removed by this read-only operation.
// Rules: rules/compiler/compiler_testing.md §§53–54,60,65–66,70.
func AuditCompilerRegressionRetirement(previous CompilerRegressionEvidence, review RegressionRetirement,
	suite CompilerSuite, obligations []CompilerObligation, histories []CompilerCellHistory,
) ([]string, error) {
	if err := previous.Provenance.Validate(); err != nil {
		return nil, err
	}
	if review.CaseID != previous.Provenance.CaseID || len(previous.Obligations) == 0 || len(previous.Obligations) > 1024 {
		return nil, fmt.Errorf("retirement must identify the previously audited regression")
	}
	if _, err := AuditRegressionRetirement(review); err != nil {
		return nil, err
	}
	before, after := []string{}, slices.Clone(review.Obligations)
	for _, obligation := range previous.Obligations {
		before = append(before, obligation.ID)
	}
	sort.Strings(before)
	sort.Strings(after)
	if !slices.Equal(before, after) {
		return nil, fmt.Errorf("retirement omits or changes the previously affected obligations")
	}
	for i, id := range before {
		if strings.TrimSpace(id) == "" || i > 0 && before[i-1] == id {
			return nil, fmt.Errorf("invalid previous regression obligation identity")
		}
	}
	graph, err := AuditCompilerEvidence(suite, obligations, histories)
	if err != nil {
		return nil, err
	}
	current := map[string]CompilerObligationEvidence{}
	for _, obligation := range graph {
		current[obligation.ID] = obligation
	}
	known := map[string]bool{}
	for _, c := range suite.Cases {
		known[c.ID] = true
	}
	gaps := []string{}
	for _, id := range before {
		row, exists := current[id]
		covered := exists && row.Satisfied && len(review.Replacements[id]) > 0
		for _, replacement := range review.Replacements[id] {
			if !known[replacement] {
				return nil, fmt.Errorf("retirement names an unknown replacement case %q", replacement)
			}
			bound, passed := false, false
			for _, cell := range row.Cells {
				if cell.Cell.CaseID == replacement {
					bound = true
					passed = passed || cell.State == "passed"
				}
			}
			if exists && !bound {
				return nil, fmt.Errorf("replacement %q does not serve affected obligation %q", replacement, id)
			}
			covered = covered && bound && passed
		}
		if !covered {
			gaps = append(gaps, id)
		}
	}
	return gaps, nil
}

// cloneRegressionObligation detaches current evidence between regression rows
// and their producers; observation metadata cannot be weakened through aliases.
// Rules: rules/compiler/compiler_testing.md §§53–54,60,70.
func cloneRegressionObligation(row CompilerObligationEvidence) CompilerObligationEvidence {
	row.Cells = slices.Clone(row.Cells)
	for i := range row.Cells {
		row.Cells[i].Cell = cloneCompilerCell(row.Cells[i].Cell)
	}
	return row
}
