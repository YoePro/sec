package testsupport

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"testing/fstest"
	"time"
)

// regressionAuditFixture joins existing independent harness/evidence fixtures;
// the regression identity intentionally differs from the current runner case.
// Rules: rules/compiler/compiler_testing.md §§53–54,64–66,70.
func regressionAuditFixture(t *testing.T) CompilerRegressionAudit {
	t.Helper()
	suite, obligations, histories := evidenceFixture(t)
	r := testRegression()
	r.PreservedInput, r.CurrentOracle = "fixtures/input.txt", suite.Cases[0].Contract
	catalog, err := NewCorpusCatalog([]CorpusCase{{ID: r.CaseID, Input: r.PreservedInput, Oracle: r.CurrentOracle, Roles: []CorpusRole{CorpusConformance, CorpusRegression}, Regression: &r}})
	if err != nil {
		t.Fatal(err)
	}
	return CompilerRegressionAudit{FixtureRoot: "fixtures", Suite: suite, Catalog: catalog, Bindings: []CompilerRegressionBinding{{RegressionID: r.CaseID, Obligations: []string{"obligation"}}}, Obligations: obligations, Histories: histories}
}

// TestRegressionSuiteBindings requires actual execution of the preserved input
// under the current oracle and retains its stable provenance and matrix cells.
// Rules: rules/compiler/compiler_testing.md §§53–54,62–66,70.
func TestRegressionSuiteBindings(t *testing.T) {
	r := regressionAuditFixture(t)
	rows, err := AuditCompilerRegressions(r)
	if err != nil || len(rows) != 1 || !rows[0].Satisfied || rows[0].Provenance.Tracking != "BUG-000070" || len(rows[0].Obligations[0].Cells) != 2 {
		t.Fatal(rows, err)
	}
	for _, histories := range [][]CompilerCellHistory{nil, r.Histories[:1]} {
		missing := r
		missing.Histories = histories
		actual, err := AuditCompilerRegressions(missing)
		if err != nil || actual[0].Satisfied {
			t.Fatal("historical AfterFix text certified missing execution", actual, err)
		}
	}
	r.Histories[0].Quarantine = &CompilerQuarantine{Reason: "known failure", Owner: "test owner", Tracking: "issue-1"}
	quarantined, err := AuditCompilerRegressions(r)
	if err != nil || quarantined[0].Satisfied {
		t.Fatal("quarantined regression certified", quarantined, err)
	}
	rows[0].Obligations[0].Cells[0].Cell.Dimensions["analysis-depth"] = "mutated"
	if reflect.DeepEqual(rows[0].Obligations[0].Cells[0].Cell, r.Histories[0].Attempts[0].Cell) {
		t.Fatal("regression evidence aliases execution metadata")
	}
	for _, history := range r.Histories {
		if history.Attempts[0].Cell.Dimensions["analysis-depth"] == "mutated" {
			t.Fatal("regression evidence mutated its producer")
		}
	}
}

// TestRegressionSuiteSelection bridges stable defect identities and ordinary
// case identities without dropping controls or selecting unrelated tests.
// Rules: rules/compiler/compiler_testing.md §§52–54,64(3–5),66,70.
func TestRegressionSuiteSelection(t *testing.T) {
	r := regressionAuditFixture(t)
	unrelated := r.Suite.Cases[0]
	unrelated.ID = "unrelated"
	r.Suite.Cases = append(r.Suite.Cases, unrelated)
	plan, err := PlanCompilerRegressionSelection(r, []string{r.Bindings[0].RegressionID})
	if err != nil || len(plan.Cases) != 2 || !plan.Cases[0].Selected || plan.Cases[1].Selected {
		t.Fatal(plan, err)
	}
	for _, selected := range [][]string{{"unknown"}, {r.Bindings[0].RegressionID, r.Bindings[0].RegressionID}, {"case-1"}} {
		if plan, err := PlanCompilerRegressionSelection(r, selected); err == nil || len(plan.Cases) != 0 {
			t.Fatal("wrong regression selection exposed", plan, err)
		}
	}
}

// TestRegressionSuiteRejectsDrift proves that provenance cannot silently drift
// away from the actual fixture, current rule, obligation or registered case.
// Rules: rules/compiler/compiler_testing.md §§53–54,60,65–66,70.
func TestRegressionSuiteRejectsDrift(t *testing.T) {
	for _, mutate := range []func(*CompilerRegressionAudit){
		func(r *CompilerRegressionAudit) { r.FixtureRoot = "../outside" },
		func(r *CompilerRegressionAudit) { r.FixtureRoot = "different-root" },
		func(r *CompilerRegressionAudit) { r.Bindings = nil },
		func(r *CompilerRegressionAudit) { r.Bindings[0].RegressionID = "unknown" },
		func(r *CompilerRegressionAudit) { r.Bindings[0].Obligations = nil },
		func(r *CompilerRegressionAudit) { r.Bindings[0].Obligations = []string{"obligation", "obligation"} },
		func(r *CompilerRegressionAudit) { r.Bindings[0].Obligations = []string{"unknown"} },
		func(r *CompilerRegressionAudit) { r.Suite.Cases[0].Fixture = "different.txt" },
		func(r *CompilerRegressionAudit) { r.Suite.Cases[0].Contract = "superseded-contract" },
		func(r *CompilerRegressionAudit) { r.Obligations[0].Bindings[0].CaseID = "missing-case" },
	} {
		r := regressionAuditFixture(t)
		mutate(&r)
		if rows, err := AuditCompilerRegressions(r); err == nil || rows != nil {
			t.Fatal("drift or malformed metadata partially certified", rows, err)
		}
	}
}

// TestRegressionCannotInheritControlPass proves that an otherwise satisfied
// obligation cannot hide an entirely unexecuted preserved reproducer, including
// during retirement review. Non-applicability is not positive regression evidence.
// Rules: rules/compiler/compiler_testing.md §§46,50–54,64,70.
func TestRegressionCannotInheritControlPass(t *testing.T) {
	r := regressionAuditFixture(t)
	r.Suite.Cases[0].Matrix.Plans = []MatrixPlan{{ID: "unsupported", Target: "target", Variant: "test", ABI: "test", Capabilities: map[string]bool{"replay": false}}}
	r.Suite.Cases[0].Matrix.Requirements[0].Capabilities = []string{"replay"}
	control := compilerSuiteForTest().Cases[0]
	control.ID, control.Fixture = "control", "control.txt"
	r.Suite.Cases = append(r.Suite.Cases, control)
	r.Obligations[0].Bindings = append(r.Obligations[0].Bindings, CompilerEvidenceBinding{CaseID: control.ID, RequirementID: "obligation-1"})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	results, err := RunCompilerSuite(ctx, fstest.MapFS{"input.txt": {Data: []byte("input")}, "control.txt": {Data: []byte("control")}}, r.Suite, nil, func(_ context.Context, invocation CompilerInvocation) (CompilerObservation, error) {
		if invocation.CaseID != "control" {
			t.Fatal("inapplicable reproducer executed")
		}
		return CompilerObservation{Completed: true, Facts: []CompilerFact{{Kind: "value", Value: "expected"}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r.Histories = nil
	for _, result := range results {
		if result.Completed {
			r.Histories = append(r.Histories, CompilerCellHistory{CellID: result.Cell.ID, Attempts: []CompilerCaseResult{result}})
		}
	}
	graph, err := AuditCompilerEvidence(r.Suite, r.Obligations, r.Histories)
	if err != nil || !graph[0].Satisfied {
		t.Fatal("control must satisfy the general declared obligation", graph, err)
	}
	rows, err := AuditCompilerRegressions(r)
	if err != nil || rows[0].Satisfied {
		t.Fatal("regression inherited the unrelated control pass", rows, err)
	}
	review := RegressionRetirement{CaseID: rows[0].Provenance.CaseID, Reason: "hypothetical replacement", Review: "review-1", Obligations: []string{"obligation"}, Replacements: map[string][]string{"obligation": {"case-1"}}}
	if gaps, err := AuditCompilerRegressionRetirement(rows[0], review, r.Suite, r.Obligations, r.Histories); err != nil || len(gaps) != 1 {
		t.Fatal("unexecuted replacement inherited the control pass", gaps, err)
	}
}

// TestRegressionRetirementRequiresExecutedReplacements rejects unexecuted,
// quarantined and unrelated replacements and requires the complete old scope.
// This audits hypothetical reviews; it does not retire any repository test.
// Rules: rules/compiler/compiler_testing.md §§53–54,60,65–66,70.
func TestRegressionRetirementRequiresExecutedReplacements(t *testing.T) {
	r := regressionAuditFixture(t)
	rows, err := AuditCompilerRegressions(r)
	if err != nil {
		t.Fatal(err)
	}
	review := RegressionRetirement{CaseID: rows[0].Provenance.CaseID, Reason: "covered by current ordinary suite", Review: "review-1", Obligations: []string{"obligation"}, Replacements: map[string][]string{"obligation": {"case-1"}}}
	if gaps, err := AuditCompilerRegressionRetirement(rows[0], review, r.Suite, r.Obligations, r.Histories); err != nil || len(gaps) != 0 {
		t.Fatal(gaps, err)
	}
	for _, histories := range [][]CompilerCellHistory{nil, r.Histories[:1]} {
		gaps, err := AuditCompilerRegressionRetirement(rows[0], review, r.Suite, r.Obligations, histories)
		if err != nil || !reflect.DeepEqual(gaps, []string{"obligation"}) {
			t.Fatal("replacement name/historical pass bit certified missing execution", gaps, err)
		}
	}
	bad := review
	bad.Obligations = []string{"different-obligation"}
	if _, err := AuditCompilerRegressionRetirement(rows[0], bad, r.Suite, r.Obligations, r.Histories); err == nil {
		t.Fatal("affected scope silently changed")
	}
	previous := rows[0]
	previous.Obligations = append(slices.Clone(previous.Obligations), CompilerObligationEvidence{ID: "cleanup"})
	if _, err := AuditCompilerRegressionRetirement(previous, review, r.Suite, r.Obligations, r.Histories); err == nil {
		t.Fatal("review silently dropped a previously affected obligation")
	}
	bad = review
	bad.Replacements = map[string][]string{"obligation": {"missing"}}
	if _, err := AuditCompilerRegressionRetirement(rows[0], bad, r.Suite, r.Obligations, r.Histories); err == nil {
		t.Fatal("unknown replacement accepted")
	}
	unrelated := r.Suite.Cases[0]
	unrelated.ID = "unrelated"
	r.Suite.Cases = append(r.Suite.Cases, unrelated)
	bad.Replacements = map[string][]string{"obligation": {"unrelated"}}
	if _, err := AuditCompilerRegressionRetirement(rows[0], bad, r.Suite, r.Obligations, r.Histories); err == nil {
		t.Fatal("unrelated replacement accepted")
	}
	r.Histories[0].Quarantine = &CompilerQuarantine{Reason: "known failure", Owner: "test owner", Tracking: "issue-1"}
	if gaps, err := AuditCompilerRegressionRetirement(rows[0], review, r.Suite, r.Obligations, r.Histories); err != nil || len(gaps) != 1 {
		t.Fatal("quarantined replacement certified", gaps, err)
	}
}
